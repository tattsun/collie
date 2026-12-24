package gitutil

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Helper runs Ops through `collie git-helper` (ServeHelper) in a project's
// container. Run starts it there with req on its stdin and returns what it
// printed, giving up after timeout; creds says whether git needs the user's
// credentials (to fetch), else it runs without their tokens. Everything
// that comes back was made in the container, so it is only ever used as
// data.
type Helper struct {
	Run func(timeout time.Duration, creds bool, req []byte) ([]byte, error)
}

type helperReq struct {
	Op       string `json:"op"`
	Repo     string `json:"repo,omitempty"`
	Path     string `json:"path,omitempty"`
	Branch   string `json:"branch,omitempty"`
	Base     string `json:"base,omitempty"`
	To       string `json:"to,omitempty"`
	Upstream bool   `json:"upstream,omitempty"`
	Author   Author `json:"author"`
	// Retire (op retire-worktree): a helper from before it doesn't know
	// the op, and so never removes work it can't check.
	Retire RetireOpts  `json:"retire"`
	States *StatesOpts `json:"states,omitempty"`
	Landed *LandedOpts `json:"landed,omitempty"`
	Park   *ParkOpts   `json:"park,omitempty"`
	Keep   string      `json:"keep,omitempty"`
	Paths  []string    `json:"paths,omitempty"`
	// Own is a member's own repository (ownrepo.go).
	Own     string   `json:"own,omitempty"`
	OwnOpts *OwnOpts `json:"ownOpts,omitempty"`
}

type helperResp struct {
	Error    string    `json:"error,omitempty"`
	Code     string    `json:"code,omitempty"` // for errors callers tell apart
	Base     string    `json:"base,omitempty"`
	Changes  *Changes  `json:"changes,omitempty"`
	Retired  *Retired  `json:"retired,omitempty"`
	States   *States   `json:"states,omitempty"`
	Landed   *Landed   `json:"landed,omitempty"`
	Parked   *Parked   `json:"parked,omitempty"`
	Restored *Restored `json:"restored,omitempty"`
}

var errCodes = map[string]error{"no-repo": ErrNoRepo, "no-commits": ErrNoCommits, "unknown-commit": ErrUnknownCommit, "branch-gone": ErrBranchGone}

// codedError is an error the helper reported with a code: it is the
// error the code names, in the helper's words.
type codedError struct {
	msg string
	err error
}

func (e codedError) Error() string { return e.msg }
func (e codedError) Unwrap() error { return e.err }

func (h Helper) call(timeout time.Duration, req helperReq) (helperResp, error) {
	b, err := json.Marshal(req)
	if err != nil {
		return helperResp{}, err
	}
	// Only a new worktree fetches, and a look at worktrees' states that
	// asks to.
	fetch := req.Op == "new-worktree" || req.Op == "own-worktree" && req.OwnOpts != nil && req.OwnOpts.From == "" ||
		req.Op == "worktree-states" && req.States != nil && req.States.Fetch ||
		req.Op == "landed" && req.Landed != nil && req.Landed.Fetch
	out, err := h.Run(timeout, fetch, b)
	if err != nil {
		return helperResp{}, err
	}
	var resp helperResp
	if err := json.Unmarshal(out, &resp); err != nil {
		return helperResp{}, errors.New("git in the project's container gave no usable answer")
	}
	if e, ok := errCodes[resp.Code]; ok {
		return resp, codedError{msg: cmp.Or(resp.Error, e.Error()), err: e}
	}
	if resp.Error != "" {
		return resp, errors.New(resp.Error)
	}
	return resp, nil
}

func (h Helper) CheckWorktrees(repo string) error {
	_, err := h.call(time.Minute, helperReq{Op: "check-worktrees", Repo: repo})
	return err
}

func (h Helper) NewWorktree(repo, path, branch string, author Author) (string, error) {
	resp, err := h.call(5*time.Minute, helperReq{Op: "new-worktree", Repo: repo, Path: path, Branch: branch, Author: author})
	if err != nil {
		return "", err
	}
	// It becomes an argument of git commands later.
	if resp.Base != "" && !isCommitID(resp.Base) {
		return "", fmt.Errorf("git in the project's container reported %q as the base commit", resp.Base)
	}
	return resp.Base, nil
}

// BranchWorktree runs without the user's tokens: nothing is fetched. A
// helper from before it, in a container kept through an update of Collie,
// doesn't know the operation and says so.
func (h Helper) BranchWorktree(repo, path, branch, from string) (string, error) {
	resp, err := h.call(5*time.Minute, helperReq{Op: "branch-worktree", Repo: repo, Path: path, Branch: branch, Base: from})
	if err != nil && strings.Contains(err.Error(), `unknown operation "branch-worktree"`) {
		return "", errOldHelper
	}
	if err != nil {
		return "", err
	}
	if !isCommitID(resp.Base) {
		return "", fmt.Errorf("git in the project's container reported %q as the base commit", resp.Base)
	}
	return resp.Base, nil
}

func (h Helper) OwnWorktree(shared, own, path, branch string, o OwnOpts) (string, error) {
	resp, err := h.call(5*time.Minute, helperReq{Op: "own-worktree", Repo: shared, Own: own, Path: path, Branch: branch, OwnOpts: &o})
	if err != nil && strings.Contains(err.Error(), `unknown operation "own-worktree"`) {
		return "", errOldHelper
	}
	if err != nil {
		return "", err
	}
	// It becomes an argument of git commands later.
	if !isCommitID(resp.Base) {
		return "", fmt.Errorf("git in the project's container reported %q as the base commit", resp.Base)
	}
	return resp.Base, nil
}

func (h Helper) EnsureOwnRepo(shared, own string) error {
	_, err := h.call(time.Minute, helperReq{Op: "own-repo", Repo: shared, Own: own})
	if err != nil && strings.Contains(err.Error(), `unknown operation "own-repo"`) {
		return errOldHelper
	}
	return err
}

func (h Helper) FetchBranch(own, src, branch, ref string) error {
	_, err := h.call(5*time.Minute, helperReq{Op: "fetch-branch", Own: own, Path: src, Branch: branch, Keep: ref})
	if err != nil && strings.Contains(err.Error(), `unknown operation "fetch-branch"`) {
		return errOldHelper
	}
	return err
}

func (h Helper) RemoveWorktree(repo, path string) error {
	_, err := h.call(2*time.Minute, helperReq{Op: "remove-worktree", Repo: repo, Path: path})
	return err
}

func (h Helper) RetireWorktree(repo, path string, o RetireOpts) (Retired, error) {
	resp, err := h.call(3*time.Minute, helperReq{Op: "retire-worktree", Repo: repo, Path: path, Retire: o})
	if err != nil {
		return Retired{}, err
	}
	if resp.Retired == nil {
		return Retired{}, errors.New("git in the project's container reported nothing about the worktree")
	}
	return *resp.Retired, nil
}

func (h Helper) PruneWorktrees(repo string, gone ...string) error {
	_, err := h.call(time.Minute, helperReq{Op: "prune-worktrees", Repo: repo, Paths: gone})
	return err
}

func (h Helper) LockWorktrees(repo string, paths []string) error {
	_, err := h.call(2*time.Minute, helperReq{Op: "lock-worktrees", Repo: repo, Paths: paths})
	return err
}

// errOldHelper: a helper from before an operation, in a container kept
// through an update of Collie, doesn't know it.
var errOldHelper = errors.New("your container for this project runs an older Collie: stop it (Project → Settings → Containers) and try again")

func (h Helper) WorktreeStates(repo string, o StatesOpts) (States, error) {
	resp, err := h.call(3*time.Minute, helperReq{Op: "worktree-states", Repo: repo, States: &o})
	if err != nil && strings.Contains(err.Error(), `unknown operation "worktree-states"`) {
		return States{}, errOldHelper
	}
	if err != nil {
		return States{}, err
	}
	if resp.States == nil {
		return States{}, errors.New("git in the project's container reported nothing about the worktrees")
	}
	return *resp.States, nil
}

// Landed: what comes back was made in the container, which its agents
// can rig (a fake origin/main, say): the caller only ever matches it
// against what it keeps itself.
func (h Helper) Landed(repo string, o LandedOpts) (Landed, error) {
	resp, err := h.call(3*time.Minute, helperReq{Op: "landed", Repo: repo, Landed: &o})
	if err != nil && strings.Contains(err.Error(), `unknown operation "landed"`) {
		return Landed{}, errOldHelper
	}
	if err != nil {
		return Landed{}, err
	}
	if resp.Landed == nil {
		return Landed{}, errors.New("git in the project's container reported nothing about the default branch")
	}
	l := *resp.Landed
	if l.Tip != "" && !isCommitID(l.Tip) {
		return Landed{}, fmt.Errorf("git in the project's container reported %q as the default branch's commit", l.Tip)
	}
	if l.Commits == nil {
		l.Commits = []LandedCommit{}
	}
	return l, nil
}

// ParkWorktree: an older helper doesn't know the operation, so it never
// removes a worktree it can't check.
func (h Helper) ParkWorktree(repo, path string, o ParkOpts) (Parked, error) {
	resp, err := h.call(3*time.Minute, helperReq{Op: "park-worktree", Repo: repo, Path: path, Park: &o})
	if err != nil && strings.Contains(err.Error(), `unknown operation "park-worktree"`) {
		return Parked{}, errOldHelper
	}
	if err != nil {
		return Parked{}, err
	}
	if resp.Parked == nil {
		return Parked{}, errors.New("git in the project's container reported nothing about the worktree")
	}
	// The server deletes it: only ever the folder moved aside.
	if t := resp.Parked.Trash; t != "" && (filepath.Dir(t) != filepath.Dir(filepath.Clean(path)) || !strings.HasPrefix(filepath.Base(t), TrashPrefix)) {
		resp.Parked.Trash = ""
	}
	return *resp.Parked, nil
}

func (h Helper) RestoreWorktree(repo, path, branch, tip, keep string) (Restored, error) {
	resp, err := h.call(5*time.Minute, helperReq{Op: "restore-worktree", Repo: repo, Path: path, Branch: branch, Base: tip, Keep: keep})
	if err != nil && strings.Contains(err.Error(), `unknown operation "restore-worktree"`) {
		return Restored{}, errOldHelper
	}
	if err != nil {
		return Restored{}, err
	}
	if resp.Restored == nil {
		return Restored{}, errors.New("git in the project's container reported nothing about the worktree")
	}
	// It becomes an argument of git commands later.
	if !isCommitID(resp.Restored.Tip) {
		return Restored{}, fmt.Errorf("git in the project's container reported %q as the commit checked out", resp.Restored.Tip)
	}
	return *resp.Restored, nil
}

func (h Helper) Diff(dir string, o DiffOpts) (*Changes, error) {
	resp, err := h.call(2*time.Minute, helperReq{Op: "diff", Repo: dir, Base: o.Base, To: o.To, Upstream: o.Upstream})
	if err != nil {
		return nil, err
	}
	if resp.Changes == nil {
		return nil, errors.New("git in the project's container reported no changes")
	}
	if o.To != "" && resp.Changes.Repo && resp.Changes.To == "" {
		// A helper from before To, whose container was kept through an
		// update of Collie: it compared with the working tree instead.
		return nil, errors.New("the project's container runs an older Collie that can't compare commits: restart the container and try again")
	}
	if resp.Changes.Files == nil {
		resp.Changes.Files = []FileChange{}
	}
	return resp.Changes, nil
}

func isCommitID(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// ServeHelper answers one request of a Helper, read from r, on w with git
// on this machine. It is `collie git-helper`, run in a project's container.
func ServeHelper(r io.Reader, w io.Writer) int {
	inContainer.Store(true)
	defer inContainer.Store(false)
	var req helperReq
	if err := json.NewDecoder(io.LimitReader(r, 1<<20)).Decode(&req); err != nil {
		fmt.Fprintln(os.Stderr, "collie git-helper:", err)
		return 2
	}
	var (
		l    Local
		resp helperResp
		err  error
	)
	switch req.Op {
	case "check-worktrees":
		err = l.CheckWorktrees(req.Repo)
	case "new-worktree":
		resp.Base, err = l.NewWorktree(req.Repo, req.Path, req.Branch, req.Author)
	case "branch-worktree":
		resp.Base, err = l.BranchWorktree(req.Repo, req.Path, req.Branch, req.Base)
	case "own-worktree":
		var o OwnOpts
		if req.OwnOpts != nil {
			o = *req.OwnOpts
		}
		resp.Base, err = l.OwnWorktree(req.Repo, req.Own, req.Path, req.Branch, o)
	case "own-repo":
		err = l.EnsureOwnRepo(req.Repo, req.Own)
	case "fetch-branch":
		err = l.FetchBranch(req.Own, req.Path, req.Branch, req.Keep)
	case "remove-worktree":
		err = l.RemoveWorktree(req.Repo, req.Path)
	case "retire-worktree":
		var res Retired
		res, err = l.RetireWorktree(req.Repo, req.Path, req.Retire)
		resp.Retired = &res
	case "prune-worktrees":
		err = l.PruneWorktrees(req.Repo, req.Paths...)
	case "lock-worktrees":
		err = l.LockWorktrees(req.Repo, req.Paths)
	case "diff":
		resp.Changes, err = l.Diff(req.Repo, DiffOpts{Base: req.Base, To: req.To, Upstream: req.Upstream})
	case "park-worktree":
		var res Parked
		var o ParkOpts
		if req.Park != nil {
			o = *req.Park
		}
		res, err = l.ParkWorktree(req.Repo, req.Path, o)
		resp.Parked = &res
	case "restore-worktree":
		var res Restored
		res, err = l.RestoreWorktree(req.Repo, req.Path, req.Branch, req.Base, req.Keep)
		resp.Restored = &res
	case "landed":
		var o LandedOpts
		if req.Landed != nil {
			o = *req.Landed
		}
		var res Landed
		res, err = l.Landed(req.Repo, o)
		resp.Landed = &res
	case "worktree-states":
		var o StatesOpts
		if req.States != nil {
			o = *req.States
		}
		var res States
		res, err = l.WorktreeStates(req.Repo, o)
		resp.States = &res
	default:
		err = fmt.Errorf("unknown operation %q", req.Op)
	}
	if err != nil {
		resp.Error = err.Error()
		for code, e := range errCodes {
			if errors.Is(err, e) {
				resp.Code = code
			}
		}
	}
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false) // diffs are full of < and >
	if err := enc.Encode(resp); err != nil {
		fmt.Fprintln(os.Stderr, "collie git-helper:", err)
		return 1
	}
	return 0
}
