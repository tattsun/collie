package session

import (
	"cmp"
	"encoding/json"
	"regexp"
	"slices"
	"strings"

	"github.com/tattsun/collie/internal/model"
)

// Tokens in the timeline. What an agent prints (`env`, `gh auth status
// -t`, a config file it reads) goes into its session's timeline, which the
// other members of a group project read too, and their Home agents. So
// before it is kept or sent to a browser, Collie masks what agents write
// (their text, tool calls and output, approvals): the values of the env
// files the session's starter has in the project, and what looks like a
// token anywhere. Short and plain values ("1", "true", a region, a path)
// are left alone, so ordinary output stays readable. The user's own
// messages are theirs and stay as written.

const redacted = "[redacted]"

// redactor masks the secrets of one session's agent.
type redactor struct {
	values *strings.Replacer // nil: patterns only
	// escaped: some value has characters JSON escapes, so it can't be
	// found in a JSON document as it is.
	escaped bool
}

// A mask is something that is a secret wherever it appears. Nearly no text
// has any, and a regexp takes long over one that doesn't: opening a long
// conversation for the first time after Collie started took seconds. So may
// is asked first, which looks for what the regexp can't match without. It
// may say yes for nothing, but never no for something the regexp finds
// (TestMasksAskFirst).
type mask struct {
	re   *regexp.Regexp
	with string
	may  func(string) bool
}

var masks = []mask{
	// Tokens by their shape: GitHub, Anthropic, OpenAI project keys, Slack,
	// AWS access key ids, private keys.
	{regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9]{30,}`), redacted, mayGitHub},
	{regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{30,}`), redacted, has("github_pat_")},
	{regexp.MustCompile(`\bsk-ant-[A-Za-z0-9_\-]{20,}`), redacted, has("sk-ant-")},
	{regexp.MustCompile(`\bsk-proj-[A-Za-z0-9_\-]{20,}`), redacted, has("sk-proj-")},
	{regexp.MustCompile(`\bxox[abposr]-[A-Za-z0-9\-]{10,}`), redacted, has("xox")},
	{regexp.MustCompile(`\b(?:AKIA|ASIA)[0-9A-Z]{16}\b`), redacted, has("AKIA", "ASIA")},
	{regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----[\s\S]*?-----END [A-Z0-9 ]*PRIVATE KEY-----`), redacted, has("PRIVATE KEY-----")},
	// Secrets by what precedes them, which stays: an Authorization header,
	// an AWS secret key or session token next to its name.
	{regexp.MustCompile(`(?i)(\bbearer\s+)([A-Za-z0-9\-._~+/]{12,}=*)`), "${1}" + redacted, mayBearer},
	{regexp.MustCompile(`(?i)(\bauthorization["']?\s*[:=]\s*["']?(?:token|basic)\s+)([A-Za-z0-9\-._~+/]{12,}=*)`), "${1}" + redacted, mayAuthorization},
	{regexp.MustCompile(`(?i)((?:aws_?secret_?access_?key|secret_?access_?key|aws_?session_?token|session_?token)["']?\s*[:=]\s*["']?)([A-Za-z0-9/+=]{16,})`), "${1}" + redacted, mayAWSName},
}

// has says whether any of the parts is in a text.
func has(parts ...string) func(string) bool {
	return func(s string) bool {
		return slices.ContainsFunc(parts, func(p string) bool { return strings.Contains(s, p) })
	}
}

// each calls at with where c, a lower case letter, is in s, in either case,
// until it says yes.
func each(s string, c byte, at func(i int) bool) bool {
	for _, c := range [2]byte{c, c - 'a' + 'A'} {
		for i := 0; ; i++ {
			j := strings.IndexByte(s[i:], c)
			if j < 0 {
				break
			}
			if i += j; at(i) {
				return true
			}
		}
	}
	return false
}

// foldAt says whether s has word, in lower case, at i, in any case.
func foldAt(s string, i int, word string) bool {
	if i < 0 || i+len(word) > len(s) {
		return false
	}
	for j := range len(word) {
		if s[i+j]|0x20 != word[j] {
			return false
		}
	}
	return true
}

// ghp_, gho_, ghu_, ghs_, ghr_
func mayGitHub(s string) bool {
	for i := 0; ; i++ {
		j := strings.Index(s[i:], "gh")
		if j < 0 {
			return false
		}
		if i += j; i+3 < len(s) && s[i+3] == '_' && strings.IndexByte("pousr", s[i+2]) >= 0 {
			return true
		}
	}
}

// "bearer" and a space
func mayBearer(s string) bool {
	return each(s, 'b', func(i int) bool {
		return foldAt(s, i, "bearer") && i+6 < len(s) && strings.IndexByte(" \t\n\f\r", s[i+6]) >= 0
	})
}

// "authorization"
func mayAuthorization(s string) bool {
	return each(s, 'z', func(i int) bool { return foldAt(s, i-len("authori"), "authorization") })
}

// "access_key" or "session_token", with the _ or without
func mayAWSName(s string) bool {
	// The regexp also takes these two for an s and a k.
	if strings.Contains(s, "\u017f") || strings.Contains(s, "\u212a") {
		return true
	}
	return each(s, 'k', func(i int) bool {
		word, from := "access", i
		if !foldAt(s, i, "key") {
			if word, from = "session", i-2; !foldAt(s, from, "token") {
				return false
			}
		}
		if from > 0 && s[from-1] == '_' {
			from--
		}
		return foldAt(s, from-len(word), word)
	})
}

var (
	// Credentials in a URL: scheme://user:password@host.
	urlCredRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.\-]*://[^/\s:@]*:[^/\s@]+@`)
	// Names of variables that hold secrets, and of those that don't.
	secretKeyRe = regexp.MustCompile(`(?i)(TOKEN|SECRET|PASSWORD|PASSWD|PASS|PWD|KEY|AUTH|CREDENTIAL|COOKIE|PRIVATE|SESSION|DSN|WEBHOOK|SIGNATURE)`)
	plainKeyRe  = regexp.MustCompile(`(?i)(^|_)(REGION|MODEL|HOST|HOSTNAME|PORT|USER|USERNAME|NAME|EMAIL|DIR|PATH|HOME|FILE|VERSION|ENV|LANG|TZ|URL|URI|ENDPOINT|PROFILE|LEVEL|MODE)$`)
	// A plain value: letters and punctuation, no digits (a word, a host name).
	plainValueRe = regexp.MustCompile(`^[A-Za-z._:/@+\-]+$`)
)

// maskable reports whether an env value is worth masking wherever it
// appears: long enough, and a secret by its name or its look.
func maskable(key, v string) bool {
	switch {
	case len(v) < 12 || strings.ContainsAny(v, " \t\r\n"):
		return false
	case urlCredRe.MatchString(v), secretKeyRe.MatchString(key):
		return true
	case plainKeyRe.MatchString(key), strings.HasPrefix(v, "/"), strings.HasPrefix(v, "~"), strings.HasPrefix(v, "./"), plainValueRe.MatchString(v):
		return false
	}
	return true
}

// newRedactor masks the values of vars that are worth it, and tokens.
func newRedactor(vars [][2]string) *redactor {
	var vals []string
	for _, kv := range vars {
		v := strings.TrimSpace(kv[1])
		for _, x := range []string{v, strings.Trim(v, `"'`)} {
			if maskable(kv[0], x) && !slices.Contains(vals, x) {
				vals = append(vals, x)
			}
		}
	}
	rd := &redactor{}
	if len(vals) > 0 {
		// Longest first, so a value that holds another is masked whole.
		slices.SortFunc(vals, func(a, b string) int { return cmp.Compare(len(b), len(a)) })
		pairs := make([]string, 0, 2*len(vals))
		for _, v := range vals {
			pairs = append(pairs, v, redacted)
		}
		rd.values = strings.NewReplacer(pairs...)
		rd.escaped = slices.ContainsFunc(vals, func(v string) bool {
			return strings.ContainsFunc(v, func(r rune) bool { return r == '"' || r == '\\' || r < 0x20 })
		})
	}
	return rd
}

// redactorFor masks what the session's agent writes: its starter's env
// values in the project, and tokens.
func (m *Manager) redactorFor(s model.Session) *redactor {
	var vars [][2]string
	if p, ok := m.st.Project(s.ProjectID); ok && m.sb != nil && s.Owner != "" {
		vars = m.sb.EnvPairs(p.ID, s.Owner)
		vars = append(vars, m.awsSecretPairs(s.Owner)...) // not in env files: see awssso.go
		// Nor are Antigravity's Gemini API key and OpenCode's keys
		// (agentsignin.go).
		// All of the user's, of every paddock (sandbox/signins.go): what
		// its home kept from where the project was before may show them
		// (a sealed session's /tmp, say), as may a container made before
		// paddocks had sign-ins of their own.
		for _, in := range m.sb.AllSignIns(s.Owner) {
			vars = append(vars, m.sb.AntigravitySecretsFor(in)...)
			vars = append(vars, m.sb.OpenCodeSecretsFor(in)...)
		}
	}
	return newRedactor(vars)
}

// text masks secrets in s. A nil redactor masks tokens only.
func (rd *redactor) text(s string) string {
	if s == "" {
		return s
	}
	if rd != nil && rd.values != nil {
		s = rd.values.Replace(s)
	}
	for _, m := range masks {
		if m.may(s) {
			s = m.re.ReplaceAllString(s, m.with)
		}
	}
	return s
}

// json masks secrets in a JSON document's strings, keeping it valid.
func (rd *redactor) json(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return raw
	}
	m := rd.text(string(raw))
	if json.Valid([]byte(m)) && (rd == nil || !rd.escaped) {
		return json.RawMessage(m)
	}
	// A secret with characters JSON escapes, or one that spans its
	// syntax: mask the strings one by one.
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return json.RawMessage(`"` + redacted + `"`)
	}
	b, err := json.Marshal(rd.walk(v))
	if err != nil {
		return json.RawMessage(`"` + redacted + `"`)
	}
	return b
}

func (rd *redactor) walk(v any) any {
	switch x := v.(type) {
	case string:
		return rd.text(x)
	case []any:
		for i := range x {
			x[i] = rd.walk(x[i])
		}
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[rd.text(k)] = rd.walk(e)
		}
		return out
	}
	return v
}

// item masks what an agent wrote in it, in place (it must be the caller's
// own copy). The user's messages are left alone.
func (rd *redactor) item(it *model.Item) {
	if it == nil || it.Kind == model.KindUser {
		return
	}
	it.Text = rd.text(it.Text)
	if t := it.Tool; t != nil {
		t.Name = rd.text(t.Name)
		t.Input = rd.json(t.Input)
		t.Output = rd.text(t.Output)
		t.Diff = rd.text(t.Diff)
	}
	// Slices are copied first: the driver may still hold them.
	if a := it.Ask; a != nil {
		a.Tool = rd.text(a.Tool)
		a.Input = rd.json(a.Input)
		a.Title = rd.text(a.Title)
		a.Body = rd.text(a.Body)
		a.Answer = rd.text(a.Answer)
		a.Options = rd.options(a.Options) // (asked.go)
		a.Questions = rd.questions(a.Questions)
	}
	it.Plan = slices.Clone(it.Plan)
	for i := range it.Plan {
		it.Plan[i].Step = rd.text(it.Plan[i].Step)
	}
	it.Media = slices.Clone(it.Media)
	for i := range it.Media {
		it.Media[i].Caption = rd.text(it.Media[i].Caption)
	}
	if h := it.HomeAnswer; h != nil {
		h.Reason = rd.text(h.Reason)
	}
	if d := it.DoneAsk; d != nil {
		d.Reason = rd.text(d.Reason)
	}
}

// ---- streamed fields ----

// A field an agent writes bit by bit (Append: its text, a command's
// output) goes out as it comes, masked; but a token could arrive in two
// bits, and a label ("Bearer", a private key's first line) before what it
// labels. So what goes out stops where no token can go on (after the last
// whitespace or non-ASCII character: tokens are ASCII, and Japanese text
// has no spaces), and before an unfinished private key block; the rest
// waits for more, or for the end of the field (flush). Each bit is masked along with what came just
// before it, and if that changes what already went out, the field is sent
// whole instead.

const (
	streamWindow = 4 << 10  // what came before a bit, masked along with it
	streamHold   = 64 << 10 // held back at most
)

// stream is one field an agent is writing.
type stream struct {
	base string // the field before the stream began
	raw  string // what the agent wrote, as it wrote it
	sent int    // how much of raw went out
}

// advance adds text and returns what may go out now, masked: a bit to add
// to the field, or with whole, the field's new value. With flush,
// everything goes.
func (st *stream) advance(text string, rd *redactor, flush bool) (out string, whole bool) {
	st.raw += text
	cut := len(st.raw)
	if !flush {
		cut = safeCut(st.raw, st.sent)
	}
	if cut <= st.sent {
		return "", false
	}
	ws := windowStart(st.raw, st.sent)
	before := rd.text(st.raw[ws:st.sent])
	after := rd.text(st.raw[ws:cut])
	st.sent = cut
	if strings.HasPrefix(after, before) {
		return after[len(before):], false
	}
	return st.base + rd.text(st.raw[:cut]), true
}

// safeCut is how far raw may go out: up to where no token can go on, not
// into an unfinished private key block, unless too much is held back.
func safeCut(raw string, sent int) int {
	cut := 0
	for i := len(raw) - 1; i >= sent; i-- {
		if b := raw[i]; b == ' ' || b == '\t' || b == '\r' || b == '\n' || b >= 0x80 {
			cut = i + 1 // after a whitespace, or the last byte of a non-ASCII character
			break
		}
	}
	if b := openPEM(raw[:cut]); b >= 0 {
		cut = max(b, sent)
	}
	if len(raw)-cut > streamHold {
		cut = len(raw)
	}
	return max(cut, sent)
}

// windowStart is where the text masked along with a new bit starts: after
// a whitespace, about streamWindow before sent, or at an unfinished
// private key block.
func windowStart(raw string, sent int) int {
	ws := 0
	if sent > streamWindow {
		ws = sent - streamWindow
		if j := strings.IndexAny(raw[ws:sent], " \t\r\n"); j >= 0 {
			ws += j + 1
		} else {
			ws = sent
		}
	}
	if b := openPEM(raw[:sent]); b >= 0 && b < ws {
		ws = b
	}
	return ws
}

// openPEM is where a private key block that hasn't ended starts in s, or -1.
func openPEM(s string) int {
	i := strings.LastIndex(s, "-----BEGIN ")
	if i < 0 || strings.Contains(s[i:], "-----END ") {
		return -1
	}
	head := s[i:min(len(s), i+80)]
	if !strings.Contains(head, "PRIVATE KEY") && len(head) == 80 {
		return -1
	}
	return i
}

// streamField is the field of it that Append writes.
func streamField(it *model.Item, field string) *string {
	if field == "output" {
		if it.Tool == nil {
			return nil
		}
		return &it.Tool.Output
	}
	return &it.Text
}
