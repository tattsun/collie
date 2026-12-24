// Package cfaccesstest stands in for a Cloudflare Access team in tests: it
// publishes signing keys where Access does and signs tokens with them.
package cfaccesstest

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"time"

	"github.com/tattsun/collie/internal/cfaccess"
)

// AUD is the Application Audience tag of the test application.
const AUD = "4714c1358e65fe4b408ad6d432a5f878f08194bdb4752441fd56faefa9b2b6f2"

// Team is a fake Access team at an HTTPS test server.
type Team struct {
	Server *httptest.Server
	key    *rsa.PrivateKey
}

// New starts a team; Close it when done.
func New() (*Team, error) {
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, err
	}
	t := &Team{key: k}
	t.Server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/cdn-cgi/access/certs" {
			http.NotFound(w, r)
			return
		}
		b64 := base64.RawURLEncoding.EncodeToString
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
			"kid": "k1", "kty": "RSA", "alg": "RS256", "use": "sig",
			"n": b64(k.N.Bytes()), "e": b64(big.NewInt(int64(k.E)).Bytes()),
		}}})
	}))
	return t, nil
}

func (t *Team) Close() { t.Server.Close() }

// Domain is the team domain to give Collie (host:port of the test server).
func (t *Team) Domain() string { return strings.TrimPrefix(t.Server.URL, "https://") }

// Verifier checks tokens of this team for AUD.
func (t *Team) Verifier() *cfaccess.Verifier {
	v, err := cfaccess.New(t.Domain(), []string{AUD})
	if err != nil {
		panic(err)
	}
	v.Client = t.Server.Client()
	return v
}

// Token is a token for email, valid for ttl, with the claims changed by
// edit (if not nil).
func (t *Team) Token(email string, ttl time.Duration, edit func(map[string]any)) string {
	now := time.Now()
	c := map[string]any{"aud": []string{AUD}, "email": email, "sub": "sub-" + email, "iss": "https://" + t.Domain(),
		"type": "app", "iat": now.Unix(), "nbf": now.Unix(), "exp": now.Add(ttl).Unix()}
	if edit != nil {
		edit(c)
	}
	b64 := base64.RawURLEncoding.EncodeToString
	h, _ := json.Marshal(map[string]any{"alg": "RS256", "kid": "k1", "typ": "JWT"})
	cb, _ := json.Marshal(c)
	in := b64(h) + "." + b64(cb)
	sum := sha256.Sum256([]byte(in))
	sig, err := rsa.SignPKCS1v15(rand.Reader, t.key, crypto.SHA256, sum[:])
	if err != nil {
		panic(err)
	}
	return in + "." + b64(sig)
}
