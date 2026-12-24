package agent

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/tattsun/collie/internal/model"
)

// Asking Claude Code for its models without a session: it lists them in
// its answer to `initialize`, the control request every session starts
// with, before any turn. The probe sends that request and nothing else,
// and its stdin then ends, so Claude Code answers and exits: no prompt,
// no turn, no tokens. It runs signed in to nothing (a HOME and config
// folder of its own, no account variables), so it can't reach Claude even
// by mistake, and reads no one's sign-in.
//
// Signed in to nothing, Claude Code lists the models of Anthropic's API:
// the same model IDs (default, opus, sonnet, haiku, fable…) as with a
// claude.ai subscription or an API key, only described differently (API
// prices). On Amazon Bedrock or Vertex AI it lists other IDs, which come
// from the account's settings (region, inference profile, pinned models),
// not from its credentials; Collie leaves those lists to the users' own
// sessions (see AgentCapsFor).

// ClaudeProbeArgs are Claude Code's arguments for a probe: the stdio
// protocol of the sessions (claude.go), and nothing that starts a turn.
var ClaudeProbeArgs = []string{"-p", "--output-format", "stream-json", "--input-format", "stream-json", "--verbose"}

const claudeProbeID = "collie-models"

// ClaudeProbeInput is all a probe writes to Claude Code: initialize.
const ClaudeProbeInput = `{"type":"control_request","request_id":"` + claudeProbeID + `","request":{"subtype":"initialize","hooks":null}}` + "\n"

// ClaudeProbeEnv is a probe's environment besides PATH: home is an empty
// folder of its own. No variable that reaches Claude (a token, a key, a
// cloud provider) is in it; Claude Code sends nothing it can do without
// (telemetry, its own update).
func ClaudeProbeEnv(home string) []string {
	return []string{
		"HOME=" + home,
		// Not the user's ~/.claude, nor (on a Mac) the keychain entry of
		// their sign-in, which goes with the default folder.
		"CLAUDE_CONFIG_DIR=" + filepath.Join(home, ".claude"),
		"TMPDIR=" + home,
		"CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1",
		"DISABLE_AUTOUPDATER=1",
		"NO_COLOR=1",
	}
}

// The most of a probe's output read: its one line is the list of commands
// and models (tens of kB).
const maxProbeOutput = 4 << 20

// ParseClaudeProbe reads what a probe printed: the models of its answer
// to initialize, with Claude Code's version. Commands are left out: those
// listed signed in to nothing are no one's.
func ParseClaudeProbe(out []byte) (model.Caps, error) {
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 0, 64<<10), maxProbeOutput)
	for sc.Scan() {
		var msg map[string]any
		if json.Unmarshal(sc.Bytes(), &msg) != nil || str(msg, "type") != "control_response" {
			continue
		}
		r := obj(msg, "response")
		if str(r, "request_id") != claudeProbeID {
			continue
		}
		if str(r, "subtype") == "error" {
			return model.Caps{}, fmt.Errorf("claude: %s", str(r, "error"))
		}
		caps := parseClaudeCaps(obj(r, "response"))
		caps.Commands = nil
		if len(caps.Models) == 0 {
			return model.Caps{}, errors.New("claude listed no models")
		}
		return caps, nil
	}
	return model.Caps{}, errors.New("claude did not answer initialize")
}

// ProbeClaude asks bin, Claude Code on this machine, for its models (see
// above), in a temporary folder it removes afterwards.
func ProbeClaude(ctx context.Context, bin string) (model.Caps, error) {
	home, err := os.MkdirTemp("", "collie-claude-models-")
	if err != nil {
		return model.Caps{}, err
	}
	defer os.RemoveAll(home)
	out, err := runProbe(ctx, bin, ClaudeProbeArgs, home, ClaudeProbeInput)
	caps, perr := ParseClaudeProbe(out)
	if perr != nil && err != nil {
		return caps, err
	}
	return caps, perr
}

// ClaudeVersion is the version bin says it is ("2.1.353"), asked the
// same way as a probe.
func ClaudeVersion(ctx context.Context, bin string) (string, error) {
	home, err := os.MkdirTemp("", "collie-claude-version-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(home)
	out, err := runProbe(ctx, bin, []string{"--version"}, home, "")
	if err != nil {
		return "", err
	}
	if v := ClaudeVersionIn(string(out)); v != "" {
		return v, nil
	}
	return "", fmt.Errorf("claude --version: unexpected answer %q", clipProbe(out))
}

var claudeVersionRe = regexp.MustCompile(`^v?([0-9]+\.[0-9]+\.[0-9]+[0-9A-Za-z.+-]*)`)

// ClaudeVersionIn reads the version off `claude --version` ("2.1.353
// (Claude Code)"), or "".
func ClaudeVersionIn(s string) string {
	m := claudeVersionRe.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return ""
	}
	return m[1]
}

// runProbe runs bin with args in home, with only the probe's environment
// and Collie's PATH (where the agents of host-run projects are found), for
// at most a minute.
func runProbe(ctx context.Context, bin string, args []string, home, input string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = home
	cmd.Env = append(ClaudeProbeEnv(home), "PATH="+os.Getenv("PATH"))
	cmd.Stdin = strings.NewReader(input)
	cmd.SysProcAttr = procAttr()
	// With all it started (its own process group).
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 5 * time.Second
	out := &capBuf{max: maxProbeOutput}
	errb := &capBuf{max: 8 << 10}
	cmd.Stdout, cmd.Stderr = out, errb
	err := cmd.Run()
	if err != nil {
		if msg := strings.TrimSpace(errb.String()); msg != "" {
			err = fmt.Errorf("%v: %s", err, clipProbe([]byte(msg)))
		}
	}
	return out.Bytes(), err
}

func clipProbe(b []byte) string {
	s := strings.TrimSpace(string(b))
	if r := []rune(s); len(r) > 300 {
		s = string(r[:299]) + "…"
	}
	return s
}

// capBuf keeps the first max bytes written to it.
type capBuf struct {
	bytes.Buffer
	max int
}

func (b *capBuf) Write(p []byte) (int, error) {
	if room := b.max - b.Len(); room > 0 {
		b.Buffer.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}
