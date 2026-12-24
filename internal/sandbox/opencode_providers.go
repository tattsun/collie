package sandbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
)

// The model providers OpenCode knows (some 340, models.dev's): what they are
// called, which environment variables give them a key, and what they take
// besides a key. OpenCode has the list in itself, so it is read from the
// image's once per build, without network (opencode_models.go), and kept.
// Until it could be, and with an image that has OpenCode 1, there are the
// well-known ones below; any other can be given by its ID all the same.

// OpenCodeProviderInfo is a provider OpenCode knows.
type OpenCodeProviderInfo struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Key: it takes an API key; SignIn: OpenCode can sign in to it instead.
	Key    bool `json:"key,omitempty"`
	SignIn bool `json:"signIn,omitempty"`
	// Env are the environment variables OpenCode looks for it in.
	Env []string `json:"env,omitempty"`
	// Fields are what it takes with a key (Azure's resource name, say).
	Fields []OpenCodeField `json:"fields,omitempty"`
	// Vars are the environment variables it needs besides (varsOf).
	Vars []string `json:"vars,omitempty"`
}

// OpenCodeField is a value a provider takes with its key.
type OpenCodeField struct {
	Key         string `json:"key"`
	Title       string `json:"title"`
	Hint        string `json:"hint,omitempty"`
	Placeholder string `json:"placeholder,omitempty"`
	Required    bool   `json:"required,omitempty"`
}

func ocProvider(id, name string, env ...string) OpenCodeProviderInfo {
	return OpenCodeProviderInfo{ID: id, Name: name, Key: true, Env: env}
}

// openCodeKnown are the providers told before OpenCode's own list is: IDs,
// names and variables as OpenCode 2.6.7 has them.
var openCodeKnown = []OpenCodeProviderInfo{
	ocProvider("anthropic", "Anthropic", "ANTHROPIC_API_KEY"),
	ocProvider("openai", "OpenAI", "OPENAI_API_KEY"),
	ocProvider("google", "Google", "GOOGLE_API_KEY", "GOOGLE_GENERATIVE_AI_API_KEY", "GEMINI_API_KEY"),
	ocProvider("openrouter", "OpenRouter", "OPENROUTER_API_KEY"),
	ocProvider("opencode", "OpenCode", "OPENCODE_API_KEY"),
	ocProvider("deepinfra", "Deep Infra", "DEEPINFRA_API_KEY"),
	ocProvider("deepseek", "DeepSeek", "DEEPSEEK_API_KEY"),
	ocProvider("xai", "xAI", "XAI_API_KEY"),
	ocProvider("groq", "Groq", "GROQ_API_KEY"),
	ocProvider("mistral", "Mistral", "MISTRAL_API_KEY"),
	ocProvider("cerebras", "Cerebras", "CEREBRAS_API_KEY"),
	ocProvider("fireworks-ai", "Fireworks AI", "FIREWORKS_API_KEY"),
	ocProvider("togetherai", "Together AI", "TOGETHER_API_KEY"),
	ocProvider("huggingface", "Hugging Face", "HF_TOKEN"),
	ocProvider("moonshotai", "Moonshot AI", "MOONSHOT_API_KEY"),
	ocProvider("zai", "Z.AI", "ZHIPU_API_KEY"),
	ocProvider("vercel", "Vercel AI Gateway", "AI_GATEWAY_API_KEY"),
	ocProvider("nvidia", "Nvidia", "NVIDIA_API_KEY"),
}

// openCodeSearch are what OpenCode takes keys for that give no models: its
// web search's services.
var openCodeSearch = []string{"exa", "firecrawl", "parallel", "tavily", "tinyfish"}

// The most providers, and fields and variables of one, Collie keeps.
const (
	maxOpenCodeProviders = 2000
	maxOpenCodeFields    = 8
)

var (
	openCodeEnvRe   = regexp.MustCompile(`^[A-Z0-9_]{2,80}$`)
	openCodeFieldRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,39}$`)
)

// oneLine is text from OpenCode's list, to show.
func oneLine(s string, n int) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return ' '
		}
		return r
	}, s)
	return clipText(strings.Join(strings.Fields(s), " "), n)
}

// cleanOpenCodeProviders keeps what OpenCode listed only as names and short
// labels.
func cleanOpenCodeProviders(list []OpenCodeProviderInfo) []OpenCodeProviderInfo {
	var out []OpenCodeProviderInfo
	seen := map[string]bool{}
	for _, p := range list {
		if len(out) >= maxOpenCodeProviders {
			break
		}
		if !ValidOpenCodeProvider(p.ID) || seen[p.ID] || !p.Key && !p.SignIn || slices.Contains(openCodeSearch, p.ID) {
			continue
		}
		seen[p.ID] = true
		c := OpenCodeProviderInfo{ID: p.ID, Name: oneLine(p.Name, 60), Key: p.Key, SignIn: p.SignIn}
		switch {
		case p.ID == "google":
			c.Name = "Google" // (OpenCode's is "Gemini API key")
		case c.Name == "":
			c.Name = p.ID
		}
		for _, e := range p.Env {
			if len(c.Env) < maxOpenCodeFields && openCodeEnvRe.MatchString(e) {
				c.Env = append(c.Env, e)
			}
		}
		for _, f := range p.Fields {
			if len(c.Fields) < maxOpenCodeFields && openCodeFieldRe.MatchString(f.Key) {
				title := oneLine(f.Title, 80) // ("Enter your Cloudflare Account ID")
				for _, ask := range []string{"Enter your ", "Enter "} {
					title = strings.TrimPrefix(title, ask)
				}
				if title == "" {
					title = f.Key
				}
				c.Fields = append(c.Fields, OpenCodeField{Key: f.Key, Title: title, Hint: oneLine(f.Hint, 200), Placeholder: oneLine(f.Placeholder, 80), Required: f.Required})
			}
		}
		c.Vars = varsOf(c)
		out = append(out, c)
	}
	return out
}

func (m *Manager) openCodeProvidersPath() string {
	return filepath.Join(m.cfg.DataDir, "opencode-providers.json")
}

// OpenCodeProviders are the providers OpenCode knows, as the image's last
// listed them, or the well-known ones.
func (m *Manager) OpenCodeProviders() []OpenCodeProviderInfo {
	m.ocMu.Lock()
	defer m.ocMu.Unlock()
	if m.ocProviders == nil {
		var kept struct {
			Providers []OpenCodeProviderInfo `json:"providers"`
		}
		if b, err := os.ReadFile(m.openCodeProvidersPath()); err == nil {
			_ = json.Unmarshal(b, &kept)
		}
		m.ocProviders = cleanOpenCodeProviders(kept.Providers)
		if len(m.ocProviders) == 0 {
			m.ocProviders = openCodeKnown
		}
	}
	return m.ocProviders
}

// ProbeOpenCodeProviders reads the providers the image's OpenCode knows, in
// a throwaway container without network or anything of a user's, and keeps
// them. What was known stays if it can't (or with OpenCode 1).
func (m *Manager) ProbeOpenCodeProviders(ctx context.Context) error {
	const home = "/tmp/collie-opencode"
	run, err := m.RunOnce(ctx, RunSpec{
		Cmd:   []string{"/bin/sh", "-c", `mkdir -p "$HOME" && cd "$HOME" && exec env BUN_BE_BUN=1 opencode -e "$1"`, "sh", openCodeModelsScript},
		Env:   []string{"HOME=" + home, "OPENCODE_DISABLE_MODELS_FETCH=1"},
		Stdin: strings.NewReader(`{"do":"providers","alone":true}` + "\n"),
		User:  ServerUser(), Name: "collie-opencode-providers-", Network: NetNone,
		Timeout: time.Minute, MaxOutput: 4 << 20,
	})
	if err != nil {
		return err
	}
	line, _, _ := strings.Cut(run.Stdout, "\n")
	var a openCodeModelsAnswer
	if json.Unmarshal([]byte(line), &a) != nil {
		return fmt.Errorf("%w: exit status %d: %s", errOpenCodeSilent, run.Exit, clipText(strings.TrimSpace(run.Stderr), 300))
	}
	if !a.V2 {
		return nil // (OpenCode 1 has no such list)
	}
	list := cleanOpenCodeProviders(a.Providers)
	if len(list) == 0 {
		return errors.New("OpenCode listed no providers")
	}
	m.ocMu.Lock()
	defer m.ocMu.Unlock()
	m.ocProviders = list
	b, err := json.Marshal(map[string]any{"version": a.Version, "providers": list})
	if err != nil {
		return err
	}
	return os.WriteFile(m.openCodeProvidersPath(), b, 0o600)
}

// OpenCodeProvider is what OpenCode knows of a provider.
func (m *Manager) OpenCodeProvider(id string) (OpenCodeProviderInfo, bool) {
	list := m.OpenCodeProviders()
	i := slices.IndexFunc(list, func(p OpenCodeProviderInfo) bool { return p.ID == id })
	if i < 0 {
		return OpenCodeProviderInfo{}, false
	}
	return list[i], true
}

// openCodeKeyVar: the variable holds a key, rather than something the
// provider takes besides one (INFOMANIAK_PRODUCT_ID): OpenCode's list
// doesn't tell them apart.
func openCodeKeyVar(name string) bool {
	for _, end := range []string{"KEY", "PAT", "SECRET"} {
		if strings.HasSuffix(name, end) {
			return true
		}
	}
	return strings.Contains(name, "TOKEN") // (AWS_BEARER_TOKEN_BEDROCK)
}

// snake is a field's name as environment variables have it: resourceName →
// RESOURCE_NAME, baseURL → BASE_URL.
func snake(s string) string {
	var b strings.Builder
	rs := []rune(s)
	for i, r := range rs {
		if i > 0 && unicode.IsUpper(r) && !unicode.IsUpper(rs[i-1]) {
			b.WriteByte('_')
		}
		b.WriteRune(unicode.ToUpper(r))
	}
	return b.String()
}

// varsOf are the environment variables the provider needs besides a key that
// can't be given with one (Fields).
func varsOf(p OpenCodeProviderInfo) []string {
	var out []string
	for _, e := range p.Env {
		if !openCodeKeyVar(e) && !slices.ContainsFunc(p.Fields, func(f OpenCodeField) bool { return strings.Contains(e, snake(f.Key)) }) {
			out = append(out, e)
		}
	}
	return out
}

// needs is what the provider still lacks, with a key and these values of its
// fields, in that environment: OpenCode would list its models, and fail when
// one is used.
func (p OpenCodeProviderInfo) needs(given map[string]any, env map[string]string) []string {
	var out []string
	for _, f := range p.Fields {
		if v, _ := given[f.Key].(string); !f.Required || v != "" {
			continue
		}
		set := false
		for name, v := range env {
			set = set || v != "" && strings.Contains(name, snake(f.Key))
		}
		if !set {
			out = append(out, f.Title)
		}
	}
	for _, e := range p.Vars {
		if env[e] == "" {
			out = append(out, e)
		}
	}
	return out
}

// openCodeEnv are the variables the environment files all of the user's
// containers in the paddock get give them: global or personal (of these, in
// a paddock of its own only the agents' keys: agentKey), and those they set
// for the paddock.
func (m *Manager) openCodeEnv(s SignIns) map[string]string {
	out := map[string]string{}
	add := func(path string, ok func(string) bool) {
		if path == "" {
			return
		}
		for k, v := range readEnv(path) {
			if ok == nil || ok(k) {
				out[k] = strings.TrimSpace(strings.Trim(strings.TrimSpace(v), `"'`))
			}
		}
	}
	add(m.SharedEnvPath(), nil)
	if s.Paddock == "" {
		add(m.UserEnvPath(s.User), nil)
		return out
	}
	add(m.UserEnvPath(s.User), agentKey)
	add(m.PaddockEnvPath(s.User, s.Paddock), nil)
	return out
}

// OpenCodeEnvProviders are the providers that the environment files all
// of the user's containers get (global or personal) give a key to.
func (m *Manager) OpenCodeEnvProviders(userID string) []string {
	return m.OpenCodeEnvProvidersFor(SignIns{User: userID})
}

// OpenCodeEnvProvidersFor is OpenCodeEnvProviders for the user's agents in a
// paddock.
func (m *Manager) OpenCodeEnvProvidersFor(s SignIns) []string {
	env := m.openCodeEnv(s)
	var out []string
	for _, p := range m.OpenCodeProviders() {
		if slices.ContainsFunc(p.Env, func(e string) bool { return openCodeKeyVar(e) && env[e] != "" }) {
			out = append(out, p.ID)
		}
	}
	slices.Sort(out)
	return out
}

// OpenCodeNeeds is what the providers the user has a key for (their
// credentials, or their environment) still lack, by provider.
func (m *Manager) OpenCodeNeeds(s SignIns) map[string][]string {
	env := m.openCodeEnv(s)
	all, _ := m.readOpenCodeAuth(s)
	given := map[string]map[string]any{}
	for id, raw := range all {
		var e openCodeEntryV1
		if json.Unmarshal(raw, &e) == nil && e.Type == "api" {
			given[id] = e.Metadata
		}
	}
	for _, id := range m.OpenCodeEnvProvidersFor(s) {
		if _, ok := all[id]; !ok {
			given[id] = nil
		}
	}
	out := map[string][]string{}
	for id, v := range given {
		if p, ok := m.OpenCodeProvider(id); ok {
			if n := p.needs(v, env); len(n) > 0 {
				out[id] = n
			}
		}
	}
	return out
}

// SaveOpenCodeKeyFor gives the user's OpenCode an API key for the provider,
// with the values it takes besides (fields), as `opencode auth login` writes
// them: in all of the user's projects in the sign-ins' paddock.
func (m *Manager) SaveOpenCodeKeyFor(s SignIns, provider, key string, fields map[string]string) error {
	if !ValidOpenCodeProvider(provider) {
		return errors.New("not a provider ID")
	}
	e := map[string]any{"type": "api", "key": key}
	p, _ := m.OpenCodeProvider(provider)
	given := map[string]any{}
	for _, f := range p.Fields {
		v := strings.TrimSpace(fields[f.Key])
		switch {
		case v == "" && f.Required:
			return fmt.Errorf("%s also needs: %s", p.Name, f.Title)
		case v == "":
		case len(v) > 500 || oneLine(v, 500) != v:
			return fmt.Errorf("%s: give it as one line", f.Title)
		default:
			given[f.Key] = v
		}
	}
	for _, k := range slices.Sorted(maps.Keys(fields)) {
		if !slices.ContainsFunc(p.Fields, func(f OpenCodeField) bool { return f.Key == k }) {
			return fmt.Errorf("%s doesn't take %q", provider, oneLine(k, 40))
		}
	}
	if len(given) > 0 {
		e["metadata"] = given
	}
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	return m.editOpenCodeAuth(s, func(st *openCodeState, now int64) {
		st.set(provider+"/", nil, now)
		st.set(provider, b, now)
	})
}

// LogOpenCodeProbe is ProbeOpenCodeProviders for a build of the image that
// just ended: a failure is only logged.
func (m *Manager) LogOpenCodeProbe(ctx context.Context) {
	if err := m.ProbeOpenCodeProviders(ctx); err != nil && ctx.Err() == nil {
		log.Printf("opencode provider probe: %v", err)
	}
}
