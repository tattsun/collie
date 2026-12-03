package awssso

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// RoleRequest is what AssumeRole asks STS for.
type RoleRequest struct {
	RoleARN     string
	SessionName string
	ExternalID  string
	Duration    time.Duration
}

// AssumeRole gets credentials for a role with the caller's credentials
// (STS's AssumeRole, in region). A role session that assumes another role
// (role chaining) gets at most an hour: ask for that much, not more.
func (c *Client) AssumeRole(ctx context.Context, region string, caller Credentials, in RoleRequest) (Credentials, error) {
	form := url.Values{
		"Action":          {"AssumeRole"},
		"Version":         {"2011-06-15"},
		"RoleArn":         {in.RoleARN},
		"RoleSessionName": {in.SessionName},
	}
	if in.Duration > 0 {
		form.Set("DurationSeconds", strconv.Itoa(int(in.Duration/time.Second)))
	}
	if in.ExternalID != "" {
		form.Set("ExternalId", in.ExternalID)
	}
	body := []byte(form.Encode())
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base("sts", region)+"/", bytes.NewReader(body))
	if err != nil {
		return Credentials{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=utf-8")
	signV4(req, body, caller, region, "sts", time.Now())
	res, err := c.http().Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return Credentials{}, fmt.Errorf("%w: %v", ErrUnreachable, err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, maxBody))
	if err != nil {
		return Credentials{}, fmt.Errorf("%w: %v", ErrUnreachable, err)
	}
	if res.StatusCode/100 != 2 {
		code, msg := stsError(b)
		return Credentials{}, &Error{Status: res.StatusCode, Code: code,
			Message: cleanMessage(msg, caller.AccessKeyID, caller.SecretAccessKey, caller.SessionToken)}
	}
	var out struct {
		Result struct {
			Credentials struct {
				AccessKeyID     string `xml:"AccessKeyId"`
				SecretAccessKey string `xml:"SecretAccessKey"`
				SessionToken    string `xml:"SessionToken"`
				Expiration      string `xml:"Expiration"`
			} `xml:"Credentials"`
		} `xml:"AssumeRoleResult"`
	}
	if err := xml.Unmarshal(b, &out); err != nil {
		return Credentials{}, errUnreadable
	}
	rc := out.Result.Credentials
	exp, err := time.Parse(time.RFC3339, strings.TrimSpace(rc.Expiration))
	if err != nil || rc.AccessKeyID == "" || rc.SecretAccessKey == "" || rc.SessionToken == "" {
		return Credentials{}, errors.New("AWS STS sent incomplete role credentials")
	}
	return Credentials{AccessKeyID: strings.TrimSpace(rc.AccessKeyID), SecretAccessKey: strings.TrimSpace(rc.SecretAccessKey),
		SessionToken: strings.TrimSpace(rc.SessionToken), Expiration: exp}, nil
}

// stsError is the code and message of an STS error. AccessDenied's
// message says who was refused what, and by which kind of policy (an
// explicit deny, no allow, the role's trust policy).
func stsError(b []byte) (code, msg string) {
	var v struct {
		Code    string `xml:"Error>Code"`
		Message string `xml:"Error>Message"`
	}
	_ = xml.Unmarshal(b, &v)
	code = strings.TrimSpace(v.Code)
	if len(code) > 64 || strings.ContainsAny(code, " \n\r\t<>") {
		code = ""
	}
	return code, v.Message
}

// maxMessage is how much of AWS's message Collie keeps (in characters).
const maxMessage = 600

// cleanMessage makes AWS's message safe to show and log: no secrets (a
// SignatureDoesNotMatch message spells out the request Collie signed,
// session token included; it is cut there, and the credentials are taken
// out wherever else they appear), one line of printable text, at most
// maxMessage characters.
func cleanMessage(msg string, secrets ...string) string {
	for _, cut := range []string{"The Canonical String", "The String-to-Sign"} {
		if i := strings.Index(msg, cut); i >= 0 {
			msg = msg[:i]
		}
	}
	for _, s := range secrets {
		if len(s) >= 8 {
			msg = strings.ReplaceAll(msg, s, "[redacted]")
		}
	}
	msg = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r == utf8.RuneError || (r >= 0x80 && r < 0xa0) {
			return ' '
		}
		return r
	}, msg)
	msg = strings.Join(strings.Fields(msg), " ")
	if utf8.RuneCountInString(msg) > maxMessage {
		msg = string([]rune(msg)[:maxMessage]) + "…"
	}
	return msg
}

// callerInvalid reports whether STS turned down the credentials the call
// was signed with (expired or revoked early, or a clock that is off), as
// opposed to the role.
func callerInvalid(err error) bool {
	return is(err, "ExpiredToken", "InvalidClientTokenId", "SignatureDoesNotMatch", "RequestExpired")
}

// signV4 signs req (whose body is body) with AWS Signature Version 4.
func signV4(req *http.Request, body []byte, cr Credentials, region, service string, now time.Time) {
	t := now.UTC()
	amzDate, day := t.Format("20060102T150405Z"), t.Format("20060102")
	req.Header.Set("X-Amz-Date", amzDate)
	if cr.SessionToken != "" {
		req.Header.Set("X-Amz-Security-Token", cr.SessionToken)
	}
	host := req.Host
	if host == "" {
		host = req.URL.Host
	}
	headers := map[string]string{"host": host}
	for k, v := range req.Header {
		headers[strings.ToLower(k)] = strings.Join(strings.Fields(strings.Join(v, ",")), " ")
	}
	names := make([]string, 0, len(headers))
	for k := range headers {
		names = append(names, k)
	}
	sort.Strings(names)
	var canon strings.Builder
	for _, k := range names {
		canon.WriteString(k + ":" + headers[k] + "\n")
	}
	signed := strings.Join(names, ";")
	path := req.URL.EscapedPath()
	if path == "" {
		path = "/"
	}
	creq := strings.Join([]string{req.Method, path, canonicalQuery(req.URL.Query()), canon.String(), signed, hexSHA256(body)}, "\n")
	scope := day + "/" + region + "/" + service + "/aws4_request"
	toSign := "AWS4-HMAC-SHA256\n" + amzDate + "\n" + scope + "\n" + hexSHA256([]byte(creq))
	k := hmacSHA256([]byte("AWS4"+cr.SecretAccessKey), day)
	for _, part := range []string{region, service, "aws4_request"} {
		k = hmacSHA256(k, part)
	}
	req.Header.Set("Authorization", "AWS4-HMAC-SHA256 Credential="+cr.AccessKeyID+"/"+scope+
		", SignedHeaders="+signed+", Signature="+hex.EncodeToString(hmacSHA256(k, toSign)))
}

// canonicalQuery is the query in SigV4's form: sorted, each part encoded
// as RFC 3986 says (url's encoding writes a space as "+").
func canonicalQuery(q url.Values) string {
	var parts []string
	for k, vs := range q {
		for _, v := range vs {
			parts = append(parts, uriEncode(k)+"="+uriEncode(v))
		}
	}
	sort.Strings(parts)
	return strings.Join(parts, "&")
}

func uriEncode(s string) string {
	return strings.ReplaceAll(url.QueryEscape(s), "+", "%20")
}

func hexSHA256(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func hmacSHA256(key []byte, data string) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(data))
	return h.Sum(nil)
}
