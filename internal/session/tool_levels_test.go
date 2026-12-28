package session

import "testing"

// What isn't a name is only counted, whatever a file has in a name's place.
func TestTellable(t *testing.T) {
	for _, n := range []string{
		"playwright", "issue-tracker", "Figma", "my_db", "v1.2-notes", "aws-well-architected-2026-review", "sk-learn-notes",
		"lint@acme", "code-review@anthropic-plugin-directory", "internationalization-helpers",
	} {
		if !tellable(n) {
			t.Errorf("%q isn't told", n)
		}
	}
	for _, n := range []string{
		"", "https://mcp.example.com/sse", "https://alice:pass@example.com", "mcp.example.com", "mcp.example.com.", "100.101.102.103", "localhost:8080",
		"npx -y tracker --token abc", "tracker --token=abc", "/usr/local/bin/tracker", "TRACKER_KEY=abc", "tracker?key=abc", "tracker key", "tracker\nkey",
		"ghp_abcdefghij0123456789", "github_pat_11ABCDEFG0123456789", "sk-ant-api03-abcdefgh", "xoxb-123456789012-abc", "AKIAIOSFODNN7EXAMPLE", "eyJhbGciOiJIUzI1NiJ9",
		"tracker-0123456789abcdef0123456789abcdef", "123e4567-e89b-12d3-a456-426614174000",
		"lint@git.example.com", "lint@https://example.com/x.git", "--token", "追跡",
		"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
	} {
		if tellable(n) {
			t.Errorf("%q is told", n)
		}
	}
}
