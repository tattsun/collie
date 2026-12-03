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
		"DurationSeconds": {strconv.Itoa(int(in.Duration / time.Second))},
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
		return Credentials{}, &Error{Status: res.StatusCode, Code: stsErrorCode(b)}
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

// stsErrorCode is the code of an STS error (only that: the message may
// repeat what was sent).
func stsErrorCode(b []byte) string {
	var v struct {
		Code string `xml:"Error>Code"`
	}
	_ = xml.Unmarshal(b, &v)
	code := strings.TrimSpace(v.Code)
	if len(code) > 64 || strings.ContainsAny(code, " \n\r\t<>") {
		return ""
	}
	return code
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
