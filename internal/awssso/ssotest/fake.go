// Package ssotest is a fake AWS for tests: IAM Identity Center (its OIDC
// and portal APIs), AWS Sign-In (the token endpoint of `aws login`) and
// STS (AssumeRole).
package ssotest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// Fake answers like IAM Identity Center. Its fields say how; set them
// before the calls, or with Lock held.
type Fake struct {
	URL string

	sync.Mutex
	Pending      int           // device polls answered authorization_pending first
	SlowDown     bool          // then one slow_down
	RefuseStart  bool          // device authorizations answer invalid_request (an unknown start URL)
	Deny         bool          // the person denies the request
	ExpireDevice bool          // the device code expires
	RefreshEnded bool          // refreshing answers invalid_grant (the session ended)
	RefreshDown  bool          // refreshing answers 500
	NoRefresh    bool          // tokens come without a refresh token
	AccessTTL    time.Duration // how long access tokens last (default 1h)
	CredTTL      time.Duration // how long role credentials last (default 1h)
	Roles        map[string]bool

	// AWS Sign-In and STS (see login.go).
	LoginEnded        bool          // renewals answer TOKEN_EXPIRED (the sign-in session ended)
	LoginNoPermission bool          // code exchanges answer INSUFFICIENT_PERMISSIONS
	LoginRefuse       bool          // code exchanges answer INVALID_REQUEST (AWS turned the client down)
	LoginDown         bool          // the token endpoint answers 500
	LoginTTL          time.Duration // how long a sign-in's own credentials last (default 15m)
	Identity          string        // who signs in (default an IAM user)
	TrustedRoles      map[string]bool
	ExternalID        string // the external ID the roles' trust policy asks for
	// SessionNameMustBe, if set, is the role session name the trust policy
	// asks for (a condition on sts:RoleSessionName, e.g. ${aws:username}).
	SessionNameMustBe string
	STSDown           bool
	// STSFault, if Code is set, is the error STS answers AssumeRole
	// with; "{token}" in its Message becomes the request's session token
	// (as SignatureDoesNotMatch's spells out the request).
	STSFault   STSFault
	Sessions   []string // role session names it was asked for
	Durations  []int    // and durations (0: none asked for)
	STSRegions []string // and the regions it was called in

	// What it saw.
	Calls     map[string]int // register, device, token:device, token:refresh, creds
	Requests  []map[string]any
	n         int
	access    map[string]bool   // valid access tokens
	refresh   map[string]string // valid refresh tokens → their client
	devices   map[string]bool
	clientIDs map[string]string // id → secret

	codes        map[string]loginCode
	loginRefresh map[string]string    // refresh token → the key it's bound to
	loginKeys    map[string]loginKeys // access key id → the sign-in's credentials
	jtis         map[string]bool
}

// Region is the SSO region the fake serves.
const Region = "eu-west-1"

// New starts a fake that lets account 123456789012 use role BedrockUser.
func New(t *testing.T) *Fake {
	f := &Fake{Roles: map[string]bool{"123456789012/BedrockUser": true}, Calls: map[string]int{},
		access: map[string]bool{}, refresh: map[string]string{}, devices: map[string]bool{}, clientIDs: map[string]string{},
		TrustedRoles: map[string]bool{RoleARN: true}, Identity: "arn:aws:iam::123456789012:user/alice",
		codes: map[string]loginCode{}, loginRefresh: map[string]string{}, loginKeys: map[string]loginKeys{}, jtis: map[string]bool{}}
	srv := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(srv.Close)
	f.URL = srv.URL
	return f
}

// Endpoint is for awssso.Client.Endpoint.
func (f *Fake) Endpoint(service, region string) string { return f.URL + "/" + service + "/" + region }

// Revoke makes every access token so far invalid (signed out on AWS's
// side; refresh tokens still work unless RefreshEnded).
func (f *Fake) Revoke() {
	f.Lock()
	defer f.Unlock()
	f.access = map[string]bool{}
}

// Count is how many calls of a kind it got.
func (f *Fake) Count(kind string) int {
	f.Lock()
	defer f.Unlock()
	return f.Calls[kind]
}

// Leak is a string that the fake puts in its error descriptions: Collie's
// errors must not repeat what AWS says (it could be a token).
const Leak = "SECRET-IN-DESCRIPTION"

func (f *Fake) fail(w http.ResponseWriter, status int, oauth, exception string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Amzn-Errortype", exception+":http://internal.amazon.com/coral/com.amazonaws.sso/")
	w.WriteHeader(status)
	body := map[string]any{"message": "denied " + Leak}
	if oauth != "" {
		body = map[string]any{"error": oauth, "error_description": "token " + Leak}
	}
	_ = json.NewEncoder(w).Encode(body)
}

func (f *Fake) next(prefix string) string {
	f.n++
	return fmt.Sprintf("%s-%d", prefix, f.n)
}

func (f *Fake) serve(w http.ResponseWriter, r *http.Request) {
	f.Lock()
	defer f.Unlock()
	parts := strings.SplitN(strings.TrimPrefix(r.URL.Path, "/"), "/", 3)
	if len(parts) < 3 || (parts[1] != Region && parts[0] != "sts") {
		f.fail(w, 400, "", "InvalidRequestException")
		return
	}
	service, path := parts[0], "/"+parts[2]
	switch service {
	case "signin":
		f.serveLogin(w, r, path)
		return
	case "sts":
		f.serveSTS(w, r, parts[1])
		return
	}
	var in map[string]any
	if r.Method == http.MethodPost {
		if r.Header.Get("Content-Type") != "application/json" || json.NewDecoder(r.Body).Decode(&in) != nil {
			f.fail(w, 400, "invalid_request", "InvalidRequestException")
			return
		}
		f.Requests = append(f.Requests, in)
	}
	str := func(k string) string { s, _ := in[k].(string); return s }
	ok := func(v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	clientOK := func() bool { return str("clientId") != "" && f.clientIDs[str("clientId")] == str("clientSecret") }
	ttl := func(d time.Duration) time.Duration {
		if d == 0 {
			return time.Hour
		}
		return d
	}
	issue := func() {
		at := f.next("at")
		f.access[at] = true
		out := map[string]any{"accessToken": at, "tokenType": "Bearer", "expiresIn": int64(ttl(f.AccessTTL) / time.Second)}
		if !f.NoRefresh {
			rt := f.next("rt")
			f.refresh[rt] = str("clientId")
			out["refreshToken"] = rt
		}
		ok(out)
	}
	switch {
	case service == "oidc" && path == "/client/register" && r.Method == http.MethodPost:
		f.Calls["register"]++
		id, secret := f.next("client"), f.next("secret")
		f.clientIDs[id] = secret
		ok(map[string]any{"clientId": id, "clientSecret": secret, "clientIdIssuedAt": time.Now().Unix(),
			"clientSecretExpiresAt": time.Now().Add(90 * 24 * time.Hour).Unix()})
	case service == "oidc" && path == "/device_authorization" && r.Method == http.MethodPost:
		f.Calls["device"]++
		if !clientOK() {
			f.fail(w, 400, "invalid_client", "InvalidClientException")
			return
		}
		if !strings.HasPrefix(str("startUrl"), "https://") || f.RefuseStart {
			f.fail(w, 400, "invalid_request", "InvalidRequestException")
			return
		}
		dc := f.next("device")
		f.devices[dc] = true
		ok(map[string]any{"deviceCode": dc, "userCode": "WXYZ-ABCD",
			"verificationUri":         "https://device.sso." + Region + ".amazonaws.com/",
			"verificationUriComplete": "https://device.sso." + Region + ".amazonaws.com/?user_code=WXYZ-ABCD",
			"expiresIn":               600, "interval": 1})
	case service == "oidc" && path == "/token" && r.Method == http.MethodPost:
		if !clientOK() {
			f.fail(w, 400, "invalid_client", "InvalidClientException")
			return
		}
		switch str("grantType") {
		case "urn:ietf:params:oauth:grant-type:device_code":
			f.Calls["token:device"]++
			switch {
			case !f.devices[str("deviceCode")]:
				f.fail(w, 400, "invalid_grant", "InvalidGrantException")
			case f.Deny:
				f.fail(w, 400, "access_denied", "AccessDeniedException")
			case f.ExpireDevice:
				f.fail(w, 400, "expired_token", "ExpiredTokenException")
			case f.Pending > 0:
				f.Pending--
				f.fail(w, 400, "authorization_pending", "AuthorizationPendingException")
			case f.SlowDown:
				f.SlowDown = false
				f.fail(w, 400, "slow_down", "SlowDownException")
			default:
				delete(f.devices, str("deviceCode"))
				issue()
			}
		case "refresh_token":
			f.Calls["token:refresh"]++
			switch {
			case f.RefreshDown:
				f.fail(w, 500, "server_error", "InternalServerException")
			case f.RefreshEnded || f.refresh[str("refreshToken")] != str("clientId"):
				f.fail(w, 400, "invalid_grant", "InvalidGrantException")
			default:
				delete(f.refresh, str("refreshToken")) // single use
				issue()
			}
		default:
			f.fail(w, 400, "unsupported_grant_type", "UnsupportedGrantTypeException")
		}
	case service == "portal" && path == "/federation/credentials" && r.Method == http.MethodGet:
		f.Calls["creds"]++
		if !f.access[r.Header.Get("x-amz-sso_bearer_token")] {
			f.fail(w, 401, "", "UnauthorizedException")
			return
		}
		q := r.URL.Query()
		if !f.Roles[q.Get("account_id")+"/"+q.Get("role_name")] {
			f.fail(w, 403, "", "ForbiddenException")
			return
		}
		// As long as AWS's: 20, 40 and several hundred characters.
		f.n++
		ok(map[string]any{"roleCredentials": map[string]any{
			"accessKeyId":     fmt.Sprintf("ASIA%016d", f.n),
			"secretAccessKey": fmt.Sprintf("wJalrXUtnFEMI/K7MDENG/bPxRfiCY%010d", f.n),
			"sessionToken":    fmt.Sprintf("IQoJb3JpZ2luX2VjE%s%06d", strings.Repeat("Ab3/xY9+", 48), f.n),
			"expiration":      time.Now().Add(ttl(f.CredTTL)).UnixMilli(),
		}})
	default:
		f.fail(w, 404, "", "ResourceNotFoundException")
	}
}
