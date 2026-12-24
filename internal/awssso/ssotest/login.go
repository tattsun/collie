package ssotest

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// RoleARN is the role the fake lets signed-in identities assume.
const RoleARN = "arn:aws:iam::123456789012:role/BedrockUser"

// ClientID is AWS's public client for signing in from another device.
const ClientID = "arn:aws:signin:::devtools/cross-device"

type loginCode struct {
	challenge, redirect string
	used                bool
}

type loginKeys struct {
	secret, token string
	expires       time.Time
}

// Approve does what the person does in the browser with the sign-in page
// at authURL: it checks the request as AWS would, and returns what AWS's
// confirmation page then shows (the code the AWS CLI asks for: base64 of
// "state=…&code=…"), that page's address, and the code alone.
func (f *Fake) Approve(authURL string) (shown, page, code string, err error) {
	f.Lock()
	defer f.Unlock()
	u, err := url.Parse(authURL)
	if err != nil {
		return "", "", "", err
	}
	q := u.Query()
	want := f.URL + "/signin/" + Region
	switch {
	case !strings.HasPrefix(authURL, want+"/v1/authorize?"):
		return "", "", "", fmt.Errorf("sign-in page %s is not AWS's", u.Path)
	case q.Get("client_id") != ClientID || q.Get("response_type") != "code" || q.Get("scope") != "openid":
		return "", "", "", fmt.Errorf("bad client, response type or scope: %v", q)
	case q.Get("code_challenge_method") != "SHA-256" || len(q.Get("code_challenge")) != 43 || q.Get("state") == "":
		return "", "", "", fmt.Errorf("bad PKCE or state: %v", q)
	case q.Get("redirect_uri") != want+"/v1/sessions/confirmation":
		return "", "", "", fmt.Errorf("bad redirect %q", q.Get("redirect_uri"))
	}
	code = f.next("authcode") + strings.Repeat("Zz9-", 300) // AWS's are long
	f.codes[code] = loginCode{challenge: q.Get("code_challenge"), redirect: q.Get("redirect_uri")}
	v := url.Values{"state": {q.Get("state")}, "code": {code}}
	shown = base64.StdEncoding.EncodeToString([]byte("state=" + q.Get("state") + "&code=" + code))
	return shown, q.Get("redirect_uri") + "?" + v.Encode(), code, nil
}

// RevokeLogin makes the credentials of every sign-in so far invalid (as if
// revoked early; renewals still work unless LoginEnded).
func (f *Fake) RevokeLogin() {
	f.Lock()
	defer f.Unlock()
	f.loginKeys = map[string]loginKeys{}
}

func (f *Fake) loginFail(w http.ResponseWriter, status int, exception, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Amzn-Errortype", exception)
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": code, "message": "refused " + Leak})
}

func (f *Fake) serveLogin(w http.ResponseWriter, r *http.Request, path string) {
	if r.Method != http.MethodPost || path != "/v1/token" {
		f.loginFail(w, 404, "ResourceNotFoundException", "RESOURCE_NOT_FOUND")
		return
	}
	var in map[string]string
	if r.Header.Get("Content-Type") != "application/json" || json.NewDecoder(r.Body).Decode(&in) != nil {
		f.loginFail(w, 400, "ValidationException", "INVALID_REQUEST")
		return
	}
	jwk, ok := f.checkDPoP(r.Header.Get("DPoP"), f.URL+"/signin/"+Region+"/v1/token")
	if !ok || in["clientId"] != ClientID {
		f.loginFail(w, 400, "ValidationException", "INVALID_REQUEST")
		return
	}
	if f.LoginDown {
		f.loginFail(w, 500, "InternalServerException", "server_error")
		return
	}
	switch in["grantType"] {
	case "authorization_code":
		f.Calls["login:code"]++
		c, found := f.codes[in["code"]]
		sum := sha256.Sum256([]byte(in["codeVerifier"]))
		switch {
		case !found || c.used:
			f.loginFail(w, 401, "AccessDeniedException", "AUTHCODE_EXPIRED")
		case f.LoginNoPermission:
			f.loginFail(w, 401, "AccessDeniedException", "INSUFFICIENT_PERMISSIONS")
		case f.LoginRefuse || in["redirectUri"] != c.redirect || base64.RawURLEncoding.EncodeToString(sum[:]) != c.challenge:
			f.loginFail(w, 400, "ValidationException", "INVALID_REQUEST")
		default:
			c.used = true
			f.codes[in["code"]] = c
			f.issueLogin(w, jwk, true)
		}
	case "refresh_token":
		f.Calls["login:refresh"]++
		switch {
		case f.LoginEnded:
			f.loginFail(w, 401, "AccessDeniedException", "TOKEN_EXPIRED")
		case f.loginRefresh[in["refreshToken"]] != jwk:
			// Unknown, used before, or sent with another key.
			f.loginFail(w, 400, "ValidationException", "INVALID_REQUEST")
		default:
			delete(f.loginRefresh, in["refreshToken"]) // a new one replaces it
			f.issueLogin(w, jwk, false)
		}
	default:
		f.loginFail(w, 400, "ValidationException", "unsupported_grant_type")
	}
}

func (f *Fake) issueLogin(w http.ResponseWriter, jwk string, first bool) {
	ttl := f.LoginTTL
	if ttl == 0 {
		ttl = 15 * time.Minute
	}
	f.n++
	akid := fmt.Sprintf("ASIALOGIN%011d", f.n)
	k := loginKeys{secret: fmt.Sprintf("loginSecret/%030d", f.n), token: fmt.Sprintf("IQoJloginToken%s%06d", strings.Repeat("Qw+/", 40), f.n),
		expires: time.Now().Add(ttl)}
	f.loginKeys[akid] = k
	rt := f.next("loginrt") + strings.Repeat("r", 600)
	f.loginRefresh[rt] = jwk
	out := map[string]any{
		"accessToken": map[string]any{"accessKeyId": akid, "secretAccessKey": k.secret, "sessionToken": k.token},
		"tokenType":   "aws_sigv4", "expiresIn": int64(ttl / time.Second), "refreshToken": rt,
	}
	if first {
		enc := base64.RawURLEncoding
		claims, _ := json.Marshal(map[string]any{"sub": f.Identity, "aws_home_region": Region, "iat": time.Now().Unix()})
		out["idToken"] = enc.EncodeToString([]byte(`{"alg":"ES384","typ":"JWT"}`)) + "." + enc.EncodeToString(claims) + ".c2ln"
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

// checkDPoP checks a DPoP proof as RFC 9449 says, and returns the public
// key it was made with (as "x.y").
func (f *Fake) checkDPoP(proof, htu string) (string, bool) {
	parts := strings.Split(proof, ".")
	if len(parts) != 3 {
		return "", false
	}
	enc := base64.RawURLEncoding
	var h struct {
		Typ, Alg string
		JWK      struct{ Kty, Crv, X, Y string } `json:"jwk"`
	}
	var p struct {
		Htm, Htu, Jti string
		Iat           int64
	}
	hb, err1 := enc.DecodeString(parts[0])
	pb, err2 := enc.DecodeString(parts[1])
	sig, err3 := enc.DecodeString(parts[2])
	if err1 != nil || err2 != nil || err3 != nil || json.Unmarshal(hb, &h) != nil || json.Unmarshal(pb, &p) != nil {
		return "", false
	}
	if h.Typ != "dpop+jwt" || h.Alg != "ES256" || h.JWK.Kty != "EC" || h.JWK.Crv != "P-256" || len(sig) != 64 {
		return "", false
	}
	if p.Htm != http.MethodPost || p.Htu != htu || p.Jti == "" || f.jtis[p.Jti] || time.Since(time.Unix(p.Iat, 0)).Abs() > 5*time.Minute {
		return "", false
	}
	x, err1 := enc.DecodeString(h.JWK.X)
	y, err2 := enc.DecodeString(h.JWK.Y)
	if err1 != nil || err2 != nil || len(x) != 32 || len(y) != 32 {
		return "", false
	}
	pub := &ecdsa.PublicKey{Curve: elliptic.P256(), X: new(big.Int).SetBytes(x), Y: new(big.Int).SetBytes(y)}
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if !ecdsa.Verify(pub, sum[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		return "", false
	}
	f.jtis[p.Jti] = true
	return h.JWK.X + "." + h.JWK.Y, true
}

// STSFault is an error STS answers with.
type STSFault struct {
	Status        int
	Code, Message string
}

func (f *Fake) stsFail(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("Content-Type", "text/xml")
	w.WriteHeader(status)
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(msg))
	fmt.Fprintf(w, `<ErrorResponse xmlns="https://sts.amazonaws.com/doc/2011-06-15/"><Error><Type>Sender</Type><Code>%s</Code><Message>%s</Message></Error><RequestId>r</RequestId></ErrorResponse>`, code, b.String())
}

func (f *Fake) serveSTS(w http.ResponseWriter, r *http.Request, region string) {
	f.Calls["sts"]++
	body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<16))
	if f.STSDown {
		f.stsFail(w, 500, "InternalFailure", "We encountered an internal error. Please try again.")
		return
	}
	if code := f.checkSigV4(r, body, region); code != "" {
		f.stsFail(w, 403, code, "The request signature we calculated does not match the signature you provided. "+
			"The Canonical String for this request should have been 'POST / x-amz-security-token:"+r.Header.Get("X-Amz-Security-Token")+"'")
		return
	}
	q, err := url.ParseQuery(string(body))
	if err != nil || r.Method != http.MethodPost || q.Get("Action") != "AssumeRole" || q.Get("Version") != "2011-06-15" {
		f.stsFail(w, 400, "InvalidAction", "Could not find operation")
		return
	}
	if c := f.STSFault; c.Code != "" {
		f.stsFail(w, c.Status, c.Code, strings.ReplaceAll(c.Message, "{token}", r.Header.Get("X-Amz-Security-Token")))
		return
	}
	asked, _ := strconv.Atoi(q.Get("DurationSeconds"))
	dur := asked
	if q.Get("DurationSeconds") == "" {
		dur = 3600
	}
	name := q.Get("RoleSessionName")
	chained := strings.HasPrefix(f.Identity, "arn:aws:sts::")
	switch {
	case !f.TrustedRoles[q.Get("RoleArn")] || q.Get("ExternalId") != f.ExternalID || f.SessionNameMustBe != "" && name != f.SessionNameMustBe:
		f.stsFail(w, 403, "AccessDenied", fmt.Sprintf("User: %s is not authorized to perform: sts:AssumeRole on resource: %s", f.Identity, q.Get("RoleArn")))
		return
	case dur < 900 || dur > 43200 || chained && dur > 3600 || len(name) < 2 || len(name) > 64:
		f.stsFail(w, 400, "ValidationError", "The requested DurationSeconds exceeds the 1 hour session limit for roles assumed by role chaining.")
		return
	}
	f.Sessions = append(f.Sessions, name)
	f.Durations = append(f.Durations, asked)
	f.STSRegions = append(f.STSRegions, region)
	f.n++
	exp := time.Now().Add(time.Duration(dur) * time.Second)
	if f.CredTTL != 0 {
		exp = time.Now().Add(f.CredTTL)
	}
	w.Header().Set("Content-Type", "text/xml")
	fmt.Fprintf(w, `<AssumeRoleResponse xmlns="https://sts.amazonaws.com/doc/2011-06-15/"><AssumeRoleResult>
<AssumedRoleUser><Arn>arn:aws:sts::123456789012:assumed-role/BedrockUser/%s</Arn><AssumedRoleId>AROA:%s</AssumedRoleId></AssumedRoleUser>
<Credentials><AccessKeyId>ASIAROLE%012d</AccessKeyId><SecretAccessKey>roleSecretKey/K7MDENG/%016d</SecretAccessKey>
<SessionToken>FwoGZXIvYXdzE%s%06d</SessionToken><Expiration>%s</Expiration></Credentials>
</AssumeRoleResult><ResponseMetadata><RequestId>r</RequestId></ResponseMetadata></AssumeRoleResponse>`,
		name, name, f.n, f.n, strings.Repeat("Ab3/xY9+", 48), f.n, exp.UTC().Format(time.RFC3339))
}

// checkSigV4 checks a request's signature (Signature Version 4) against
// the sign-in credentials the fake handed out: "" when it holds up, else
// the error code STS would answer.
func (f *Fake) checkSigV4(r *http.Request, body []byte, region string) string {
	auth := r.Header.Get("Authorization")
	const alg = "AWS4-HMAC-SHA256 "
	if !strings.HasPrefix(auth, alg) {
		return "MissingAuthenticationToken"
	}
	fields := map[string]string{}
	for _, kv := range strings.Split(strings.TrimPrefix(auth, alg), ", ") {
		k, v, _ := strings.Cut(kv, "=")
		fields[k] = v
	}
	cred := strings.Split(fields["Credential"], "/")
	if len(cred) != 5 || cred[2] != region || cred[3] != "sts" || cred[4] != "aws4_request" {
		return "IncompleteSignature"
	}
	k, ok := f.loginKeys[cred[0]]
	if !ok {
		return "InvalidClientTokenId"
	}
	if time.Now().After(k.expires) {
		return "ExpiredToken"
	}
	if r.Header.Get("X-Amz-Security-Token") != k.token {
		return "InvalidClientTokenId"
	}
	date := r.Header.Get("X-Amz-Date")
	if t, err := time.Parse("20060102T150405Z", date); err != nil || time.Since(t).Abs() > 5*time.Minute || !strings.HasPrefix(date, cred[1]) {
		return "SignatureDoesNotMatch"
	}
	signed := strings.Split(fields["SignedHeaders"], ";")
	if !sort.StringsAreSorted(signed) {
		return "SignatureDoesNotMatch"
	}
	var canon strings.Builder
	for _, h := range signed {
		v := r.Header.Get(h)
		if h == "host" {
			v = r.Host
		}
		canon.WriteString(h + ":" + strings.TrimSpace(v) + "\n")
	}
	sum := sha256.Sum256(body)
	creq := strings.Join([]string{r.Method, r.URL.EscapedPath(), "", canon.String(), fields["SignedHeaders"], hex.EncodeToString(sum[:])}, "\n")
	csum := sha256.Sum256([]byte(creq))
	scope := strings.Join(cred[1:], "/")
	toSign := "AWS4-HMAC-SHA256\n" + date + "\n" + scope + "\n" + hex.EncodeToString(csum[:])
	mac := func(key []byte, s string) []byte {
		h := hmac.New(sha256.New, key)
		h.Write([]byte(s))
		return h.Sum(nil)
	}
	kk := mac([]byte("AWS4"+k.secret), cred[1])
	for _, s := range cred[2:] {
		kk = mac(kk, s)
	}
	if !hmac.Equal([]byte(hex.EncodeToString(mac(kk, toSign))), []byte(fields["Signature"])) {
		return "SignatureDoesNotMatch"
	}
	for _, need := range []string{"host", "x-amz-date", "x-amz-security-token"} {
		if !strings.Contains(";"+fields["SignedHeaders"]+";", ";"+need+";") {
			return "SignatureDoesNotMatch"
		}
	}
	return ""
}
