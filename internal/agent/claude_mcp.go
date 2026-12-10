package agent

import (
	"errors"
	"net/url"
	"time"

	"github.com/tattsun/collie/internal/model"
)

// Signing in to MCP servers. Run with -p, Claude Code doesn't sign in to
// an MCP server that asks for it (OAuth): it tells its model to send the
// user to an interactive session. Its control channel does it for a
// client, though, as for the Agent SDK's: mcp_authenticate starts the
// sign-in and gives the page to open, mcp_oauth_callback_url hands it the
// address the browser came back to, and mcp_reconnect connects with the
// new sign-in. Claude Code keeps the sign-in in its own credentials (in
// the user's home of the project's container), for its later sessions too.

// claudeNeedsAuth lists the MCP servers of a status list (the init
// message's mcp_servers, mcp_status's mcpServers) that wait for a sign-in.
func claudeNeedsAuth(servers []any) []string {
	var out []string
	for _, x := range servers {
		if m, ok := x.(map[string]any); ok && str(m, "status") == "needs-auth" && str(m, "name") != "" {
			out = append(out, str(m, "name"))
		}
	}
	return out
}

// setMCPAuth reports the servers that wait for a sign-in (replacing the
// list as a whole, as the session's lists are).
func (c *Claude) setMCPAuth(names []string) {
	c.sink.Meta(func(s *model.Session) { s.MCPAuth = names })
}

func (c *Claude) MCPSignIn(server, redirect string) (MCPAuth, error) {
	req := map[string]any{"subtype": "mcp_authenticate", "serverName": server}
	if redirect != "" {
		req["redirectUri"] = redirect
	}
	// Claude Code first finds the server's sign-in and registers with it.
	resp, err := c.control(req, 90*time.Second)
	if err != nil {
		return MCPAuth{}, err
	}
	a := MCPAuth{URL: str(resp, "authUrl"), State: str(resp, "state")}
	if need, _ := resp["requiresUserAction"].(bool); !need {
		// Signed in already (in a terminal, by another session): it is
		// connected again.
		c.refreshMCP()
		return MCPAuth{}, nil
	}
	if a.URL == "" {
		return MCPAuth{}, errors.New("claude gave no sign-in page")
	}
	expected, _ := resp["callbackExpected"].(bool)
	a.NoCallback = !expected
	a.Local = expected && str(resp, "redirectScheme") != "custom"
	return a, nil
}

func (c *Claude) MCPFinish(server, callback string) error {
	u, err := url.Parse(callback)
	if err != nil || !u.IsAbs() || (!u.Query().Has("code") && !u.Query().Has("error")) {
		return errors.New("that isn't the address the sign-in came back to: it has no code")
	}
	// Claude Code answers once it has the server's tokens.
	if _, err := c.control(map[string]any{"subtype": "mcp_oauth_callback_url", "serverName": server, "callbackUrl": callback}, 2*time.Minute); err != nil {
		return err
	}
	// The tokens alone don't connect it: ask.
	_, err = c.control(map[string]any{"subtype": "mcp_reconnect", "serverName": server}, time.Minute)
	c.refreshMCP()
	return err
}

// refreshMCP reports which servers still wait for a sign-in.
func (c *Claude) refreshMCP() {
	resp, err := c.control(map[string]any{"subtype": "mcp_status"}, 30*time.Second)
	if err != nil {
		return
	}
	c.setMCPAuth(claudeNeedsAuth(arr(resp, "mcpServers")))
}
