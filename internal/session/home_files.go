package session

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/tattsun/collie/internal/model"
)

// Files between Home and sessions, as attached files (files.go) with the
// rules those have: kept by the session they are in, seen by whoever sees
// it, and deleted with it.
//
// Home attaches files from its container to start_session and
// send_message ("files"): Collie reads them as Home's agent sees them, and
// sends them as the user's attached files. The session's agent gets copies
// outside its worktree, with their paths after the message.
//
// A session's agent attaches files to its conversation (attach_files), for
// the user and their Home: results, reports, logs, anything that isn't
// committed. What it attaches is masked as its messages are (redact.go):
// text files whole, other files not at all.
//
// Home lists a session's attachments (read_session with attachments), and
// copies one into its workspace (get_attachment) or shows it (show_media
// with session and attachment). Its copies are deleted with the session
// they came from; those of sessions on other servers stay until Home or
// the user deletes them, as this server isn't told when those go.
//
// Home gives the user files by attaching them to its own conversation
// (attach_files too), from its container, read as the files it passes to
// sessions are. They are that conversation's, as a session's are its own,
// so they stay behind its paddock's wall: the user downloads them, the
// Home conversations of that Home reach them (viewSession: no Home of
// another paddock, nor the default one's), and no session nor another
// server's Home does (SessionAttachmentHere).

// fromSessions is where get_attachment puts its copies in Home's
// workspace: fromSessions/<session>/<attachment>/<name>.
const fromSessions = "from-sessions"

// attachedFilesArg names, in start_session's and send_message's arguments,
// the files they send: ids of the user's attached files on the server
// that runs the tool. Only Collie sets it (homeFilesArg, or the server
// Home runs on for CallToolHere): Home names paths, in "files".
const attachedFilesArg = "attached_files"

// maxListedAttachments is the most read_session lists with attachments.
const maxListedAttachments = 100

// sessionRefRe is what a session id from elsewhere must look like to name
// a folder of Home's copies.
var sessionRefRe = regexp.MustCompile(`^[0-9A-Za-z_-]{1,64}$`)

var (
	errNoAttachment   = errors.New("no such attachment in that session (read_session with attachments: true lists them)")
	errFilesElsewhere = errors.New("files can't be attached to sessions on another server yet: put what they hold in the message, or have the session get them")
	errFetchElsewhere = errors.New("that session runs on another server, and Home can't fetch its attachments yet")
)

// ---- hooks for builds with other servers ----

// RemoteToolFiles is a RemoteTools that carries the files Home attaches to
// start_session and send_message to where the session runs. Their
// arguments name them in attached_files, as ids of the user's attached
// files here (AttachedFile, FileVisible). CallToolWithFiles uploads each
// there as the user, as for a page's message, names that server's ids in
// their place, and runs the tool there (CallToolHere). Without it, Home
// can't attach files to sessions elsewhere.
type RemoteToolFiles interface {
	CallToolWithFiles(a Actor, tool string, args json.RawMessage) (text string, found bool, err error)
}

// RemoteAttachments is a Remote whose sessions' attachments Home may copy
// and show. SessionAttachment writes to w attachment id of session sid
// elsewhere, as a sees it there (SessionAttachmentHere), and says what it
// is called; found is false when sid isn't a session there.
type RemoteAttachments interface {
	SessionAttachment(a Actor, sid, id string, w io.Writer) (name string, found bool, err error)
}

// SessionAttachmentHere is, for another server's Home (RemoteAttachments),
// where attachment id of session sid is here, and what it is called: one
// that uid may see, held by that session.
func (m *Manager) SessionAttachmentHere(uid, sid, id string) (path, name string, err error) {
	if m.UserActive != nil && !m.UserActive(uid) {
		return "", "", ErrNotFound
	}
	// Another server's Home is a default paddock's (one in any other
	// paddock reaches no other server), and the user's Home conversations
	// here are left out for it, as from all it does here (CallToolHere).
	a := m.toolActor(uid, "")
	s, p, err := m.viewSession(a, sid)
	if err != nil || p.Home {
		return "", "", ErrNotFound
	}
	at, err := m.findAttachment(Actor{ID: uid}, s, id)
	if err != nil {
		return "", "", ErrNotFound
	}
	return at.path, at.Name, nil
}

// ---- tool definitions ----

var attachFilesDef = map[string]any{
	"name": "attach_files",
	"description": "Attach files to this conversation in Collie, for the user and their Home agent: results, reports, logs, data, archives. Any kind of file; show_media is for looking at images, videos and pages. " +
		"The user downloads them from the chat. The Home agent, which coordinates the user's sessions and can't see this session's folder, reads them from here. " +
		"Up to 25 MB each and 20 at once; to attach a folder, zip it first. " +
		"Text files are masked as your messages are (secret values and tokens become [redacted]); other files go as they are. Never attach keys or tokens: those go in the project's secrets. " +
		"Files are copied when attached: after changing one, attach it again.",
	"inputSchema": obj(map[string]any{
		"files": map[string]any{
			"type": "array", "minItems": 1, "maxItems": maxMsgFiles,
			"description": "The files' paths: absolute, or relative to the session's working directory",
			"items":       map[string]any{"type": "string"},
		},
		"title": prop("string", "One line saying what these are (shown above them)"),
	}, "files"),
	"annotations": map[string]any{"readOnlyHint": true, "destructiveHint": false, "openWorldHint": false},
}

// homeAttachFilesDef is attach_files for Home: the user gets the files in
// the Home conversation.
var homeAttachFilesDef = func() map[string]any {
	def := cloneDef(attachFilesDef)
	def["description"] = "Give the user files: attach them to this conversation in Collie, for them to download right from this chat. " +
		"Documents, slides, PDFs, spreadsheets, archives, data: any kind of file; show_media is for looking at images, videos and pages. " +
		"Up to 25 MB each and 20 at once; to attach a folder, zip it first. " +
		"Text files are masked as your messages are (secret values and tokens become [redacted]); other files go as they are. Never attach keys or tokens. " +
		"Files are copied when attached: after changing one, attach it again. To give a session files, use `files` on start_session or send_message instead."
	files := def["inputSchema"].(map[string]any)["properties"].(map[string]any)["files"].(map[string]any)
	files["description"] = "The files' paths in your container: absolute, or relative to your workspace"
	return def
}()

// homeFileProp is start_session's and send_message's "files".
var homeFileProp = map[string]any{
	"type": "array", "maxItems": maxMsgFiles, "items": map[string]any{"type": "string"},
	"description": "Files to attach: paths in your container, absolute or relative to your workspace (up to 20, 25 MB each; zip a folder first). " +
		"The agent gets copies outside its worktree, their paths listed after the message, and the session shows them as attachments. " +
		"Put long scripts, data and documents here rather than in the text. Never keys or tokens: those go in the project's secrets",
}

var homeFileToolDefs = []map[string]any{
	{
		"name": "get_attachment",
		"description": "Copy a file attached in a session (or one of the user's Home conversations) into your workspace, to read it: one the user, you or its agent attached (attach_files), an image or page its agent showed, an image from a tool's result. " +
			"read_session shows each with its id; `attachments: true` lists them all. " +
			"The copy goes to " + fromSessions + "/<session>/<attachment>/ here. Collie deletes it with the session it came from (except for sessions on another server); delete it yourself once you're done with it. " +
			"To show an image, video or page to the user, pass the session and attachment to show_media instead.",
		"inputSchema": obj(map[string]any{
			"session":    prop("string", "Session id"),
			"attachment": prop("string", "The attachment's id, from read_session"),
		}, "session", "attachment"),
	},
}

// homeShowMediaDef is show_media for Home: a file may also be an
// attachment of a session.
var homeShowMediaDef = func() map[string]any {
	def := cloneDef(showMediaDef)
	def["description"] = def["description"].(string) +
		" A session's attachment (an image, video or page, from read_session) is shown by its `session` and `attachment` in place of `path`." +
		" To give the user any other kind of file (a PDF, slides, an archive), use attach_files."
	files := def["inputSchema"].(map[string]any)["properties"].(map[string]any)["files"].(map[string]any)
	item := files["items"].(map[string]any)
	props := item["properties"].(map[string]any)
	props["path"] = prop("string", "File path: absolute, or relative to your workspace (or give session and attachment)")
	props["session"] = prop("string", "With attachment: the session the attachment is in")
	props["attachment"] = prop("string", "An attachment's id, from read_session")
	delete(item, "required")
	return def
}()

// cloneDef copies a tool definition deeply.
func cloneDef(def map[string]any) map[string]any {
	var out map[string]any
	_ = json.Unmarshal(mustJSON(def), &out)
	return out
}

// homeFileTool: name is one of the tools here that Home runs here only.
func homeFileTool(name string) bool {
	return slices.ContainsFunc(homeFileToolDefs, func(d map[string]any) bool { return d["name"] == name })
}

func (m *Manager) callHomeFileTool(tc *toolConn, name string, raw json.RawMessage) (string, error) {
	switch name {
	case "get_attachment":
		var p struct {
			Session    string `json:"session"`
			Attachment string `json:"attachment"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return "", err
		}
		return m.toolGetAttachment(m.scopeActor(tc.scope), p.Session, p.Attachment)
	}
	return "", fmt.Errorf("unknown tool %q", name)
}

// ---- Home → session ----

// homeFilesArg reads the files Home attaches to start_session or
// send_message and names them in its arguments as attached files (see
// attachedFilesArg); it returns their ids, for dropUnsent.
func (m *Manager) homeFilesArg(tc *toolConn, name string, raw json.RawMessage) (json.RawMessage, []string, error) {
	if name != "start_session" && name != "send_message" {
		return raw, nil, nil
	}
	var o map[string]json.RawMessage
	if json.Unmarshal(raw, &o) != nil || o == nil {
		return raw, nil, nil // (its own error says so)
	}
	_, named := o[attachedFilesArg]
	files, given := o["files"]
	if !named && !given {
		return raw, nil, nil
	}
	delete(o, attachedFilesArg)
	delete(o, "files")
	var paths stringList
	if given && string(files) != "null" {
		if err := json.Unmarshal(files, &paths); err != nil {
			return nil, nil, errors.New("files must be a list of paths")
		}
	}
	if len(paths) == 0 {
		return mustJSON(o), nil, nil
	}
	ids, err := m.homeFiles(tc, paths)
	if err != nil {
		return nil, nil, err
	}
	o[attachedFilesArg] = mustJSON(ids)
	return mustJSON(o), ids, nil
}

// homeFiles reads files in the user's Home container, as its agent sees
// them, and keeps them as the user's attached files, not sent yet.
func (m *Manager) homeFiles(tc *toolConn, paths []string) ([]string, error) {
	if len(paths) > maxMsgFiles {
		return nil, errManyFiles
	}
	if err := m.diskFull(); err != nil {
		return nil, err
	}
	h, s, err := m.homeReader(tc)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, given := range paths {
		f, err := m.homeFile(h, s, given)
		if err != nil {
			m.dropUnsent(ids)
			return nil, fmt.Errorf("%s: %w", given, err)
		}
		ids = append(ids, f.ID)
	}
	return ids, nil
}

func (m *Manager) homeFile(h model.Project, s model.Session, given string) (model.File, error) {
	if strings.TrimSpace(given) == "" {
		return model.File{}, errors.New("a file has no path")
	}
	p := agentPath(s, given)
	data, err := m.readGated(h, s, p, MaxFile)
	if err != nil {
		return model.File{}, err
	}
	return m.SaveFileBy(s.Owner, filepath.Base(p), bytes.NewReader(data))
}

// homeReader is the user's Home and the conversation of tc, to read files
// as its agent sees them (one of its own if Collie doesn't know which).
func (m *Manager) homeReader(tc *toolConn) (model.Project, model.Session, error) {
	uid := tc.scope.uid
	h, ok := m.homeOf(uid, tc.scope.paddock)
	if !ok {
		return model.Project{}, model.Session{}, errors.New("the user has no Home")
	}
	if s, ok := m.st.Session(tc.session); ok && s.ProjectID == h.ID && s.Owner == uid {
		return h, s, nil
	}
	return h, model.Session{ProjectID: h.ID, Owner: uid, Cwd: h.Path}, nil
}

// readGated reads a file as the session's agent sees it, holding one of
// the user's slots for that (see mediaGate).
func (m *Manager) readGated(p model.Project, s model.Session, path string, limit int64) ([]byte, error) {
	release, err := m.media.acquire(s.Owner)
	if err != nil {
		return nil, err
	}
	defer release()
	return m.readAgentFile(p, s, path, limit)
}

// dropUnsent deletes those of the attached files no session holds: what
// Home read for a message that didn't go out, or went to another server.
func (m *Manager) dropUnsent(ids []string) {
	for _, id := range ids {
		if c, ok := m.fileClaim(id); ok && claimOf(c) == "" {
			_ = os.RemoveAll(filepath.Join(m.st.FilesDir(), id))
		}
	}
}

// ---- session → Home ----

// attachFilesFor is the session or Home conversation tc serves, if its
// agent gets attach_files: any but a sealed one (kept apart, see
// sealed.go), while its socket still serves it (a Home's: a conversation
// of that Home, in its paddock).
func (m *Manager) attachFilesFor(tc *toolConn) (model.Session, bool) {
	s, ok := m.st.Session(tc.session)
	return s, tc.session != "" && ok && !s.Sealed && !tc.sealed && m.toolSessionOK(tc.scope, s.ID)
}

// toolAttachFiles is attach_files for the session or Home conversation tc
// serves: the files are kept as its own.
func (m *Manager) toolAttachFiles(tc *toolConn, raw json.RawMessage) (string, error) {
	if tc.session == "" {
		return "", errors.New("Collie does not know which session this is; it needs a restart of the session (stop it, then send a message)")
	}
	s, ok := m.attachFilesFor(tc)
	if !ok {
		return "", errors.New("attach_files isn't offered to this conversation")
	}
	p, ok := m.st.Project(s.ProjectID)
	if !ok {
		return "", errSessionGone
	}
	title, files, err := parseShowMedia(raw)
	if err != nil {
		return "", errors.New(strings.ReplaceAll(err.Error(), "{path, caption}", "paths"))
	}
	if err := m.diskFull(); err != nil {
		return "", err
	}
	red := m.redactorFor(s)
	var kept []model.File
	var names, masked []string
	drop := func() {
		for _, f := range kept {
			_ = os.RemoveAll(filepath.Join(m.st.FilesDir(), f.ID))
		}
	}
	for _, f := range files {
		if f.Path == "" {
			drop()
			return "", errors.New("a file has no path")
		}
		path := agentPath(s, f.Path)
		data, err := m.readGated(p, s, path, MaxFile)
		if err != nil {
			drop()
			return "", fmt.Errorf("%s: %w", f.Path, err)
		}
		name := filepath.Base(path)
		if isText(data) {
			if out := red.text(string(data)); out != string(data) {
				data = []byte(out)
				masked = append(masked, name)
			}
		}
		file, err := m.saveSessionFile(s.ID, name, data)
		if err != nil {
			drop()
			return "", fmt.Errorf("%s: %w", f.Path, err)
		}
		kept = append(kept, file)
		names = append(names, fmt.Sprintf("%s (%s)", file.Name, sizeLabel(file.Size)))
	}
	r, err := m.runtime(s.ID)
	if err != nil {
		drop()
		return "", err
	}
	r.sinkPut(&model.Item{ID: "m-" + model.NewID(), Kind: model.KindMedia, Text: red.text(title), Files: kept, Done: true})
	out := fmt.Sprintf("Attached to this conversation in Collie: %s. The user can download them there, and their Home agent can read them.", strings.Join(names, ", "))
	if p.Home {
		out = fmt.Sprintf("Attached to this conversation in Collie: %s. The user can download them from this chat.", strings.Join(names, ", "))
	}
	if len(masked) > 0 {
		out += fmt.Sprintf(" Collie masked secrets in %s ([redacted]).", strings.Join(masked, ", "))
	}
	return out, nil
}

// isText says whether a file is text that masking can't break: UTF-8,
// without NULs.
func isText(data []byte) bool {
	return utf8.Valid(data) && !bytes.ContainsRune(data, 0)
}

// saveSessionFile keeps a file a session's agent attached, as the
// session's.
func (m *Manager) saveSessionFile(sid, name string, data []byte) (model.File, error) {
	f, err := m.SaveFileBy("", name, bytes.NewReader(data))
	if err != nil {
		return f, err
	}
	c, _ := m.fileClaim(f.ID)
	if err := claim(c, sid); err != nil {
		_ = os.RemoveAll(filepath.Join(m.st.FilesDir(), f.ID))
		return model.File{}, err
	}
	return f, nil
}

// attachment is one of the images and files a session's timeline shows.
type attachment struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Kind    string `json:"kind"` // file, image, video or page
	Size    string `json:"size,omitempty"`
	Caption string `json:"caption,omitempty"`
	Entry   int    `json:"entry"` // its entry's number in read_session
	By      string `json:"by"`
	path    string // where it is on the server
}

// sessionAttachments lists what the session's timeline shows that the
// session holds, in timeline order.
func (m *Manager) sessionAttachments(a Actor, s model.Session) ([]attachment, error) {
	items, _, err := m.Items(a, s.ID, 0, math.MaxInt32)
	if err != nil {
		return nil, err
	}
	return m.attachmentsIn(s, items, func(it *model.Item) string { return m.senderFor(a, it) }), nil
}

// attachmentsIn are the attachments of the session's items, with who
// attached each (sender, for a user message).
func (m *Manager) attachmentsIn(s model.Session, items []*model.Item, sender func(*model.Item) string) []attachment {
	var out []attachment
	upload := func(id string, n int, by, name, caption string) {
		c, ok := m.uploadClaim(id)
		if !ok || claimOf(c) != s.ID {
			return
		}
		p, _ := m.UploadPath(id)
		fi, err := os.Stat(p)
		if err != nil {
			return
		}
		kind := "image"
		switch filepath.Ext(id) {
		case ".mp4", ".webm":
			kind = "video"
		case ".html":
			kind = "page"
		}
		out = append(out, attachment{ID: id, Name: cmp.Or(name, id), Kind: kind, Size: sizeLabel(fi.Size()), Caption: caption, Entry: n, By: by, path: p})
	}
	for i, it := range items {
		n := i + 1
		by := "agent"
		if it.Kind == model.KindUser {
			by = sender(it)
		}
		for _, id := range it.Images {
			caption := ""
			if it.Kind == model.KindTool && it.Tool != nil {
				caption = "from " + it.Tool.Name + "'s result"
			}
			upload(id, n, by, "", caption)
		}
		for _, md := range it.Media {
			upload(md.ID, n, by, md.Name, md.Caption)
		}
		for _, f := range it.Files {
			c, ok := m.fileClaim(f.ID)
			if !ok || claimOf(c) != s.ID {
				continue
			}
			p, got, ok := m.AttachedFile(f.ID)
			if !ok {
				continue
			}
			out = append(out, attachment{ID: f.ID, Name: got.Name, Kind: "file", Size: sizeLabel(got.Size), Entry: n, By: by, path: p})
		}
	}
	return out
}

// senderFor says who sent a user message, for Home.
func (m *Manager) senderFor(a Actor, it *model.Item) string {
	name := "the user"
	if it.By != "" && it.By != a.ID {
		name = it.By
		if m.acc != nil {
			name = cmp.Or(m.acc.UserName(it.By), it.By)
		}
	}
	switch it.Via {
	case "home":
		if name == "the user" {
			return "you (the Home agent)"
		}
		return name + "'s Home agent"
	case "schedule":
		return name + "'s schedule"
	case "collie":
		return "Collie"
	}
	return name
}

// readAttachments is read_session with attachments: the newest first.
func (m *Manager) readAttachments(a Actor, s model.Session, b *strings.Builder) (string, error) {
	list, err := m.sessionAttachments(a, s)
	if err != nil {
		return "", err
	}
	if len(list) == 0 {
		b.WriteString("No attachments.")
		return b.String(), nil
	}
	// The latest entries first, each one's in its order.
	slices.SortStableFunc(list, func(x, y attachment) int { return cmp.Compare(y.Entry, x.Entry) })
	more := len(list) - maxListedAttachments
	list = list[:min(len(list), maxListedAttachments)]
	fmt.Fprintf(b, "Attachments, newest first (get_attachment copies one into your workspace; show_media shows images, videos and pages):\n%s\n", pretty(list))
	if more > 0 {
		fmt.Fprintf(b, "%d older attachments are not listed: page back through the entries with before to find them.\n", more)
	}
	return b.String(), nil
}

// findAttachment is the session's attachment id.
func (m *Manager) findAttachment(a Actor, s model.Session, id string) (attachment, error) {
	id = strings.TrimSpace(id)
	if !fileIDRe.MatchString(id) && !uploadRe.MatchString(id) {
		return attachment{}, errNoAttachment
	}
	list, err := m.sessionAttachments(a, s)
	if err != nil {
		return attachment{}, err
	}
	for _, at := range list {
		if at.ID == id {
			return at, nil
		}
	}
	return attachment{}, errNoAttachment
}

// toolGetAttachment copies a session's attachment into the user's Home
// workspace.
func (m *Manager) toolGetAttachment(a Actor, sid, id string) (string, error) {
	sid, id = strings.TrimSpace(sid), strings.TrimSpace(id)
	h, ok := m.homeOf(a.ID, a.Paddock)
	if !ok {
		return "", errors.New("the user has no Home")
	}
	if err := m.diskFull(); err != nil {
		return "", err
	}
	if m.remoteID(sid) && m.reachesFar(a) {
		return m.getAttachmentElsewhere(a, h, sid, id)
	}
	s, _, err := m.viewSession(a, sid)
	if err != nil {
		return "", err
	}
	at, err := m.findAttachment(a, s, id)
	if err != nil {
		return "", err
	}
	src, err := os.Open(at.path)
	if err != nil {
		return "", errNoAttachment
	}
	defer src.Close()
	dst, n, err := m.copyToHome(h, s.ID, at.ID, at.Name, func(w io.Writer) (string, error) {
		_, err := io.Copy(w, src)
		return at.Name, err
	})
	if err != nil {
		return "", err
	}
	return gotAttachment(dst, n, false), nil
}

// getAttachmentElsewhere is get_attachment for a session on another server.
func (m *Manager) getAttachmentElsewhere(a Actor, h model.Project, sid, id string) (string, error) {
	ra, ok := m.remote.(RemoteAttachments)
	if !ok {
		return "", errFetchElsewhere
	}
	if !sessionRefRe.MatchString(sid) || (!fileIDRe.MatchString(id) && !uploadRe.MatchString(id)) {
		return "", errNoAttachment
	}
	found := true
	dst, n, err := m.copyToHome(h, sid, id, "", func(w io.Writer) (string, error) {
		name, ok, err := ra.SessionAttachment(a, sid, id, &cappedWriter{w: w, left: maxVideo})
		found = ok
		return name, err
	})
	switch {
	case !found:
		return "", fmt.Errorf("no session %q (see list_sessions)", sid)
	case err != nil:
		return "", err
	}
	return gotAttachment(dst, n, true), nil
}

func gotAttachment(path string, n int64, far bool) string {
	out := fmt.Sprintf("Copied to %s (%s).", path, sizeLabel(n))
	if far {
		return out + " The session runs on another server, so Collie keeps the copy until you or the user delete it: delete it once you're done with it."
	}
	return out + " Collie deletes the copy with the session it came from; delete it sooner once you're done with it."
}

// copyToHome writes an attachment into the Home's workspace, at
// fromSessions/<sid>/<id>/<name>, and returns its path and size. fill
// writes it and says what it is called (name, if not known before).
// The workspace is the Home agent's to change: Collie writes only inside
// it, never following a link out of it, and replaces what has the name.
func (m *Manager) copyToHome(h model.Project, sid, id, name string, fill func(io.Writer) (string, error)) (string, int64, error) {
	root, err := os.OpenRoot(h.Path)
	if err != nil {
		return "", 0, err
	}
	defer root.Close()
	dir := path.Join(fromSessions, sid, id)
	if err := root.MkdirAll(dir, 0o700); err != nil {
		return "", 0, fmt.Errorf("make %s in your workspace: %w", dir, err)
	}
	tmp := path.Join(dir, ".collie-tmp-"+model.NewID())
	f, err := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", 0, err
	}
	cw := &counter{w: f}
	got, err := fill(cw)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = root.Remove(tmp)
		return "", 0, err
	}
	rel := path.Join(dir, cleanFileName(cmp.Or(got, name, id)))
	if err := root.Rename(tmp, rel); err != nil {
		_ = root.Remove(tmp)
		return "", 0, err
	}
	return filepath.Join(h.Path, filepath.FromSlash(rel)), cw.n, nil
}

type counter struct {
	w io.Writer
	n int64
}

func (c *counter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}

// attachmentBytes reads a session's attachment for show_media in Home, up
// to limit bytes, and says what it is called.
func (m *Manager) attachmentBytes(a Actor, sid, id string, limit int64) ([]byte, string, error) {
	sid, id = strings.TrimSpace(sid), strings.TrimSpace(id)
	if sid == "" {
		return nil, "", errors.New("an attachment needs its session")
	}
	var buf bytes.Buffer
	if m.remoteID(sid) && m.reachesFar(a) {
		ra, ok := m.remote.(RemoteAttachments)
		if !ok {
			return nil, "", errFetchElsewhere
		}
		name, found, err := ra.SessionAttachment(a, sid, id, &cappedWriter{w: &buf, left: limit})
		switch {
		case !found:
			return nil, "", fmt.Errorf("no session %q (see list_sessions)", sid)
		case err != nil:
			return nil, "", err
		}
		return buf.Bytes(), cmp.Or(name, id), nil
	}
	s, _, err := m.viewSession(a, sid)
	if err != nil {
		return nil, "", err
	}
	at, err := m.findAttachment(a, s, id)
	if err != nil {
		return nil, "", err
	}
	f, err := os.Open(at.path)
	if err != nil {
		return nil, "", errNoAttachment
	}
	defer f.Close()
	if _, err := io.Copy(&cappedWriter{w: &buf, left: limit}, f); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), at.Name, nil
}

// dropHomeCopies deletes the copies Home agents made of a deleted
// session's attachments.
func (m *Manager) dropHomeCopies(sid string) {
	if !sessionRefRe.MatchString(sid) {
		return
	}
	for _, p := range m.st.Projects() {
		if !p.Home {
			continue
		}
		root, err := os.OpenRoot(p.Path)
		if err != nil {
			continue
		}
		if err := root.RemoveAll(path.Join(fromSessions, sid)); err != nil {
			log.Printf("session %s: delete Home's copies in %s: %v", sid, p.Path, err)
		}
		root.Close()
	}
}
