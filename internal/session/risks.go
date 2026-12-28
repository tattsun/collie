package session

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"

	"github.com/tattsun/collie/internal/model"
)

// What an approval's card warns of (Ask.Risks). It is worked out here, from
// the request as the agent made it, so that what is masked on its way to the
// page (redact.go) counts too.

var (
	riskNet = regexp.MustCompile(`\b(curl|wget|ssh|scp|rsync|nc|telnet|ftp)\b|https?://` +
		`|\b(npm|pnpm|yarn|bun)\s+(i|install|add|publish)\b|\bpip3?\s+install\b|\b(gem|cargo|go)\s+(install|get)\b` +
		`|\b(apt|apt-get|brew|apk)\s+(install|add)\b|\bgh\s`)
	riskGitNet  = gitCommand(`clone|fetch|pull|push|ls-remote`)
	riskGitPush = gitCommand(`push`)
	riskDeletes = regexp.MustCompile(`(?i)(^|[\s;&|(])(rm|rmdir|unlink|shred)\s` +
		`|\bgit\s+(clean|reset\s+--hard|branch\s+-D|checkout\s+--\s|restore\s)` +
		`|\bgit\s+push\s+[^;&|]*(--force|\s-f\b|--delete)` +
		`|\bdrop\s+(table|database|schema)\b|\btruncate\s+table\b`)
	browserNavigate = regexp.MustCompile(`^mcp__.*browser_navigate$`)

	dotDot   = regexp.MustCompile(`(^|/)\.\.(/|$)`)
	harmless = regexp.MustCompile(`^/(tmp(/|$)|dev/(null|stdout|stderr|stdin)$|usr/|bin/|proc/self/)`)
	quoted   = regexp.MustCompile(`'[^']*'|"[^"]*"`)
	// A path from the top of the file system, where people's and the
	// system's files are.
	topPath = regexp.MustCompile(`^/(home|root|etc|var|opt|srv|mnt|media|Users|boot|data|workspaces?|projects)(/|$)`)
)

// gitCommand matches git's commands; its own options may come before them
// (git -C dir push).
func gitCommand(sub string) *regexp.Regexp {
	return regexp.MustCompile(`\bgit(\s+(-[cC]\s+\S+|-\S+))*\s+(` + sub + `)\b`)
}

// risks are what to warn of in a request the agent made in cwd; never nil.
func risks(ask model.Ask, cwd string) []string {
	out := []string{}
	if ask.Tool == "ExitPlanMode" {
		return out
	}
	var in map[string]any
	_ = json.Unmarshal(ask.Input, &in)
	cmd := ""
	if ask.Tool == "Bash" {
		cmd, _ = in["command"].(string)
	}
	if ask.Tool == "WebFetch" || ask.Tool == "WebSearch" || browserNavigate.MatchString(ask.Tool) ||
		riskNet.MatchString(cmd) || riskGitNet.MatchString(cmd) {
		out = append(out, model.RiskNetwork)
	}
	if riskGitPush.MatchString(cmd) {
		out = append(out, model.RiskGitPush)
	}
	if riskDeletes.MatchString(cmd) {
		out = append(out, model.RiskDeletes)
	}
	if outside(in, cmd, cwd) {
		out = append(out, model.RiskOutside)
	}
	return out
}

// outside says whether a request reaches beyond the session's folder (a path
// elsewhere, or ../ out of it).
func outside(in map[string]any, cmd, cwd string) bool {
	if cwd == "" {
		return false
	}
	under := func(p string) bool {
		return p == cwd || strings.HasPrefix(p, strings.TrimSuffix(cwd, "/")+"/")
	}
	paths := []any{in["file_path"], in["path"], in["notebook_path"]}
	if l, ok := in["files"].([]any); ok { // (a patch's)
		paths = append(paths, l...)
	}
	if slices.ContainsFunc(paths, func(v any) bool {
		p, _ := v.(string)
		return strings.HasPrefix(p, "/") && !under(p) && !harmless.MatchString(p) || dotDot.MatchString(p)
	}) {
		return true
	}
	// Unquoted words only: quoted ones are mostly patterns ("/api/", '/a/,/b/p').
	for _, p := range strings.FieldsFunc(quoted.ReplaceAllString(cmd, " "), func(r rune) bool {
		return strings.ContainsRune(" \t\r\n;&|<>()=", r)
	}) {
		if p == "~" || strings.HasPrefix(p, "~/") || dotDot.MatchString(p) || topPath.MatchString(p) && !under(p) {
			return true
		}
	}
	return false
}
