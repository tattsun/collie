package sandbox

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A fake OpenCode for the script that asks it (opencode-models.js): a server
// whose plugins take a moment to load, and which finds a model more after
// that.
const fakeOpenCodeServer = `#!/usr/bin/env node
const fs = require("node:fs"), dir = __dirname
if (process.argv[2] === "--version") { console.log(fs.readFileSync(dir + "/version", "utf8")); process.exit() }
if (process.env.BUN_BE_BUN) process.exit(9)
const start = Date.now(), after = (ms) => Date.now() - start > ms
const model = (id, more) => ({ id, providerID: "deepinfra", name: id.toUpperCase(), enabled: true, ...more })
const answers = {
  "/api/plugin": () => after(300) ? [{ id: "x" }] : [],
  "/api/model": () => !after(300) ? [] : [
    model("maker/one", { variants: [{ id: "low" }, { id: "default" }], limit: { context: 1000 }, cost: [{ tier: { size: 9 }, input: 9, output: 9 }, { input: 1, output: 2 }] }),
    model("off", { enabled: false }),
    ...(after(600) ? [model("late")] : []),
  ],
  "/api/provider": () => [{ id: "deepinfra", name: "Deep Infra" }],
  "/api/model/default": () => model("maker/one"),
  "/api/integration": () => [
    { id: "azure", name: "Azure", methods: [{ type: "env", names: ["AZURE_API_KEY", "AZURE_RESOURCE_NAME"] }, { type: "key", form: [{ key: "resourceName", title: "Enter Resource name", required: true }, { key: "secret", hidden: true }] }] },
    { id: "copilot", name: "Copilot", methods: [{ type: "oauth" }] },
    { id: "mine", name: "Mine", metadata: { source: "mcp" }, methods: [{ type: "key" }] },
  ],
}
fs.appendFileSync(dir + "/log", "started\n")
const server = require("node:http").createServer((q, r) => {
  const u = new URL(q.url, "http://x")
  const ok = q.headers.authorization === "Basic " + Buffer.from("opencode:" + process.env.OPENCODE_PASSWORD).toString("base64")
  fs.appendFileSync(dir + "/log", u.searchParams.get("location[directory]") + "\n")
  r.statusCode = ok && answers[u.pathname] ? 200 : 401
  r.end(JSON.stringify({ data: ok ? answers[u.pathname]?.() : null }))
}).listen(0, "127.0.0.1", () => console.log(JSON.stringify({ url: "http://127.0.0.1:" + server.address().port })))
process.stdin.resume().on("end", () => { fs.appendFileSync(dir + "/log", "ended\n"); process.exit() })
`

func TestOpenCodeModelsScript(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed here")
	}
	dir := t.TempDir()
	write := func(name, s string, mode os.FileMode) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(s), mode); err != nil {
			t.Fatal(err)
		}
	}
	write("opencode", fakeOpenCodeServer, 0o755)
	write("version", "opencode v2.6.7", 0o644)
	env := []string{"PATH=" + dir + ":" + filepath.Dir(node) + ":/usr/bin:/bin", "HOME=" + dir}
	argv := []string{node, "--no-warnings", "-e", openCodeModelsScript}
	log := func() string {
		b, _ := os.ReadFile(filepath.Join(dir, "log"))
		return string(b)
	}

	a, err := askOpenCodeModels(context.Background(), argv, env, map[string]string{"do": "models", "dir": dir})
	if err != nil {
		t.Fatal(err)
	}
	got := a.models()
	b, _ := json.Marshal(got)
	want := `{"Version":"2.6.7","V2":true,"Models":[` +
		`{"id":"deepinfra/maker/one","label":"MAKER/ONE","efforts":["low"],"provider":"Deep Infra","price":{"in":1,"out":2},"context":1000},` +
		`{"id":"deepinfra/late","label":"LATE","efforts":[],"provider":"Deep Infra"}],"Total":2,"Default":"deepinfra/maker/one"}`
	if string(b) != want {
		t.Errorf("models:\n%s\nwant\n%s", b, want)
	}
	if l := log(); !strings.HasSuffix(l, "ended\n") || !strings.Contains(l, "\n"+dir+"\n") {
		t.Errorf("OpenCode's server: %s", l)
	}

	a, err = askOpenCodeModels(context.Background(), argv, env, map[string]string{"do": "providers"})
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := json.Marshal(cleanOpenCodeProviders(a.Providers)); string(b) != `[{"id":"azure","name":"Azure","key":true,"env":["AZURE_API_KEY","AZURE_RESOURCE_NAME"],"fields":[{"key":"resourceName","title":"Resource name","required":true}]},`+
		`{"id":"copilot","name":"Copilot","signIn":true}]` {
		t.Errorf("providers: %s", b)
	}

	// OpenCode 1 has no such server: it isn't started.
	write("version", "1.19.0", 0o644)
	write("log", "", 0o644)
	a, err = askOpenCodeModels(context.Background(), argv, env, map[string]string{"do": "models"})
	if err != nil || a.V2 || a.Version != "1.19.0" || log() != "" {
		t.Errorf("OpenCode 1: %+v, %v, %s", a, err, log())
	}
	// One that doesn't come up, or in another way, is an error.
	write("version", "opencode v2.6.7", 0o644)
	write("opencode", strings.Replace(fakeOpenCodeServer, `"/api/model": () => !after(300) ? [] : [`, `"/api/model": () => ({ changed: 1 }), "/x": () => [`, 1), 0o755)
	if _, err = askOpenCodeModels(context.Background(), argv, env, map[string]string{"do": "models"}); err == nil || !strings.Contains(err.Error(), "in a way Collie doesn't know") {
		t.Errorf("with another answer: %v", err)
	}
}

func TestCleanOpenCodeProviders(t *testing.T) {
	many := make([]OpenCodeProviderInfo, maxOpenCodeProviders+5)
	for i := range many {
		many[i] = OpenCodeProviderInfo{ID: fmt.Sprintf("p%d", i), Key: true}
	}
	if n := len(cleanOpenCodeProviders(many)); n != maxOpenCodeProviders {
		t.Errorf("%d providers kept", n)
	}
	got := cleanOpenCodeProviders([]OpenCodeProviderInfo{
		{ID: "google", Name: "Gemini API key", Key: true},
		{ID: "x", Name: "A\nname\u202e that " + strings.Repeat("goes on ", 50), Key: true, Env: []string{"X_KEY", "PATH=/tmp", "x"}, Fields: []OpenCodeField{{Key: "ok"}, {Key: "../no"}}},
		{ID: "x", Name: "twice", Key: true}, {ID: "../etc", Key: true}, {ID: "tavily", Key: true}, {ID: "nothing"},
	})
	if len(got) != 2 || got[0].Name != "Google" || strings.ContainsAny(got[1].Name, "\n\u202e") || len(got[1].Name) > 70 ||
		!slices.Equal(got[1].Env, []string{"X_KEY"}) || len(got[1].Fields) != 1 || got[1].Fields[0].Title != "ok" {
		t.Errorf("kept %+v", got)
	}
	for name, key := range map[string]bool{"AWS_BEARER_TOKEN_BEDROCK": true, "HF_TOKEN": true, "WATSONX_AI_APIKEY": true, "WATSONX_AI_PROJECT_ID": false} {
		if openCodeKeyVar(name) != key {
			t.Errorf("%s holds a key: %v", name, !key)
		}
	}
	for _, p := range openCodeKnown {
		if !ValidOpenCodeProvider(p.ID) || !p.Key || !slices.ContainsFunc(p.Env, openCodeKeyVar) {
			t.Errorf("%+v", p)
		}
	}
}

// What a provider takes besides its key is asked for as it is saved, and
// said where a key came another way.
func TestOpenCodeNeeds(t *testing.T) {
	m := newTestManager(t)
	azure := OpenCodeProviderInfo{ID: "azure", Name: "Azure", Key: true, Env: []string{"AZURE_RESOURCE_NAME", "AZURE_API_KEY"},
		Fields: []OpenCodeField{{Key: "resourceName", Title: "Resource name", Required: true}, {Key: "note", Title: "Note"}}}
	infomaniak := OpenCodeProviderInfo{ID: "infomaniak", Name: "Infomaniak", Key: true, Env: []string{"INFOMANIAK_API_KEY", "INFOMANIAK_PRODUCT_ID"}}
	m.ocProviders = cleanOpenCodeProviders(append(slices.Clone(openCodeKnown), azure, infomaniak))
	if p, _ := m.OpenCodeProvider("azure"); len(p.Vars) > 0 {
		t.Errorf("azure's resource name is asked for with its key, and wanted as %v", p.Vars)
	}
	s := SignIns{User: "alice"}
	if err := m.SaveOpenCodeKeyFor(s, "azure", "k", nil); err == nil || !strings.Contains(err.Error(), "Resource name") {
		t.Errorf("a key without what it needs: %v", err)
	}
	if err := m.SaveOpenCodeKeyFor(s, "azure", "k", map[string]string{"resourceName": "mine", "baseURL": "x"}); err == nil {
		t.Error("a value it doesn't take")
	}
	if err := m.SaveOpenCodeKeyFor(s, "azure", "k", map[string]string{"resourceName": "a\nb"}); err == nil {
		t.Error("a value of two lines")
	}
	if len(m.OpenCodeAuthFor(s).Providers) != 0 {
		t.Error("saved all the same")
	}
	if err := m.SaveOpenCodeKeyFor(s, "azure", "k", map[string]string{"resourceName": " mine ", "note": ""}); err != nil {
		t.Fatal(err)
	}
	all, _ := m.readOpenCodeAuth(s)
	if got := strings.Join(strings.Fields(string(all["azure"])), ""); got != `{"key":"k","metadata":{"resourceName":"mine"},"type":"api"}` {
		t.Errorf("saved as %s", got)
	}
	if err := m.SaveOpenCodeKeyFor(s, "infomaniak", "k", nil); err != nil {
		t.Fatal(err)
	}
	needs := func(want string) {
		t.Helper()
		if got := fmt.Sprint(m.OpenCodeNeeds(s)); got != want {
			t.Errorf("needs %s, want %s", got, want)
		}
	}
	needs("map[infomaniak:[INFOMANIAK_PRODUCT_ID]]")
	env := func(text string) {
		p := m.UserEnvPath("alice")
		_ = os.MkdirAll(filepath.Dir(p), 0o700)
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	env("INFOMANIAK_PRODUCT_ID=7\n")
	needs("map[]")
	// Keys from the environment, for providers known from OpenCode's list.
	if err := m.RemoveOpenCodeProviderFor(s, "azure"); err != nil {
		t.Fatal(err)
	}
	env("INFOMANIAK_PRODUCT_ID=7\nAZURE_API_KEY=k\nDEEPINFRA_API_KEY=k\nOPENAI_API_KEY=\n")
	if got := m.OpenCodeEnvProviders("alice"); !slices.Equal(got, []string{"azure", "deepinfra"}) {
		t.Errorf("from the environment: %v", got)
	}
	needs("map[azure:[Resource name]]")
	env("INFOMANIAK_PRODUCT_ID=7\nAZURE_API_KEY=k\nAZURE_RESOURCE_NAME=mine\n")
	needs("map[]")
}

// A list is asked for again when what it depends on changes, and only then.
func TestOpenCodeModelsKey(t *testing.T) {
	m := newTestManager(t)
	project := t.TempDir()
	key := func() string { return m.OpenCodeModelsKey("p1", "alice", "img", project) }
	was := key()
	if key() != was {
		t.Fatal("not the same twice")
	}
	changed := func(what string) {
		t.Helper()
		if now := key(); now == was {
			t.Errorf("the same after %s", what)
		} else {
			was = now
		}
	}
	put := func(path, text string) {
		_ = os.MkdirAll(filepath.Dir(path), 0o700)
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.SaveOpenCodeKeyFor(SignIns{User: "alice"}, "openai", "k", nil); err != nil {
		t.Fatal(err)
	}
	changed("a key")
	auth := filepath.Join(m.OpenCodeAuthDir("alice"), "auth.json")
	put(auth, `{"openai":{"type":"api","key":"k","metadata":{"a":"1"}}}`)
	changed("a value that goes with it")
	put(m.UserEnvPath("alice"), "X=1\n")
	changed("a variable")
	put(filepath.Join(project, "opencode.json"), "{}")
	changed("the project's settings")
	put(filepath.Join(m.HomeDir("p1", "alice"), ".config/opencode/opencode.json"), "{}")
	changed("their own")
	if m.OpenCodeModelsKey("p1", "alice", "img2", project) == was {
		t.Error("the same with another image")
	}
	if err := m.SaveOpenCodeKeyFor(SignIns{User: "bob"}, "openai", "k", nil); err != nil {
		t.Fatal(err)
	}
	if key() != was {
		t.Error("another user's key changed it")
	}
}
