package sandbox

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// The fingerprint of what an agent is signed in with changes with the
// account, for the project, its paddock or by default, and not as the
// agent renews its tokens.
func TestSignInFingerprint(t *testing.T) {
	px := "" // where the project is
	m := signInsManager(t, &px)
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	account := func(name, key string) string {
		t.Helper()
		id, err := m.SaveAccount("u1", AccountInput{Name: name, Kind: KindAPIKey, Values: map[string]string{"ANTHROPIC_API_KEY": key}})
		ok(err)
		return id
	}
	codex := func(dir, email, org, access string) {
		t.Helper()
		id := "x." + base64.RawURLEncoding.EncodeToString([]byte(`{"email":"`+email+`"}`)) + ".x"
		ok(os.MkdirAll(dir, 0o700))
		ok(os.WriteFile(filepath.Join(dir, "auth.json"), []byte(`{"auth_mode":"chatgpt","tokens":{"id_token":"`+id+`","account_id":"`+org+`","access_token":"`+access+`"}}`), 0o600))
	}
	first, second := account("First", "k1"), account("Second", "k2")
	ok(m.SetDefaultAccount("u1", first))
	codex(m.CodexAuthDir("u1"), "a@example.com", "o1", "t1")
	ok(m.SaveOpenCodeKey("u1", "openrouter", "k1"))
	ok(m.SaveAntigravityKey("u1", "k1"))

	of := map[string]string{}
	for _, agent := range []string{"claude", "codex", "opencode", "antigravity"} {
		of[agent] = m.SignInFingerprint(agent, "px", "u1")
		if len(of[agent]) != 16 || of[agent] != m.SignInFingerprint(agent, "px", "u1") {
			t.Errorf("%s: %q, then %q", agent, of[agent], m.SignInFingerprint(agent, "px", "u1"))
		}
		if of[agent] == m.SignInFingerprint(agent, "px", "u2") {
			t.Errorf("%s: another user's is the same", agent)
		}
	}
	changed := func(agent, what string, want bool) {
		t.Helper()
		now := m.SignInFingerprint(agent, "px", "u1")
		if (now != of[agent]) != want {
			t.Errorf("%s, %s: changed = %v", agent, what, !want)
		}
		of[agent] = now
	}
	ok(m.SetProjectAccount("u1", "px", second))
	changed("claude", "another account for the project", true)
	ok(m.SetProjectAccount("u1", "px", first))
	of["claude"] = m.SignInFingerprint("claude", "px", "u1")
	ok(m.SetProjectAccount("u1", "p0", second))
	changed("claude", "another account for another project", false)

	codex(m.CodexAuthDir("u1"), "a@example.com", "o1", "t2")
	changed("codex", "tokens renewed", false)
	codex(m.CodexAuthDir("u1"), "a@example.com", "o2", "t2")
	changed("codex", "another workspace", true)
	codex(m.CodexAuthDir("u1"), "b@example.com", "o2", "t2")
	changed("codex", "another person", true)
	ok(m.SaveOpenCodeKey("u1", "openrouter", "k2"))
	changed("opencode", "another key", true)
	openCode := func(auth string) {
		t.Helper()
		ok(os.WriteFile(filepath.Join(m.OpenCodeAuthDir("u1"), "auth.json"), []byte(auth), 0o600))
	}
	openCode(`{"azure":{"type":"api","key":"k","metadata":{"resourceName":"one"}}}`)
	of["opencode"] = m.SignInFingerprint("opencode", "px", "u1")
	openCode(`{"azure":{"type":"api","key":"k","metadata":{"resourceName":"two"}}}`)
	changed("opencode", "the same key for another resource", true)
	openCode(`{"openai":{"type":"oauth","access":"a1","refresh":"r1","expires":1,"accountId":"acc1"}}`)
	of["opencode"] = m.SignInFingerprint("opencode", "px", "u1")
	openCode(`{"openai":{"type":"oauth","access":"a2","refresh":"r2","expires":2,"accountId":"acc1","opencode2":{"metadata":{"plan":"pro"}}}}`)
	changed("opencode", "tokens renewed", false)
	openCode(`{"openai":{"type":"oauth","access":"a3","refresh":"r3","expires":3,"accountId":"acc2"}}`)
	changed("opencode", "another ChatGPT account", true)

	px = "pdA" // the project moves to a paddock, which has sign-ins of its own
	for agent := range of {
		changed(agent, "another paddock", true)
	}
}

// OpenCode reads its keys, and the values that go with them, once as it
// starts: their fingerprint, by which a running one is started again,
// changes with any of them, and with nothing else.
func TestOpenCodeAuthFingerprint(t *testing.T) {
	m := newTestManager(t)
	in := SignIns{User: "u1"}
	write := func(auth string) {
		t.Helper()
		if err := os.MkdirAll(m.OpenCodeAuthDir("u1"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(m.OpenCodeAuthDir("u1"), "auth.json"), []byte(auth), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const (
		oauth = `,"openai":{"type":"oauth","access":"a1","refresh":"r1","expires":1}`
		plain = `{"azure":{"type":"api","key":"k"}` + oauth + `}`
		one   = `{"azure":{"type":"api","key":"k","metadata":{"resourceName":"one"}}` + oauth + `}`
		both  = `{"azure":{"type":"api","key":"k","metadata":{"resourceName":"one","note":"n"}}` + oauth + `}`
	)
	for _, c := range []struct {
		what, from, to string
		want           bool
	}{
		{"a value added", plain, one, true},
		{"a second value added", one, both, true},
		{"a value changed", one, `{"azure":{"type":"api","key":"k","metadata":{"resourceName":"two"}}` + oauth + `}`, true},
		{"a value under another name", one, `{"azure":{"type":"api","key":"k","metadata":{"note":"one"}}` + oauth + `}`, true},
		{"one of two values removed", both, one, true},
		{"the only value removed", one, plain, true},
		{"the key changed", one, `{"azure":{"type":"api","key":"k2","metadata":{"resourceName":"one"}}` + oauth + `}`, true},
		{"another provider's value changed", `{"azure":{"type":"api","key":"k"},"other":{"type":"api","key":"k","metadata":{"a":"1"}}}`,
			`{"azure":{"type":"api","key":"k"},"other":{"type":"api","key":"k","metadata":{"a":"2"}}}`, true}, // (as its key would)
		{"a value moved to another provider", `{"azure":{"type":"api","key":"k","metadata":{"a":"1"}},"other":{"type":"api","key":"k"}}`,
			`{"azure":{"type":"api","key":"k"},"other":{"type":"api","key":"k","metadata":{"a":"1"}}}`, true},

		{"nothing changed", both, both, false},
		{"the same, written another way", both, `{ "openai":{"expires":1,"type":"oauth","refresh":"r1","access":"a1"},
			"azure":{"metadata":{"note":"n", "resourceName":"one"},"key":"k","type":"api"} }`, false},
		{"no values, written out", plain, `{"azure":{"type":"api","key":"k","metadata":{}}` + oauth + `}`, false},
		{"a sign-in renewed, with what OpenCode keeps of it", one, `{"azure":{"type":"api","key":"k","metadata":{"resourceName":"one"}},` +
			`"openai":{"type":"oauth","access":"a2","refresh":"r2","expires":2,"opencode2":{"metadata":{"plan":"pro"}}}}`, false},
	} {
		write(c.from)
		was := m.OpenCodeAuthFingerprintFor(in)
		write(c.to)
		if now := m.OpenCodeAuthFingerprintFor(in); (now != was) != c.want {
			t.Errorf("%s: changed = %v", c.what, !c.want)
		}
	}
	// Nothing of a value can be read from it.
	write(`{"azure":{"type":"api","key":"k","metadata":{"resourceName":"contoso-east"}}}`)
	if fp := m.OpenCodeAuthFingerprintFor(in); !regexp.MustCompile(`^[0-9a-f]{16}$`).MatchString(fp) {
		t.Errorf("not a hash: %q", fp)
	}
}
