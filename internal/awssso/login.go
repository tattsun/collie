package awssso

// AWS Sign-In with console credentials, as `aws login --remote` does it:
// the person opens AWS's sign-in page, signs in (or picks a console session
// they have open), and AWS shows them a code to paste back. Collie trades
// the code for the identity's own credentials (15 minutes) and a refresh
// token, both bound to a key only Collie holds (DPoP, RFC 9449). The
// refresh token renews the credentials for as long as AWS's sign-in session
// lasts (the "sign-in duration" of the IAM user or role: 12 hours unless an
// administrator changed it, at most 90 days).
//
// The endpoints are AWS Sign-In's AuthorizeOAuth2Access and
// CreateOAuth2Token, with the public client AWS's own tools use for the
// cross-device flow. What AWS documents of them, and what only the AWS CLI's
// and SDKs' code shows (the DPoP proof, the shape of the pasted code), is
// in docs/bedrock.md.

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// loginClientID is AWS's public client for signing in from another device
// (`aws login --remote`).
const loginClientID = "arn:aws:signin:::devtools/cross-device"

// LoginToken is a sign-in with console credentials: what renews it, and the
// identity's own short-lived credentials. None of it is ever handed out:
// those credentials are the person's console identity, which may do far
// more than the role.
type LoginToken struct {
	ClientID     string `json:"clientId"`
	RefreshToken string `json:"refreshToken"` // a new one comes with every renewal
	// DPoPKey proves that a request comes from the holder of the sign-in:
	// AWS binds the refresh token to it (PEM, EC P-256).
	DPoPKey string      `json:"dpopKey"`
	Creds   Credentials `json:"creds"`
	// Identity is who signed in: an IAM user's, the root user's or a role
	// session's ARN ("" if AWS didn't say).
	Identity string `json:"identity,omitempty"`
}

// LoginRequest is a sign-in waiting for its code: the page to open, and
// what Collie checks the code against (never shown anywhere).
type LoginRequest struct {
	Region   string
	URL      string // AWS's sign-in page
	state    string
	verifier string
	key      *ecdsa.PrivateKey
}

// Outcomes of a sign-in with console credentials that are the person's to
// fix, not Collie's.
var (
	ErrBadCode      = errors.New("that isn't the code from AWS's page: copy all of it and paste it here")
	ErrOtherSignIn  = errors.New("that code belongs to another sign-in: start again")
	ErrCodeExpired  = errors.New("the code expired before it reached Collie: start again")
	ErrNoPermission = errors.New("AWS doesn't let this identity sign in this way: it needs signin:AuthorizeOAuth2Access and signin:CreateOAuth2Token (the SignInLocalDevelopmentAccess policy)")
	// ErrRefused: AWS turned down the sign-in for a reason it doesn't give
	// (also what it would answer if it stopped accepting the client ID of
	// its own tools from Collie).
	ErrRefused = errors.New("AWS refused the sign-in")
)

func randomString(n int) (string, error) {
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_" // 64: no bias
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	for i := range b {
		b[i] = alphabet[b[i]%64]
	}
	return string(b), nil
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func (c *Client) redirectURI(region string) string {
	return c.base("signin", region) + "/v1/sessions/confirmation"
}

// StartLogin prepares a sign-in in region: the PKCE verifier, the state
// that ties the pasted code to it, and the key the sign-in is bound to.
func (c *Client) StartLogin(region string) (LoginRequest, error) {
	verifier, err := randomString(64)
	if err != nil {
		return LoginRequest{}, err
	}
	state, err := randomHex(16)
	if err != nil {
		return LoginRequest{}, err
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return LoginRequest{}, err
	}
	sum := sha256.Sum256([]byte(verifier))
	q := url.Values{
		"response_type":         {"code"},
		"client_id":             {loginClientID},
		"state":                 {state},
		"code_challenge_method": {"SHA-256"},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(sum[:])},
		"scope":                 {"openid"},
		"redirect_uri":          {c.redirectURI(region)},
	}
	return LoginRequest{Region: region, URL: c.base("signin", region) + "/v1/authorize?" + q.Encode(),
		state: state, verifier: verifier, key: key}, nil
}

var (
	b64Encodings = []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding}
	bareCodeRe   = regexp.MustCompile(`^[\x21-\x7e]+$`)
)

// minCode is shorter than any code AWS hands out (they run to well over a
// thousand characters): a shorter one is a typo or a partial copy.
const minCode = 16

// ParseLoginCode reads what the person pasted: the code AWS's page shows
// (the AWS CLI reads it as base64 of "state=…&code=…"), the address of that
// page (…/v1/sessions/confirmation?code=…&state=…), or the code alone. A
// state that doesn't match the sign-in's is refused; without one, PKCE
// still ties the code to this sign-in.
func ParseLoginCode(pasted, state string) (string, error) {
	s := strings.Join(strings.Fields(pasted), "") // a copy may break the lines
	if s == "" || len(s) > 16<<10 {
		return "", ErrBadCode
	}
	var q url.Values
	if strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "http://") {
		u, err := url.Parse(s)
		if err != nil {
			return "", ErrBadCode
		}
		q = u.Query()
	} else {
		for _, enc := range b64Encodings {
			b, err := enc.DecodeString(s)
			if err != nil || !utf8.Valid(b) {
				continue
			}
			if v, err := url.ParseQuery(string(b)); err == nil && v.Get("code") != "" {
				q = v
				break
			}
		}
	}
	if q == nil {
		if len(s) < minCode || !bareCodeRe.MatchString(s) {
			return "", ErrBadCode
		}
		return s, nil
	}
	code := q.Get("code")
	if len(code) < minCode || !bareCodeRe.MatchString(code) {
		return "", ErrBadCode
	}
	if st := q.Get("state"); st != "" && st != state {
		return "", ErrOtherSignIn
	}
	return code, nil
}

// loginOutput is CreateOAuth2Token's answer to AWS's tools: the access
// token is a set of credentials.
type loginOutput struct {
	AccessToken *struct {
		AccessKeyID     string `json:"accessKeyId"`
		SecretAccessKey string `json:"secretAccessKey"`
		SessionToken    string `json:"sessionToken"`
	} `json:"accessToken"`
	ExpiresIn    int64  `json:"expiresIn"`
	RefreshToken string `json:"refreshToken"`
	IDToken      string `json:"idToken"`
}

func (o loginOutput) creds(now time.Time) (Credentials, error) {
	a := o.AccessToken
	if a == nil || a.AccessKeyID == "" || a.SecretAccessKey == "" || a.SessionToken == "" {
		return Credentials{}, errors.New("AWS Sign-In sent incomplete credentials")
	}
	ttl := time.Duration(o.ExpiresIn) * time.Second
	if ttl <= 0 || ttl > time.Hour {
		ttl = 15 * time.Minute // AWS's documented longest
	}
	return Credentials{AccessKeyID: a.AccessKeyID, SecretAccessKey: a.SecretAccessKey, SessionToken: a.SessionToken,
		Expiration: now.Add(ttl)}, nil
}

// loginToken calls CreateOAuth2Token with a DPoP proof made with key.
func (c *Client) loginToken(ctx context.Context, region string, key *ecdsa.PrivateKey, body map[string]any) (loginOutput, error) {
	u := c.base("signin", region) + "/v1/token"
	proof, err := dpopProof(key, u, time.Now())
	if err != nil {
		return loginOutput{}, err
	}
	var raw json.RawMessage
	if err := c.call(ctx, http.MethodPost, u, body, map[string]string{"DPoP": proof}, &raw); err != nil {
		return loginOutput{}, err
	}
	// The API's model has the answer as the body; take it wrapped too.
	var wrap struct {
		TokenOutput json.RawMessage `json:"tokenOutput"`
	}
	if json.Unmarshal(raw, &wrap) == nil && len(wrap.TokenOutput) > 0 {
		raw = wrap.TokenOutput
	}
	var out loginOutput
	if err := json.Unmarshal(raw, &out); err != nil {
		return loginOutput{}, errors.New("AWS Sign-In sent a token Collie can't use")
	}
	return out, nil
}

// FinishLogin trades the code of a sign-in for its tokens.
func (c *Client) FinishLogin(ctx context.Context, req LoginRequest, code string) (LoginToken, error) {
	out, err := c.loginToken(ctx, req.Region, req.key, map[string]any{
		"clientId": loginClientID, "grantType": "authorization_code", "code": code,
		"codeVerifier": req.verifier, "redirectUri": c.redirectURI(req.Region),
	})
	if err != nil {
		return LoginToken{}, loginError(err)
	}
	cr, err := out.creds(time.Now())
	if err != nil {
		return LoginToken{}, err
	}
	if out.RefreshToken == "" {
		return LoginToken{}, errors.New("AWS Sign-In sent no refresh token")
	}
	der, err := x509.MarshalECPrivateKey(req.key)
	if err != nil {
		return LoginToken{}, err
	}
	return LoginToken{ClientID: loginClientID, RefreshToken: out.RefreshToken,
		DPoPKey: string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: der})),
		Creds:   cr, Identity: idTokenSubject(out.IDToken)}, nil
}

// loginError says what a failed code exchange means for the person.
func loginError(err error) error {
	switch {
	case is(err, "AUTHCODE_EXPIRED"):
		return ErrCodeExpired
	case is(err, "INSUFFICIENT_PERMISSIONS"):
		return ErrNoPermission
	case status(err) >= 400 && status(err) < 500 && status(err) != 429:
		return fmt.Errorf("%w (%v)", ErrRefused, err)
	}
	return err
}

// RefreshLogin renews a sign-in's credentials (and its refresh token,
// which AWS replaces each time: only the newest one works).
func (c *Client) RefreshLogin(ctx context.Context, region string, t LoginToken) (LoginToken, error) {
	key, err := parseDPoPKey(t.DPoPKey)
	if err != nil {
		return LoginToken{}, err
	}
	out, err := c.loginToken(ctx, region, key, map[string]any{
		"clientId": t.ClientID, "grantType": "refresh_token", "refreshToken": t.RefreshToken,
	})
	if err != nil {
		return LoginToken{}, err
	}
	cr, err := out.creds(time.Now())
	if err != nil {
		return LoginToken{}, err
	}
	t.Creds = cr
	if out.RefreshToken != "" {
		t.RefreshToken = out.RefreshToken
	}
	return t, nil
}

// loginOver reports whether a renewal failed because the sign-in session is
// over (it ended, was revoked, the password changed, the permission was
// taken away), as opposed to a passing failure.
func loginOver(err error) bool {
	s := status(err)
	return s >= 400 && s < 500 && s != 408 && s != 429
}

func parseDPoPKey(s string) (*ecdsa.PrivateKey, error) {
	b, _ := pem.Decode([]byte(s))
	if b == nil {
		return nil, errors.New("the sign-in's key is missing: sign in again")
	}
	k, err := x509.ParseECPrivateKey(b.Bytes)
	if err != nil || k.Curve != elliptic.P256() {
		return nil, errors.New("the sign-in's key is unreadable: sign in again")
	}
	return k, nil
}

// dpopProof is a DPoP proof (RFC 9449) for a POST to htu: a JWT signed
// with key (ES256) that carries its public half.
func dpopProof(key *ecdsa.PrivateKey, htu string, now time.Time) (string, error) {
	pub, err := key.PublicKey.Bytes() // 0x04 || X || Y
	if err != nil || len(pub) != 65 {
		return "", errors.New("unusable sign-in key")
	}
	enc := base64.RawURLEncoding
	header, _ := json.Marshal(map[string]any{"typ": "dpop+jwt", "alg": "ES256",
		"jwk": map[string]string{"kty": "EC", "crv": "P-256", "x": enc.EncodeToString(pub[1:33]), "y": enc.EncodeToString(pub[33:])}})
	jti, err := randomHex(16)
	if err != nil {
		return "", err
	}
	payload, _ := json.Marshal(map[string]any{"htm": http.MethodPost, "htu": htu, "iat": now.Unix(), "jti": jti})
	msg := enc.EncodeToString(header) + "." + enc.EncodeToString(payload)
	sum := sha256.Sum256([]byte(msg))
	r, s, err := ecdsa.Sign(rand.Reader, key, sum[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64) // r || s, as JWS wants (not ASN.1)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return msg + "." + enc.EncodeToString(sig), nil
}

var (
	arnRe     = regexp.MustCompile(`^arn:aws:(iam|sts)::[0-9]{12}:[A-Za-z0-9+=,.@_/:-]+$`)
	iamUserRe = regexp.MustCompile(`^arn:aws:iam::[0-9]{12}:(user/.+|root)$`)
)

// idTokenSubject is who signed in, from the ID token AWS sent with the
// first tokens ("" if it can't be read). It came straight from AWS over
// TLS, so its signature isn't checked: it is only shown.
func idTokenSubject(tok string) string {
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		return ""
	}
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return ""
	}
	var v struct {
		Sub string `json:"sub"`
	}
	if json.Unmarshal(b, &v) != nil || len(v.Sub) > 2048 || !arnRe.MatchString(v.Sub) {
		return ""
	}
	return v.Sub
}

// IAMUser reports whether identity is an IAM user or the root user (not a
// role session): its sign-in lasts 12 hours unless an administrator set
// another sign-in duration.
func IAMUser(identity string) bool {
	return iamUserRe.MatchString(identity)
}
