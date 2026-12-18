package relnotes

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"

	"github.com/tattsun/collie/internal/auth"
)

// View is what the web app gets: the notes in the user's language, and
// which of them are new to them.
type View struct {
	// Read is the version read up to ("": none).
	Read string `json:"read"`
	// Unread are the versions after it, newest first.
	Unread []string `json:"unread"`
	// Notes are the notes, newest first (only the unread ones when asked).
	Notes []ViewNote `json:"notes"`
}

// ViewNote is one version's notes in a language.
type ViewNote struct {
	Version string `json:"version"`
	// Lang is the language they are in: the one asked for, or the other
	// when they aren't written in it.
	Lang string `json:"lang"`
	Text string `json:"text,omitempty"`
	// Admin is for admins only: not sent to anyone else.
	Admin string `json:"admin,omitempty"`
}

// View is u's view of the notes in lang, all of them or only the unread
// ones. Versions with nothing for u (only notes for admins, when u isn't
// one) are left out.
func (s *Store) View(u auth.User, lang string, unreadOnly bool) (View, error) {
	read, err := s.ReadUpTo(u)
	v := View{Read: read, Unread: []string{}, Notes: []ViewNote{}}
	if err != nil {
		return v, err
	}
	for _, n := range s.notes.List() {
		text, admin, shown := n.In(lang)
		if !u.Admin {
			admin = ""
		}
		if text == "" && admin == "" {
			continue
		}
		unread := s.notes.newer(n.Version, read)
		if unread {
			v.Unread = append(v.Unread, n.Version)
		}
		if unread || !unreadOnly {
			v.Notes = append(v.Notes, ViewNote{Version: n.Version, Lang: shown, Text: text, Admin: admin})
		}
	}
	return v, nil
}

// Handler serves the notes to signed-in users (current says who asks; a
// zero user is no one):
//
//	GET  /api/release-notes?lang=ja[&unread=1]  View
//	POST /api/release-notes/read?lang=ja        {"version": "v0.7.68"}: read up to it; the View after
func (s *Store) Handler(current func(*http.Request) auth.User) http.Handler {
	mux := http.NewServeMux()
	view := func(w http.ResponseWriter, r *http.Request, u auth.User) {
		v, err := s.View(u, r.URL.Query().Get("lang"), r.URL.Query().Get("unread") == "1")
		if err != nil {
			log.Printf("release notes of %s: %v", u.ID, err)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "private, no-cache")
		_ = json.NewEncoder(w).Encode(v)
	}
	mux.HandleFunc("GET /api/release-notes", func(w http.ResponseWriter, r *http.Request) {
		u := current(r)
		if u.ID == "" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		view(w, r, u)
	})
	mux.HandleFunc("POST /api/release-notes/read", func(w http.ResponseWriter, r *http.Request) {
		u := current(r)
		if u.ID == "" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var req struct {
			Version string `json:"version"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&req); err != nil {
			jsonError(w, http.StatusBadRequest, "bad request")
			return
		}
		if err := s.MarkRead(u, req.Version); err != nil {
			if errors.Is(err, ErrUnknownVersion) {
				jsonError(w, http.StatusBadRequest, err.Error())
				return
			}
			log.Printf("release notes read by %s: %v", u.ID, err)
			jsonError(w, http.StatusInternalServerError, "couldn't keep that you read them")
			return
		}
		view(w, r, u)
	})
	return mux
}

// jsonError answers as Collie's API does: {"error": msg}.
func jsonError(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}
