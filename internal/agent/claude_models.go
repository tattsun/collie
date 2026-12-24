package agent

import "regexp"

// bedrockModelRe is a Claude model ID on Amazon Bedrock, as Claude Code
// lists them there: an optional inference profile prefix (global., us.,
// jp., us-gov., ...), anthropic., the model, an optional version suffix
// (-v1:0, -v1) and Claude Code's 1M context mark.
var bedrockModelRe = regexp.MustCompile(`^(?:[a-z]+(?:-[a-z]+)?\.)?anthropic\.(claude-[a-z0-9-]+?)(?:-v[0-9]+(?::[0-9]+)?)?(\[1m\])?$`)

// AnthropicModel is the name Anthropic's own API knows a Bedrock model ID
// by (global.anthropic.claude-sonnet-5-5 → claude-sonnet-5-5), or id as
// it is when it isn't one. Claude Code on Bedrock takes these names too:
// it calls them through the account's inference profile.
func AnthropicModel(id string) string {
	if m := bedrockModelRe.FindStringSubmatch(id); m != nil {
		return m[1] + m[2]
	}
	return id
}
