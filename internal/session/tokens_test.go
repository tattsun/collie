package session

import (
	"os"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestEstTokens(t *testing.T) {
	for _, c := range []struct {
		s    string
		want int
	}{
		{"", 0},
		{"hello world", 4},
		{"toolReadSession", 4},
		{"if err != nil {", 6},
		{"\n\t\t", 1},
		{"2026", 2},
		{"日本語です", 7},
		{"🐕", 2},
	} {
		if got := estTokens(c.s); got != c.want {
			t.Errorf("estTokens(%q) = %d, want %d", c.s, got, c.want)
		}
	}
	// Never down as text grows.
	s := "func main() {\n\tfmt.Println(\"日本語 and English\")\n}\n"
	var c tokenCount
	last := 0
	for _, r := range s {
		c.add(r)
		if c.total() < last {
			t.Fatalf("the estimate went down at %q", r)
		}
		last = c.total()
	}
}

// The estimate errs high where it matters: Go code (Claude Code refused a
// diff of 60,339 characters as over 25,000 tokens, so at most 2.41
// characters a token) and Japanese (about a character a token).
func TestEstTokensErrsHigh(t *testing.T) {
	var b strings.Builder
	for _, name := range []string{"home_follow.go", "home.go", "manager.go"} {
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		b.WriteString("+" + strings.ReplaceAll(string(src), "\n", "\n+"))
	}
	code := b.String()
	if n := estTokens(code); float64(len(code))/float64(n) > 2.41 {
		t.Errorf("Go code: %d characters, %d tokens estimated", len(code), n)
	}
	ja := strings.Repeat("ホームから見えるのは、あなたが見られるものだけです。", 50)
	if n := estTokens(ja); n < utf8.RuneCountInString(ja) {
		t.Errorf("Japanese: %d characters, %d tokens estimated", utf8.RuneCountInString(ja), n)
	}
}

func TestCutTokens(t *testing.T) {
	s := strings.Repeat("日本語", 100)
	for n := range 40 {
		if c := cutTokens(s, n); !utf8.ValidString(c) || estTokens(c) > n || !strings.HasPrefix(s, c) {
			t.Fatalf("cutTokens(%d) = %q", n, c)
		}
	}
	if c := cutTokens("short", 10); c != "short" {
		t.Errorf("cut what fits: %q", c)
	}
	// At a line end in the last quarter, if there is one.
	text := strings.Repeat("word ", 30) + "\n" + strings.Repeat("more ", 20)
	if c := cutTokens(text, 35); !strings.HasSuffix(c, "\n") {
		t.Errorf("not at the line end: %q", c)
	}
	if c := cutTokens("aa\n"+strings.Repeat("b ", 50), 30); strings.HasSuffix(c, "\n") {
		t.Errorf("cut back to an early line end: %q", c)
	}
}

func TestAllot(t *testing.T) {
	for _, c := range []struct {
		costs  []int
		budget int
		want   []int
	}{
		{[]int{100, 5000}, 3000, []int{100, 2900}},             // the short one whole, the long one the rest
		{[]int{5000, 100, 5000}, 3000, []int{1450, 100, 1450}}, // long ones split it
		{[]int{100, 200}, 3000, []int{100, 200}},               // all fits
		{[]int{1000, 1000, 1000}, 500, []int{0, 0, 500}},       // too little for all: left out
		{[]int{1000}, -5, []int{0}},
	} {
		if got := allot(c.costs, c.budget); !slices.Equal(got, c.want) {
			t.Errorf("allot(%v, %d) = %v, want %v", c.costs, c.budget, got, c.want)
		}
	}
}
