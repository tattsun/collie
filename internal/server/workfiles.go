package server

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"path"
	"strings"

	"github.com/tattsun/collie/internal/session"
	"github.com/tattsun/collie/internal/workfs"
)

// The Files tab of a session (the folder it works in) and of a project
// (its folder): list, download (a file, or a folder as a zip), add files,
// make folders, edit files, and rename and delete files and folders.
// Seeing the session or project is enough to read; changing anything
// needs what session.WorkDir says.
func (s *Server) workFilesRoutes() {
	for _, base := range []string{"/api/sessions/{id}/files", "/api/projects/{id}/files"} {
		s.mux.HandleFunc("GET "+base, s.listWorkFiles)
		s.mux.HandleFunc("PUT "+base, s.putWorkFile)
		s.mux.HandleFunc("DELETE "+base, s.deleteWorkFile)
		s.mux.HandleFunc("GET "+base+"/download", s.downloadWorkFile)
		s.mux.HandleFunc("GET "+base+"/zip", s.zipWorkFolder)
		s.mux.HandleFunc("POST "+base+"/folder", s.makeWorkFolder)
		s.mux.HandleFunc("POST "+base+"/rename", s.renameWorkFile)
	}
}

func (s *Server) workDir(w http.ResponseWriter, r *http.Request) (*session.WorkDir, bool) {
	var (
		d   *session.WorkDir
		err error
	)
	if strings.HasPrefix(r.URL.Path, "/api/projects/") {
		d, err = s.m.ProjectWorkDir(actor(r), r.PathValue("id"))
	} else {
		d, err = s.m.SessionWorkDir(actor(r), r.PathValue("id"))
	}
	if err != nil {
		fail(w, err)
		return nil, false
	}
	return d, true
}

// workFail answers with what went wrong in a work folder.
func workFail(w http.ResponseWriter, err error) {
	var tooBig *http.MaxBytesError
	switch {
	case errors.Is(err, fs.ErrNotExist):
		httpError(w, http.StatusNotFound, "not found")
	case errors.Is(err, workfs.ErrExists):
		// "exists": the UI offers to replace it.
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": err.Error(), "code": "exists"})
	case errors.Is(err, workfs.ErrChanged):
		// "changed": the UI asks whether to overwrite it all the same.
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusPreconditionFailed)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": err.Error(), "code": "changed"})
	case errors.Is(err, workfs.ErrIsDir):
		httpError(w, http.StatusConflict, err.Error())
	case errors.As(err, &tooBig), errors.Is(err, workfs.ErrTooBig):
		httpError(w, http.StatusRequestEntityTooLarge, workfs.ErrTooBig.Error())
	case errors.Is(err, workfs.ErrZipLarge), errors.Is(err, workfs.ErrZipDeep):
		httpError(w, http.StatusRequestEntityTooLarge, err.Error())
	case errors.Is(err, fs.ErrPermission):
		httpError(w, http.StatusForbidden, "Collie isn't allowed to open this on the server")
	case errors.Is(err, workfs.ErrBadPath), errors.Is(err, workfs.ErrBadName), errors.Is(err, workfs.ErrNotDir), errors.Is(err, workfs.ErrNotFile),
		errors.Is(err, workfs.ErrGit), errors.Is(err, workfs.ErrInto), errors.Is(err, workfs.ErrLink):
		httpError(w, http.StatusBadRequest, err.Error())
	default:
		fail(w, err)
	}
}

func workPath(w http.ResponseWriter, p string) (string, bool) {
	c, err := workfs.Clean(p)
	if err != nil {
		workFail(w, err)
		return "", false
	}
	return c, true
}

// fileLabel makes a name safe as a download's file name and a zip's top
// folder.
func fileLabel(name string) string {
	name = strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r < 0x20 || r == 0x7f {
			return '-'
		}
		return r
	}, name)
	if strings.Trim(name, ".- ") == "" {
		return "files"
	}
	return name
}

func attachmentHeader(disp, name string) string {
	if v := mime.FormatMediaType(disp, map[string]string{"filename": name}); v != "" {
		return v
	}
	return disp
}

func (s *Server) listWorkFiles(w http.ResponseWriter, r *http.Request) {
	d, ok := s.workDir(w, r)
	if !ok {
		return
	}
	defer d.Close()
	p, ok := workPath(w, r.URL.Query().Get("path"))
	if !ok {
		return
	}
	l, err := workfs.List(r.Context(), d.Root, p)
	if err != nil {
		workFail(w, err)
		return
	}
	res := map[string]any{"name": d.Name, "path": l.Path, "entries": l.Entries, "truncated": l.Truncated, "writable": d.Writable}
	if err := d.CheckWrite(); err != nil {
		res["readOnly"] = err.Error()
	}
	writeJSON(w, res)
}

// previewType is the type a file is shown inline with (?inline=1), judged
// by its content: images and videos, and SVG (which has no signature) by
// its name too. Anything else is only ever downloaded.
func previewType(name string, head []byte) string {
	switch ct := http.DetectContentType(head); {
	case strings.HasPrefix(ct, "image/"), ct == "video/mp4", ct == "video/webm":
		return ct
	}
	if strings.EqualFold(path.Ext(name), ".svg") && strings.Contains(string(head), "<svg") {
		return "image/svg+xml"
	}
	return ""
}

func (s *Server) downloadWorkFile(w http.ResponseWriter, r *http.Request) {
	d, ok := s.workDir(w, r)
	if !ok {
		return
	}
	defer d.Close()
	p, ok := workPath(w, r.URL.Query().Get("path"))
	if !ok {
		return
	}
	f, fi, err := workfs.Open(d.Root, p)
	if err != nil {
		workFail(w, err)
		return
	}
	defer f.Close()
	name := fileLabel(path.Base(p))
	h := w.Header()
	ctype, disp, csp := "application/octet-stream", "attachment", "sandbox; default-src 'none'"
	if r.URL.Query().Get("inline") == "1" {
		head := make([]byte, 4096)
		n, _ := f.ReadAt(head, 0)
		if t := previewType(name, head[:n]); t != "" {
			// What agents wrote is never a document of Collie's origin
			// (see sandboxCSP).
			ctype, disp, csp = t, "inline", sandboxCSP
			h.Set("Referrer-Policy", "no-referrer")
		}
	}
	h.Set("Content-Type", ctype)
	h.Set("Content-Disposition", attachmentHeader(disp, name))
	h.Set("Content-Security-Policy", csp)
	h.Set("Cache-Control", "private, no-cache")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	// What an edit sends back as If-Match (see putWorkFile).
	h.Set("ETag", workfs.Version(fi))
	http.ServeContent(w, r, "", fi.ModTime(), f)
}

func (s *Server) zipWorkFolder(w http.ResponseWriter, r *http.Request) {
	d, ok := s.workDir(w, r)
	if !ok {
		return
	}
	defer d.Close()
	p, ok := workPath(w, r.URL.Query().Get("path"))
	if !ok {
		return
	}
	z, err := workfs.NewZip(r.Context(), d.Root, p)
	if err != nil {
		workFail(w, err)
		return
	}
	if r.URL.Query().Get("check") == "1" {
		// Asked first by the UI, which can't show a failed download's
		// reason.
		writeJSON(w, map[string]any{"files": z.Files(), "size": z.Size()})
		return
	}
	name := d.Name
	if p != "." {
		name = path.Base(p)
	}
	name = fileLabel(name)
	h := w.Header()
	h.Set("Content-Type", "application/zip")
	h.Set("Content-Disposition", attachmentHeader("attachment", name+".zip"))
	h.Set("Content-Security-Policy", "sandbox; default-src 'none'")
	h.Set("Cache-Control", "no-store")
	if err := z.Write(r.Context(), w, name); err != nil {
		// Cut the connection: the browser then reports a failed download
		// rather than keeping a broken archive.
		log.Printf("zip %s: %v", p, err)
		panic(http.ErrAbortHandler)
	}
}

func (s *Server) putWorkFile(w http.ResponseWriter, r *http.Request) {
	d, ok := s.workDir(w, r)
	if !ok {
		return
	}
	defer d.Close()
	if err := d.CheckWrite(); err != nil {
		fail(w, err)
		return
	}
	p, ok := workPath(w, r.URL.Query().Get("path"))
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, workfs.MaxUpload+1)
	var (
		e   workfs.Entry
		err error
	)
	if r.URL.Query().Get("edit") == "1" {
		// A file edited in the UI: If-Match is the ETag it was read
		// with (which a proxy may have marked weak), left out to
		// overwrite whatever is there now.
		e, err = workfs.Edit(d.Root, p, r.Body, strings.TrimPrefix(r.Header.Get("If-Match"), "W/"))
	} else {
		e, err = workfs.Write(d.Root, p, r.Body, r.URL.Query().Get("replace") == "1")
	}
	if err != nil {
		workFail(w, err)
		return
	}
	writeJSON(w, e)
}

func (s *Server) makeWorkFolder(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path string `json:"path"`
	}
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	d, ok := s.workDir(w, r)
	if !ok {
		return
	}
	defer d.Close()
	if err := d.CheckWrite(); err != nil {
		fail(w, err)
		return
	}
	p, ok := workPath(w, req.Path)
	if !ok {
		return
	}
	if err := workfs.Mkdir(d.Root, p); err != nil {
		workFail(w, err)
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}

func (s *Server) deleteWorkFile(w http.ResponseWriter, r *http.Request) {
	d, ok := s.workDir(w, r)
	if !ok {
		return
	}
	defer d.Close()
	if err := d.CheckWrite(); err != nil {
		fail(w, err)
		return
	}
	p, ok := workPath(w, r.URL.Query().Get("path"))
	if !ok {
		return
	}
	if err := workfs.Remove(d.Root, p); err != nil {
		workFail(w, err)
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}

func (s *Server) renameWorkFile(w http.ResponseWriter, r *http.Request) {
	var req struct {
		From string `json:"from"`
		To   string `json:"to"`
	}
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	d, ok := s.workDir(w, r)
	if !ok {
		return
	}
	defer d.Close()
	if err := d.CheckWrite(); err != nil {
		fail(w, err)
		return
	}
	from, ok := workPath(w, req.From)
	if !ok {
		return
	}
	to, ok := workPath(w, req.To)
	if !ok {
		return
	}
	if err := workfs.Rename(d.Root, from, to); err != nil {
		workFail(w, err)
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}
