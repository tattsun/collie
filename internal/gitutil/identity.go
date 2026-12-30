package gitutil

import (
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// The most characters a commit name and email Collie takes may have.
const (
	maxAuthorName  = 255
	maxAuthorEmail = 254
)

var (
	errAuthorName  = errors.New("a commit name is one line of up to 255 characters, without < or >")
	errAuthorCrud  = errors.New("a commit name needs a letter or digit: git drops a name that is only punctuation")
	errAuthorEmail = errors.New("that isn't an email address git can use: one address like alice@example.com, without spaces, quotes, < or >")
)

// CleanAuthorName checks a name for commits ("" is none), without the
// blanks around it. What git would drop or change without a word (line
// breaks, < and >) is refused.
func CleanAuthorName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", nil
	}
	if !oneLine(name) || utf8.RuneCountInString(name) > maxAuthorName || strings.ContainsAny(name, "<>") {
		return "", errAuthorName
	}
	if !strings.ContainsFunc(name, func(r rune) bool { return !crud(r) }) {
		return "", errAuthorCrud
	}
	return name, nil
}

// CleanAuthorEmail is CleanAuthorName for the email address.
func CleanAuthorEmail(email string) (string, error) {
	email = strings.TrimSpace(email)
	if email == "" {
		return "", nil
	}
	user, host, ok := strings.Cut(email, "@")
	if !ok || user == "" || host == "" || strings.Contains(host, "@") ||
		!oneLine(email) || utf8.RuneCountInString(email) > maxAuthorEmail ||
		strings.ContainsFunc(email, unicode.IsSpace) || strings.ContainsAny(email, `<>"'\,;:`) ||
		strings.HasPrefix(email, ".") || strings.HasSuffix(email, ".") {
		return "", errAuthorEmail
	}
	return email, nil
}

// oneLine reports whether s is text without line breaks or other control
// characters.
func oneLine(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsFunc(s, func(r rune) bool {
		return unicode.IsControl(r) || r == '\u2028' || r == '\u2029' || r == utf8.RuneError
	})
}

// crud reports whether git strips r from the ends of a name (or nobody
// would see it there).
func crud(r rune) bool { return !unicode.IsGraphic(r) || strings.ContainsRune(` .,:;<>"\'`, r) }

// AuthorConfig is a git configuration file that sets user.name and
// user.email to name and email, those that are given, and nothing else:
// values that couldn't be saved (CleanAuthorName, CleanAuthorEmail) are
// an error, and the rest is quoted, so that no value ends its line or
// starts another setting. "" when neither is given.
func AuthorConfig(name, email string) (string, error) {
	name, err := CleanAuthorName(name)
	if err != nil {
		return "", err
	}
	email, err = CleanAuthorEmail(email)
	if err != nil {
		return "", err
	}
	if name == "" && email == "" {
		return "", nil
	}
	out := "[user]\n"
	if name != "" {
		out += "\tname = " + quoteConfig(name) + "\n"
	}
	if email != "" {
		out += "\temail = " + quoteConfig(email) + "\n"
	}
	return out, nil
}

// quoteConfig is a one-line value as git's configuration reads it back
// as it is.
func quoteConfig(v string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(v) + `"`
}

// repoIdentity is name and email with what the repository's own
// configuration (.git/config) says instead, as git takes it over the
// user's.
func repoIdentity(repo, name, email string) (string, string) {
	c, cancel := ctx(5 * time.Second)
	defer cancel()
	for key, to := range map[string]*string{"user.name": &name, "user.email": &email} {
		// Reading the configuration runs nothing.
		if out, err := run(c, repo, "config", "--local", "--get", key); err == nil && strings.TrimSpace(out) != "" {
			*to = strings.TrimSpace(out)
		}
	}
	return name, email
}
