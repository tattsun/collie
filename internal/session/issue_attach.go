package session

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
)

// Attachments in issues: images and files pasted into an issue's
// description or comments. The text refers to them by Collie's URLs
// (/api/uploads/<name>, /api/files/<id>/<name>); when it is saved, those
// its writer uploaded and hadn't used yet become the issue's: their claim
// (see retention.go) names "issue:<id>". Whoever sees the issue fetches
// them, and they are deleted with it. An agent reading the issue gets
// copies where it can read them, and the text with their paths in place of
// the URLs, so it sees the screenshots people pasted.

const (
	issueClaim = "issue:"
	// maxIssueAttach is how many new attachments one save may hold.
	maxIssueAttach = 20
	// stagedIssues holds the agents' copies, by issue, in stageDir.
	stagedIssues = "issues"
)

var (
	attachRefRe    = regexp.MustCompile(`/api/(uploads|files)/([0-9a-f]{16}(?:[0-9a-f]{16})?\.(?:png|jpe?g|gif|webp|svg|mp4|webm|html)|[0-9a-f]{32})\b`)
	errAttachTaken = errors.New("an attached image or file belongs to something else; attach it again")
	errManyAttach  = fmt.Errorf("at most %d new images and files at once", maxIssueAttach)
)

// attachRef is one image or file a text refers to.
type attachRef struct {
	file bool   // an attached file, else an upload (image, video)
	id   string // the upload's name, or the file's id
}

// attachRefs are the images and files text refers to, each once.
func attachRefs(text string) []attachRef {
	var out []attachRef
	seen := map[string]bool{}
	for _, mt := range attachRefRe.FindAllStringSubmatch(text, -1) {
		r := attachRef{file: mt[1] == "files", id: mt[2]}
		if r.file != fileIDRe.MatchString(r.id) || seen[r.id] {
			continue // an upload's name under /api/files, or the other way round
		}
		seen[r.id] = true
		out = append(out, r)
	}
	return out
}

// claimPath is where r's claim is, and its uploader's mark.
func (m *Manager) claimPath(r attachRef) (claimFile, ownerFile string, ok bool) {
	if r.file {
		c, ok := m.fileClaim(r.id)
		return c, filepath.Join(m.st.FilesDir(), r.id, ownerName), ok
	}
	c, ok := m.uploadClaim(r.id)
	p, _ := m.UploadPath(r.id)
	return c, p + ownerExt, ok
}

// attachExists reports whether r is still on the server.
func (m *Manager) attachExists(r attachRef) bool {
	if r.file {
		_, _, ok := m.AttachedFile(r.id)
		return ok
	}
	p, ok := m.UploadPath(r.id)
	if !ok {
		return false
	}
	_, err := os.Stat(p)
	return err == nil
}

// claimIssueAttachments makes the images and files that texts refer to
// issue id's, when user uid uploaded them and they weren't used yet. Those
// already the issue's, another session's or issue's (a link copied from
// there), or gone, are left as they are. It checks everything before
// claiming anything, so a refused save claims nothing.
func (m *Manager) claimIssueAttachments(uid, id string, texts ...string) error {
	var todo []string
	seen := map[string]bool{}
	for _, text := range texts {
		for _, r := range attachRefs(text) {
			c, owner, ok := m.claimPath(r)
			if !ok || seen[c] {
				continue
			}
			seen[c] = true
			if claimOf(c) != "" || !m.attachExists(r) {
				continue // another's, or gone: a link that shows nothing
			}
			b, _ := os.ReadFile(owner)
			if string(b) != uid {
				// Only its uploader knows its name until it is used.
				return errAttachTaken
			}
			todo = append(todo, c)
		}
	}
	if len(todo) > maxIssueAttach {
		return errManyAttach
	}
	for _, c := range todo {
		if err := claim(c, issueClaim+id); err != nil && !errors.Is(err, errClaimed) {
			return err
		}
	}
	return nil
}

// issueAttachmentVisible: what an issue holds is seen by whoever sees the
// issue. ok is false for a claim that isn't an issue's.
func (m *Manager) issueAttachmentVisible(uid, claim string) (visible, ok bool) {
	id, ok := strings.CutPrefix(claim, issueClaim)
	if !ok {
		return false, false
	}
	x, found := m.st.Issue(id)
	return found && m.IssueVisible(uid, x), true
}

// issueTexts are the texts of x that may refer to its attachments.
func issueTexts(x model.Issue) []string {
	out := []string{x.Description}
	for _, ev := range x.Events {
		if ev.Text != "" {
			out = append(out, ev.Text)
		}
	}
	return out
}

// removeIssueAttachments deletes what a deleted issue held, and the copies
// agents were given. What its texts no longer refer to (an image taken out
// of the description) goes with the hourly sweep.
func (m *Manager) removeIssueAttachments(x model.Issue) {
	for _, text := range issueTexts(x) {
		for _, r := range attachRefs(text) {
			c, _, ok := m.claimPath(r)
			if !ok || claimOf(c) != issueClaim+x.ID {
				continue
			}
			if r.file {
				_ = os.RemoveAll(filepath.Join(m.st.FilesDir(), r.id))
			} else {
				m.removeUpload(r.id)
			}
		}
	}
	m.removeStagedIssue(x)
	m.issueDeletedElsewhere(x)
}

// removeStagedIssue deletes the copies of x's attachments given to agents:
// those of its project, and of its epic's other projects and Home, which
// read it too.
func (m *Manager) removeStagedIssue(x model.Issue) {
	rel := stagedIssues + "/" + x.ID
	type home struct{ project, owner string }
	homes := map[home]bool{}
	for _, s := range m.st.Sessions() {
		_ = os.RemoveAll(filepath.Join(m.hostStageDir(s.ID), rel))
		homes[home{s.ProjectID, s.Owner}] = true
	}
	if m.sb == nil {
		return
	}
	for h := range homes {
		if p, ok := m.st.Project(h.project); !ok || !p.Isolated() {
			continue
		}
		if err := m.sb.RemoveStaged(h.project, h.owner, stageDir+"/"+rel); err != nil {
			log.Printf("issue %s: delete the agents' copies: %v", x.ID, err)
		}
	}
}

// stageIssueText gives session s's agent copies of what x holds and
// returns text with their paths in place of Collie's URLs. Anything else
// (not x's, or gone) is left as it is.
func (m *Manager) stageIssueText(s model.Session, x model.Issue, text string) string {
	p, ok := m.st.Project(s.ProjectID)
	if !ok {
		return text
	}
	root, err := m.stageRoot(p, s)
	if err != nil {
		return text
	}
	staged := 0
	out := attachRefRe.ReplaceAllStringFunc(text, func(ref string) string {
		rs := attachRefs(ref)
		if len(rs) != 1 {
			return ref
		}
		r := rs[0]
		c, _, ok := m.claimPath(r)
		if !ok || claimOf(c) != issueClaim+x.ID {
			return ref
		}
		var src, name string
		if r.file {
			var f model.File
			src, f, ok = m.AttachedFile(r.id)
			name = r.id + "/" + f.Name
		} else {
			src, ok = m.UploadPath(r.id)
			name = r.id
		}
		if !ok {
			return ref
		}
		rel := stagedIssues + "/" + x.ID + "/" + name
		path, err := m.stageCopy(p, s, root, src, rel)
		if err != nil {
			log.Printf("session %s: copy %s of issue %s: %v", s.ID, name, x.ID, err)
			return ref
		}
		staged++
		return path
	})
	if staged > 0 {
		out += "\nThe images and files above are copies Collie saved for you: read them at those paths (images too) when they matter for the work.\n"
	}
	return out
}

// stageCopy copies src for s's agent as rel under its stage folder (root
// as the agent sees it), unless an earlier read did: attachments never
// change.
func (m *Manager) stageCopy(p model.Project, s model.Session, root, src, rel string) (string, error) {
	if p.Isolated() {
		if _, err := os.Stat(filepath.Join(m.sb.HomeDir(p.ID, s.Owner), stageDir, rel)); err == nil {
			return sandbox.Home + "/" + stageDir + "/" + rel, nil
		}
		return m.sb.StageUpload(p.ID, s.Owner, src, stageDir+"/"+rel)
	}
	dst := filepath.Join(root, rel)
	if _, err := os.Stat(dst); err == nil {
		return dst, nil
	}
	return dst, copyFile(src, dst)
}
