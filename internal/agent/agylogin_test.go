package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeAgy is a stand-in for `agy acp --login`, as it talks.
const fakeAgy = `#!/bin/sh
[ "$1 $2" = "acp --login" ] || { echo "wrong arguments: $*" >&2; exit 2; }
echo "Open this link in a browser to log in with Google:"
echo
echo "  https://accounts.google.com/o/oauth2/auth?client_id=x&state=y"
echo
echo "Then paste the authorization code, or the full URL of the page you land on, and press Enter:"
echo
read code
if [ "$code" = "good-code" ]; then echo "Logged in."; exit 0; fi
echo "couldn't log in: token exchange failed: oauth2: \"invalid_grant\" \"Malformed auth code.\""
exit 1
`

func TestAntigravityLogin(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "agy")
	if err := os.WriteFile(bin, []byte(fakeAgy), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		code string
		ok   bool
	}{{"good-code", true}, {"bad", false}} {
		l, err := StartAntigravityLogin(Config{Bin: bin, Cwd: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		u, err := l.URL(10 * time.Second)
		if err != nil || u != "https://accounts.google.com/o/oauth2/auth?client_id=x&state=y" {
			t.Fatalf("url = %q, %v", u, err)
		}
		if err := l.Code(tc.code); err != nil {
			t.Fatal(err)
		}
		select {
		case <-l.Exited():
		case <-time.After(10 * time.Second):
			t.Fatal("it didn't exit")
		}
		err = l.Result()
		if tc.ok && err != nil {
			t.Fatalf("%s: %v", tc.code, err)
		}
		if !tc.ok && (err == nil || !strings.Contains(err.Error(), "Malformed auth code")) {
			t.Fatalf("%s: %v", tc.code, err)
		}
		l.Close()
	}
}
