package agent

import (
	"cmp"
	"errors"
	"net/url"
	"slices"
	"strings"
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
//
// The connectors of the user's claude.ai account are signed in to on
// claude.ai instead: mcp_authenticate gives claude.ai's page for the
// connector, nothing comes back, and the account keeps the sign-in. Claude
// Code doesn't look by itself whether that was done: it takes the connector
// for signed out until it is told to reconnect (and new processes do, for
// some minutes: mcp-needs-auth-cache.json).

// claudeNeedsAuth lists the MCP servers of a status list (the init
// message's mcp_servers, mcp_status's mcpServers) that wait for a sign-in,
// and which of them are connectors of the user's claude.ai account.
func claudeNeedsAuth(servers []any) (names, connectors []string) {
	for _, x := range servers {
		m, ok := x.(map[string]any)
		if !ok || str(m, "status") != "needs-auth" || str(m, "name") == "" {
			continue
		}
		names = append(names, str(m, "name"))
		if claudeConnector(m) {
			connectors = append(connectors, str(m, "name"))
		}
	}
	return names, connectors
}

// claudeConnector tells a connector of the user's claude.ai account from
// the servers set up for Claude Code. It goes by where Claude Code says the
// server came from (in both lists; mcp_status also has it as its scope):
// connectors are named "claude.ai <name>", but so may be a server the user
// added. Only a Claude Code too old to say is taken by the name.
func claudeConnector(m map[string]any) bool {
	if from := cmp.Or(str(m, "source"), str(m, "scope")); from != "" {
		return from == "claudeai"
	}
	return strings.HasPrefix(str(m, "name"), "claude.ai ")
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

func (c *Claude) MCPReconnect(server string) error {
	_, err := c.control(map[string]any{"subtype": "mcp_reconnect", "serverName": server}, time.Minute)
	if slices.Contains(c.refreshMCP(), server) {
		return ErrMCPSignedOut
	}
	return err
}

// refreshMCP reports which servers still wait for a sign-in (replacing the
// lists as a whole, as the session's lists are), and returns them.
func (c *Claude) refreshMCP() []string {
	resp, err := c.control(map[string]any{"subtype": "mcp_status"}, 30*time.Second)
	if err != nil {
		return nil
	}
	names, connectors := claudeNeedsAuth(arr(resp, "mcpServers"))
	c.sink.Meta(func(s *model.Session) { s.MCPAuth, s.MCPConnectors = names, connectors })
	return names
}
