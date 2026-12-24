package update

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// release is the part of a GitHub release the updater uses.
type release struct {
	Tag       string
	Notes     string
	URL       string
	Published time.Time
	assets    map[string]asset
}

type asset struct {
	url  string // API URL; served as the file with Accept: application/octet-stream
	size int64
}

type github struct {
	api, repo string
	hc        *http.Client
}

var repoRe = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)

// newGitHub reads releases anonymously: the repository is public. hc nil
// is a client with a 10-minute timeout.
func newGitHub(api, repo string, hc *http.Client) github {
	if api == "" {
		api = "https://api.github.com"
	}
	if hc == nil {
		hc = &http.Client{Timeout: 10 * time.Minute}
	}
	return github{api: api, repo: repo, hc: hc}
}

func (g github) request(ctx context.Context, url, accept string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "collie-updater")
	return g.hc.Do(req)
}

// latest returns the newest published release (GitHub leaves drafts and
// pre-releases out).
func (g github) latest(ctx context.Context) (release, error) {
	return g.release(ctx, "latest")
}

// tagged is the release of version v (its tag v or "v"+v).
func (g github) tagged(ctx context.Context, v string) (release, error) {
	v = strings.TrimPrefix(v, "v")
	if !parseVersion(v).release() {
		return release{}, fmt.Errorf("%q is not a release's version", v)
	}
	rel, err := g.release(ctx, "tags/v"+v)
	if errors.Is(err, errNoRelease) {
		rel, err = g.release(ctx, "tags/"+v)
	}
	if errors.Is(err, errNoRelease) {
		return release{}, fmt.Errorf("there is no release %s", v)
	}
	return rel, err
}

// errNoRelease: GitHub has no such release (of a tag).
var errNoRelease = errors.New("no such release")

// release reads the release at which ("latest", or "tags/<tag>").
func (g github) release(ctx context.Context, which string) (release, error) {
	if !repoRe.MatchString(g.repo) {
		return release{}, fmt.Errorf("invalid repository %q (want owner/name)", g.repo)
	}
	resp, err := g.request(ctx, g.api+"/repos/"+g.repo+"/releases/"+which, "application/vnd.github+json")
	if err != nil {
		return release{}, fmt.Errorf("check for updates: %w", err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound && which != "latest":
		return release{}, errNoRelease
	case resp.StatusCode == http.StatusNotFound:
		return release{}, g.notFound(ctx)
	case resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests:
		return release{}, errors.New("GitHub refused the request (rate limit)")
	case resp.StatusCode != http.StatusOK:
		return release{}, fmt.Errorf("check for updates: GitHub returned %s", resp.Status)
	}
	var body struct {
		TagName     string    `json:"tag_name"`
		Body        string    `json:"body"`
		HTMLURL     string    `json:"html_url"`
		PublishedAt time.Time `json:"published_at"`
		Assets      []struct {
			Name string `json:"name"`
			URL  string `json:"url"`
			Size int64  `json:"size"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&body); err != nil {
		return release{}, fmt.Errorf("check for updates: %w", err)
	}
	rel := release{Tag: body.TagName, Notes: body.Body, URL: body.HTMLURL, Published: body.PublishedAt, assets: map[string]asset{}}
	for _, a := range body.Assets {
		rel.assets[a.Name] = asset{url: a.URL, size: a.Size}
	}
	v := parseVersion(rel.Tag)
	if !v.ok {
		return release{}, fmt.Errorf("release tag %q is not a version", rel.Tag)
	}
	// GitHub's pre-release flag isn't signed: anyone who can edit releases
	// can clear it. Servers go only to plain releases, whatever it says.
	if v.pre != "" {
		return release{}, fmt.Errorf("the release %s is a pre-release; servers update only to releases", rel.Tag)
	}
	return rel, nil
}

// notFound says why there is no latest release: GitHub answers 404 both
// when the repository has none and when it can't be seen (it doesn't
// exist, or it is private and the request can't read it).
func (g github) notFound(ctx context.Context) error {
	resp, err := g.request(ctx, g.api+"/repos/"+g.repo, "application/vnd.github+json")
	if err == nil {
		resp.Body.Close()
		if resp.StatusCode == http.StatusNotFound {
			return fmt.Errorf("can't see the repository %s: it doesn't exist, or this server's access doesn't include it", g.repo)
		}
	}
	return errors.New("no release found")
}

// transientError is a download that didn't get through but may next time:
// the release host couldn't be reached, timed out, cut the file off,
// answered with a server error or limited the rate of requests.
type transientError struct{ err error }

func (e transientError) Error() string { return e.err.Error() }
func (e transientError) Unwrap() error { return e.err }

// transient reports whether err is a transientError.
func transient(err error) bool {
	var t transientError
	return errors.As(err, &t)
}

// fetch writes an asset to w, refusing anything larger than max bytes.
func (g github) fetch(ctx context.Context, a asset, max int64, w io.Writer) error {
	if a.size > max {
		return fmt.Errorf("release file is too large (%d bytes)", a.size)
	}
	resp, err := g.request(ctx, a.url, "application/octet-stream")
	if err != nil {
		return transientError{fmt.Errorf("download: %w", err)}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		err := fmt.Errorf("download: GitHub returned %s", resp.Status)
		if resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests ||
			resp.StatusCode == http.StatusForbidden && resp.Header.Get("X-RateLimit-Remaining") == "0" {
			return transientError{err}
		}
		return err
	}
	body := &readErr{r: io.LimitReader(resp.Body, max+1)}
	n, err := io.Copy(w, body)
	switch {
	case body.err != nil:
		return transientError{fmt.Errorf("download: %w", body.err)}
	case err != nil: // writing it here
		return fmt.Errorf("download: %w", err)
	case n > max:
		return errors.New("release file is too large")
	}
	return nil
}

// readErr keeps the error reading from r failed with, other than io.EOF.
type readErr struct {
	r   io.Reader
	err error
}

func (r *readErr) Read(p []byte) (int, error) {
	n, err := r.r.Read(p)
	if err != nil && err != io.EOF {
		r.err = err
	}
	return n, err
}

func (g github) get(ctx context.Context, a asset, max int64) ([]byte, error) {
	var buf bytes.Buffer
	if err := g.fetch(ctx, a, max, &buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
