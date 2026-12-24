package sandbox

import (
	"bufio"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/tattsun/collie/internal/model"
)

// What OpenCode 2 offers, asked without a session: OpenCode says over ACP
// which models there are only once a session starts, and the efforts of the
// one it is set to alone. Its own server tells all of it at once, with
// prices, without calling a model. A script (opencode-models.js) starts one
// for itself where OpenCode runs, and what it says is taken like anything
// an agent prints.
//
//   - The models are those of a user's keys, so it is asked in their own
//     container for the project (or on the server, for a host-run one),
//     with the same environment as their OpenCode there.
//   - The providers there are, and what each takes, are the same for
//     everyone: the ones the image's OpenCode knows, asked in a throwaway
//     container without network or anything of a user's.
//
// OpenCode 1 has no such server: then its models are what its sessions
// list.

//go:embed opencode-models.js
var openCodeModelsJS string

var openCodeModelsScript = openCodeVersionJS + openCodeModelsJS

const (
	// The most the script may say (some 10,000 models, all of models.dev,
	// are 1.6 MB), and how long it may take (it gives up before that).
	maxOpenCodeModels     = 8 << 20
	openCodeModelsTimeout = 40 * time.Second
)

// OpenCodeModels is what an OpenCode offers. The caller cleans Models.
type OpenCodeModels struct {
	Version string
	// V2: it is OpenCode 2, and the rest is known.
	V2     bool
	Models []model.ModelOpt
	// Total is how many models it has, which may be more than it listed.
	Total int
	// Default is the model a session gets that asks for none.
	Default string
}

type openCodeModelsAnswer struct {
	Version string `json:"version"`
	V2      bool   `json:"v2"`
	Total   int    `json:"total"`
	Default string `json:"default"`
	Models  []struct {
		ID       string   `json:"id"`
		Label    string   `json:"label"`
		Provider string   `json:"provider"`
		Efforts  []string `json:"efforts"`
		In       *float64 `json:"in"`
		Out      *float64 `json:"out"`
		Context  float64  `json:"context"`
	} `json:"models"`
	Providers []OpenCodeProviderInfo `json:"providers"`
}

// askOpenCodeModels runs the script with a command line that runs it.
func askOpenCodeModels(ctx context.Context, argv, env []string, req map[string]string) (openCodeModelsAnswer, error) {
	var a openCodeModelsAnswer
	ctx, cancel := context.WithTimeout(ctx, openCodeModelsTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Env = env
	cmd.WaitDelay = 2 * time.Second
	errb := &cappedBuffer{max: 4 << 10}
	cmd.Stderr = errb
	in, err := cmd.StdinPipe()
	if err != nil {
		return a, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return a, err
	}
	if err := cmd.Start(); err != nil {
		return a, fmt.Errorf("%w: %v", errOpenCodeSilent, err)
	}
	// (Its input stays open while it works: the script stops OpenCode's
	// server when it closes.)
	_, _ = in.Write(append(mustMarshal(req), '\n'))
	line, rerr := bufio.NewReader(io.LimitReader(out, maxOpenCodeModels)).ReadBytes('\n')
	_ = in.Close()
	if rerr != nil && len(line) >= maxOpenCodeModels {
		cancel()
		_ = cmd.Wait()
		return a, errors.New("it said more than Collie reads")
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(out, 1<<20))
	_ = cmd.Wait()
	switch {
	case rerr == nil:
		if json.Unmarshal(line, &a) != nil {
			return openCodeModelsAnswer{}, errOpenCodeSilent
		}
		return a, nil
	case ctx.Err() != nil:
		return a, errors.New("it took too long")
	}
	if s := strings.TrimSpace(errb.String()); s != "" {
		return a, fmt.Errorf("%w: %s", errOpenCodeSilent, clipText(s, 300))
	}
	return a, errOpenCodeSilent
}

func mustMarshal(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

func (a openCodeModelsAnswer) models() OpenCodeModels {
	out := OpenCodeModels{Version: a.Version, V2: a.V2, Default: a.Default, Total: max(a.Total, len(a.Models)), Models: make([]model.ModelOpt, 0, len(a.Models))}
	for _, m := range a.Models {
		mo := model.ModelOpt{ID: m.ID, Label: m.Label, Provider: m.Provider, Efforts: []string{}}
		for _, e := range m.Efforts {
			if e != "default" { // (Collie's Default is that)
				mo.Efforts = append(mo.Efforts, e)
			}
		}
		if m.In != nil && m.Out != nil {
			mo.Price = &model.ModelPrice{In: *m.In, Out: *m.Out}
		}
		if m.Context > 0 && m.Context < 1e12 {
			mo.Context = int64(m.Context)
		}
		out.Models = append(out.Models, mo)
	}
	return out
}

// OpenCodeModels asks the OpenCode in the user's container for the project,
// which must run and have their credentials (SyncOpenCode), which models a
// session in dir would have.
func (m *Manager) OpenCodeModels(ctx context.Context, projectID, userID, dir string) (OpenCodeModels, error) {
	var a openCodeModelsAnswer
	err := errOpenCodeSilent
	for _, rt := range openCodeRuntimes {
		argv, _ := m.Exec(projectID, userID, Home, "opencode-"+randomHex(6), false, nil, append(slices.Clone(rt), openCodeModelsScript))
		a, err = askOpenCodeModels(ctx, argv, nil, map[string]string{"do": "models", "dir": dir})
		if !errors.Is(err, errOpenCodeSilent) {
			break
		}
	}
	return a.models(), err
}

// HostOpenCodeModels is OpenCodeModels for the OpenCode (bin) that runs on
// the server itself, with env.
func HostOpenCodeModels(ctx context.Context, bin string, env []string, dir string) (OpenCodeModels, error) {
	a, err := askOpenCodeModels(ctx, []string{"env", "BUN_BE_BUN=1", bin, "-e", openCodeModelsScript}, env, map[string]string{"do": "models", "dir": dir})
	return a.models(), err
}

// openCodeConfigs are where OpenCode's settings may name providers and
// models of the user's own, in their home and in a project's folder.
var openCodeConfigs = struct{ home, project []string }{
	home:    []string{".config/opencode/opencode.json", ".config/opencode/opencode.jsonc", ".config/opencode/config.json"},
	project: []string{"opencode.json", "opencode.jsonc", ".opencode/opencode.json", ".opencode/opencode.jsonc"},
}

// OpenCodeModelsKey tells apart what the user's OpenCode in the project
// lists its models by: their keys for it, their environment, the image,
// and OpenCode's settings in their home and, with project, in that folder.
func (m *Manager) OpenCodeModelsKey(projectID, userID, image, project string) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s\n%s\n", image, m.OpenCodeAuthFingerprintFor(m.SignInsOf(projectID, userID)))
	for _, f := range m.envFiles(projectID, userID) {
		b, _ := os.ReadFile(f)
		fmt.Fprintf(h, "%x\n", sha256.Sum256(b))
	}
	if root, err := os.OpenRoot(m.HomeDir(projectID, userID)); err == nil {
		for _, f := range openCodeConfigs.home {
			if fi, err := root.Lstat(f); err == nil {
				fmt.Fprintf(h, "%s %d %d\n", f, fi.Size(), fi.ModTime().UnixNano())
			}
		}
		_ = root.Close()
	}
	openCodeProjectKey(h, project)
	return hex.EncodeToString(h.Sum(nil))[:16]
}

func openCodeProjectKey(w io.Writer, project string) {
	if project == "" {
		return
	}
	for _, f := range openCodeConfigs.project {
		if fi, err := os.Lstat(filepath.Join(project, f)); err == nil {
			fmt.Fprintf(w, "%s %s %d %d\n", project, f, fi.Size(), fi.ModTime().UnixNano())
		}
	}
}

// HostOpenCodeModelsKey is OpenCodeModelsKey for the OpenCode (bin) that
// runs on the server itself, with env.
func HostOpenCodeModelsKey(bin string, env []string, project string) string {
	h := sha256.New()
	fmt.Fprintf(h, "%q\n", env)
	var files []string
	if p, err := exec.LookPath(bin); err == nil {
		if p, err = filepath.EvalSymlinks(p); err == nil {
			files = append(files, p)
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		files = append(files, filepath.Join(home, openCodeAuthName))
		for _, f := range openCodeConfigs.home {
			files = append(files, filepath.Join(home, f))
		}
	}
	for _, f := range files {
		if fi, err := os.Lstat(f); err == nil {
			fmt.Fprintf(h, "%s %d %d\n", f, fi.Size(), fi.ModTime().UnixNano())
		}
	}
	openCodeProjectKey(h, project)
	return hex.EncodeToString(h.Sum(nil))[:16]
}
