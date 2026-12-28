package session

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/github"
	"github.com/tattsun/collie/internal/gitutil"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
)

// GitHub in a paddock. Each member chooses, for each paddock they see, the
// GitHub connection their Home there and the paddock's projects without a
// choice of their own use: none until they do (package github). A
// connection fits a paddock when it reaches only repositories of the
// paddock's owners (Paddock.GitHubOwners, noted from its projects'
// remotes): Collie says so (ok), or that it reaches further (warn: a
// customer's agents could clone and push another's repositories), from
// where GitHub last said the connection reaches (github.Reach).

// GitHubPaddocks is what package github's choices also do for paddocks.
// Choices without them (a build's own) leave paddocks without GitHub.
type GitHubPaddocks interface {
	SetPaddock(uid, paddock, id string) error
	PaddockChoice(uid, paddock string) string
	UsedIn(uid, projectID string) string
	CheckReach(ctx context.Context, uid, id string) (github.Reach, error)
	ReachOf(uid, id string) (github.Reach, bool)
	OwnerOf(remote string) string
	Connections(uid string) github.View
	// ProjectChoices counts, and DropProject forgets, every user's own
	// choice for a project (a move to another paddock drops them).
	ProjectChoices(projectID string) int
	DropProject(projectID string) int
}

func (m *Manager) ghPaddocks() (GitHubPaddocks, bool) {
	g, ok := m.gh.(GitHubPaddocks)
	return g, ok && g != nil
}

// ProjectPaddock is the paddock of the project with this id (PaddockOf);
// for a project it doesn't know, a paddock no project is in.
func (m *Manager) ProjectPaddock(id string) string {
	p, ok := m.st.Project(id)
	if !ok {
		return noPaddock
	}
	return m.PaddockOf(p)
}

// PaddockGitHub is how a GitHub connection fits a paddock.
type PaddockGitHub struct {
	// Conn is the connection ("" none).
	Conn string `json:"conn"`
	// State: "ok" (it reaches only the paddock's owners' repositories),
	// "warn" (others too), "none" (no connection), "unknown" (GitHub
	// hasn't said yet, or Collie couldn't ask: Error).
	State string `json:"state"`
	// Owners are the paddock's repositories' owners.
	Owners []string `json:"owners"`
	// Inside: how many repositories of those it reaches, and some of them.
	Inside      int      `json:"inside"`
	InsideRepos []string `json:"insideRepos,omitempty"`
	// Outside: the other owners it reaches (most repositories first, up
	// to 5), and how many of their repositories.
	Outside      []string `json:"outside,omitempty"`
	OutsideRepos int      `json:"outsideRepos,omitempty"`
	// More: it reaches more than Collie counted.
	More      bool   `json:"more,omitempty"`
	CheckedAt int64  `json:"checkedAt,omitempty"`
	Error     string `json:"error,omitempty"`
	// Unused: the paddock takes only connections that fit, and this one
	// doesn't (or wasn't checked yet): its agents there have no GitHub.
	Unused bool `json:"unused,omitempty"`
}

// Paddock fit states.
const (
	FitOK      = "ok"
	FitWarn    = "warn"
	FitNone    = "none"
	FitUnknown = "unknown"
)

// reachFresh is how long what GitHub said a connection reaches does when
// a page asks: older, it is asked again.
const reachFresh = 10 * time.Minute

// fit compares where a connection reaches with the paddock's owners.
func fit(conn string, r github.Reach, known bool, owners []string) PaddockGitHub {
	out := PaddockGitHub{Conn: conn, Owners: owners, State: FitUnknown}
	if out.Owners == nil {
		out.Owners = []string{}
	}
	if conn == "" {
		out.State = FitNone
		return out
	}
	if !known {
		return out
	}
	in := map[string]bool{}
	for _, o := range owners {
		in[strings.ToLower(o)] = true
	}
	var outside []string
	for o, n := range r.Owners {
		if in[strings.ToLower(o)] {
			out.Inside += n
		} else {
			outside = append(outside, o)
			out.OutsideRepos += n
		}
	}
	sort.Slice(outside, func(i, j int) bool {
		if r.Owners[outside[i]] != r.Owners[outside[j]] {
			return r.Owners[outside[i]] > r.Owners[outside[j]]
		}
		return outside[i] < outside[j]
	})
	if len(outside) > 5 {
		outside = outside[:5]
	}
	out.Outside = outside
	for _, name := range r.Repos {
		if o, _, _ := strings.Cut(name, "/"); in[strings.ToLower(o)] && len(out.InsideRepos) < 10 {
			out.InsideRepos = append(out.InsideRepos, name)
		}
	}
	out.More, out.CheckedAt = r.More, r.CheckedAt
	switch {
	case out.OutsideRepos > 0:
		out.State = FitWarn
	case r.More:
		// Only part of what it reaches was counted: what wasn't may be
		// anyone's.
		out.State = FitUnknown
	default:
		out.State = FitOK
	}
	return out
}

// PaddockGitHubFit is how one of the user's connections (conn; "" the one
// they chose for the paddock) fits a paddock they see, as GitHub last
// said; with check, or when that is older than reachFresh, asked again.
func (m *Manager) PaddockGitHubFit(a Actor, id, conn string, check bool) (PaddockGitHub, error) {
	pd, err := m.visiblePaddock(a.ID, id)
	if err != nil {
		return PaddockGitHub{}, err
	}
	g, ok := m.ghPaddocks()
	if !ok {
		return PaddockGitHub{}, errNoGitHub
	}
	if conn == "" {
		conn = g.PaddockChoice(a.ID, pd.ID)
	}
	if conn == github.None {
		conn = ""
	}
	if conn != "" && !slices.ContainsFunc(g.Connections(a.ID).Conns, func(c github.ConnStatus) bool { return c.ID == conn }) {
		return PaddockGitHub{}, github.ErrUnknownConn
	}
	return m.fitNow(g, a.ID, pd, conn, check), nil
}

// fitNow is how conn fits pd, asking GitHub when check or stale.
func (m *Manager) fitNow(g GitHubPaddocks, uid string, pd model.Paddock, conn string, check bool) PaddockGitHub {
	if conn == "" {
		return fit("", github.Reach{}, false, pd.GitHubOwners)
	}
	r, known := g.ReachOf(uid, conn)
	var cerr error
	if check || !known || time.Since(time.Unix(r.CheckedAt, 0)) > reachFresh {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		nr, err := g.CheckReach(ctx, uid, conn)
		cancel()
		if err == nil {
			r, known = nr, true
		}
		cerr = err
	}
	out := fit(conn, r, known, pd.GitHubOwners)
	if cerr != nil {
		out.Error = cerr.Error()
	}
	out.Unused = pd.GitHubFitOnly && !fitsOnly(pd, out.State)
	return out
}

// SetPaddockGitHub chooses the user's GitHub connection for a paddock they
// see (conn; github.None or "" for none), which their Home there and the
// paddock's projects without a choice of their own use from now on. The
// server has checked a fresh passkey for a connection: it widens what
// leaves the paddock. It says how the connection fits. was, if not nil, is
// the one they changed it from: with another one chosen by now that one
// stays (ErrPaddockChanged, with it in Conn).
func (m *Manager) SetPaddockGitHub(a Actor, id, conn string, was *string) (PaddockGitHub, error) {
	pd, err := m.visiblePaddock(a.ID, id)
	if err != nil {
		return PaddockGitHub{}, err
	}
	g, ok := m.ghPaddocks()
	if !ok {
		return PaddockGitHub{}, errNoGitHub
	}
	if conn == github.None {
		conn = ""
	}
	m.paddockGitHubMu.Lock()
	if now := g.PaddockChoice(a.ID, pd.ID); meanwhile(was, &conn, now) {
		m.paddockGitHubMu.Unlock()
		return PaddockGitHub{Conn: now}, ErrPaddockChanged
	}
	err = g.SetPaddock(a.ID, pd.ID, conn)
	m.paddockGitHubMu.Unlock()
	if err != nil {
		return PaddockGitHub{}, err
	}
	f := m.fitNow(g, a.ID, pd, conn, true)
	d := map[string]any{"conn": conn, "state": f.State}
	if c, ok := connStatus(g, a.ID, conn); ok {
		d["login"] = c.Login
	}
	m.record(a, audit.Entry{Action: audit.PaddockGitHub, Scope: audit.ScopePersonal, User: a.ID, Target: "paddock:" + pd.ID, TargetName: pd.Name, Detail: d})
	return f, nil
}

// PaddockGitHubFits is package github's PaddockFits: in a paddock whose
// owner allows only connections that fit (GitHubFitOnly), one is used only
// while what it was last found to reach fits (FitOK); not before it was
// checked, nor once the paddock is gone.
func (m *Manager) PaddockGitHubFits(uid, paddock, conn string, r *github.Reach) bool {
	pd, ok := m.st.Paddock(paddock)
	if !ok {
		return false
	}
	if !pd.GitHubFitOnly {
		return true
	}
	return r != nil && fitsOnly(pd, fit(conn, *r, true, pd.GitHubOwners).State)
}

// fitsOnly: a connection whose reach was found to be st may be used in pd
// while it allows only connections that fit. (Before Collie knows whose
// its repositories are, none fits: not even one that reaches none.)
func fitsOnly(pd model.Paddock, st string) bool {
	return st == FitOK && len(pd.GitHubOwners) > 0
}

// paddockGitHubChanged has every member's folder for the paddock's
// projects and Homes get the GitHub token they may use there again: what
// fits it changed (its rule, or its repositories' owners).
func (m *Manager) paddockGitHubChanged(paddock string) {
	if m.sb == nil || paddock == "" {
		return
	}
	for _, p := range m.st.Projects() {
		if p.Paddock == paddock {
			m.sb.SyncGitHubProject(p.ID)
		}
	}
}

// paddockRules is what the sandbox is told of a paddock's owner's
// choices: for a paddock Collie doesn't know, the strictest.
func (m *Manager) paddockRules(paddock string) sandbox.PaddockRules {
	pd, ok := m.st.Paddock(paddock)
	if !ok {
		return sandbox.PaddockRules{GitHubFitOnly: true}
	}
	r := sandbox.PaddockRules{GitHubFitOnly: pd.GitHubFitOnly, AllowOwn: pd.AllowOwn, Connectors: pd.AllowConnectors}
	if pd.OwnerGroup != "" {
		r.GroupPlugins = slices.Clone(pd.GroupPlugins)
	}
	return r
}

func connStatus(g GitHubPaddocks, uid, id string) (github.ConnStatus, bool) {
	for _, c := range g.Connections(uid).Conns {
		if c.ID == id {
			return c, true
		}
	}
	return github.ConnStatus{}, false
}

// errHomeGitHub: a Home has no choice of its own.
var errHomeGitHub = errors.New("a Home uses the GitHub connection of its paddock (the default paddock's: your default)")

// ---- the owners of a paddock's repositories ----

// projectOwnersNow are the GitHub owners of the project's remotes, as its
// repository says now, and of the address Collie clones it from.
func projectOwnersNow(g GitHubPaddocks, p model.Project) []string {
	var out []string
	add := func(url string) {
		if o := g.OwnerOf(url); o != "" && !slices.ContainsFunc(out, func(x string) bool { return strings.EqualFold(x, o) }) {
			out = append(out, o)
		}
	}
	add(p.CloneURL)
	if p.Path != "" && p.Status != model.ProjectCloning {
		for _, u := range gitutil.RemoteURLs(p.Path) {
			add(u)
		}
	}
	sortOwners(out)
	return out
}

func sortOwners(o []string) {
	sort.Slice(o, func(i, j int) bool { return strings.ToLower(o[i]) < strings.ToLower(o[j]) })
}

// noteProjectOwners notes the owners of the project's remotes now (Collie
// does when it is made in, cloned into or moved into a paddock: its own
// doing, not an agent's), then its paddock's.
func (m *Manager) noteProjectOwners(pid, by string) {
	g, ok := m.ghPaddocks()
	if !ok {
		return
	}
	p, ok := m.st.Project(pid)
	if !ok || p.Home || p.Elsewhere != nil || p.Paddock == "" {
		return
	}
	m.noteTheseOwners(p, by, projectOwnersNow(g, p))
}

// noteTheseOwners notes owners as the project's, then its paddock's
// (noteProjectOwners, noteSeenOwners).
func (m *Manager) noteTheseOwners(p model.Project, by string, owners []string) {
	pid := p.ID
	if !slices.Equal(owners, p.GitHubOwners) {
		m.st.UpdateProject(pid, func(x *model.Project) { x.GitHubOwners = owners })
	}
	// Its owners join the paddock's, where whoever made, cloned or moved
	// it in may add them (noteOwners).
	pd, _ := m.st.Paddock(p.Paddock)
	var admit func(string) bool
	if by != "" && m.PaddockManageable(by, pd) {
		admit = func(o string) bool {
			return slices.ContainsFunc(owners, func(x string) bool { return strings.EqualFold(x, o) })
		}
	}
	m.noteOwners(p.Paddock, admit)
}

// admitAll: noteOwners adds every owner its projects have (its owner
// noting them all again).
func admitAll(string) bool { return true }

// noteOwners has the paddock's owners be what its projects' say, as
// noted (after one of them was noted again, left or was deleted), and
// returns them. Nothing is read from the projects' folders here.
//
// Where only connections that fit are used, more owners make more of
// them fit: there, an owner the paddock doesn't have yet is added only
// when admit says so (the paddock's owner noted them all again, or made,
// cloned or moved in a project of theirs: its own owners). Whoever may
// make a project in it would otherwise choose what fits.
func (m *Manager) noteOwners(id string, admit func(owner string) bool) []string {
	if id == "" || id == noPaddock {
		return nil
	}
	var owners []string
	for _, p := range m.st.Projects() {
		if p.Home || p.Elsewhere != nil || p.Paddock != id {
			continue
		}
		for _, o := range p.GitHubOwners {
			if !slices.ContainsFunc(owners, func(x string) bool { return strings.EqualFold(x, o) }) {
				owners = append(owners, o)
			}
		}
	}
	sortOwners(owners)
	if pd, ok := m.st.Paddock(id); !ok || slices.Equal(owners, pd.GitHubOwners) {
		return owners
	}
	changed := false
	np, ok := m.st.UpdatePaddock(id, func(x *model.Paddock) {
		next := owners
		if x.GitHubFitOnly {
			next = slices.DeleteFunc(slices.Clone(owners), func(o string) bool {
				had := slices.ContainsFunc(x.GitHubOwners, func(h string) bool { return strings.EqualFold(h, o) })
				return !had && (admit == nil || !admit(o))
			})
		}
		if !slices.Equal(next, x.GitHubOwners) {
			x.GitHubOwners, changed = next, true
		}
	})
	if !ok {
		return nil
	}
	if changed {
		// What fits it changes: each connection reaches as before, but
		// what that is compared with doesn't.
		m.pushPaddock(np)
		if np.GitHubFitOnly {
			m.paddockGitHubChanged(id)
		}
	}
	return np.GitHubOwners
}

// NotePaddockOwners has the owners of a paddock's repositories noted
// again from its projects' remotes now: by its owner, who saw what they
// are (PaddockOwners): of those, only the ones seen has. One a remote got
// since is left out, until they see it. The server has checked a fresh
// passkey: more owners can make more connections fit.
func (m *Manager) NotePaddockOwners(a Actor, id string, seen []string) (model.Paddock, error) {
	pd, err := m.ownersPaddock(a, id)
	if err != nil {
		return pd, err
	}
	var left []string
	if g, ok := m.ghPaddocks(); ok {
		for _, p := range m.st.Projects() {
			if p.Home || p.Elsewhere != nil || p.Paddock != pd.ID {
				continue
			}
			o, out := seenOf(projectOwnersNow(g, p), seen)
			for _, x := range out {
				if !hasOwner(left, x) {
					left = append(left, x)
				}
			}
			if !slices.Equal(o, p.GitHubOwners) {
				m.st.UpdateProject(p.ID, func(x *model.Project) { x.GitHubOwners = o })
			}
		}
	}
	owners := m.noteOwners(pd.ID, admitAll)
	np, _ := m.st.Paddock(pd.ID)
	d := map[string]any{"owners": owners}
	if len(left) > 0 {
		sortOwners(left)
		d["leftOut"] = left
	}
	m.record(a, m.paddockEntry(np, audit.Entry{Action: audit.PaddockOwners, Detail: d}))
	return np, nil
}

// ---- the members' connections, for the paddock's owners ----

// PaddockMemberGitHub is how a member's GitHub connection for a paddock
// fits it: only that, for its owners, who see neither the connection nor
// where it reaches.
type PaddockMemberGitHub struct {
	User string `json:"user"`
	Name string `json:"name"`
	// State: FitOK, FitWarn, FitUnknown, or FitNone (no connection).
	State string `json:"state"`
	// Used: their agents there get it (with GitHubFitOnly, only one that
	// fits).
	Used bool `json:"used"`
}

// PaddockMembersGitHubView is PaddockMembersGitHub's answer.
type PaddockMembersGitHubView struct {
	Members []PaddockMemberGitHub `json:"members"`
	// SecretToken: the paddock's secrets give a GitHub token, which its
	// agents use instead of anyone's connection.
	SecretToken bool `json:"secretToken"`
}

// PaddockMembersGitHub says, to a paddock's owner, how each member's
// connection for it fits, as last checked. groupMembers lists a group's
// members, for a group's paddock (the server knows them); a user's own
// paddock has only them.
func (m *Manager) PaddockMembersGitHub(a Actor, id string, groupMembers func(groupID string) []string) (PaddockMembersGitHubView, error) {
	pd, err := m.visiblePaddock(a.ID, id)
	if err != nil {
		return PaddockMembersGitHubView{}, err
	}
	if !m.PaddockManageable(a.ID, pd) {
		return PaddockMembersGitHubView{}, fmt.Errorf("%w: %v", ErrForbidden, errPaddockMakers)
	}
	g, ok := m.ghPaddocks()
	if !ok {
		return PaddockMembersGitHubView{}, errNoGitHub
	}
	members := []string{pd.OwnerUser}
	if pd.OwnerGroup != "" {
		members = groupMembers(pd.OwnerGroup)
	}
	v := PaddockMembersGitHubView{Members: []PaddockMemberGitHub{}}
	for _, uid := range members {
		if pd.OwnerGroup != "" && m.role(pd.OwnerGroup, uid) == "" {
			continue
		}
		conn := g.PaddockChoice(uid, pd.ID)
		if conn == github.None {
			conn = ""
		}
		r, known := g.ReachOf(uid, conn)
		st := fit(conn, r, known, pd.GitHubOwners).State
		name := uid
		if m.acc != nil {
			name = cmp.Or(m.acc.UserName(uid), uid)
		}
		v.Members = append(v.Members, PaddockMemberGitHub{User: uid, Name: name, State: st,
			Used: st != FitNone && (!pd.GitHubFitOnly || fitsOnly(pd, st))})
	}
	sort.Slice(v.Members, func(i, j int) bool { return strings.ToLower(v.Members[i].Name) < strings.ToLower(v.Members[j].Name) })
	if m.sb != nil {
		keys, _ := m.sb.PaddockSecretKeys(pd.ID)
		v.SecretToken = slices.ContainsFunc(keys, func(k string) bool { return slices.Contains([]string{"GH_TOKEN", "GITHUB_TOKEN"}, k) })
	}
	return v, nil
}
