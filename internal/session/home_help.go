package session

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log"
	"os"
	"path"
	"slices"
	"strings"

	"github.com/tattsun/collie/internal/help"
	"github.com/tattsun/collie/internal/relnotes"
	"github.com/tattsun/collie/internal/version"
)

// The Home agent gets Collie's docs (the user manual and the topic docs,
// with the pages a build adds) as a skill in its workspace, so that it can
// guide the user through Collie itself. Claude Code finds the skill by
// itself; Codex is pointed to it by Home's instructions.

// homeHelpDir is the skill's folder in Home's workspace.
const homeHelpDir = ".claude/skills/collie-help"

// SetHelp gives Home agents the docs of l (nil: none).
func (m *Manager) SetHelp(l *help.Library) { m.help = l }

// homeHelpSkill is the skill's SKILL.md.
func homeHelpSkill(extra string, notes bool) string {
	var b strings.Builder
	b.WriteString(`---
name: collie-help
description: The user manual and docs of the Collie this server runs. Use it whenever the user asks how to do something in Collie, what a screen, setting, mark or message means, or why Collie works the way it does, and whenever they are stuck with Collie itself — a session that won't start, an agent that was stopped or killed, a host the container can't reach, a push that fails, notifications that don't arrive, a passkey, an invite, a setting only an admin can change.
---
<!-- Managed by Collie: rewritten when Home starts. Changes made here are lost. -->

# Helping the user with Collie

`)
	fmt.Fprintf(&b, "The docs of the Collie this server runs (version %s) are in `docs/` next to this file, as Markdown. English pages are `name.md`, Japanese ones `name.ja.md`: read the user's language, or the other one when a page has only that.\n\n", version.Version)
	b.WriteString("- `docs/manual/README.md`: the user manual's contents. Its chapters go step by step and say why things work the way they do. Start there.\n")
	b.WriteString("- `docs/manual/troubleshooting.md`: common problems, from what the user sees to what to do.\n")
	b.WriteString("- `docs/*.md`: the topic docs (setup, how it works, security, operations, GitHub, Cloudflare, Bedrock): exact behavior and edge cases, mostly for admins.\n")
	if notes {
		fmt.Fprintf(&b, "- `docs/%s.md`: the release notes, what changed in each version, newest first. Read it when the user asks what's new, or since when something works. Its Help page is `#/help/%s`.\n", relnotes.PagePath, relnotes.PagesDir)
	}
	if extra != "" {
		fmt.Fprintf(&b, "- `docs/%s/`: pages for features this server adds to Collie (start with its README). Their links to `../` lead to Collie's own docs.\n", extra)
	}
	b.WriteString(`
## How to help

0. A question asked from a page of Help ends with a note that links it (` + "`#/help/manual/sessions?s=permission-modes`" + `: ` + "`docs/manual/sessions.md`" + `, its "Permission modes" section). That page is what they were reading: read it first (that section, if there is one), and answer about it. Its diagrams are SVG images next to it in Help that you don't have; the image's alt text in the page says what each shows.
1. Find the page: search ` + "`docs/`" + ` for the words the user used, the label of a button, or the message they saw (in their language and in English).
2. Answer from what the docs say: the steps, with the screens and buttons named as the docs name them, and in a sentence why, when that helps. Don't fill gaps with guesses about Collie: say what the docs don't cover, and who can tell (an admin of this server).
3. When something of theirs is stuck, look at it too: ` + "`list_sessions` and `read_session`" + ` show a session's state and the notices Collie wrote in it (a memory limit, a blocked host, a missing account …), so you can match them to the docs.
4. Link the page, so they can read it in Collie: ` + "`[title](#/help/manual/notifications)`" + `, the file's path in ` + "`docs/`" + ` without ` + "`.md` or `.ja.md`" + `; add ` + "`?s=<anchor>`" + ` for a section (the heading's anchor, as GitHub makes it). Help shows the page in the user's language.
5. Settings, approvals, sign-ins and passkeys are the user's to do: tell them where. Some things only an admin can change (the docs say so): say that, rather than suggesting a way around it.
`)
	return b.String()
}

// writeHomeHelp (re)writes the skill into Home's workspace dir when the
// docs changed. Like the instructions, whatever is in the skill's folder is
// replaced, and nothing there is followed out of the workspace.
func (m *Manager) writeHomeHelp(dir string) {
	if m.help == nil {
		return
	}
	notes := slices.ContainsFunc(m.help.Index().Pages, func(p help.Page) bool { return p.Path == relnotes.PagePath })
	files := map[string][]byte{"SKILL.md": []byte(homeHelpSkill(m.help.Extra(), notes))}
	sum := sha256.New()
	sum.Write(files["SKILL.md"])
	err := m.help.Markdown(func(name string, b []byte) error {
		files[path.Join("docs", name)] = b
		fmt.Fprintf(sum, "\x00%s\x00%d\x00", name, len(b))
		sum.Write(b)
		return nil
	})
	if err != nil {
		log.Printf("home: help: %v", err)
		return
	}
	stamp := hex.EncodeToString(sum.Sum(nil))
	root, err := os.OpenRoot(dir)
	if err != nil {
		log.Printf("home: help: %v", err)
		return
	}
	defer root.Close()
	stampFile := homeHelpDir + "/.collie-stamp"
	if b, err := root.ReadFile(stampFile); err == nil && string(b) == stamp {
		return
	}
	if err := root.RemoveAll(homeHelpDir); err != nil {
		log.Printf("home: help: %v", err)
		return
	}
	for name, b := range files {
		p := path.Join(homeHelpDir, name)
		if err := root.MkdirAll(path.Dir(p), 0o700); err != nil {
			log.Printf("home: help: %v", err)
			return
		}
		if err := root.WriteFile(p, b, 0o600); err != nil {
			log.Printf("home: help: %v", err)
			return
		}
	}
	if err := root.WriteFile(stampFile, []byte(stamp), 0o600); err != nil {
		log.Printf("home: help: %v", err)
	}
}
