// Package cfaccess checks the token Cloudflare Access adds to every request
// it lets through (the Cf-Access-Jwt-Assertion header), so that Collie
// itself refuses what reaches it any other way: a host name no Access
// application covers, a policy that lets everyone in by mistake, or a path
// around Cloudflare to the server.
//
// The token is an RS256 JWT signed with the team's keys, published at
// https://<team>.cloudflareaccess.com/cdn-cgi/access/certs. A token counts
// when its signature is good, it was issued by that team (iss), it is for
// one of the expected Access applications (aud) and it is within its
// lifetime (exp, nbf).
package cfaccess

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Header carries the token on requests from Cloudflare to the origin.
const Header = "Cf-Access-Jwt-Assertion"

const (
	// refreshEvery is how long fetched keys are used before they are
	// fetched again (in the background). Cloudflare rotates them every six
	// weeks and keeps the old one valid for a week; a key revoked by hand
	// stops working here within this time.
	refreshEvery = time.Hour
	// minFetchGap keeps tokens with unknown key ids from making Collie
	// fetch the keys on every request.
	minFetchGap  = 30 * time.Second
	fetchTimeout = 15 * time.Second
	maxToken     = 16 << 10
	maxCerts     = 1 << 20
	minRSABits   = 2048
)

// Errors Verify returns (wrapped with the details).
var (
	// ErrMissing: the request carries no token at all.
	ErrMissing = errors.New("no Cloudflare Access token (Cf-Access-Jwt-Assertion header)")
	// ErrInvalid: the token is there but doesn't count.
	ErrInvalid = errors.New("Cloudflare Access token rejected")
	// ErrKeys: the team's keys couldn't be fetched, so nothing can be
	// checked.
	ErrKeys = errors.New("can't get the Cloudflare Access keys")
)

// Claims is what Collie uses of a valid token.
type Claims struct {
	// Email of the user Access signed in (empty for service tokens).
	Email   string
	Subject string
	Expires time.Time
}

// Verifier checks tokens for one Access team and a set of applications.
type Verifier struct {
	issuer string // https://<team>.cloudflareaccess.com
	certs  string
	aud    []string

	// Client fetches the keys (nil: a default with a timeout).
	Client *http.Client
	// Now is the clock (tests).
	Now func() time.Time
	// Leeway allows for clocks a little apart (default 30 seconds).
	Leeway time.Duration

	fetchMu sync.Mutex // one fetch at a time
	mu      sync.Mutex
	keys    map[string]*rsa.PublicKey
	fetched time.Time // last successful fetch
	tried   time.Time // last attempt
	lastErr error
}

// New makes a Verifier for a team domain (myteam.cloudflareaccess.com,
// its https:// URL, or just "myteam") and the Application Audience (AUD)
// tags of the Access applications in front of Collie.
func New(team string, aud []string) (*Verifier, error) {
	host, err := TeamHost(team)
	if err != nil {
		return nil, err
	}
	v := &Verifier{issuer: "https://" + host, certs: "https://" + host + "/cdn-cgi/access/certs", Leeway: 30 * time.Second}
	for _, a := range aud {
		a = strings.TrimSpace(a)
		if a == "" {
			continue
		}
		if strings.ContainsAny(a, " \t\r\n,\"") {
			return nil, fmt.Errorf("--cf-access-aud: %q is not an Application Audience (AUD) tag", a)
		}
		v.aud = append(v.aud, a)
	}
	if len(v.aud) == 0 {
		return nil, errors.New("--cf-access-aud: give the Application Audience (AUD) tag of the Access application")
	}
	return v, nil
}

// TeamHost reads a team domain as the host name tokens are issued by.
func TeamHost(team string) (string, error) {
	t := strings.ToLower(strings.TrimSpace(team))
	bad := fmt.Errorf("--cf-access-team-domain %q: give your team domain, e.g. myteam.cloudflareaccess.com", team)
	if strings.HasPrefix(t, "http://") {
		return "", bad
	}
	t = strings.TrimSuffix(strings.TrimPrefix(t, "https://"), "/")
	if t == "" || strings.ContainsAny(t, "/?#@ ") {
		return "", bad
	}
	if !strings.Contains(t, ".") && !strings.Contains(t, ":") {
		t += ".cloudflareaccess.com"
	}
	u, err := url.Parse("https://" + t)
	if err != nil || u.Host != t || u.Hostname() == "" {
		return "", bad
	}
	return t, nil
}

// Issuer is the iss tokens must carry.
func (v *Verifier) Issuer() string { return v.issuer }

// Audiences are the AUD tags accepted.
func (v *Verifier) Audiences() []string { return append([]string(nil), v.aud...) }

func (v *Verifier) now() time.Time {
	if v.Now != nil {
		return v.Now()
	}
	return time.Now()
}

func (v *Verifier) client() *http.Client {
	if v.Client != nil {
		return v.Client
	}
	return &http.Client{Timeout: 10 * time.Second}
}

// Prefetch fetches the keys (at start, so the first request needn't wait).
func (v *Verifier) Prefetch(ctx context.Context) error { return v.refresh(ctx, true) }

// Verify checks a token and returns its claims.
func (v *Verifier) Verify(ctx context.Context, token string) (Claims, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return Claims{}, ErrMissing
	}
	invalid := func(why string) (Claims, error) { return Claims{}, fmt.Errorf("%w: %s", ErrInvalid, why) }
	if len(token) > maxToken {
		return invalid("too long")
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return invalid("not a JWT")
	}
	var hdr struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
	}
	if err := decodePart(parts[0], &hdr); err != nil {
		return invalid("bad header")
	}
	// Only what Access signs with: never "none", nor an HMAC that could
	// be keyed with the public key.
	if hdr.Alg != "RS256" {
		return invalid("unexpected algorithm " + fmt.Sprintf("%q", hdr.Alg))
	}
	if hdr.Kid == "" {
		return invalid("no key id")
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return invalid("bad signature encoding")
	}
	key, err := v.key(ctx, hdr.Kid)
	if err != nil {
		return Claims{}, err
	}
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if rsa.VerifyPKCS1v15(key, crypto.SHA256, sum[:], sig) != nil {
		return invalid("bad signature")
	}
	var c struct {
		Iss   string   `json:"iss"`
		Aud   audience `json:"aud"`
		Exp   *float64 `json:"exp"`
		Nbf   *float64 `json:"nbf"`
		Iat   *float64 `json:"iat"`
		Email string   `json:"email"`
		Sub   string   `json:"sub"`
	}
	if err := decodePart(parts[1], &c); err != nil {
		return invalid("bad claims")
	}
	if c.Iss != v.issuer {
		return invalid(fmt.Sprintf("issued by %q, not %q", c.Iss, v.issuer))
	}
	if !v.audOK(c.Aud) {
		return invalid("for another Access application (aud)")
	}
	now := v.now()
	if c.Exp == nil {
		return invalid("no expiry")
	}
	exp := unix(*c.Exp)
	if !now.Before(exp.Add(v.Leeway)) {
		return invalid("expired")
	}
	if c.Nbf != nil && now.Add(v.Leeway).Before(unix(*c.Nbf)) {
		return invalid("not valid yet")
	}
	if c.Iat != nil && now.Add(v.Leeway).Before(unix(*c.Iat)) {
		return invalid("issued in the future")
	}
	return Claims{Email: c.Email, Subject: c.Sub, Expires: exp}, nil
}

func (v *Verifier) audOK(got audience) bool {
	for _, a := range got {
		for _, want := range v.aud {
			if a == want {
				return true
			}
		}
	}
	return false
}

// audience is the aud claim: a string or a list of them.
type audience []string

func (a *audience) UnmarshalJSON(b []byte) error {
	var one string
	if err := json.Unmarshal(b, &one); err == nil {
		*a = audience{one}
		return nil
	}
	var many []string
	if err := json.Unmarshal(b, &many); err != nil {
		return err
	}
	*a = many
	return nil
}

func unix(f float64) time.Time { return time.Unix(int64(f), 0) }

func decodePart(s string, v any) error {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// key returns the public key a token names, fetching the keys when it is
// one not seen yet (Cloudflare rotated them).
func (v *Verifier) key(ctx context.Context, kid string) (*rsa.PublicKey, error) {
	v.mu.Lock()
	k, ok := v.keys[kid]
	stale := v.now().Sub(v.fetched) > refreshEvery
	v.mu.Unlock()
	if ok {
		if stale {
			go func() { _ = v.refresh(context.Background(), false) }()
		}
		return k, nil
	}
	if err := v.refresh(ctx, true); err != nil {
		return nil, err
	}
	v.mu.Lock()
	k, ok = v.keys[kid]
	v.mu.Unlock()
	if !ok {
		return nil, fmt.Errorf("%w: signed with a key the team doesn't publish (kid %q)", ErrInvalid, kid)
	}
	return k, nil
}

// refresh fetches the keys, unless that was just tried. wait: wait for a
// fetch already under way (else leave it to that one).
func (v *Verifier) refresh(ctx context.Context, wait bool) error {
	if wait {
		v.fetchMu.Lock()
	} else if !v.fetchMu.TryLock() {
		return nil
	}
	defer v.fetchMu.Unlock()
	v.mu.Lock()
	if !v.tried.IsZero() && v.now().Sub(v.tried) < minFetchGap {
		err := v.lastErr
		v.mu.Unlock()
		return err
	}
	v.tried = v.now()
	v.mu.Unlock()
	// Not cut short when the request that asked goes away: its failure
	// would count for everyone until the next try.
	fctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), fetchTimeout)
	defer cancel()
	keys, err := v.fetch(fctx)
	v.mu.Lock()
	defer v.mu.Unlock()
	if err != nil {
		// (The keys fetched before stay in use.)
		v.lastErr = fmt.Errorf("%w from %s: %v", ErrKeys, v.certs, err)
		return v.lastErr
	}
	v.keys, v.fetched, v.lastErr = keys, v.now(), nil
	return nil
}

func (v *Verifier) fetch(ctx context.Context) (map[string]*rsa.PublicKey, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, v.certs, nil)
	if err != nil {
		return nil, err
	}
	c := *v.client()
	// The keys come from the team's own address, never from where a
	// redirect points.
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var body struct {
		Keys []struct {
			Kid string `json:"kid"`
			Kty string `json:"kty"`
			Alg string `json:"alg"`
			N   string `json:"n"`
			E   string `json:"e"`
		} `json:"keys"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxCerts)).Decode(&body); err != nil {
		return nil, fmt.Errorf("reading the keys: %v", err)
	}
	keys := map[string]*rsa.PublicKey{}
	for _, k := range body.Keys {
		if k.Kty != "RSA" || k.Kid == "" || (k.Alg != "" && k.Alg != "RS256") {
			continue
		}
		n, err1 := base64.RawURLEncoding.DecodeString(k.N)
		e, err2 := base64.RawURLEncoding.DecodeString(k.E)
		if err1 != nil || err2 != nil || len(e) == 0 || len(e) > 4 {
			continue
		}
		pub := &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: int(new(big.Int).SetBytes(e).Int64())}
		if pub.N.BitLen() < minRSABits || pub.E < 3 {
			continue
		}
		keys[k.Kid] = pub
	}
	if len(keys) == 0 {
		return nil, errors.New("no RSA keys in the answer")
	}
	return keys, nil
}
