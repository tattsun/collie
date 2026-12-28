package session

import (
	"errors"
	"io"
	"io/fs"
	"log"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
)

// What issues kept elsewhere hold (see issues_elsewhere.go and
// issue_attach.go). An agent here reads its issue from the server that
// keeps it, so the text refers to the images and files pasted in by that
// server's URLs, which the agent can't open. When that server hands them
// over (IssueAttachments), the agent gets copies here as it would there,
// and the text their paths. The keeping server hands over only what the
// issues the agent may read hold (its project's, its epic's), and tells
// when an issue is deleted, so that the copies go too (IssueCopies).

// IssueAttachments is an IssuesElsewhere that also hands over what issues
// hold, for agents here to read.
type IssueAttachments interface {
	// Attachment writes to w the image or file at ref, the URL path in the
	// text the agent of uid's session s read (/api/uploads/<name>,
	// /api/files/<id>), and says which issue holds it and what its copy is
	// called (<name>, or <id>/<file name>): see IssueAttachmentElsewhere.
	Attachment(uid string, s model.Session, ref string, w io.Writer) (issueID, name string, err error)
}

// IssueCopies is an IssueProjects whose servers may keep copies of what
// issues hold for their agents (IssueAttachments): it hears when an issue
// is deleted, for them to delete theirs (RemoveIssueCopies).
type IssueCopies interface {
	IssueDeleted(x model.Issue)
}

// maxAttachment is the most an image or file from elsewhere may be (as
// uploads and attached files here).
const maxAttachment = MaxFile + 1<<20

var (
	issueIDRe        = regexp.MustCompile(`^[0-9A-Za-z_-]{1,64}$`)
	errAttachTooBig  = errors.New("the image or file is too large")
	errAttachNotSafe = errors.New("the image or file has an odd name")
)

// ---- the keeping server ----

// IssueAttachmentElsewhere is, for the server running uid's session s, the
// image or file at ref that an issue its agent may read holds: one of its
// project's, or of its issue's epic (as for issue_get). It says which
// issue, what the agent's copy is called, and where it is here.
func (m *Manager) IssueAttachmentElsewhere(uid string, s model.Session, ref string) (issueID, name, path string, err error) {
	if _, err := m.elsewhereProject(uid, s.ProjectID); err != nil {
		return "", "", "", err
	}
	rs := attachRefs(ref)
	if len(rs) != 1 {
		return "", "", "", ErrNotFound
	}
	r := rs[0]
	c, _, ok := m.claimPath(r)
	id, isIssue := strings.CutPrefix(claimOf(c), issueClaim)
	if !ok || !isIssue {
		return "", "", "", ErrNotFound
	}
	x, err := m.visibleIssue(m.toolActor(uid, ""), id)
	if err != nil || x.ID != id {
		return "", "", "", ErrNotFound
	}
	if x.ProjectID != s.ProjectID {
		mine, ok := m.st.Issue(s.Issue)
		if !ok || mine.ProjectID != s.ProjectID || mine.Epic == "" || x.Epic != mine.Epic {
			return "", "", "", ErrNotFound
		}
	}
	if r.file {
		src, f, ok := m.AttachedFile(r.id)
		if !ok {
			return "", "", "", ErrNotFound
		}
		return x.ID, r.id + "/" + f.Name, src, nil
	}
	src, ok := m.UploadPath(r.id)
	if !ok {
		return "", "", "", ErrNotFound
	}
	if _, err := os.Stat(src); err != nil {
		return "", "", "", ErrNotFound
	}
	return x.ID, r.id, src, nil
}

// issueDeletedElsewhere tells the servers that may keep copies of what x
// held for their agents that it was deleted.
func (m *Manager) issueDeletedElsewhere(x model.Issue) {
	if c, ok := m.issueProjects.(IssueCopies); ok {
		c.IssueDeleted(x)
	}
}

// ---- the server running the project ----

// RemoveIssueCopies deletes the copies agents here got of what an issue
// kept elsewhere held: it was deleted there.
func (m *Manager) RemoveIssueCopies(issueID string) {
	if issueIDRe.MatchString(issueID) {
		m.removeStagedIssue(model.Issue{ID: issueID})
	}
}

// stageElsewhere gives the agent of uid's session s copies of what the
// issues in text (as the keeping server wrote it) hold, and returns text
// with their paths in place of the URLs, as stageIssueText does. Anything
// it can't get is left as it is.
func (m *Manager) stageElsewhere(uid string, s model.Session, xa IssueAttachments, text string) string {
	p, ok := m.st.Project(s.ProjectID)
	if !ok {
		return text
	}
	root, err := m.stageRoot(p, s)
	if err != nil {
		return text
	}
	home, dir := root, "."
	if p.Isolated() {
		home, dir = m.sb.HomeDir(p.ID, s.Owner), stageDir
	}
	agentPath := func(rel string) string {
		if p.Isolated() {
			return sandbox.Home + "/" + stageDir + "/" + rel
		}
		return filepath.Join(root, filepath.FromSlash(rel))
	}
	staged := 0
	out := attachRefRe.ReplaceAllStringFunc(text, func(ref string) string {
		rs := attachRefs(ref)
		if len(rs) != 1 {
			return ref
		}
		r := rs[0]
		// Attachments never change: a copy from an earlier read does.
		if rel, ok := stagedBefore(home, dir, r); ok {
			staged++
			return agentPath(rel)
		}
		at, err := m.fetchAttachment(uid, s, p, root, xa, ref, r)
		if err != nil {
			log.Printf("session %s: copy %s of its issue: %v", s.ID, ref, err)
			return ref
		}
		staged++
		return at
	})
	if staged > 0 {
		out += "\nThe images and files above are copies Collie saved for you: read them at those paths (images too) when they matter for the work.\n"
	}
	return out
}

// stagedBefore finds the copy of r in an agent's stage folder (dir, in
// home, which the agent can't swap), and returns its path there. Nothing
// outside home is looked at.
func stagedBefore(home, dir string, r attachRef) (string, bool) {
	root, err := os.OpenRoot(home)
	if err != nil {
		return "", false
	}
	defer root.Close()
	issues, _ := fs.ReadDir(root.FS(), path.Join(dir, stagedIssues))
	for _, x := range issues {
		rel := path.Join(stagedIssues, x.Name(), r.id)
		if !r.file {
			if isRegularIn(root, path.Join(dir, rel)) {
				return rel, true
			}
			continue
		}
		files, _ := fs.ReadDir(root.FS(), path.Join(dir, rel))
		for _, f := range files {
			if rel := path.Join(rel, f.Name()); isRegularIn(root, path.Join(dir, rel)) {
				return rel, true
			}
		}
	}
	return "", false
}

// isRegularIn reports whether name in root is a regular file, not a link.
func isRegularIn(root *os.Root, name string) bool {
	fi, err := root.Lstat(name)
	return err == nil && fi.Mode().IsRegular()
}

// fetchAttachment gets r from the keeping server and copies it for the
// agent of s.
func (m *Manager) fetchAttachment(uid string, s model.Session, p model.Project, root string, xa IssueAttachments, ref string, r attachRef) (string, error) {
	tmp, err := os.CreateTemp(m.st.Dir(), ".issue-attach-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	issueID, name, err := xa.Attachment(uid, s, ref, &cappedWriter{w: tmp, left: maxAttachment})
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", err
	}
	want := r.id
	if r.file {
		n, ok := strings.CutPrefix(name, r.id+"/")
		if !ok || n == "" || cleanFileName(n) != n {
			return "", errAttachNotSafe
		}
		want = r.id + "/" + n
	}
	if name != want || !issueIDRe.MatchString(issueID) {
		return "", errAttachNotSafe
	}
	return m.stageCopy(p, s, root, tmp.Name(), stagedIssues+"/"+issueID+"/"+name)
}

// cappedWriter fails once more than left bytes were written.
type cappedWriter struct {
	w    io.Writer
	left int64
}

func (c *cappedWriter) Write(b []byte) (int, error) {
	if int64(len(b)) > c.left {
		return 0, errAttachTooBig
	}
	c.left -= int64(len(b))
	return c.w.Write(b)
}
