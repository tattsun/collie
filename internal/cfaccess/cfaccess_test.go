package cfaccess

import (
	"context"
	"crypto"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const testAUD = "4714c1358e65fe4b408ad6d432a5f878f08194bdb4752441fd56faefa9b2b6f2"

// fakeTeam is a Cloudflare Access team: it publishes keys at
// /cdn-cgi/access/certs, as https://<team>.cloudflareaccess.com does, and
// signs tokens with them.
type fakeTeam struct {
	srv     *httptest.Server
	fetches atomic.Int32
	mu      sync.Mutex
	keys    map[string]*rsa.PrivateKey
	down    bool
}

func newTeam(t *testing.T) *fakeTeam {
	t.Helper()
	ft := &fakeTeam{keys: map[string]*rsa.PrivateKey{}}
	ft.addKey(t, "k1")
	ft.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/cdn-cgi/access/certs" {
			http.NotFound(w, r)
			return
		}
		ft.fetches.Add(1)
		ft.mu.Lock()
		defer ft.mu.Unlock()
		if ft.down {
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		var keys []map[string]string
		for kid, k := range ft.keys {
			keys = append(keys, map[string]string{"kid": kid, "kty": "RSA", "alg": "RS256", "use": "sig",
				"n": b64(k.N.Bytes()), "e": b64(big.NewInt(int64(k.E)).Bytes())})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": keys, "public_cert": map[string]string{}, "public_certs": []any{}})
	}))
	t.Cleanup(ft.srv.Close)
	return ft
}

func (ft *fakeTeam) addKey(t *testing.T, kid string) *rsa.PrivateKey {
	t.Helper()
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	ft.mu.Lock()
	ft.keys[kid] = k
	ft.mu.Unlock()
	return k
}

func (ft *fakeTeam) setDown(d bool) {
	ft.mu.Lock()
	ft.down = d
	ft.mu.Unlock()
}

func (ft *fakeTeam) host() string { return strings.TrimPrefix(ft.srv.URL, "https://") }

func (ft *fakeTeam) verifier(t *testing.T, aud ...string) *Verifier {
	t.Helper()
	if len(aud) == 0 {
		aud = []string{testAUD}
	}
	v, err := New(ft.host(), aud)
	if err != nil {
		t.Fatal(err)
	}
	v.Client = ft.srv.Client()
	return v
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func (ft *fakeTeam) claims() map[string]any {
	now := time.Now()
	return map[string]any{
		"aud": []string{testAUD}, "email": "alice@example.com", "sub": "7335d417-61da-459d-899c-0a01c76a2f94",
		"iss": "https://" + ft.host(), "type": "app", "identity_nonce": "6ei69kawdKzMIAPF",
		"iat": now.Unix(), "nbf": now.Unix(), "exp": now.Add(time.Hour).Unix(), "country": "JP",
	}
}

// sign makes an RS256 token with the team's key kid.
func (ft *fakeTeam) sign(t *testing.T, kid string, claims map[string]any) string {
	t.Helper()
	ft.mu.Lock()
	k := ft.keys[kid]
	ft.mu.Unlock()
	if k == nil {
		var err error
		if k, err = rsa.GenerateKey(rand.Reader, 2048); err != nil {
			t.Fatal(err)
		}
	}
	return signWith(t, k, map[string]any{"alg": "RS256", "kid": kid, "typ": "JWT"}, claims)
}

func signWith(t *testing.T, k *rsa.PrivateKey, hdr, claims map[string]any) string {
	t.Helper()
	h, _ := json.Marshal(hdr)
	c, _ := json.Marshal(claims)
	in := b64(h) + "." + b64(c)
	sum := sha256.Sum256([]byte(in))
	sig, err := rsa.SignPKCS1v15(rand.Reader, k, crypto.SHA256, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	return in + "." + b64(sig)
}

func TestValidTokenPasses(t *testing.T) {
	ft := newTeam(t)
	v := ft.verifier(t)
	c, err := v.Verify(context.Background(), ft.sign(t, "k1", ft.claims()))
	if err != nil {
		t.Fatal(err)
	}
	if c.Email != "alice@example.com" || c.Expires.Before(time.Now()) {
		t.Fatalf("claims: %+v", c)
	}
	// aud as a single string, as some tokens carry it.
	cl := ft.claims()
	cl["aud"] = testAUD
	if _, err := v.Verify(context.Background(), ft.sign(t, "k1", cl)); err != nil {
		t.Fatalf("aud as a string: %v", err)
	}
	// One of several applications.
	v2 := ft.verifier(t, "0000", testAUD)
	if _, err := v2.Verify(context.Background(), ft.sign(t, "k1", ft.claims())); err != nil {
		t.Fatalf("second AUD: %v", err)
	}
}

func TestTokensThatDontCount(t *testing.T) {
	ft := newTeam(t)
	v := ft.verifier(t)
	v.Leeway = 0
	good := ft.claims()
	with := func(k string, val any) map[string]any {
		c := map[string]any{}
		for k, v := range good {
			c[k] = v
		}
		if val == nil {
			delete(c, k)
		} else {
			c[k] = val
		}
		return c
	}
	k1 := func() *rsa.PrivateKey { ft.mu.Lock(); defer ft.mu.Unlock(); return ft.keys["k1"] }()
	tampered := func() string {
		tok := ft.sign(t, "k1", good)
		p := strings.Split(tok, ".")
		c, _ := json.Marshal(with("email", "mallory@example.com"))
		return p[0] + "." + b64(c) + "." + p[2]
	}()
	// HS256 keyed with the public key: the classic algorithm confusion.
	hs := func() string {
		pub, _ := x509.MarshalPKIXPublicKey(&k1.PublicKey)
		h, _ := json.Marshal(map[string]any{"alg": "HS256", "kid": "k1"})
		c, _ := json.Marshal(good)
		in := b64(h) + "." + b64(c)
		m := hmac.New(sha256.New, pub)
		m.Write([]byte(in))
		return in + "." + b64(m.Sum(nil))
	}()
	none := func() string {
		h, _ := json.Marshal(map[string]any{"alg": "none", "kid": "k1"})
		c, _ := json.Marshal(good)
		return b64(h) + "." + b64(c) + "."
	}()
	cases := map[string]string{
		"wrong application":         ft.sign(t, "k1", with("aud", []string{"another-app"})),
		"no aud":                    ft.sign(t, "k1", with("aud", nil)),
		"another team":              ft.sign(t, "k1", with("iss", "https://other.cloudflareaccess.com")),
		"no iss":                    ft.sign(t, "k1", with("iss", nil)),
		"expired":                   ft.sign(t, "k1", with("exp", time.Now().Add(-time.Second).Unix())),
		"no expiry":                 ft.sign(t, "k1", with("exp", nil)),
		"not valid yet":             ft.sign(t, "k1", with("nbf", time.Now().Add(time.Hour).Unix())),
		"issued in the future":      ft.sign(t, "k1", with("iat", time.Now().Add(time.Hour).Unix())),
		"key the team never had":    ft.sign(t, "k9", good),
		"other key, known kid":      signWith(t, ft.addKeyless(t), map[string]any{"alg": "RS256", "kid": "k1"}, good),
		"tampered claims":           tampered,
		"alg none":                  none,
		"HS256 with the public key": hs,
		"garbage":                   "not.a.token",
		"two parts":                 "a.b",
		"huge":                      strings.Repeat("a", maxToken+1),
	}
	for name, tok := range cases {
		_, err := v.Verify(context.Background(), tok)
		if !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: got %v, want ErrInvalid", name, err)
		}
	}
	if _, err := v.Verify(context.Background(), ""); !errors.Is(err, ErrMissing) {
		t.Errorf("no token: got %v", err)
	}
}

// addKeyless makes a key the team doesn't publish.
func (ft *fakeTeam) addKeyless(t *testing.T) *rsa.PrivateKey {
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestRotatedKeyIsFetched(t *testing.T) {
	ft := newTeam(t)
	v := ft.verifier(t)
	if err := v.Prefetch(context.Background()); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	v.Now = func() time.Time { return now }
	// Cloudflare rotates: tokens come signed with a new key.
	ft.addKey(t, "k2")
	now = now.Add(time.Minute)
	if _, err := v.Verify(context.Background(), ft.sign(t, "k2", ft.claims())); err != nil {
		t.Fatalf("new key: %v", err)
	}
	// Tokens with unknown keys don't make it fetch on every request.
	before := ft.fetches.Load()
	for range 20 {
		if _, err := v.Verify(context.Background(), ft.sign(t, "nope", ft.claims())); !errors.Is(err, ErrInvalid) {
			t.Fatalf("unknown key: %v", err)
		}
	}
	if n := ft.fetches.Load() - before; n > 0 {
		t.Fatalf("fetched %d more times within %v", n, minFetchGap)
	}
}

func TestKeysUnavailable(t *testing.T) {
	ft := newTeam(t)
	ft.setDown(true)
	v := ft.verifier(t)
	if _, err := v.Verify(context.Background(), ft.sign(t, "k1", ft.claims())); !errors.Is(err, ErrKeys) {
		t.Fatalf("got %v, want ErrKeys", err)
	}
	// Once they could be fetched, the keys stay in use through an outage.
	ft.setDown(false)
	now := time.Now().Add(time.Minute)
	v.Now = func() time.Time { return now }
	if _, err := v.Verify(context.Background(), ft.sign(t, "k1", ft.claims())); err != nil {
		t.Fatal(err)
	}
	ft.setDown(true)
	now = now.Add(2 * refreshEvery)
	cl := ft.claims()
	cl["exp"] = now.Add(time.Hour).Unix()
	if _, err := v.Verify(context.Background(), ft.sign(t, "k1", cl)); err != nil {
		t.Fatalf("during an outage: %v", err)
	}
}

func TestKeysAreNotTakenFromRedirects(t *testing.T) {
	ft := newTeam(t)
	redir := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, ft.srv.URL+r.URL.Path, http.StatusFound)
	}))
	defer redir.Close()
	v, err := New(strings.TrimPrefix(redir.URL, "https://"), []string{testAUD})
	if err != nil {
		t.Fatal(err)
	}
	v.Client = ft.srv.Client()
	cl := ft.claims()
	cl["iss"] = redir.URL
	if _, err := v.Verify(context.Background(), ft.sign(t, "k1", cl)); !errors.Is(err, ErrKeys) {
		t.Fatalf("got %v, want ErrKeys", err)
	}
}

func TestTeamHost(t *testing.T) {
	for in, want := range map[string]string{
		"myteam":                               "myteam.cloudflareaccess.com",
		"myteam.cloudflareaccess.com":          "myteam.cloudflareaccess.com",
		"https://MyTeam.cloudflareaccess.com/": "myteam.cloudflareaccess.com",
		" myteam.cloudflareaccess.com ":        "myteam.cloudflareaccess.com",
	} {
		if got, err := TeamHost(in); err != nil || got != want {
			t.Errorf("%q: got %q, %v", in, got, err)
		}
	}
	for _, in := range []string{"", "http://myteam.cloudflareaccess.com", "https://myteam.cloudflareaccess.com/cdn-cgi/access/certs",
		"user@myteam.cloudflareaccess.com", "my team"} {
		if got, err := TeamHost(in); err == nil {
			t.Errorf("%q: accepted as %q", in, got)
		}
	}
	if _, err := New("myteam", []string{" ", ""}); err == nil {
		t.Error("no AUD accepted")
	}
	if _, err := New("myteam", []string{"a b"}); err == nil {
		t.Error("AUD with a space accepted")
	}
}

// A client that goes away while its request fetches the keys doesn't keep
// everyone else from having them.
func TestCancelledRequestDoesNotBlockKeys(t *testing.T) {
	ft := newTeam(t)
	v := ft.verifier(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := v.Verify(ctx, ft.sign(t, "k1", ft.claims())); err != nil {
		t.Fatalf("cancelled request: %v", err)
	}
	if _, err := v.Verify(context.Background(), ft.sign(t, "k1", ft.claims())); err != nil {
		t.Fatalf("next request: %v", err)
	}
}
