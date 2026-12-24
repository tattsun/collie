package server

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// The sign-in with the gh there is (the agent image's; on GitHub's runners,
// a recent one), against a stand-in for GitHub: Collie reads the code gh
// prints, and gets a token that lasts, whatever gh does by default.
func TestGitHubCLISignInWithGH(t *testing.T) {
	path, err := exec.LookPath("gh")
	if err != nil {
		t.Skip("no gh")
	}
	if runtime.GOOS != "linux" {
		t.Skip("gh takes the stand-in's certificate from SSL_CERT_FILE only on Linux")
	}
	version, _ := exec.Command(path, "--version").Output()
	t.Logf("%s", version)

	var mu sync.Mutex
	var scopes []string
	var hosts []string // that gh connected to
	fake := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		_ = r.ParseForm()
		form := func(kv ...string) {
			v := url.Values{}
			for i := 0; i < len(kv); i += 2 {
				v.Set(kv[i], kv[i+1])
			}
			w.Header().Set("Content-Type", "application/x-www-form-urlencoded")
			_, _ = io.WriteString(w, v.Encode())
		}
		switch r.Host + r.URL.Path {
		case "github.com/login/device/code":
			scopes = strings.Fields(r.Form.Get("scope"))
			form("device_code", "d", "user_code", "ABCD-1234", "verification_uri", gitHubDevicePage, "interval", "1", "expires_in", "900")
		case "github.com/login/oauth/access_token":
			if slices.Contains(scopes, "offline_access") { // how gh asks for a token that expires
				form("access_token", "gho_expiring456789abcdefghij0123456789", "token_type", "bearer", "expires_in", "28800",
					"refresh_token", "ghr_0123456789abcdefghij0123456789", "refresh_token_expires_in", "15897600")
				return
			}
			form("access_token", ghCLIToken, "token_type", "bearer", "scope", "gist,read:org,repo")
		case "api.github.com/graphql":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"data":{"viewer":{"login":"alice"}}}`)
		default:
			http.NotFound(w, r)
		}
	})
	cert, certFile := gitHubCert(t)
	gitHub := httptest.NewUnstartedServer(fake)
	gitHub.TLS = &tls.Config{Certificates: []tls.Certificate{cert}}
	gitHub.StartTLS()
	defer gitHub.Close()
	// Every connection gh makes comes through here, and ends at the stand-in.
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hosts = append(hosts, r.Host)
		mu.Unlock()
		if r.Method != http.MethodConnect {
			http.Error(w, "CONNECT only", http.StatusMethodNotAllowed)
			return
		}
		up, err := net.Dial("tcp", gitHub.Listener.Addr().String())
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer up.Close()
		down, _, err := http.NewResponseController(w).Hijack()
		if err != nil {
			return
		}
		defer down.Close()
		_, _ = io.WriteString(down, "HTTP/1.1 200 OK\r\n\r\n")
		go func() { _, _ = io.Copy(up, down); up.Close() }()
		_, _ = io.Copy(down, up)
	}))
	defer proxy.Close()
	home := t.TempDir()
	for k, v := range map[string]string{
		"HTTPS_PROXY": proxy.URL, "https_proxy": proxy.URL, "NO_PROXY": "", "no_proxy": "", "SSL_CERT_FILE": certFile,
		"HOME": home, "XDG_CONFIG_HOME": "", "XDG_STATE_HOME": "", "XDG_DATA_HOME": "", "XDG_CACHE_HOME": "",
	} {
		t.Setenv(k, v)
	}

	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	l := &ghCLILogin{state: "starting"}
	token, err := ghOnHost(ctx, path, &lines{fn: l.line})
	if err != nil {
		t.Fatalf("sign-in: %v\n%s", err, l.said())
	}
	if l.state != "code" || l.userCode != "ABCD-1234" {
		t.Errorf("the code: state %q, code %q; gh said:\n%s", l.state, l.userCode, l.said())
	}
	if token != ghCLIToken {
		t.Errorf("got the token %q (scopes asked for: %q), want the one that lasts", token, scopes)
	}
	mu.Lock()
	defer mu.Unlock()
	if slices.Contains(hosts, "cafe.github.com:443") {
		t.Error("gh sent usage data")
	}
}

// gitHubCert is a certificate for GitHub's names that is its own authority,
// and the file it is in.
func gitHubCert(t *testing.T) (tls.Certificate, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		DNSNames: []string{"github.com", "api.github.com"}, IsCA: true, BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "github.pem")
	if err := os.WriteFile(file, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, file
}
