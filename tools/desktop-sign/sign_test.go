// Package desktopsign has only the test of sign.sh.
package desktopsign

import (
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// sign.sh, with stand-ins for the Mac's tools. notarytool gives one answer
// after another: "COMMAND: ANSWER" is what the script must ask next, and what
// it gets.
func TestSignAsksAgainOnlyWhenTheConnectionBreaksOff(t *testing.T) {
	for _, p := range []string{"jq", "openssl"} {
		if _, err := exec.LookPath(p); err != nil {
			t.Skipf("%s isn't installed", p)
		}
	}
	if _, err := os.ReadFile("sign.sh"); err != nil { // (go test's cache follows what the test itself reads)
		t.Fatal(err)
	}
	const (
		sent     = `out {"id":"id-1","message":"Successfully uploaded file"}`
		accepted = `out {"id":"id-1","message":"Processing complete","status":"Accepted"}`
		invalid  = `out {"id":"id-1","message":"Processing complete","status":"Invalid"}`
		lost     = `err Error: HTTPError(statusCode: nil, error: Error Domain=NSURLErrorDomain Code=-1001 "The request timed out.")`
		midway   = `both {"id":"id-1","status":"In Progress"}`
		offline  = `err Error: The Internet connection appears to be offline.`
		down     = `err Error: HTTP status code: 503. Service unavailable.`
		refused  = `err Error: HTTP status code: 403. A required agreement is missing or has expired.`
		late     = `out {"id":"id-1","message":"Timeout of 1800.0 second(s) was reached before processing completed.","status":"In Progress"}`
	)
	dmg := []string{"submit: " + sent, "wait: " + accepted}
	for _, tt := range []struct {
		name  string
		asked []string // about the app, then about the disk image
		fails string   // what it says when it fails; "": it signs both
	}{
		{"accepted", append([]string{"submit: " + sent, "wait: " + accepted}, dmg...), ""},
		{"cut off while waiting", append([]string{"submit: " + sent, "wait: " + lost, "wait: " + down, "wait: " + accepted}, dmg...), ""},
		{"cut off with the state so far", append([]string{"submit: " + sent, "wait: " + midway, "wait: " + accepted}, dmg...), ""},
		{"cut off while sending", append([]string{"submit: " + offline, "submit: " + lost, "submit: " + sent, "wait: " + accepted}, dmg...), ""},
		{"cut off for the disk image", []string{"submit: " + sent, "wait: " + accepted, "submit: " + sent, "wait: " + lost, "wait: " + accepted}, ""},
		{"never comes through again", []string{"submit: " + sent, "wait: " + lost, "wait: " + lost, "wait: " + lost, "wait: " + lost, "wait: " + lost, "log: " + lost},
			"Apple did not notarize app.zip: no answer"},
		{"never sent", []string{"submit: " + lost, "submit: " + lost, "submit: " + lost}, "Apple did not notarize app.zip: no answer"},
		{"invalid", []string{"submit: " + sent, "wait: " + invalid, "log: " + `out {"issues":["not signed"]}`}, "Apple did not notarize app.zip: Invalid"},
		{"invalid, after a break", []string{"submit: " + sent, "wait: " + lost, "wait: " + invalid, "log: " + `out {"issues":["not signed"]}`}, "Apple did not notarize app.zip: Invalid"},
		{"refused", []string{"submit: " + refused}, "Apple did not notarize app.zip: no answer"},
		{"no verdict in time", []string{"submit: " + sent, "wait: " + late, "log: " + lost}, "Apple did not notarize app.zip: In Progress"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir, bin := t.TempDir(), t.TempDir()
			app := filepath.Join(dir, "Collie.app")
			if err := os.MkdirAll(filepath.Join(app, "Contents/MacOS"), 0o700); err != nil {
				t.Fatal(err)
			}
			for i, a := range tt.asked {
				os.WriteFile(filepath.Join(bin, fmt.Sprint(i+1)), []byte(a+"\n"), 0o600)
			}
			for name, script := range map[string]string{
				"codesign": "", "ditto": "", "spctl": "", "sleep": "",
				"hdiutil":  `for f; do :; done; : > "$f"`,
				"security": `[ "$1" != find-identity ] || echo '  1) ABC "Developer ID Application: Acme (TEAM123456)"'`,
				"xcrun": `[ "$1" = notarytool ] || exit 0
shift
case "$*" in *" --key-id KEY --issuer ISSUER"*) ;; *) echo "without the key: $*" >&2; exit 9 ;; esac
case "$1" in wait|log) [ "$2" = id-1 ] || { echo "of another: $*" >&2; exit 9; } ;; esac
echo "$1" >> ` + bin + `/asked
n="$(grep -c . ` + bin + `/asked)"
read -r want how what < ` + bin + `/"$n" || exit 9
[ "$want" = "$1:" ] || { echo "asked $1, not $want" >&2; exit 9; }
[ "$how" = err ] || echo "$what"
[ "$how" = out ] || { [ "$how" = err ] || what="Error: The request timed out."; echo "$what" >&2; exit 1; }`,
			} {
				if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/bash\n"+script+"\n"), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			cmd := exec.Command("/bin/bash", "sign.sh", app, filepath.Join(dir, "Collie.dmg"))
			cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"),
				"APPLE_CERTIFICATE="+base64.StdEncoding.EncodeToString([]byte("x")), "APPLE_CERTIFICATE_PASSWORD=x",
				"APPLE_TEAM_ID=TEAM123456", "APPLE_API_ISSUER=ISSUER", "APPLE_API_KEY_ID=KEY", "APPLE_API_KEY=x")
			b, err := cmd.CombinedOutput()
			out := string(b)
			asked, _ := os.ReadFile(filepath.Join(bin, "asked"))
			if n := strings.Count(string(asked), "\n"); n != len(tt.asked) {
				t.Errorf("asked Apple %d times, want %d: %s", n, len(tt.asked), strings.Fields(string(asked)))
			}
			if tt.fails == "" && (err != nil || !strings.Contains(out, "Notarized Collie.dmg (id-1)")) {
				t.Errorf("failed: %v", err)
			}
			if tt.fails != "" && (err == nil || !strings.Contains(out, "::error::"+tt.fails)) {
				t.Errorf("want it to fail and say %q, got %v", tt.fails, err)
			}
			if t.Failed() {
				t.Log(out)
			}
		})
	}
}
