#!/bin/bash
# Signs the Mac app with the Developer ID certificate, has Apple notarize
# it, and puts it into a disk image, signed and notarized too, so that
# macOS opens it after a download. The Release workflow's publish job runs
# it, with the `release` environment's secrets (docs/releasing.md):
#
#   tools/desktop-sign/sign.sh Collie.app Collie.dmg
#
# APPLE_CERTIFICATE           the Developer ID Application certificate and
#                             its private key (.p12), base64
# APPLE_CERTIFICATE_PASSWORD  the .p12's password
# APPLE_TEAM_ID               the team the certificate belongs to
# APPLE_API_ISSUER            the App Store Connect API key's issuer ID
# APPLE_API_KEY_ID            its key ID
# APPLE_API_KEY               the key itself (the .p8's contents)
set -euo pipefail

app="$1"
dmg="$2"
for v in APPLE_CERTIFICATE APPLE_CERTIFICATE_PASSWORD APPLE_TEAM_ID APPLE_API_ISSUER APPLE_API_KEY_ID APPLE_API_KEY; do
  [ -n "${!v:-}" ] || { echo "::error::The release environment has no secret $v (docs/releasing.md)"; exit 1; }
done
[ -d "$app/Contents/MacOS" ] || { echo "not an app: $app" >&2; exit 1; }

work="$(mktemp -d)"
keychain="$work/signing.keychain-db"
cleanup() {
  security delete-keychain "$keychain" 2>/dev/null || true
  rm -rf "$work"
}
trap cleanup EXIT

# The certificate goes into a keychain of its own, for this run only.
pass="$(openssl rand -hex 24)"
security create-keychain -p "$pass" "$keychain"
security set-keychain-settings -lut 3600 "$keychain"
security unlock-keychain -p "$pass" "$keychain"
# (codesign finds identities and their chains through the search list)
security list-keychains -d user -s "$keychain" $(security list-keychains -d user | tr -d '"')
# Apple's Developer ID intermediate certificate (G2), which the chain needs:
# from https://www.apple.com/certificateauthority/, checked here against
# its SHA-256 fingerprint.
ca="$(dirname "$0")/DeveloperIDG2CA.cer"
fp="$(openssl x509 -inform DER -in "$ca" -noout -fingerprint -sha256 | cut -d= -f2 | tr a-f A-F)"
[ "$fp" = "F1:6C:D3:C5:4C:7F:83:CE:A4:BF:1A:3E:6A:08:19:C8:AA:A8:E4:A1:52:8F:D1:44:71:5F:35:06:43:D2:DF:3A" ] ||
  { echo "::error::$ca is not Apple's Developer ID G2 certificate"; exit 1; }
security import "$ca" -k "$keychain" >/dev/null
printf '%s' "$APPLE_CERTIFICATE" | base64 --decode > "$work/cert.p12"
security import "$work/cert.p12" -k "$keychain" -P "$APPLE_CERTIFICATE_PASSWORD" -T /usr/bin/codesign >/dev/null
rm -f "$work/cert.p12"
# (lets codesign use the key without asking)
security set-key-partition-list -S apple-tool:,apple:,codesign: -s -k "$pass" "$keychain" >/dev/null
identity="$(security find-identity -v -p codesigning "$keychain" |
  sed -n "s/.*\"\(Developer ID Application: .* ($APPLE_TEAM_ID)\)\".*/\1/p" | head -n1)"
[ -n "$identity" ] || { echo "::error::APPLE_CERTIFICATE holds no Developer ID Application certificate of team $APPLE_TEAM_ID"; exit 1; }
echo "Signing with $identity"

sign() {
  codesign --force --timestamp --keychain "$keychain" --sign "$identity" "$@"
}

printf '%s\n' "$APPLE_API_KEY" > "$work/key.p8"
# ask COMMAND...: runs notarytool, with its answer in notary.json.
ask() {
  local rc=0
  : > "$work/notary.json"
  xcrun notarytool "$@" --key "$work/key.p8" --key-id "$APPLE_API_KEY_ID" --issuer "$APPLE_API_ISSUER" \
    --output-format json > "$work/notary.json" 2> "$work/notary.err" || rc=$?
  cat "$work/notary.err" >&2
  return "$rc"
}
answer() { jq -r ".$1 // empty" "$work/notary.json" 2>/dev/null || true; }
# cut_off: whether the last ask ended because Apple couldn't be reached, not
# by an answer.
cut_off() {
  grep -qiE 'NSURLErrorDomain|CFNetwork|POSIXError|NWError|timed out|connection|network|offline|status ?code: *(Optional\()?(429|5[0-9][0-9])' "$work/notary.err"
}

# notarize FILE: sends FILE (a zip or a disk image) to Apple and waits for
# its verdict, half an hour at most. Only when the connection breaks off
# does it ask again: Apple goes on with what it has received.
notarize() {
  local name id='' status='' try left end=$((SECONDS + 1800))
  name="$(basename "$1")"
  for try in 1 2 3; do
    if ask submit "$1"; then id="$(answer id)"; break; fi
    if [ "$try" = 3 ] || ! cut_off; then break; fi
    echo "Couldn't reach Apple to send $name (attempt $try)"
    sleep $((try * 15))
  done
  for try in 1 2 3 4 5; do
    left=$((end - SECONDS))
    if [ -z "$id" ] || [ "$left" -le 0 ]; then break; fi
    ask wait "$id" --timeout "${left}s" || true
    status="$(answer status)"
    case "$status" in '' | 'In Progress') ;; *) break ;; esac # (a verdict)
    if [ "$try" = 5 ] || ! cut_off; then break; fi
    echo "Lost Apple while waiting for its verdict on $name ($id, attempt $try)"
    sleep $((try * 15))
  done
  if [ "$status" != Accepted ]; then
    echo "::error::Apple did not notarize $name: ${status:-no answer}"
    cat "$work/notary.json" || true
    if [ -n "$id" ]; then
      xcrun notarytool log "$id" --key "$work/key.p8" --key-id "$APPLE_API_KEY_ID" --issuer "$APPLE_API_ISSUER" || true
    fi
    exit 1
  fi
  echo "Notarized $name ($id)"
}

# Inside out: the Collie binary the app carries, then the app itself (its
# own executable and the seal over everything in it). Hardened runtime,
# as notarization requires.
sign --options runtime "$app/Contents/MacOS/collie-server"
sign --options runtime "$app"
codesign --verify --strict --deep --verbose=2 "$app"

ditto -c -k --keepParent "$app" "$work/app.zip"
notarize "$work/app.zip"
xcrun stapler staple "$app"

# The disk image: the app, and a link to Applications to drag it onto.
mkdir "$work/dmg"
ditto "$app" "$work/dmg/$(basename "$app")"
ln -s /Applications "$work/dmg/Applications"
rm -f "$dmg"
for try in 1 2 3; do
  # (hdiutil sometimes finds the image busy on CI)
  hdiutil create -volname Collie -srcfolder "$work/dmg" -fs HFS+ -format UDZO "$dmg" && break
  [ "$try" = 3 ] && exit 1
  sleep $((try * 5))
done
sign "$dmg"
notarize "$dmg"
xcrun stapler staple "$dmg"

# What Gatekeeper makes of them, as on a Mac that downloaded them.
spctl --assess --type execute --verbose=2 "$app"
spctl --assess --type open --context context:primary-signature --verbose=2 "$dmg"
