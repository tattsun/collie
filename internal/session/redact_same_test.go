package session

import (
	"encoding/json"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"unicode"

	"github.com/tattsun/collie/internal/model"
)

// always masks as text does, but runs every regexp: what text must come to.
func (rd *redactor) always(s string) string {
	if rd != nil && rd.values != nil {
		s = rd.values.Replace(s)
	}
	for _, m := range masks {
		s = m.re.ReplaceAllString(s, m.with)
	}
	return s
}

// What secrets are made of, and what is close to one: in either case, in the
// letters outside ASCII that a regexp takes for an s and a k, cut short, next
// to Japanese and emoji, and in broken UTF-8.
var secretParts = []string{
	"ghp_", "gho_", "ghu_", "ghs_", "ghr_", "GHP_", "ghx_", "gh", "ghp", "github_pat_", "sk-ant-", "sk-ant-api03-", "sk-proj-", "sk-", "xoxb-", "xoxp-", "xox", "AKIA", "ASIA", "akia",
	"-----BEGIN PRIVATE KEY-----", "-----BEGIN RSA PRIVATE KEY-----", "-----BEGIN OPENSSH PRIVATE KEY-----", "-----BEGIN CERTIFICATE-----", "-----BEGIN ", "PRIVATE KEY-----", "-----END PRIVATE KEY-----", "-----END RSA PRIVATE KEY-----", "-----END ", "MIIEpAIBAAKCAQEA\nabc+/=\n",
	"Bearer", "bearer", "BEARER", "beaRer", "bearer ", "Bearer\t", "bearer\n", "Bearer\v", "bearer\u00a0", "bearer\u3000", "bearers ", "Authorization", "authorization", "AUTHORIZATION", "author", "ization", "token ", "Basic ", "TOKEN ", "to\u212aen ", "ba\u017fic ",
	"Authorization: token ", `"authorization":"Basic `, "authorization='TOKEN\t", "AWS_SECRET_ACCESS_KEY=", "aws_session_token\": \"", " AKIA", "\nASIA",
	"aws_secret_access_key", "AWS_SECRET_ACCESS_KEY", "awsSecretAccessKey", "SecretAccessKey", "secret_accesskey", "secretaccess_key", "aws_\u017fecret_acce\u017f\u017f_\u212aey", "secret_access_\u212aey", "access_key", "accessKeyId", "aws_session_token", "AWS_SESSION_TOKEN", "SessionToken", "sessiontoken", "\u017fe\u017f\u017fion_to\u212aen", "session", "_token", "token", "key", "_key",
	"=", ":", ": ", " = ", `"`, "'", `": "`, `\"`, `\n`, " ", "  ", "\n", "\r\n", "\t", "-", "_", ".", "/", "+", "==", ",", ")", "{", "}", "$1", "${1}", redacted,
	"Which key should I use? ", "Allow for this session: ", "どのトークンを使いますか？", "はい、", " (2)",
	"設定を読む", "。", "の", "🐕", "👩‍💻", "é", "ß", "İ", "ı", "\xff", "\xc5", "\xe2\x84", "\x00",
	"s3cret-pw-of-app", "correcthorsebatterystaple", "pass\"word\\1234", "日本語のパスワード12", "s3cret-pw", "horse",
}

func secretText(r *rand.Rand) string {
	const alnum = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"
	var b strings.Builder
	for range 1 + r.IntN(9) {
		if r.IntN(3) > 0 {
			b.WriteString(secretParts[r.IntN(len(secretParts))])
			continue
		}
		// As long as a token needs, one less, one more, …
		n, of := []int{1, 9, 10, 11, 12, 13, 15, 16, 16, 16, 17, 19, 20, 21, 29, 30, 31, 45}[r.IntN(18)], len(alnum)
		if r.IntN(2) == 0 {
			of = 26
		}
		for range n {
			b.WriteByte(alnum[r.IntN(of)])
		}
	}
	s := []byte(b.String())
	switch i := r.IntN(len(s) + 1); r.IntN(12) {
	case 0: // a letter in the other case
		if i < len(s) {
			s[i] ^= 0x20
		}
	case 1: // one gone
		if i < len(s) {
			s = append(s[:i], s[i+1:]...)
		}
	case 2: // cut short
		s = s[:i]
	}
	return string(s)
}

// Asking first whether a mask may match changes nothing about what is masked.
func TestMasksAskFirst(t *testing.T) {
	redactors := map[string]*redactor{
		"tokens only": nil,
		"with values": newRedactor([][2]string{{"DB_PASSWORD", "s3cret-pw-of-app"}, {"MY_PASSWORD", "correcthorsebatterystaple"}, {"QUOTED_KEY", `pass"word\1234`}, {"JA_SECRET", "日本語のパスワード12"}, {"TOKEN", "ghp_0123456789"}}),
	}
	r := rand.New(rand.NewPCG(7, 7))
	hits, yes := make([]int, len(masks)), make([]int, len(masks))
	const n = 4_000
	for range n {
		s := secretText(r)
		for i, m := range masks {
			may, does := m.may(s), m.re.MatchString(s)
			if does && !may {
				t.Fatalf("%v matches %q, but its may says no", m.re, s)
			}
			if does {
				hits[i]++
			}
			if may {
				yes[i]++
			}
		}
		for name, rd := range redactors {
			if got, want := rd.text(s), rd.always(s); got != want {
				t.Fatalf("%s: %q\nmasked %q\nwant   %q", name, s, got, want)
			}
		}
	}
	for i, m := range masks {
		if hits[i] == 0 {
			t.Errorf("%v matched only %d of %d texts: they say little about it", m.re, hits[i], n)
		}
		if yes[i] > n/2 {
			t.Errorf("may of %v says yes to %d of %d texts", m.re, yes[i], n)
		}
	}
}

// secretItem is an item with secrets, or what is close to one, everywhere an
// agent may write: what it asks and the choices, too.
func secretItem(r *rand.Rand) *model.Item {
	some := func() string {
		if r.IntN(3) == 0 {
			return []string{"Yes", "No", "Which color?", "どちらにしますか？", ""}[r.IntN(5)]
		}
		return secretText(r)
	}
	raw := func() json.RawMessage {
		return mustJSON(map[string]any{"command": some(), "env": []string{some(), some()}, "n": 1.5})
	}
	it := &model.Item{ID: "i", Kind: model.KindQuestion, Text: some(),
		Tool: &model.Tool{Name: some(), Input: raw(), Output: some(), Diff: some()},
		Ask:  &model.Ask{Tool: some(), Input: raw(), Title: some(), Body: some(), Answer: some()},
		Plan: []model.PlanStep{{Step: some()}}, Media: []model.Media{{Caption: some()}}}
	for range r.IntN(4) {
		it.Ask.Options = append(it.Ask.Options, model.Option{ID: some(), Label: some(), Adds: []model.PermAdd{{Kind: "rule", Value: some()}}})
	}
	for range r.IntN(4) {
		q := model.Question{ID: some(), Header: some(), Question: some()}
		for range r.IntN(4) {
			q.Options = append(q.Options, model.QOption{Label: some(), Description: some()})
		}
		it.Ask.Questions = append(it.Ask.Questions, q)
	}
	return it
}

// The same for whole items: messages, tools, and what an agent asks.
func TestItemMasksAskFirst(t *testing.T) {
	asks := masks
	defer func() { masks = asks }()
	every := slices.Clone(masks)
	for i := range every {
		every[i].may = func(string) bool { return true }
	}
	rd := newRedactor([][2]string{{"DB_PASSWORD", "s3cret-pw-of-app"}, {"QUOTED_KEY", `pass"word\1234`}, {"JA_SECRET", "日本語のパスワード12"}})
	masked := func(seed uint64, by []mask) string {
		masks = by
		it := secretItem(rand.New(rand.NewPCG(3, seed)))
		rd.item(it)
		return string(mustJSON(it))
	}
	const n = 300
	asked := 0
	for i := range uint64(n) {
		got, want := masked(i, asks), masked(i, every)
		if got != want {
			t.Fatalf("masked %s\nwant   %s", got, want)
		}
		var it model.Item
		if err := json.Unmarshal([]byte(got), &it); err != nil {
			t.Fatal(err)
		}
		for _, q := range it.Ask.Questions {
			if strings.Contains(q.Question, redacted) {
				asked++
			}
		}
	}
	if asked < n/10 {
		t.Errorf("only %d questions had something to mask", asked)
	}
}

// The letters may looks for in either case have no other form that a regexp
// takes for them, but for the two mayAWSName knows.
func TestMasksKnowTheOtherLetters(t *testing.T) {
	other := map[rune]bool{}
	for _, c := range "bearerauthorizationaccess_keysession_token" {
		for f := unicode.SimpleFold(c); f != c; f = unicode.SimpleFold(f) {
			if f > unicode.MaxASCII {
				other[f] = true
				if strings.ContainsRune("bearerauthorization", c) {
					t.Errorf("%q is also %q", c, f)
				}
			}
		}
	}
	if len(other) != 2 || !other['\u017f'] || !other['\u212a'] {
		t.Errorf("others: %v", other)
	}
}

// Ordinary text, which nearly everything in a timeline is, runs no regexp.
func TestOrdinaryTextRunsNoMask(t *testing.T) {
	for _, s := range []string{
		"The bearers of the key is authorized to access the session; tokens are kept, keys too. A weight of 3, high and light.",
		"func (s *Session) Token() string { return s.token } // session tokens, the access key's name, a barrier",
		"設定を読み直してから、セッションを開きます。キーは見つかりました。🐕 check the key, then break",
		"github.com/acme/app right_here highlight_ through_ AKI ASI sk-an task-anticipate ghx_ -----BEGIN CERTIFICATE-----",
		`{"file_path":"/srv/app/authorize.go","old_string":"author","new_string":"session_id := key"}`,
	} {
		for _, m := range masks {
			if m.may(s) {
				t.Errorf("%v runs over %q", m.re, s)
			}
		}
	}
}

func FuzzMasksAskFirst(f *testing.F) {
	r := rand.New(rand.NewPCG(1, 2))
	for range 50 {
		f.Add(secretText(r))
	}
	f.Fuzz(func(t *testing.T, s string) {
		if got, want := (*redactor)(nil).text(s), (*redactor)(nil).always(s); got != want {
			t.Fatalf("%q masked %q, want %q", s, got, want)
		}
	})
}
