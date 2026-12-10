package server

import (
	"errors"
	"net/http"

	"github.com/tattsun/collie/internal/session"
)

// MCPReturnPath is Collie's page a browser comes back to from an MCP
// server's sign-in (see session/mcpauth.go). The page hands the server
// what the browser brought (POST /api/mcp/return), as GitHub's return
// pages do: a request from another site never acts by itself.
const MCPReturnPath = "/mcp/callback"

func (s *Server) mcpSignIn(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Server string `json:"server"`
	}
	if err := decode(r, &req); err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	auth, err := s.m.MCPSignIn(actor(r), r.PathValue("id"), req.Server, s.origin(r)+MCPReturnPath)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]any{"url": auth.URL, "local": auth.Local, "noCallback": auth.NoCallback})
}

func (s *Server) mcpPaste(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Server string `json:"server"`
		URL    string `json:"url"`
	}
	if err := decode(r, &req); err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.m.MCPPaste(actor(r), r.PathValue("id"), req.Server, req.URL); err != nil {
		fail(w, err)
		return
	}
	ok(w)
}

func (s *Server) mcpReturn(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Query string `json:"query"`
	}
	if err := decode(r, &req); err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	sid, server, err := s.m.MCPReturn(actor(r), req.Query)
	switch {
	case errors.Is(err, session.ErrMCPNotWaiting):
		httpError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, session.ErrMCPOtherUser):
		httpError(w, http.StatusForbidden, err.Error())
	case err != nil && sid == "":
		fail(w, err)
	case err != nil:
		// The agent failed to finish it: the page says why, and goes back
		// to the session.
		writeJSON(w, map[string]any{"sid": sid, "server": server, "error": err.Error()})
	default:
		writeJSON(w, map[string]any{"sid": sid, "server": server})
	}
}
