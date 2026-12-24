package github

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Where a connection reaches: the accounts (users and organizations) that
// own the repositories it can work in. In a paddock (a customer's
// projects), a connection should reach that customer's repositories only;
// Collie compares this with the owners of the paddock's repositories
// (package session) and says so.
//
// Collie asks GitHub when the user chooses a connection, when they ask
// again, and about the connections used in paddocks every reachEvery. A
// token's reach is what GitHub lists as the account's (or a fine-grained
// token's) repositories; an app connection's, the repositories of the
// installations its account sees. Public repositories anyone can read
// don't count, nor does what is added on GitHub after the last check.

// Reach is what Collie last found a connection to reach.
type Reach struct {
	// Owners: each owner's login, and how many of its repositories the
	// connection reaches.
	Owners map[string]int `json:"owners"`
	// Repos are some of those repositories (owner/name, sorted).
	Repos []string `json:"repos,omitempty"`
	// More: it reaches more than Collie counted (the counts are at least).
	More      bool  `json:"more,omitempty"`
	CheckedAt int64 `json:"checkedAt"` // Unix seconds
}

const (
	// reachEvery is how often the reach of the connections used in
	// paddocks is checked again.
	reachEvery = time.Hour
	// reachBudget is how long one round of RefreshDue spends on it.
	reachBudget = 3 * time.Minute
	// reachPages is how many pages (of 100) of a token's repositories are
	// read, maxReachRepos how many names are kept.
	reachPages    = 10
	maxReachRepos = 50
)

// Total is how many repositories it reaches (at least, if More).
func (r Reach) Total() int {
	n := 0
	for _, c := range r.Owners {
		n += c
	}
	return n
}

// CheckReach asks GitHub where one of the user's connections reaches now,
// and keeps the answer with it.
func (s *Service) CheckReach(ctx context.Context, uid, id string) (Reach, error) {
	acct := s.current(uid)
	i := acct.find(id)
	if i < 0 {
		return Reach{}, ErrUnknownConn
	}
	c := acct.Conns[i]
	if c.Broken != "" {
		return Reach{}, errors.New(c.Broken)
	}
	tok, err := s.Token(ctx, uid, id)
	if err != nil {
		return Reach{}, err
	}
	var r Reach
	if c.IsToken() {
		r, err = s.tokenReach(ctx, tok)
	} else {
		r, err = s.appReach(ctx, tok)
	}
	if err != nil {
		var ae *apiError
		if errors.As(err, &ae) && ae.status == http.StatusUnauthorized {
			return Reach{}, ErrDisconnected
		}
		return Reach{}, err
	}
	r.CheckedAt = s.cfg.Now().Unix()
	// Kept only with the same connection to the same account: a token
	// replaced meanwhile is checked anew.
	err = s.edit(uid, func(acct *account) error {
		i := acct.find(id)
		if i < 0 {
			return ErrUnknownConn
		}
		if x := acct.Conns[i]; x.GitHubID != c.GitHubID || x.ConnectedAt != c.ConnectedAt || c.IsToken() && x.AccessToken != c.AccessToken {
			return ErrUnknownConn
		}
		acct.Conns[i].Reach = &r
		return nil
	})
	return r, err
}

// ReachOf is what Collie last found the connection to reach (ok false:
// never checked, or no such connection).
func (s *Service) ReachOf(uid, id string) (Reach, bool) {
	acct := s.current(uid)
	if i := acct.find(id); i >= 0 && acct.Conns[i].Reach != nil {
		return *acct.Conns[i].Reach, true
	}
	return Reach{}, false
}

// OtherOwner stands for the owners whose names GitHub gave in a form
// Collie doesn't take (a login no user or organization can have): their
// repositories count as outside every paddock's.
const OtherOwner = "(other)"

// tokenReach: the repositories the token's account owns, collaborates on
// or reaches as a member of an organization (for a fine-grained token,
// those it was given).
func (s *Service) tokenReach(ctx context.Context, tok string) (Reach, error) {
	r := Reach{Owners: map[string]int{}}
	var names []string
	for page := 1; page <= reachPages; page++ {
		var repos []struct {
			FullName string `json:"full_name"`
			Owner    struct {
				Login string `json:"login"`
			} `json:"owner"`
		}
		path := fmt.Sprintf("/user/repos?per_page=100&affiliation=owner,collaborator,organization_member&page=%d", page)
		if err := s.apiCall(ctx, "GET", path, tok, nil, &repos); err != nil {
			return Reach{}, err
		}
		for _, x := range repos {
			if !loginRe.MatchString(x.Owner.Login) {
				r.Owners[OtherOwner]++ // still outside every paddock
				continue
			}
			r.Owners[x.Owner.Login]++
			names = append(names, x.FullName)
		}
		if len(repos) < 100 {
			break
		}
		if page == reachPages {
			r.More = true
		}
	}
	r.Repos = keepNames(names)
	return r, nil
}

// appReach: the repositories of each installation the connection's
// account sees.
func (s *Service) appReach(ctx context.Context, tok string) (Reach, error) {
	var inst struct {
		Installations []struct {
			ID      int64 `json:"id"`
			Account struct {
				Login string `json:"login"`
			} `json:"account"`
		} `json:"installations"`
	}
	if err := s.apiCall(ctx, "GET", "/user/installations?per_page=100", tok, nil, &inst); err != nil {
		return Reach{}, err
	}
	r := Reach{Owners: map[string]int{}}
	var names []string
	for _, in := range inst.Installations {
		login, named := in.Account.Login, loginRe.MatchString(in.Account.Login)
		if !named {
			login = OtherOwner // still outside every paddock
		}
		var rs struct {
			Total int `json:"total_count"`
			Repos []struct {
				FullName string `json:"full_name"`
			} `json:"repositories"`
		}
		if err := s.apiCall(ctx, "GET", fmt.Sprintf("/user/installations/%d/repositories?per_page=100", in.ID), tok, nil, &rs); err != nil {
			return Reach{}, err
		}
		n := max(rs.Total, len(rs.Repos))
		if n == 0 {
			continue
		}
		r.Owners[login] += n
		for _, x := range rs.Repos {
			if named {
				names = append(names, x.FullName)
			}
		}
	}
	if len(inst.Installations) == 100 {
		r.More = true
	}
	r.Repos = keepNames(names)
	return r, nil
}

func keepNames(names []string) []string {
	sort.Strings(names)
	if len(names) > maxReachRepos {
		names = names[:maxReachRepos]
	}
	return names
}

// paddockUsed are the connections of acct that a paddock uses: chosen for
// a paddock, or for a project in one.
func (s *Service) paddockUsed(acct account) map[string]bool {
	used := map[string]bool{}
	for _, id := range acct.Paddocks {
		used[id] = true
	}
	for pid, id := range acct.Projects {
		if s.paddockOf(pid) != "" {
			used[id] = true
		}
	}
	return used
}

// UsedInPaddock reports whether a paddock uses the user's connection.
func (s *Service) UsedInPaddock(uid, id string) bool {
	return s.paddockUsed(s.current(uid))[id]
}

// refreshReach checks again where the user's connections used in
// paddocks reach, if not for reachEvery.
func (s *Service) refreshReach(ctx context.Context, uid string) {
	acct := s.current(uid)
	used := s.paddockUsed(acct)
	for _, c := range acct.Conns {
		if !used[c.ID] || c.Broken != "" {
			continue
		}
		if c.Reach != nil && s.cfg.Now().Sub(time.Unix(c.Reach.CheckedAt, 0)) < reachEvery {
			continue
		}
		if _, err := s.CheckReach(ctx, uid, c.ID); err != nil && !errors.Is(err, ErrDisconnected) {
			log.Printf("github: where %s's connection %s reaches: %v", uid, c.Login, err)
		}
	}
}

// ---- the owners of repositories ----

var (
	scpRemoteRe = regexp.MustCompile(`^[A-Za-z0-9._-]+@([A-Za-z0-9.-]+):/?([A-Za-z0-9](?:[A-Za-z0-9-]{0,38}))/[^/]+$`)
	repoNameRe  = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
)

// OwnerOf is the GitHub account that owns the repository at a git
// remote's URL, if it is on this GitHub (github.com): "acme" for
// https://github.com/acme/api.git or git@github.com:acme/api.git; "" for
// anything else.
func (s *Service) OwnerOf(remote string) string {
	// Host names only: an ssh:// remote may name a port of its own.
	host := "github.com"
	if u, err := url.Parse(s.cfg.Web); err == nil && u.Hostname() != "" {
		host = u.Hostname()
	}
	remote = strings.TrimSpace(remote)
	if m := scpRemoteRe.FindStringSubmatch(remote); m != nil {
		if strings.EqualFold(m[1], host) {
			return m[2]
		}
		return ""
	}
	u, err := url.Parse(remote)
	if err != nil || !strings.EqualFold(u.Hostname(), host) {
		return ""
	}
	switch u.Scheme {
	case "https", "http", "ssh", "git":
	default:
		return ""
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) != 2 || !loginRe.MatchString(parts[0]) || !repoNameRe.MatchString(strings.TrimSuffix(parts[1], ".git")) {
		return ""
	}
	return parts[0]
}
