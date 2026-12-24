package agent

import "testing"

func TestAnthropicModel(t *testing.T) {
	for in, want := range map[string]string{
		// What Claude Code 2.1.335 lists on Bedrock.
		"global.anthropic.claude-sonnet-5-5":               "claude-sonnet-5-5",
		"global.anthropic.claude-fable-5-2":                "claude-fable-5-2",
		"apac.anthropic.claude-fable-5-2":                  "claude-fable-5-2",
		"global.anthropic.claude-sonnet-4-6[1m]":           "claude-sonnet-4-6[1m]",
		"global.anthropic.claude-opus-4-1-20250805-v1:0":   "claude-opus-4-1-20250805",
		"global.anthropic.claude-opus-4-6-v1":              "claude-opus-4-6",
		"global.anthropic.claude-opus-4-6-v1[1m]":          "claude-opus-4-6[1m]",
		"apac.anthropic.claude-haiku-4-5-20251001-v1:0":    "claude-haiku-4-5-20251001",
		"us-gov.anthropic.claude-sonnet-4-5-20250929-v1:0": "claude-sonnet-4-5-20250929",
		"anthropic.claude-3-5-sonnet-20240620-v1:0":        "claude-3-5-sonnet-20240620",
		// Anything else stays as it is.
		"":                      "",
		"sonnet":                "sonnet",
		"opus[1m]":              "opus[1m]",
		"claude-sonnet-5-5":     "claude-sonnet-5-5",
		"anthropic.claude-v2:1": "anthropic.claude-v2:1",
		"arn:aws:bedrock:us-east-1:123456789012:application-inference-profile/abc": "arn:aws:bedrock:us-east-1:123456789012:application-inference-profile/abc",
		"gpt-5.5": "gpt-5.5",
	} {
		if got := AnthropicModel(in); got != want {
			t.Errorf("AnthropicModel(%q) = %q, want %q", in, got, want)
		}
	}
}
