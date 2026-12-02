package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/awssso"
)

// fakeToolsSocket answers one request per connection with answer.
func fakeToolsSocket(t *testing.T, answer func(req map[string]any) map[string]any) string {
	t.Helper()
	sock := filepath.Join(t.TempDir(), "collie.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			line, _ := bufio.NewReader(c).ReadBytes('\n')
			var req map[string]any
			_ = json.Unmarshal(line, &req)
			_ = json.NewEncoder(c).Encode(answer(req))
			c.Close()
		}
	}()
	return sock
}

func TestAWSCredentialsHelper(t *testing.T) {
	exp := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	creds := awssso.Credentials{AccessKeyID: "ASIA1", SecretAccessKey: "s", SessionToken: "t", Expiration: exp}
	var asked string
	sock := fakeToolsSocket(t, func(req map[string]any) map[string]any {
		asked, _ = req["method"].(string)
		return map[string]any{"jsonrpc": "2.0", "id": req["id"], "result": creds.Export()}
	})
	var out, errOut bytes.Buffer
	if code := awsCredentials(sock, &out, &errOut); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	if asked != "collie/aws-credentials" {
		t.Fatalf("asked %q", asked)
	}
	// What Claude Code's awsCredentialExport accepts: AccessKeyId,
	// SecretAccessKey and SessionToken at the top level (or under
	// Credentials), and an Expiration it can parse.
	var v map[string]any
	if err := json.Unmarshal(out.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"AccessKeyId", "SecretAccessKey", "SessionToken", "Expiration"} {
		if s, _ := v[k].(string); s == "" {
			t.Fatalf("%s missing: %s", k, out.String())
		}
	}
	if got, err := time.Parse(time.RFC3339, v["Expiration"].(string)); err != nil || !got.Equal(exp) {
		t.Fatalf("expiration %v (%v)", got, err)
	}

	// Collie refuses: the message goes to stderr, nothing to stdout.
	sock = fakeToolsSocket(t, func(req map[string]any) map[string]any {
		return map[string]any{"jsonrpc": "2.0", "id": req["id"], "error": map[string]any{"code": -32000, "message": "sign in again under Account → Agent accounts"}}
	})
	out.Reset()
	errOut.Reset()
	if code := awsCredentials(sock, &out, &errOut); code == 0 || out.Len() != 0 || !strings.Contains(errOut.String(), "sign in again") {
		t.Fatalf("refused: %d %q %q", code, out.String(), errOut.String())
	}
	// No Collie there.
	if code := awsCredentials(filepath.Join(t.TempDir(), "none.sock"), &out, &errOut); code == 0 {
		t.Fatal("no socket")
	}
}
