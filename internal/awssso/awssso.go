// Package awssso signs a user in to AWS IAM Identity Center (the OIDC
// device authorization flow) and gets short-lived credentials for one
// account and role with them (GetRoleCredentials).
//
// It runs in Collie on the host, never in a container: an SSO access or
// refresh token can get credentials for every account and role the person
// has in Identity Center, so the tokens stay in Collie, and agents only
// ever see the role credentials Collie hands out (see Broker). No error
// this package returns carries a token.
//
// The calls are plain JSON over HTTPS: these APIs take no SigV4 signature,
// so the AWS SDK isn't needed.
package awssso

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	regionRe  = regexp.MustCompile(`^[a-z]{2}(-[a-z]+)+-[0-9]{1,2}$`)
	accountRe = regexp.MustCompile(`^[0-9]{12}$`)
	roleRe    = regexp.MustCompile(`^[A-Za-z0-9+=,.@_-]{1,64}$`)
)

// ValidRegion reports whether s looks like an AWS region name (it ends up
// in host names, so nothing else may pass).
func ValidRegion(s string) bool { return regionRe.MatchString(s) }

// DNSSuffix is the domain of AWS's endpoints in a region.
func DNSSuffix(region string) string {
	if strings.HasPrefix(region, "cn-") {
		return "amazonaws.com.cn"
	}
	return "amazonaws.com"
}

// Config is where to sign in and what to get credentials for.
type Config struct {
	StartURL  string `json:"startUrl"`  // the AWS access portal, https://….awsapps.com/start
	Region    string `json:"region"`    // Identity Center's region
	AccountID string `json:"accountId"` // the AWS account the agents use
	RoleName  string `json:"roleName"`  // the permission set
}

// Normalize trims the fields and checks them.
func (c Config) Normalize() (Config, error) {
	c.StartURL = strings.TrimSpace(c.StartURL)
	c.Region = strings.TrimSpace(c.Region)
	c.AccountID = strings.ReplaceAll(strings.TrimSpace(c.AccountID), "-", "")
	c.RoleName = strings.TrimSpace(c.RoleName)
	u, err := url.Parse(c.StartURL)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || len(c.StartURL) > 512 {
		return c, errors.New("the SSO start URL must be an https:// address, e.g. https://my-company.awsapps.com/start")
	}
	if !ValidRegion(c.Region) {
		return c, errors.New("the SSO region must be an AWS region name, e.g. us-east-1")
	}
	if !accountRe.MatchString(c.AccountID) {
		return c, errors.New("the AWS account ID is 12 digits")
	}
	if !roleRe.MatchString(c.RoleName) {
		return c, errors.New("give the role (permission set) name, e.g. BedrockUser")
	}
	return c, nil
}

// Client calls IAM Identity Center's OIDC and portal APIs.
type Client struct {
	HTTP *http.Client
	// Endpoint, if set, stands in for AWS (tests): the base URL of service
	// ("oidc" or "portal") in a region.
	Endpoint func(service, region string) string
}

func (c *Client) base(service, region string) string {
	if c.Endpoint != nil {
		return c.Endpoint(service, region)
	}
	if service == "portal" {
		return "https://portal.sso." + region + "." + DNSSuffix(region)
	}
	return "https://oidc." + region + "." + DNSSuffix(region)
}

func (c *Client) http() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return defaultHTTP
}

var defaultHTTP = &http.Client{Timeout: 30 * time.Second}

// ErrUnreachable: AWS could not be reached (or broke off the answer).
var ErrUnreachable = errors.New("could not reach AWS IAM Identity Center")

// Error is a failure AWS reported. Only its code and status are kept:
// AWS's own description is left out, so nothing it echoes back ends up in
// a log or on screen.
type Error struct {
	Status int
	Code   string // e.g. invalid_grant, UnauthorizedException
}

func (e *Error) Error() string {
	if e.Code == "" {
		return fmt.Sprintf("AWS IAM Identity Center answered HTTP %d", e.Status)
	}
	return fmt.Sprintf("AWS IAM Identity Center: %s (HTTP %d)", e.Code, e.Status)
}

// is reports whether err is an AWS error with one of the codes (the OAuth
// one or the exception name, either matches).
func is(err error, codes ...string) bool {
	var e *Error
	if !errors.As(err, &e) {
		return false
	}
	for _, c := range codes {
		if strings.EqualFold(e.Code, c) {
			return true
		}
	}
	return false
}

func status(err error) int {
	var e *Error
	if errors.As(err, &e) {
		return e.Status
	}
	return 0
}

const maxBody = 1 << 20

func (c *Client) call(ctx context.Context, method, u string, body any, header map[string]string, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	for k, v := range header {
		req.Header.Set(k, v)
	}
	res, err := c.http().Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err // the URL is known to the caller; keep the message short
		}
		return fmt.Errorf("%w: %v", ErrUnreachable, err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, maxBody))
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnreachable, err)
	}
	if res.StatusCode/100 != 2 {
		return &Error{Status: res.StatusCode, Code: errorCode(res.Header.Get("X-Amzn-Errortype"), b)}
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(b, out); err != nil {
		return errors.New("AWS IAM Identity Center sent an answer Collie could not read")
	}
	return nil
}

// errorCode reads AWS's error code: the OAuth one in the body ("error"),
// else the exception's name (header or body).
func errorCode(header string, body []byte) string {
	var v struct {
		Error string `json:"error"`
		Type  string `json:"__type"`
		Code  string `json:"code"`
	}
	_ = json.Unmarshal(body, &v)
	code := v.Error
	for _, c := range []string{header, v.Type, v.Code} {
		if code != "" {
			break
		}
		code = c
	}
	// "UnauthorizedException:http://internal.amazon.com/…", "aws.protocols#Foo"
	code, _, _ = strings.Cut(code, ":")
	if i := strings.LastIndexByte(code, '#'); i >= 0 {
		code = code[i+1:]
	}
	if len(code) > 64 || strings.ContainsAny(code, " \n\r\t") {
		return ""
	}
	return code
}

// Registration is Collie's client registration with Identity Center (valid
// for about 90 days; reused across sign-ins).
type Registration struct {
	Region       string    `json:"region"`
	ClientID     string    `json:"clientId"`
	ClientSecret string    `json:"clientSecret"`
	ExpiresAt    time.Time `json:"expiresAt"`
}

// Usable reports whether the registration is for region and still valid
// for a while.
func (r *Registration) Usable(region string, now time.Time) bool {
	return r != nil && r.Region == region && r.ClientID != "" && r.ClientSecret != "" && r.ExpiresAt.After(now.Add(24*time.Hour))
}

// Scope that lets a token get account and role credentials (and makes
// Identity Center issue refresh tokens).
const scopeAccountAccess = "sso:account:access"

// Register registers Collie as a public client.
func (c *Client) Register(ctx context.Context, region, name string) (Registration, error) {
	var out struct {
		ClientID              string `json:"clientId"`
		ClientSecret          string `json:"clientSecret"`
		ClientSecretExpiresAt int64  `json:"clientSecretExpiresAt"`
	}
	err := c.call(ctx, http.MethodPost, c.base("oidc", region)+"/client/register", map[string]any{
		"clientName": name, "clientType": "public", "scopes": []string{scopeAccountAccess},
	}, nil, &out)
	if err != nil {
		return Registration{}, err
	}
	if out.ClientID == "" || out.ClientSecret == "" {
		return Registration{}, errors.New("AWS IAM Identity Center did not register Collie")
	}
	exp := time.Unix(out.ClientSecretExpiresAt, 0)
	if out.ClientSecretExpiresAt == 0 {
		exp = time.Now().Add(80 * 24 * time.Hour)
	}
	return Registration{Region: region, ClientID: out.ClientID, ClientSecret: out.ClientSecret, ExpiresAt: exp}, nil
}

// Device is a pending device authorization: the person opens URL, checks
// that it shows UserCode and approves.
type Device struct {
	Code      string // the device code: lets its holder fetch the token, so it stays in Collie
	UserCode  string
	URL       string // verificationUriComplete (the code filled in), else verificationUri
	ExpiresAt time.Time
	Interval  time.Duration
}

// StartDevice starts a device authorization for the access portal at
// startURL.
func (c *Client) StartDevice(ctx context.Context, reg Registration, startURL string) (Device, error) {
	var out struct {
		DeviceCode              string `json:"deviceCode"`
		UserCode                string `json:"userCode"`
		VerificationURI         string `json:"verificationUri"`
		VerificationURIComplete string `json:"verificationUriComplete"`
		ExpiresIn               int64  `json:"expiresIn"`
		Interval                int64  `json:"interval"`
	}
	err := c.call(ctx, http.MethodPost, c.base("oidc", reg.Region)+"/device_authorization", map[string]any{
		"clientId": reg.ClientID, "clientSecret": reg.ClientSecret, "startUrl": startURL,
	}, nil, &out)
	if err != nil {
		return Device{}, err
	}
	link := out.VerificationURIComplete
	if link == "" {
		link = out.VerificationURI
	}
	if u, err := url.Parse(link); err != nil || u.Scheme != "https" || u.Host == "" || out.DeviceCode == "" {
		return Device{}, errors.New("AWS IAM Identity Center sent no usable sign-in link")
	}
	d := Device{Code: out.DeviceCode, UserCode: out.UserCode, URL: link,
		ExpiresAt: time.Now().Add(time.Duration(out.ExpiresIn) * time.Second), Interval: time.Duration(out.Interval) * time.Second}
	if out.ExpiresIn <= 0 {
		d.ExpiresAt = time.Now().Add(10 * time.Minute)
	}
	if d.Interval <= 0 {
		d.Interval = 5 * time.Second
	}
	return d, nil
}

// Token is an SSO access token (and the refresh token that renews it, if
// Identity Center issued one).
type Token struct {
	AccessToken  string    `json:"accessToken"`
	ExpiresAt    time.Time `json:"expiresAt"`
	RefreshToken string    `json:"refreshToken,omitempty"`
}

const (
	grantDevice  = "urn:ietf:params:oauth:grant-type:device_code"
	grantRefresh = "refresh_token"
)

func (c *Client) createToken(ctx context.Context, reg Registration, req map[string]any) (Token, error) {
	req["clientId"], req["clientSecret"] = reg.ClientID, reg.ClientSecret
	var out struct {
		AccessToken  string `json:"accessToken"`
		ExpiresIn    int64  `json:"expiresIn"`
		RefreshToken string `json:"refreshToken"`
	}
	if err := c.call(ctx, http.MethodPost, c.base("oidc", reg.Region)+"/token", req, nil, &out); err != nil {
		return Token{}, err
	}
	if out.AccessToken == "" {
		return Token{}, errors.New("AWS IAM Identity Center sent no token")
	}
	return Token{AccessToken: out.AccessToken, RefreshToken: out.RefreshToken,
		ExpiresAt: time.Now().Add(time.Duration(out.ExpiresIn) * time.Second)}, nil
}

// Outcomes of a device authorization that are the person's, not errors.
var (
	ErrDenied        = errors.New("the sign-in was denied")
	ErrDeviceExpired = errors.New("the sign-in code expired")
)

// slowDown is what AWS's slow_down adds to the polling interval (the
// device flow's RFC says 5 seconds).
var slowDown = 5 * time.Second

// PollToken waits for the person to approve the device authorization and
// returns the token (ErrDenied, ErrDeviceExpired, or ctx's error if it
// ends first).
func (c *Client) PollToken(ctx context.Context, reg Registration, d Device) (Token, error) {
	interval := d.Interval
	for {
		wait := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			wait.Stop()
			return Token{}, ctx.Err()
		case <-wait.C:
		}
		if !d.ExpiresAt.IsZero() && time.Now().After(d.ExpiresAt) {
			return Token{}, ErrDeviceExpired
		}
		tok, err := c.createToken(ctx, reg, map[string]any{"grantType": grantDevice, "deviceCode": d.Code})
		switch {
		case err == nil:
			return tok, nil
		case is(err, "authorization_pending", "AuthorizationPendingException"):
		case is(err, "slow_down", "SlowDownException"):
			interval += slowDown
		case is(err, "expired_token", "ExpiredTokenException"):
			return Token{}, ErrDeviceExpired
		case is(err, "access_denied", "AccessDeniedException"):
			return Token{}, ErrDenied
		case ctx.Err() != nil:
			return Token{}, ctx.Err()
		case errors.Is(err, ErrUnreachable) || status(err) >= 500:
			// A hiccup on the way: keep waiting for the person.
		default:
			return Token{}, err
		}
	}
}

// Refresh gets a new access token with the refresh token. The answer may
// carry a new refresh token; when it doesn't, the old one stays valid.
func (c *Client) Refresh(ctx context.Context, reg Registration, refreshToken string) (Token, error) {
	tok, err := c.createToken(ctx, reg, map[string]any{"grantType": grantRefresh, "refreshToken": refreshToken})
	if err != nil {
		return Token{}, err
	}
	if tok.RefreshToken == "" {
		tok.RefreshToken = refreshToken
	}
	return tok, nil
}

// signInOver reports whether a refresh failed because the sign-in (or
// Collie's registration) is no longer valid, as opposed to a passing
// failure.
func signInOver(err error) bool {
	return is(err, "invalid_grant", "InvalidGrantException", "expired_token", "ExpiredTokenException",
		"invalid_client", "InvalidClientException", "unauthorized_client", "UnauthorizedClientException",
		"access_denied", "AccessDeniedException")
}

// Credentials are short-lived credentials for one role.
type Credentials struct {
	AccessKeyID     string
	SecretAccessKey string
	SessionToken    string
	Expiration      time.Time
}

// RoleCredentials gets credentials for roleName in accountID with an access
// token.
func (c *Client) RoleCredentials(ctx context.Context, region, accessToken, accountID, roleName string) (Credentials, error) {
	q := url.Values{"account_id": {accountID}, "role_name": {roleName}}
	var out struct {
		RoleCredentials struct {
			AccessKeyID     string `json:"accessKeyId"`
			SecretAccessKey string `json:"secretAccessKey"`
			SessionToken    string `json:"sessionToken"`
			Expiration      int64  `json:"expiration"` // ms since the epoch
		} `json:"roleCredentials"`
	}
	err := c.call(ctx, http.MethodGet, c.base("portal", region)+"/federation/credentials?"+q.Encode(), nil,
		map[string]string{"x-amz-sso_bearer_token": accessToken}, &out)
	if err != nil {
		return Credentials{}, err
	}
	rc := out.RoleCredentials
	if rc.AccessKeyID == "" || rc.SecretAccessKey == "" || rc.SessionToken == "" || rc.Expiration == 0 {
		return Credentials{}, errors.New("AWS IAM Identity Center sent incomplete role credentials")
	}
	return Credentials{AccessKeyID: rc.AccessKeyID, SecretAccessKey: rc.SecretAccessKey, SessionToken: rc.SessionToken,
		Expiration: time.UnixMilli(rc.Expiration)}, nil
}

// Export is the credentials as Claude Code's awsCredentialExport (and
// the AWS SDKs' credential_process) read them.
func (c Credentials) Export() map[string]any {
	return map[string]any{
		"Version":         1,
		"AccessKeyId":     c.AccessKeyID,
		"SecretAccessKey": c.SecretAccessKey,
		"SessionToken":    c.SessionToken,
		"Expiration":      c.Expiration.UTC().Format(time.RFC3339),
	}
}

// ParseExport reads what Export wrote (the helper in a container).
func ParseExport(b []byte) (Credentials, error) {
	var v struct {
		AccessKeyID     string `json:"AccessKeyId"`
		SecretAccessKey string `json:"SecretAccessKey"`
		SessionToken    string `json:"SessionToken"`
		Expiration      string `json:"Expiration"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return Credentials{}, err
	}
	exp, err := time.Parse(time.RFC3339, v.Expiration)
	if err != nil || v.AccessKeyID == "" || v.SecretAccessKey == "" || v.SessionToken == "" {
		return Credentials{}, errors.New("incomplete credentials")
	}
	return Credentials{AccessKeyID: v.AccessKeyID, SecretAccessKey: v.SecretAccessKey, SessionToken: v.SessionToken, Expiration: exp}, nil
}

// clientName is how Collie shows up among Identity Center's registered
// clients.
func clientName(now time.Time) string { return "collie-" + strconv.FormatInt(now.Unix(), 10) }
