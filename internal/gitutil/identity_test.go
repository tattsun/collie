package gitutil

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCleanAuthor(t *testing.T) {
	long := strings.Repeat("あ", 255)
	for in, want := range map[string]string{
		"":                       "",
		"  \t ":                  "",
		" Alice Example ":        "Alice Example",
		"山田 花子":                  "山田 花子",
		`Alice "Al" O'Example`:   `Alice "Al" O'Example`,
		`back\slash`:             `back\slash`,
		"alice; # [core] = x":    "alice; # [core] = x",
		long:                     long,
		"👩‍💻 Alice":              "👩‍💻 Alice",
		"Alice Example, Ph.D. ;": "Alice Example, Ph.D. ;",
	} {
		if got, err := CleanAuthorName(in); err != nil || got != want {
			t.Errorf("CleanAuthorName(%q) = %q, %v", in, got, err)
		}
	}
	for _, in := range []string{
		"a\nb", "a\rb", "a\x00b", "a\x1bb", "a\tb", "a\u0085b", "a\u2028b", "a\x7fb", "bad\xffutf8", "a\ufffdb",
		"Alice <alice@example.com>", "a>b", long + "x", "...", `"\"`, "'", "\u200b",
	} {
		if got, err := CleanAuthorName(in); err == nil {
			t.Errorf("CleanAuthorName(%q) took it as %q", in, got)
		}
	}
	for in, want := range map[string]string{
		"":                                       "",
		" alice@example.com ":                    "alice@example.com",
		"101+alice-dev@users.noreply.github.com": "101+alice-dev@users.noreply.github.com",
		"alice@localhost":                        "alice@localhost",
		"o_x-1/2=3@例え.example":                   "o_x-1/2=3@例え.example",
	} {
		if got, err := CleanAuthorEmail(in); err != nil || got != want {
			t.Errorf("CleanAuthorEmail(%q) = %q, %v", in, got, err)
		}
	}
	for _, in := range []string{
		"alice", "@example.com", "alice@", "a@b@c", "alice @example.com", "alice@example.com\nx", "alice@exa\x00mple.com",
		"<alice@example.com>", `"alice"@example.com`, `alice@example.com\`, "alice@example.com, bob@example.com", "alice@example.com;", "a\u3000b@example.com",
		"alice@example.com.", ".alice@example.com", strings.Repeat("a", 250) + "@b.example",
	} {
		if got, err := CleanAuthorEmail(in); err == nil {
			t.Errorf("CleanAuthorEmail(%q) took it as %q", in, got)
		}
	}
}

// configList is what git reads in a configuration file: "key\nvalue" each.
func configList(t *testing.T, content string) []string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("git", "config", "--file", path, "--no-includes", "-z", "--list").Output()
	if err != nil {
		t.Fatalf("git doesn't read %q: %v", content, err)
	}
	return strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
}

// Whatever a name and email hold, git reads back these two and nothing
// more, and just as they were typed; or they are refused.
func TestAuthorConfig(t *testing.T) {
	names := []string{
		"Alice Example", "山田 花子", `Alice "Al" Example`, `"`, `a"`, `a\`, `a\\`, `a\"`, `a\n[core]`, `x" [core] y = "z`,
		"[core]", "[include]", "a # b", "a ; b", "a = b", "'a'", "$(touch /x)", "`id`", "a\n[core]\n\tpager = sh", "a\r[core]", "a\x00b", "a\\\n[core]",
	}
	emails := []string{
		"alice@example.com", "a#b@example.com", `a"@example.com`, `a\@example.com`, `alice@example.com\`, "a@b\n[core]\n\tsshCommand = sh", "[core]@x", "a@[core]", "$(id)@x",
	}
	taken := 0
	check := func(name, email string) {
		t.Helper()
		content, err := AuthorConfig(name, email)
		if err != nil {
			if content != "" {
				t.Errorf("AuthorConfig(%q, %q) refused, yet %q", name, email, content)
			}
			return
		}
		taken++
		var want []string
		if name != "" {
			want = append(want, "user.name\n"+name)
		}
		if email != "" {
			want = append(want, "user.email\n"+email)
		}
		if got := configList(t, content); strings.Join(got, "|") != strings.Join(want, "|") {
			t.Errorf("AuthorConfig(%q, %q): git reads %q\n%s", name, email, got, content)
		}
	}
	for _, n := range names {
		check(n, "")
		check(n, "alice@example.com")
	}
	for _, e := range emails {
		check("", e)
		check("Alice Example", e)
	}
	if taken < 40 {
		t.Errorf("only %d were taken", taken)
	}
	if got, err := AuthorConfig("", ""); got != "" || err != nil {
		t.Errorf("neither: %q %v", got, err)
	}
}

// The first commit of an empty repository is by whoever git commits as
// there: what the repository itself says wins over the user's.
func TestInitialCommitAuthor(t *testing.T) {
	author := func(set ...[2]string) string {
		t.Helper()
		repo := t.TempDir()
		git(t, repo, "init", "-q")
		for _, kv := range set {
			git(t, repo, "config", kv[0], kv[1])
		}
		if _, err := (Local{}).NewWorktree(repo, filepath.Join(t.TempDir(), "wt"), "collie/x", Author{Name: "Alice Example", Email: "alice@example.com"}); err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(gitOut(t, repo, "log", "-1", "--format=%an <%ae> %cn <%ce>"))
	}
	if got, want := author(), "Alice Example <alice@example.com> Alice Example <alice@example.com>"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got, want := author([2]string{"user.email", "repo@example.com"}), "Alice Example <repo@example.com> Alice Example <repo@example.com>"; got != want {
		t.Errorf("with the repository's email: got %q, want %q", got, want)
	}
	if got, want := author([2]string{"user.name", "Repo"}, [2]string{"user.email", "repo@example.com"}), "Repo <repo@example.com> Repo <repo@example.com>"; got != want {
		t.Errorf("with the repository's: got %q, want %q", got, want)
	}
}
