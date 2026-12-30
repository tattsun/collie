package sandbox

import (
	"cmp"
	"errors"
	"log"
	"os"
	"path/filepath"

	"github.com/tattsun/collie/internal/gitutil"
)

// A GitHub connection may have a commit name and email of its own, for
// where it is used. The profile's gitconfig is one file for all of the
// user's projects, so it can't have them: it includes a file of the
// project's GitHub folder instead (authorInclude), which only its
// container has mounted, and which syncGitHub rewrites whenever the
// connection, or the choice of one, changes. Git reads it at every
// command, so that also reaches what runs already.
//
// Not GIT_AUTHOR_* or GIT_CONFIG_* variables: those would win over a
// repository's own .git/config, and stay as they were in processes that
// run for days.

// authorFile is that file's name in the GitHub folder.
const authorFile = "gitconfig"

// authorInclude ends every ~/.gitconfig that Collie writes. Git passes
// over an include whose file isn't there.
const authorInclude = "# The commit name and email of the project's GitHub connection, if it has its own.\n" +
	"[include]\n\tpath = " + gitHubMount + "/" + authorFile + "\n"

// GitHubAuthors is a source of GitHub tokens (GitHubTokens) that knows the
// commit name and email of the connections, each "" for the profile's.
// Unlike the token, they are the connection's also while it doesn't work.
// With a source without it, commits are the profile's everywhere.
type GitHubAuthors interface {
	// AuthorForProject is for the connection the user's agents use in the
	// project.
	AuthorForProject(uid, projectID string) (name, email string)
	// AuthorForPaddockHome is for the one they chose for a paddock, which
	// their Home there uses.
	AuthorForPaddockHome(uid, paddock string) (name, email string)
}

// gitHubAuthor is the commit name and email of the connection that the
// user's processes in the project use, by the rules for its token
// (gitHubFor). None where a token of the user's, the project's or the
// paddock's own is used instead of the connection (GitHubVar), nor where
// no connection is ever used (a walled Home of the default paddock).
func (m *Manager) gitHubAuthor(projectID, userID string) (name, email string) {
	src, ok := m.gitHubSource().(GitHubAuthors)
	if !ok {
		return "", ""
	}
	if own, _ := m.GitHubVar(projectID, "", userID); own != "" {
		return "", ""
	}
	if !m.isWalled(projectID) {
		return src.AuthorForProject(userID, projectID)
	}
	if pd := m.paddock(projectID); pd != "" {
		return src.AuthorForPaddockHome(userID, pd)
	}
	return "", ""
}

// GitIdentityIn is who the user's agents commit as in the (isolated)
// project, unless a repository there says otherwise: as the GitHub
// connection they use there says, else as their profile does ("" if
// unset).
func (m *Manager) GitIdentityIn(projectID, userID string) (name, email string) {
	name, email = m.GitIdentity(userID)
	n, e := m.gitHubAuthor(projectID, userID)
	return cmp.Or(n, name), cmp.Or(e, email)
}

// writeAuthor writes the commit name and email of the connection used in
// the project into its GitHub folder, or takes them away when there are
// none (or they can't be written: commits are the profile's then). The
// caller holds the folder's lock.
func (m *Manager) writeAuthor(projectID, userID string) {
	dir := m.GitHubDir(projectID, userID)
	path := filepath.Join(dir, authorFile)
	config, err := gitutil.AuthorConfig(m.gitHubAuthor(projectID, userID))
	if err == nil && config != "" {
		if err = os.MkdirAll(dir, 0o700); err == nil {
			err = replaceFile(path, config)
		}
		if err == nil {
			return
		}
	}
	if err != nil {
		log.Printf("commit name and email for %s in %s: %v", userID, projectID, err)
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("commit name and email for %s in %s: %v", userID, projectID, err)
	}
}
