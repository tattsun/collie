package sandbox

import (
	"os"
	"path/filepath"
	"testing"
)

func TestClaudeReady(t *testing.T) {
	write := func(t *testing.T, path, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for name, setup := range map[string]func(t *testing.T, m *Manager){
		"an account": func(t *testing.T, m *Manager) {
			if _, err := m.SaveAccount("u1", AccountInput{Name: "Work", Kind: KindAPIKey, Values: map[string]string{"ANTHROPIC_API_KEY": "sk-ant-api03-x"}}); err != nil {
				t.Fatal(err)
			}
		},
		"a key in the global environment": func(t *testing.T, m *Manager) {
			write(t, m.SharedEnvPath(), "ANTHROPIC_API_KEY=sk-ant-api03-x\n")
		},
		"Bedrock in the user's environment": func(t *testing.T, m *Manager) {
			write(t, m.UserEnvPath("u1"), "CLAUDE_CODE_USE_BEDROCK=1\nAWS_REGION=us-east-1\n")
		},
		"a gateway in the user's environment": func(t *testing.T, m *Manager) {
			write(t, m.UserEnvPath("u1"), "ANTHROPIC_BASE_URL=https://llm.example.com\n")
		},
		"a login in the container": func(t *testing.T, m *Manager) {
			write(t, filepath.Join(m.HomeDir("p1", "u1"), ".claude", ".credentials.json"), `{"claudeAiOauth":{}}`)
		},
		"an apiKeyHelper in the global profile": func(t *testing.T, m *Manager) {
			write(t, filepath.Join(m.SharedPath(), "claude", "settings.json"), `{"apiKeyHelper":"/opt/key.sh"}`)
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := newTestManager(t)
			if m.ClaudeReady("p1", "u1") {
				t.Fatal("ready with nothing set up")
			}
			setup(t, m)
			if !m.ClaudeReady("p1", "u1") {
				t.Fatal("not ready")
			}
		})
	}

	// What doesn't count: other variables, empty values, another
	// project's secrets, another user's login, or Claude settings in project
	// secrets (which may not set them; see ReservedProjectKey).
	m := newTestManager(t)
	write(t, m.UserEnvPath("u1"), "GH_TOKEN=gh\nANTHROPIC_API_KEY=\nANTHROPIC_AUTH_TOKEN=\"\"\n")
	write(t, m.ProjectEnvPath("p2"), "ANTHROPIC_API_KEY=sk-ant-api03-x\n")
	write(t, m.ProjectEnvPath("p1"), "CLAUDE_CODE_USE_BEDROCK=1\nANTHROPIC_API_KEY=sk-ant-api03-x\n")
	write(t, filepath.Join(m.HomeDir("p1", "u2"), ".claude", ".credentials.json"), `{}`)
	write(t, filepath.Join(m.HomeDir("p1", "u1"), ".claude", ".credentials.json"), ``)
	if m.ClaudeReady("p1", "u1") {
		t.Fatal("ready from what doesn't count")
	}
}
