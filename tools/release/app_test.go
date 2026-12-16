package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/update"
)

// An app update signed with the release key verifies against the key in
// minisign's form, for the version it was signed for, and nothing else
// does.
func TestAppSignature(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	data := []byte("the installer")
	sig := appSign(priv, data, "Collie-Setup.exe", "0.7.61", time.Unix(1700000000, 0))
	v, err := appVerify(appKey(pub), sig, data)
	if err != nil || v != "0.7.61" {
		t.Fatalf("verify: %q %v", v, err)
	}
	text, _ := base64.StdEncoding.DecodeString(sig)
	if !strings.Contains(string(text), "trusted comment: timestamp:1700000000\tfile:Collie-Setup.exe\tversion:0.7.61\n") {
		t.Errorf("trusted comment:\n%s", text)
	}
	if _, err := appVerify(appKey(pub), sig, []byte("another installer")); err == nil {
		t.Error("another file verified")
	}
	other, _, _ := ed25519.GenerateKey(rand.Reader)
	if _, err := appVerify(appKey(other), sig, data); err == nil {
		t.Error("verified against another key")
	}
	// A changed trusted comment (another version) breaks the global
	// signature.
	forged := base64.StdEncoding.EncodeToString([]byte(strings.Replace(string(text), "version:0.7.61", "version:0.7.99", 1)))
	if _, err := appVerify(appKey(pub), forged, data); err == nil {
		t.Error("a signature with another version in it verified")
	}
}

// The app trusts the key releases are signed with: the last one in
// release.pub (`go run ./tools/release app-key` prints it for
// tauri.conf.json).
func TestAppTrustsTheReleaseKey(t *testing.T) {
	conf, err := os.ReadFile("../../" + tauriConf)
	if err != nil {
		t.Fatal(err)
	}
	got, err := trustedKey(conf)
	if err != nil {
		t.Fatal(err)
	}
	want, err := appKeyOf(update.Keys())
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("%s has plugins.updater.pubkey %s, but the release key is %s (go run ./tools/release app-key)", tauriConf, got, want)
	}
}
