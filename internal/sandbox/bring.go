package sandbox

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// What each member brings into a paddock of their own (other than the
// default one), where nothing of their personal profile's MCP servers and
// plugins reaches otherwise (paddockProfile, PluginLevels):
//
//   - MCP servers of their personal profile (Claude Code's mcp.json and
//     Codex's [mcp_servers.<name>] tables, by name) and plugins of it, each
//     one they turned on there, only while the paddock's owner lets
//     members bring their own (PaddockRules.AllowOwn), and only as it was
//     when they turned it on: one whose definition changed since (another
//     command, URL or key) stays out until they turn it on again;
//   - claude.ai's connectors and Codex's apps, when they turned them on
//     there, only while its owner allows connectors
//     (PaddockRules.Connectors).
//
// The group's plugins come into the paddock's projects (never its Homes)
// as its owner chose them (PaddockRules.GroupPlugins).

// Bring is what the user turned on for a paddock (see the top).
type Bring struct {
	// MCP: names of personal MCP servers, each with its definition's
	// hash when it was turned on (ownMCP).
	MCP map[string]string `json:"mcp,omitempty"`
	// Plugins: personal plugins (name@marketplace), each with its hash.
	Plugins map[string]string `json:"plugins,omitempty"`
	// Connectors: claude.ai's connectors and Codex's apps.
	Connectors bool `json:"connectors,omitempty"`
}

// Same reports whether b and o bring in the same.
func (b Bring) Same(o Bring) bool {
	return maps.Equal(b.MCP, o.MCP) && maps.Equal(b.Plugins, o.Plugins) && b.Connectors == o.Connectors
}

func (m *Manager) bringPath(userID, paddock string) string {
	d := m.paddockDir(userID, paddock)
	if d == "" {
		return ""
	}
	return filepath.Join(d, "bring.json")
}

// PaddockBring is what the user turned on for the paddock, whether its
// owner allows it now or not (brought: what comes in).
func (m *Manager) PaddockBring(userID, paddock string) (Bring, error) {
	path := m.bringPath(userID, paddock)
	if path == "" {
		return Bring{}, nil
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Bring{}, nil
	}
	if err != nil {
		return Bring{}, err
	}
	var v Bring
	if err := json.Unmarshal(b, &v); err != nil {
		return Bring{}, err
	}
	return v, nil
}

// SetPaddockBring replaces what the user turned on for the paddock (at
// once: what reads it sees the old or the new). The profile their
// containers there mount is written anew (RebuildPaddockProfile).
func (m *Manager) SetPaddockBring(userID, paddock string, v Bring) error {
	path := m.bringPath(userID, paddock)
	if path == "" {
		return errors.New("not a paddock")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, _ := json.Marshal(v)
	tmp := path + ".new"
	os.Remove(tmp)
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// DropPaddockBring takes what every member turned on for the paddock off
// (own: their MCP servers and plugins; connectors: theirs), as its owner
// stopped allowing it: allowed again, each member turns theirs on again.
// It returns the members who had something of it on, whose profiles
// there are written anew.
func (m *Manager) DropPaddockBring(paddock string, own, connectors bool) []string {
	if !paddockIDRe.MatchString(paddock) {
		return nil
	}
	files, _ := filepath.Glob(filepath.Join(m.cfg.DataDir, "users", "*", "paddocks", paddock, "bring.json"))
	var users []string
	for _, f := range files {
		uid := filepath.Base(filepath.Dir(filepath.Dir(filepath.Dir(f))))
		v, err := m.PaddockBring(uid, paddock)
		if err != nil {
			// Unreadable: nothing of it comes in (brought); gone, it
			// can't come back either.
			os.Remove(f)
			continue
		}
		next := v
		if own {
			next.MCP, next.Plugins = nil, nil
			_ = m.SetOwnPins(uid, paddock, nil, nil)
		}
		if connectors {
			next.Connectors = false
		}
		if next.Same(v) {
			continue
		}
		if err := m.SetPaddockBring(uid, paddock, next); err != nil {
			os.Remove(f)
		}
		users = append(users, uid)
		_ = m.RebuildPaddockProfile(uid, paddock)
	}
	return users
}

// brought is what of the user's comes into the paddock now: what they
// turned on, of what its owner allows.
func (m *Manager) brought(userID, paddock string) Bring {
	if paddock == "" {
		return Bring{}
	}
	r := m.paddockRules(paddock)
	v, err := m.PaddockBring(userID, paddock)
	if err != nil {
		return Bring{}
	}
	if !r.AllowOwn {
		v.MCP, v.Plugins = nil, nil
	}
	if !r.Connectors {
		v.Connectors = false
	}
	return v
}

// connectorsOn: the user's agents in the project get claude.ai's
// connectors and Codex's apps although it is in a paddock (or a walled
// Home of one): they turned them on there, and its owner allows them.
func (m *Manager) connectorsOn(projectID, userID string) bool {
	pd := m.paddock(projectID)
	return pd != "" && paddockIDRe.MatchString(pd) && m.brought(userID, pd).Connectors
}

// ConnectorsOn is connectorsOn, for the agents' options.
func (m *Manager) ConnectorsOn(projectID, userID string) bool {
	return m.connectorsOn(projectID, userID)
}

// errConnectorsMeanwhile: connectors were turned off for the user's
// container while it was readied with them.
var errConnectorsMeanwhile = errors.New("connectors were turned off in the paddock while the container was readied: try again")

// connectorsLabel marks a container whose agents get connectors
// (connectorsOn).
const connectorsLabel = "collie.connectors=on"

// RebuildPaddockProfile writes the profile the user's containers in the
// paddock mount anew, with what comes in now (running ones see it at once:
// the directory is mounted, the files replaced in it).
func (m *Manager) RebuildPaddockProfile(userID, paddock string) error {
	e := m.PaddockEffectiveDir(userID, paddock)
	if e == "" {
		return nil
	}
	if _, err := os.Stat(e); errors.Is(err, os.ErrNotExist) {
		return nil // made before a container mounts it
	}
	return m.buildEffective(userID, e, true, paddock)
}

// ---- the user's own MCP servers and plugins ----

// OwnItem is one of the user's own MCP servers or plugins, as the
// paddock's page lists them (never what it holds: its keys, headers or
// command).
type OwnItem struct {
	Kind string `json:"kind"` // "mcp" or "plugin"
	// Name: the MCP server's name, the plugin's name@marketplace.
	Name string `json:"name"`
	// Remote: the host of an MCP server that runs elsewhere (by URL).
	Remote string `json:"remote,omitempty"`
	// Agents: which agents an MCP server is defined for ("claude",
	// "codex").
	Agents []string `json:"agents,omitempty"`
	// Hash of its definition, which Bring keeps.
	Hash string `json:"-"`
}

// ownMCP is one of the user's MCP servers: its Claude Code definition
// (JSON) and its Codex tables (lines of TOML).
type ownMCP struct {
	claude json.RawMessage
	codex  []string
}

func (o ownMCP) hash() string {
	h := sha256.New()
	if len(o.claude) > 0 {
		var v any
		if json.Unmarshal(o.claude, &v) == nil {
			b, _ := json.Marshal(v) // keys sorted
			h.Write(b)
		} else {
			// (What Go can't read, such as 1e400: as it is written.)
			h.Write([]byte{1})
			h.Write(o.claude)
		}
	}
	h.Write([]byte{0})
	for _, l := range o.codex {
		h.Write([]byte(strings.TrimSpace(l) + "\n"))
	}
	return hex.EncodeToString(h.Sum(nil))
}

// mcpNameRe: names an MCP server may have to be brought in.
var mcpNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,99}$`)

// ownMCPs reads the user's MCP servers from their personal profile.
func (m *Manager) ownMCPs(userID string) map[string]ownMCP {
	out := map[string]ownMCP{}
	u := m.PersonalDir(userID)
	if b, err := os.ReadFile(filepath.Join(u, "claude", "mcp.json")); err == nil {
		var v struct {
			Servers map[string]json.RawMessage `json:"mcpServers"`
		}
		if json.Unmarshal(b, &v) == nil {
			for name, def := range v.Servers {
				if mcpNameRe.MatchString(name) {
					out[name] = ownMCP{claude: def}
				}
			}
		}
	}
	if b, err := os.ReadFile(filepath.Join(u, "codex", "config.toml")); err == nil {
		for name, lines := range codexMCPTables(string(b)) {
			o := out[name]
			o.codex = lines
			out[name] = o
		}
	}
	return out
}

// OwnItems lists the user's own MCP servers and plugins, which they may
// bring into a paddock.
func (m *Manager) OwnItems(userID string) []OwnItem {
	var out []OwnItem
	mcps := m.ownMCPs(userID)
	for _, name := range slices.Sorted(maps.Keys(mcps)) {
		o := mcps[name]
		it := OwnItem{Kind: "mcp", Name: name, Hash: o.hash()}
		if len(o.claude) > 0 {
			it.Agents = append(it.Agents, "claude")
		}
		if len(o.codex) > 0 {
			it.Agents = append(it.Agents, "codex")
		}
		it.Remote = cmp.Or(claudeMCPHost(o.claude), codexMCPHost(o.codex))
		out = append(out, it)
	}
	s := m.ownPlugins(userID)
	for _, id := range slices.Sorted(maps.Keys(s.EnabledPlugins)) {
		if s.EnabledPlugins[id] {
			out = append(out, OwnItem{Kind: "plugin", Name: id, Hash: pluginHash(s, id)})
		}
	}
	return out
}

func (m *Manager) ownPlugins(userID string) PluginSet {
	s, err := ReadPluginSet(m.PersonalPluginsPath(userID))
	if err != nil {
		return PluginSet{}
	}
	s, _ = s.clean(false)
	return s
}

// pluginHash: a plugin of the set, with where its marketplace comes from
// when the set says so.
func pluginHash(s PluginSet, id string) string {
	h := sha256.New()
	h.Write([]byte(id))
	h.Write([]byte{0})
	if mk, ok := s.ExtraKnownMarketplaces[pluginMarket(id)]; ok {
		b, _ := json.Marshal(mk.Source)
		h.Write(b)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func pluginMarket(id string) string {
	return id[strings.LastIndex(id, "@")+1:]
}

// pickPlugins keeps of s only the plugins keep takes (and the
// marketplaces they come from), each turned on.
func pickPlugins(s PluginSet, keep func(id string) bool) PluginSet {
	out := PluginSet{EnabledPlugins: map[string]bool{}, ExtraKnownMarketplaces: map[string]Marketplace{}}
	for id, on := range s.EnabledPlugins {
		if !on || !keep(id) {
			continue
		}
		out.EnabledPlugins[id] = true
		if mk, ok := s.ExtraKnownMarketplaces[pluginMarket(id)]; ok {
			out.ExtraKnownMarketplaces[pluginMarket(id)] = mk
		}
	}
	return out
}

// broughtMCP are the user's MCP servers that come into the paddock now.
func (m *Manager) broughtMCP(userID, paddock string) map[string]ownMCP {
	want := m.brought(userID, paddock).MCP
	if len(want) == 0 {
		return nil
	}
	out := map[string]ownMCP{}
	for name, o := range m.ownMCPs(userID) {
		if h, ok := want[name]; ok && h == o.hash() {
			out[name] = o
		}
	}
	return out
}

// mcpJSON is an mcp.json with the Claude Code definitions of servers.
func mcpJSON(servers map[string]ownMCP) string {
	list := map[string]json.RawMessage{}
	for name, o := range servers {
		if len(o.claude) > 0 {
			list[name] = o.claude
		}
	}
	if len(list) == 0 {
		return ""
	}
	b, _ := json.Marshal(map[string]any{"mcpServers": list})
	return string(b)
}

// codexMCPConfig is the Codex tables of servers.
func codexMCPConfig(servers map[string]ownMCP) string {
	var out []string
	for _, name := range slices.Sorted(maps.Keys(servers)) {
		out = append(out, servers[name].codex...)
	}
	if len(out) == 0 {
		return ""
	}
	return strings.Join(out, "\n") + "\n"
}

func claudeMCPHost(def json.RawMessage) string {
	var v struct {
		URL string `json:"url"`
	}
	if len(def) == 0 || json.Unmarshal(def, &v) != nil {
		return ""
	}
	return urlHost(v.URL)
}

var codexURLLine = regexp.MustCompile(`^\s*url\s*=\s*"([^"\\]*)"`)

func codexMCPHost(lines []string) string {
	for _, l := range lines[min(1, len(lines)):] {
		if strings.HasPrefix(strings.TrimSpace(l), "[") {
			break // a table under it
		}
		if mm := codexURLLine.FindStringSubmatch(l); mm != nil {
			return urlHost(mm[1])
		}
	}
	return ""
}

func urlHost(s string) string {
	if s == "" {
		return ""
	}
	u, err := url.Parse(s)
	if err != nil || u.Hostname() == "" {
		return "?"
	}
	return u.Hostname()
}

// codexMCPTables finds the Codex MCP servers of a config, each with the
// lines of its tables ([mcp_servers.<name>], [mcp_servers.<name>.env]...),
// without comments. It reads each line as TOML does (strings with their
// escapes, multi-line strings, arrays and inline tables over lines, quoted
// keys), and leaves out what it can't read for certain: a server whose
// tables hold a multi-line string or that is an array of tables; and
// every server when the config sets one otherwise than in its own tables
// ([mcp_servers] itself, dotted keys of the top, a header with an escape
// in it, one it can't read).
func codexMCPTables(s string) map[string][]string {
	const root = "\x00" // under [mcp_servers] itself
	out := map[string][]string{}
	bad := map[string]bool{}
	unsure := false
	cur, in, depth, top := "", "", 0, true
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSuffix(line, "\r")
		wasIn := in
		cut, next, d, ml := tomlLine(line, in)
		in = next
		code := strings.TrimRight(line[:cut], " \t")
		t := strings.TrimSpace(code)
		if wasIn == "" && depth == 0 && top && t != "" && t[0] != '[' {
			// A key of the top: mcp_servers.<name>.… would set a server.
			if keys, _, ok := tomlKeys(t); !ok || keys[0] == "mcp_servers" {
				unsure = true
			}
		}
		switch {
		case wasIn != "" || ml:
			// In, or with, a multi-line string: never a header.
			if cur == root || (wasIn == "" && depth == 0 && strings.HasPrefix(t, "[")) {
				unsure = true
			} else if cur != "" {
				bad[cur] = true
			}
			depth = max(0, depth+d)
		case depth > 0:
			// A line of an array or inline table that goes on over
			// lines: never a header.
			if cur == root {
				unsure = true
			} else if cur != "" && t != "" {
				out[cur] = append(out[cur], code)
			}
			depth = max(0, depth+d)
		case t == "":
		case t[0] == '[':
			top, cur = false, ""
			keys, array, ok := tomlHeaderKeys(t)
			switch {
			case !ok:
				unsure = true
			case keys[0] != "mcp_servers":
			case len(keys) == 1:
				if array {
					unsure = true
				}
				cur = root
			case array:
				bad[keys[1]] = true
			case mcpNameRe.MatchString(keys[1]):
				cur = keys[1]
				out[cur] = append(out[cur], t)
			}
		default:
			depth = max(0, d)
			if cur == root {
				unsure = true
			} else if cur != "" {
				out[cur] = append(out[cur], code)
			}
		}
	}
	if unsure {
		return map[string][]string{}
	}
	for name := range bad {
		delete(out, name)
	}
	return out
}

// tomlLine reads a line of TOML, from inside a multi-line string (in: its
// delimiter) or not (""): where its comment starts (len(line) for none),
// the multi-line string it ends inside ("" for none), how many more arrays
// and inline tables it opens than it closes, and whether it has (or is
// in) a multi-line string.
func tomlLine(line, in string) (comment int, out string, depth int, ml bool) {
	ml = in != ""
	for i := 0; i < len(line); {
		if in != "" {
			switch {
			case in == `"""` && line[i] == '\\':
				i += 2
			case strings.HasPrefix(line[i:], in):
				// (Up to two quotes more are the string's.)
				i += 3
				for k := 0; k < 2 && i < len(line) && line[i] == in[0]; k++ {
					i++
				}
				in = ""
			default:
				i++
			}
			continue
		}
		switch c := line[i]; {
		case strings.HasPrefix(line[i:], `"""`), strings.HasPrefix(line[i:], `'''`):
			in, ml = line[i:i+3], true
			i += 3
		case c == '"':
			for i++; i < len(line) && line[i] != '"'; i++ {
				if line[i] == '\\' {
					i++
				}
			}
			i++
		case c == '\'':
			for i++; i < len(line) && line[i] != '\''; i++ {
			}
			i++
		case c == '#':
			return i, in, depth, ml
		case c == '[' || c == '{':
			depth++
			i++
		case c == ']' || c == '}':
			depth--
			i++
		default:
			i++
		}
	}
	return len(line), in, depth, ml
}

// tomlKeyPart is a key of a dotted key: bare, quoted without escapes, or
// literal.
var tomlKeyPart = regexp.MustCompile(`^[ \t]*(?:([A-Za-z0-9_-]+)|"([^"\\]*)"|'([^']*)')[ \t]*`)

// tomlKeys reads a dotted key (a."b".'c') at the start of s: its keys, and
// the rest of s. Not ok for one it can't read for certain (an escape in a
// quoted key).
func tomlKeys(s string) (keys []string, rest string, ok bool) {
	for {
		mm := tomlKeyPart.FindStringSubmatch(s)
		if mm == nil {
			return nil, s, false
		}
		keys = append(keys, mm[1]+mm[2]+mm[3])
		s = s[len(mm[0]):]
		if !strings.HasPrefix(s, ".") {
			return keys, s, true
		}
		s = s[1:]
	}
}

// tomlHeaderKeys reads a table's header ([a.b], or [[a.b]] for an array
// of tables), without its comment.
func tomlHeaderKeys(t string) (keys []string, array, ok bool) {
	array = strings.HasPrefix(t, "[[")
	open, end := "[", "]"
	if array {
		open, end = "[[", "]]"
	}
	keys, rest, ok := tomlKeys(strings.TrimPrefix(t, open))
	if !ok || strings.TrimSpace(rest) != end {
		return nil, array, false
	}
	return keys, array, true
}
