package preview

import (
	"context"
	"html"
	"io"
	"mime"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Page titles: the Previews tab names a server by its page's <title> when
// it has one ("My app" rather than port 5173).

const (
	titleTimeout = 2 * time.Second
	titleTTL     = time.Minute
	titleRetry   = 10 * time.Second // after no answer (a dev server still compiling)
	titleMaxRead = 64 << 10
	titleMaxLen  = 80
)

type titleEntry struct {
	title string
	at    time.Time
	ttl   time.Duration
}

var titleRe = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title`)

// Title is the <title> of the page a server on the port serves at /, ""
// if it has none (not HTML, an error, a redirect, too slow). Answers are
// kept for a minute; no answer at all (it was too slow, or refused) for
// ten seconds.
func (u *Upstream) Title(ctx context.Context, port int) string {
	u.tmu.Lock()
	if e, ok := u.titles[port]; ok && time.Since(e.at) < e.ttl {
		u.tmu.Unlock()
		return e.title
	}
	u.tmu.Unlock()
	t, answered := u.fetchTitle(ctx, port)
	ttl := titleTTL
	if !answered {
		ttl = titleRetry
	}
	u.tmu.Lock()
	if u.titles == nil {
		u.titles = map[int]titleEntry{}
	}
	for p, e := range u.titles {
		if time.Since(e.at) >= e.ttl {
			delete(u.titles, p)
		}
	}
	u.titles[port] = titleEntry{title: t, at: time.Now(), ttl: ttl}
	u.tmu.Unlock()
	return t
}

// fetchTitle asks the server; answered is false when it didn't answer.
func (u *Upstream) fetchTitle(ctx context.Context, port int) (title string, answered bool) {
	if !ValidPort(port) || u.Check(port) != nil {
		return "", true
	}
	ctx, cancel := context.WithTimeout(ctx, titleTimeout)
	defer cancel()
	// localhost: what dev servers accept as a host by default.
	req, err := http.NewRequestWithContext(ctx, "GET", "http://localhost:"+strconv.Itoa(port)+"/", nil)
	if err != nil {
		return "", true
	}
	req.Header.Set("Accept", "text/html")
	c := &http.Client{Transport: u.tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.Do(req)
	if err != nil {
		return "", false
	}
	defer resp.Body.Close()
	if mt, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type")); resp.StatusCode/100 != 2 || mt != "text/html" {
		return "", true
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, titleMaxRead))
	return pageTitle(string(b)), true
}

// pageTitle reads an HTML page's title: unescaped, on one line, clipped.
func pageTitle(page string) string {
	m := titleRe.FindStringSubmatch(page)
	if m == nil {
		return ""
	}
	t := strings.Join(strings.Fields(html.UnescapeString(m[1])), " ")
	if r := []rune(t); len(r) > titleMaxLen {
		t = string(r[:titleMaxLen-1]) + "…"
	}
	return t
}
