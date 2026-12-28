package session

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/tattsun/collie/internal/model"
)

func TestRisks(t *testing.T) {
	const net, push, del, out = model.RiskNetwork, model.RiskGitPush, model.RiskDeletes, model.RiskOutside
	for _, c := range []struct {
		tool  string
		input map[string]any
		want  []string
	}{
		{"Bash", map[string]any{"command": "npm test"}, nil},
		{"Bash", map[string]any{"command": "npm ci && npm install left-pad"}, []string{net}},
		{"Bash", map[string]any{"command": "go build ./...\ncurl -fsS https://example.com/x"}, []string{net}},
		{"Bash", map[string]any{"command": "git -C web push origin main"}, []string{net, push}},
		{"Bash", map[string]any{"command": "git push --force"}, []string{net, push, del}},
		{"Bash", map[string]any{"command": "git log --oneline"}, nil},
		{"Bash", map[string]any{"command": "cd web && rm -rf dist"}, []string{del}},
		{"Bash", map[string]any{"command": "psql -c 'DROP TABLE carts'"}, []string{del}},
		{"Bash", map[string]any{"command": "cat ../notes.txt"}, []string{out}},
		{"Bash", map[string]any{"command": "cat ~/.profile"}, []string{out}},
		{"Bash", map[string]any{"command": "cat /etc/hosts /work/shop/a"}, []string{out}},
		{"Bash", map[string]any{"command": "ls /work/shop/src /tmp/x 2>/dev/null"}, nil},
		{"Bash", map[string]any{"command": "sed -n '/home/,/etc/p' a.txt"}, nil},
		{"Write", map[string]any{"file_path": "/work/shop/a.ts", "content": "rm -rf /"}, nil},
		{"Write", map[string]any{"file_path": "/work/shopping/a.ts"}, []string{out}},
		{"Edit", map[string]any{"file_path": "/work/shop/../b.ts"}, []string{out}},
		{"NotebookEdit", map[string]any{"notebook_path": "/srv/a.ipynb"}, []string{out}},
		{"Read", map[string]any{"file_path": "/tmp/a.png"}, nil},
		{"Patch", map[string]any{"files": []string{"src/a.ts", "/work/shop/b.ts"}}, nil},
		{"Patch", map[string]any{"files": []string{"src/a.ts", "/etc/hosts"}}, []string{out}},
		{"WebFetch", map[string]any{"url": "https://example.com"}, []string{net}},
		{"mcp__playwright__browser_navigate", map[string]any{"url": "http://localhost:3000"}, []string{net}},
		{"mcp__db__query", map[string]any{"query": "select 1"}, nil},
		{"ExitPlanMode", map[string]any{"plan": "curl it", "file_path": "/etc"}, nil},
	} {
		b, _ := json.Marshal(c.input)
		got := risks(model.Ask{Tool: c.tool, Input: b}, "/work/shop")
		if !slices.Equal(got, c.want) || got == nil {
			t.Errorf("%s %s: %q, want %q", c.tool, b, got, c.want)
		}
	}
}
