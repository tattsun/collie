package server

import (
	"crypto/rand"
	"log"
	"net/http"
	"sync"
	"time"
)

// Homes Collie holds for the admins since their users left a group
// (session/paddock_leave.go). Settings → Users lists them; downloading one,
// giving it back and deleting it each take a passkey check within
// moveCheck, and are in the audit log.
func (s *Server) heldRoutes() {
	mx := s.mux
	mx.HandleFunc("GET /api/admin/held-homes", s.listHeldHomes)
	mx.HandleFunc("POST /api/admin/held-homes/{id}/export", s.exportHeldHome)
	mx.HandleFunc("GET /api/admin/held-homes/download/{token}", s.downloadHeldHome)
	mx.HandleFunc("POST /api/admin/held-homes/{id}/give-back", s.giveBackHome)
	mx.HandleFunc("DELETE /api/admin/held-homes/{id}", s.deleteHeldHome)
}

// heldDownloadFor is how long the link to a download works: the page asks
// for it, then opens it at once.
const heldDownloadFor = time.Minute

// heldDownloads are the links to downloads of held Homes: each for one
// admin and Home, once, for a minute. (The download is a plain GET the
// browser saves as it comes, so it can't carry the passkey check itself.)
type heldDownloads struct {
	mu    sync.Mutex
	links map[string]heldDownload
}

type heldDownload struct {
	admin, home string
	until       time.Time
}

func (d *heldDownloads) add(admin, home string) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	now := time.Now()
	for t, l := range d.links {
		if now.After(l.until) {
			delete(d.links, t)
		}
	}
	if d.links == nil {
		d.links = map[string]heldDownload{}
	}
	t := rand.Text()
	d.links[t] = heldDownload{admin: admin, home: home, until: now.Add(heldDownloadFor)}
	return t
}

// take uses up a link of the admin's, and says which Home it is for.
func (d *heldDownloads) take(admin, token string) (string, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	l, ok := d.links[token]
	if !ok || l.admin != admin || time.Now().After(l.until) {
		return "", false
	}
	delete(d.links, token)
	return l.home, true
}

// heldVerified checks that an admin's session made a passkey check within
// moveCheck, as for what widens a paddock.
func (s *Server) heldVerified(w http.ResponseWriter, r *http.Request) bool {
	if s.opt.NoAuth || verifiedWithin(r, moveCheck) {
		return true
	}
	s.reauthFor(w, "confirm it's you with your passkey: this is someone else's Home")
	return false
}

func (s *Server) listHeldHomes(w http.ResponseWriter, r *http.Request) {
	if !requireAdmin(w, r) {
		return
	}
	list, err := s.m.HeldHomes(actor(r))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]any{"homes": list})
}

// exportHeldHome checks the admin's passkey, and gives them the link to
// the download.
func (s *Server) exportHeldHome(w http.ResponseWriter, r *http.Request) {
	if !requireAdmin(w, r) || !s.heldVerified(w, r) {
		return
	}
	id := r.PathValue("id")
	if err := s.m.CheckHeldExport(r.Context(), actor(r), id); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]any{"url": "/api/admin/held-homes/download/" + s.held.add(current(r).ID, id)})
}

func (s *Server) downloadHeldHome(w http.ResponseWriter, r *http.Request) {
	if !requireAdmin(w, r) {
		return
	}
	id, ok := s.held.take(current(r).ID, r.PathValue("token"))
	if !ok {
		httpError(w, http.StatusGone, "this download link has expired: download it again from Settings → Users → Homes kept after leaving a group")
		return
	}
	x, err := s.m.ExportHeldHome(r.Context(), actor(r), id)
	if err != nil {
		fail(w, err)
		return
	}
	defer x.Close()
	h := w.Header()
	h.Set("Content-Type", "application/zip")
	h.Set("Content-Disposition", attachmentHeader("attachment", x.Name()))
	h.Set("Content-Security-Policy", "sandbox; default-src 'none'")
	h.Set("Cache-Control", "no-store")
	if err := x.Write(r.Context(), w); err != nil {
		// Cut the connection: the browser then reports a failed download
		// rather than keeping a broken archive.
		log.Printf("held Home %s: %v", id, err)
		panic(http.ErrAbortHandler)
	}
}

func (s *Server) giveBackHome(w http.ResponseWriter, r *http.Request) {
	if !requireAdmin(w, r) || !s.heldVerified(w, r) {
		return
	}
	p, err := s.m.GiveBackHome(actor(r), r.PathValue("id"))
	if err != nil {
		fail(w, err)
		return
	}
	// Its conversations show again for its user.
	s.m.Revalidate(s.stateForID)
	writeJSON(w, map[string]any{"id": p.ID})
}

func (s *Server) deleteHeldHome(w http.ResponseWriter, r *http.Request) {
	if !requireAdmin(w, r) || !s.heldVerified(w, r) {
		return
	}
	if err := s.m.DeleteHeldHome(actor(r), r.PathValue("id")); err != nil {
		fail(w, err)
		return
	}
	ok(w)
}
