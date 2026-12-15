package main

// The desktop app's updates (desktop/src-tauri/src/appupdate.rs). Tauri's
// updater installs only what a minisign signature by the key in the app
// (tauri.conf.json, plugins.updater.pubkey) vouches for, and the release
// signs it with the key it signs SHA256SUMS with. That is minisign's
// prehashed Ed25519 (algorithm "ED"): the signature is over the file's
// BLAKE2b-512 hash, and a second, global one over that signature and the
// trusted comment, where the version goes (the app refuses a signature
// made for another version: requireSignedVersion). Neither message can be
// the one SHA256SUMS.sig signs, which starts with "collie-release-v1\n".

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"golang.org/x/crypto/blake2b"

	"github.com/tattsun/collie/internal/update"
)

// tauriConf has the key the app trusts.
const tauriConf = "desktop/src-tauri/tauri.conf.json"

// keyID names a key in minisign's files: the first 8 bytes of its SHA-256.
func keyID(pub ed25519.PublicKey) []byte {
	h := sha256.Sum256(pub)
	return h[:8]
}

// appKey is the minisign public key for pub, as tauri.conf.json takes it:
// the key file's text, in base64.
func appKey(pub ed25519.PublicKey) string {
	bin := append(append([]byte("Ed"), keyID(pub)...), pub...)
	text := "untrusted comment: Collie release key\n" + base64.StdEncoding.EncodeToString(bin) + "\n"
	return base64.StdEncoding.EncodeToString([]byte(text))
}

// appSign is the minisign signature of data, the file name for version, as
// Tauri takes it: the .sig file's text, in base64.
func appSign(key ed25519.PrivateKey, data []byte, name, version string, now time.Time) string {
	pub := key.Public().(ed25519.PublicKey)
	hash := blake2b.Sum512(data)
	sig := ed25519.Sign(key, hash[:])
	trusted := fmt.Sprintf("timestamp:%d\tfile:%s\tversion:%s", now.Unix(), name, version)
	global := ed25519.Sign(key, append(append([]byte{}, sig...), trusted...))
	bin := append(append([]byte("ED"), keyID(pub)...), sig...)
	text := "untrusted comment: signature from the Collie release key\n" +
		base64.StdEncoding.EncodeToString(bin) + "\n" +
		"trusted comment: " + trusted + "\n" +
		base64.StdEncoding.EncodeToString(global) + "\n"
	return base64.StdEncoding.EncodeToString([]byte(text))
}

// appVerify checks sig (appSign's) of data against key (appKey's), as
// minisign does, and returns the version it was made for.
func appVerify(key, sig string, data []byte) (string, error) {
	kt, err := base64.StdEncoding.DecodeString(key)
	if err != nil {
		return "", fmt.Errorf("key: %w", err)
	}
	kl := strings.Split(strings.TrimRight(string(kt), "\n"), "\n")
	if len(kl) != 2 {
		return "", errors.New("key: not a minisign key")
	}
	kb, err := base64.StdEncoding.DecodeString(kl[1])
	if err != nil || len(kb) != 42 || string(kb[:2]) != "Ed" {
		return "", errors.New("key: not a minisign Ed25519 key")
	}
	pub := ed25519.PublicKey(kb[10:])
	st, err := base64.StdEncoding.DecodeString(sig)
	if err != nil {
		return "", fmt.Errorf("signature: %w", err)
	}
	sl := strings.Split(strings.TrimRight(string(st), "\n"), "\n")
	if len(sl) != 4 || !strings.HasPrefix(sl[2], "trusted comment: ") {
		return "", errors.New("signature: not a minisign signature")
	}
	sb, err := base64.StdEncoding.DecodeString(sl[1])
	if err != nil || len(sb) != 74 || string(sb[:2]) != "ED" {
		return "", errors.New("signature: not a prehashed minisign signature")
	}
	if !bytes.Equal(sb[2:10], kb[2:10]) {
		return "", errors.New("signed with another key")
	}
	global, err := base64.StdEncoding.DecodeString(sl[3])
	if err != nil || len(global) != 64 {
		return "", errors.New("signature: no global signature")
	}
	hash := blake2b.Sum512(data)
	trusted := strings.TrimPrefix(sl[2], "trusted comment: ")
	if !ed25519.Verify(pub, hash[:], sb[10:]) || !ed25519.Verify(pub, append(append([]byte{}, sb[10:]...), trusted...), global) {
		return "", errors.New("the signature doesn't match")
	}
	for _, kv := range strings.Split(trusted, "\t") {
		if v, ok := strings.CutPrefix(kv, "version:"); ok {
			return v, nil
		}
	}
	return "", errors.New("signature: no version")
}

// The update the app finds at
// https://github.com/<repo>/releases/latest/download/latest-<os>.json
// (Tauri's static JSON).
type appManifest struct {
	Version   string                 `json:"version"`
	Notes     string                 `json:"notes"`
	PubDate   string                 `json:"pub_date"`
	Platforms map[string]appPlatform `json:"platforms"`
}

type appPlatform struct {
	Signature string `json:"signature"`
	URL       string `json:"url"`
}

// trustedKey is the key the app trusts, from tauri.conf.json.
func trustedKey(conf []byte) (string, error) {
	var c struct {
		Plugins struct {
			Updater struct {
				Pubkey string `json:"pubkey"`
			} `json:"updater"`
		} `json:"plugins"`
	}
	if err := json.Unmarshal(conf, &c); err != nil {
		return "", err
	}
	if c.Plugins.Updater.Pubkey == "" {
		return "", errors.New("no plugins.updater.pubkey")
	}
	return c.Plugins.Updater.Pubkey, nil
}

// appKeyOf is the key the apps are to trust: the last in release.pub, the
// one releases are signed with once a new key has been added
// (docs/releasing.md#replacing-the-key).
func appKeyOf(keys []ed25519.PublicKey) (string, error) {
	if len(keys) == 0 {
		return "", errors.New("no keys in " + pubFile)
	}
	return appKey(keys[len(keys)-1]), nil
}

// app signs an app update for a release and writes its JSON:
//
//	release app -tag v0.4.0 -url URL -platforms darwin-aarch64,darwin-x86_64 -out latest-darwin.json Collie.app.tar.gz
func app(args []string) error {
	fs := flag.NewFlagSet("app", flag.ExitOnError)
	tag := fs.String("tag", "", "release tag, e.g. v0.4.0")
	url := fs.String("url", "", "where the app downloads FILE from")
	platforms := fs.String("platforms", "", "Tauri's platforms it is for, comma separated (darwin-aarch64, windows-x86_64, …)")
	notes := fs.String("notes", "", "the release notes or a link to them")
	out := fs.String("out", "", "the JSON file to write")
	_ = fs.Parse(args)
	if *tag == "" || *url == "" || *platforms == "" || *out == "" || fs.NArg() != 1 {
		usage()
	}
	version := strings.TrimPrefix(*tag, "v")
	key, err := update.ParsePrivateKey(os.Getenv("COLLIE_SIGNING_KEY"))
	if err != nil {
		return fmt.Errorf("COLLIE_SIGNING_KEY: %w", err)
	}
	data, err := os.ReadFile(fs.Arg(0))
	if err != nil {
		return err
	}
	sig := appSign(key, data, filepath.Base(fs.Arg(0)), version, time.Now())
	// Signed with a key of release.pub, as SHA256SUMS is (sign checks
	// the same): the apps out there trust the one that was last in it when
	// they were built. This app is to trust the last one now, which signs
	// the releases after a new key's first (docs/releasing.md).
	pub := key.Public().(ed25519.PublicKey)
	if !slices.ContainsFunc(update.Keys(), func(k ed25519.PublicKey) bool { return k.Equal(pub) }) {
		return errors.New("COLLIE_SIGNING_KEY is none of the keys in " + pubFile)
	}
	if v, err := appVerify(appKey(pub), sig, data); err != nil || v != version {
		return fmt.Errorf("the signature doesn't verify: %v", err)
	}
	conf, err := os.ReadFile(tauriConf)
	if err != nil {
		return fmt.Errorf("%w (run from the repository root)", err)
	}
	trusted, err := trustedKey(conf)
	if err != nil {
		return fmt.Errorf("%s: %w", tauriConf, err)
	}
	if want, err := appKeyOf(update.Keys()); err != nil || trusted != want {
		return fmt.Errorf("the app trusts another key than the last in %s: put `go run ./tools/release app-key` into %s", pubFile, tauriConf)
	}
	m := appManifest{Version: version, Notes: *notes, PubDate: time.Now().UTC().Format(time.RFC3339), Platforms: map[string]appPlatform{}}
	for _, p := range strings.Split(*platforms, ",") {
		m.Platforms[strings.TrimSpace(p)] = appPlatform{Signature: sig, URL: *url}
	}
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(*out, append(b, '\n'), 0o644); err != nil {
		return err
	}
	fmt.Printf("signed %s for %s: %s\n", fs.Arg(0), *tag, *out)
	return nil
}

// trustInApp makes pub the key the app trusts, in tauri.conf.json.
func trustInApp(pub ed25519.PublicKey) error {
	conf, err := os.ReadFile(tauriConf)
	if err != nil {
		return err
	}
	old, err := trustedKey(conf)
	if err != nil {
		return fmt.Errorf("%s: %w", tauriConf, err)
	}
	quoted := func(s string) []byte { return []byte(`"` + s + `"`) }
	if bytes.Count(conf, quoted(old)) != 1 {
		return fmt.Errorf("%s: can't find plugins.updater.pubkey", tauriConf)
	}
	return os.WriteFile(tauriConf, bytes.Replace(conf, quoted(old), quoted(appKey(pub)), 1), 0o644)
}

// appKeyCmd prints the key for tauri.conf.json.
func appKeyCmd() error {
	k, err := appKeyOf(update.Keys())
	if err != nil {
		return err
	}
	fmt.Println(k)
	return nil
}
