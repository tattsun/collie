package session

import (
	"regexp"
	"slices"
	"strings"

	"github.com/tattsun/collie/internal/sandbox"
)

// What each level gives the agents (the whole server, my groups, me, the
// projects and paddocks I see), for the pages of Settings that show one
// below the other. Names only, and of variables how many: how an MCP
// server is started or reached, where a marketplace is, and what a variable
// is called or holds isn't told here. Whoever may read or change that asks
// for the level itself, which checks it.

// Names are what things are called, and how many more there are whose name
// isn't told (see tellable).
type Names struct {
	Names  []string `json:"names"`
	Others int      `json:"others"`
}

// PluginNames are the plugins a level turns on, and those it turns off.
type PluginNames struct {
	On  Names `json:"on"`
	Off Names `json:"off"`
}

// ProfileLevel is what a profile and its environment have.
type ProfileLevel struct {
	Skills Names `json:"skills"`
	MCP    Names `json:"mcp"`
	// Plugins: nil when they can't be read.
	Plugins *PluginNames `json:"plugins"`
	Env     int          `json:"env"`
}

type ProjectLevel struct {
	Plugins *PluginNames `json:"plugins"`
	// Env: how many of its secrets reach my agents.
	Env int `json:"env"`
}

type PaddockLevel struct {
	// Env: how many variables I have for it; Secrets: how many it has for
	// everyone in it; Own: how many of my own MCP servers and plugins I
	// bring in.
	Env     int `json:"env"`
	Secrets int `json:"secrets"`
	Own     int `json:"own"`
}

type ToolLevels struct {
	Server   ProfileLevel            `json:"server"`
	Me       ProfileLevel            `json:"me"`
	Groups   map[string]*PluginNames `json:"groups"`
	Projects map[string]ProjectLevel `json:"projects"`
	Paddocks map[string]PaddockLevel `json:"paddocks"`
	// Unread: the names of other servers (model.Elsewhere) whose projects
	// aren't among Projects, for a build that shows those: they couldn't be
	// read. The page says so. Never set here.
	Unread []string `json:"unread,omitempty"`
}

var (
	toolNameRe = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]{0,63}$`)
	hostNameRe = regexp.MustCompile(`^(?:(?:[A-Za-z0-9_-]+\.)+[A-Za-z]{2,}|\d+(?:\.\d+){3})\.?$`)
	keyStartRe = regexp.MustCompile(`(?i)(?:gh[pousr]_|github_pat_|glpat-|[sp]k[-_]|xox[a-z]-|AKIA|ASIA|eyJ)[A-Za-z0-9_-]{8,}`)
	longRunRe  = regexp.MustCompile(`[A-Za-z0-9]{20,}`)
	uuidRe     = regexp.MustCompile(`(?i)[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}`)
)

// tellable says whether a name is one, and may be told to those the thing
// is for. The files it is from take any text for a name: an address, a
// command with its arguments, a key. Those are only counted.
func tellable(name string) bool {
	digit := func(s string) bool { return strings.ContainsAny(s, "0123456789") }
	for _, part := range strings.SplitN(name, "@", 2) { // (a plugin's: name@marketplace)
		if !toolNameRe.MatchString(part) || hostNameRe.MatchString(part) || uuidRe.MatchString(part) ||
			slices.ContainsFunc(keyStartRe.FindAllString(part, -1), digit) ||
			slices.ContainsFunc(longRunRe.FindAllString(part, -1), digit) {
			return false
		}
	}
	return true
}

func namesOf(list []string) Names {
	out := Names{Names: []string{}}
	for _, n := range list {
		if tellable(n) {
			out.Names = append(out.Names, n)
		} else {
			out.Others++
		}
	}
	return out
}

func pluginNames(path string) *PluginNames {
	set, err := sandbox.ReadPluginSet(path)
	if err != nil {
		return nil // (the error is for whoever opens the level)
	}
	on, off := set.Names()
	return &PluginNames{On: namesOf(on), Off: namesOf(off)}
}

// ToolLevels: groups are those whose plugins the user may read.
func (m *Manager) ToolLevels(a Actor, groups []string) (ToolLevels, error) {
	if m.sb == nil {
		return ToolLevels{}, errNoSandbox
	}
	shared, err := m.SharedEnv() // (writes a new server's profile first)
	if err != nil {
		return ToolLevels{}, err
	}
	own, err := m.UserEnv(a.ID)
	if err != nil {
		return ToolLevels{}, err
	}
	level := func(dir, plugins, env string) ProfileLevel {
		skills, mcp := sandbox.ProfileNames(dir)
		return ProfileLevel{Skills: namesOf(skills), MCP: namesOf(mcp), Plugins: pluginNames(plugins), Env: len(sandbox.EnvKeys(env))}
	}
	out := ToolLevels{
		Server:   level(m.sb.SharedPath(), m.sb.GlobalPluginsPath(), shared),
		Me:       level(m.sb.PersonalDir(a.ID), m.sb.PersonalPluginsPath(a.ID), own),
		Groups:   map[string]*PluginNames{},
		Projects: map[string]ProjectLevel{},
		Paddocks: map[string]PaddockLevel{},
	}
	for _, g := range groups {
		out.Groups[g] = pluginNames(m.sb.GroupPluginsPath(g))
	}
	for _, p := range m.VisibleProjects(a.ID) {
		if p.Home {
			continue
		}
		l := ProjectLevel{Plugins: pluginNames(m.sb.ProjectPluginsPath(p.ID))}
		if env, err := m.ProjectEnv(a, p.ID); err == nil {
			l.Env = len(env.Keys)
		}
		out.Projects[p.ID] = l
	}
	for _, pd := range m.ClientPaddocks(a.ID) {
		var l PaddockLevel
		if v, err := m.PaddockEnv(a, pd.ID); err == nil {
			l.Env = len(sandbox.EnvKeys(v.Env))
		}
		if v, err := m.PaddockSecrets(a, pd.ID); err == nil {
			l.Secrets = len(v.Keys)
		}
		if v, err := m.PaddockBring(a, pd.ID); err == nil {
			for _, it := range v.Items {
				if it.On {
					l.Own++
				}
			}
		}
		out.Paddocks[pd.ID] = l
	}
	return out, nil
}
