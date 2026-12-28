package session

import (
	"context"
	"errors"
	"log"
	"strings"
	"time"

	"github.com/tattsun/collie/internal/awssso"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
)

// Claude Code on Amazon Bedrock with an account that signs in to AWS from
// the browser (IAM Identity Center, or console credentials as `aws login`
// does). The sign-in's tokens stay in Collie (package awssso); Claude
// Code gets the role's short-lived credentials through its
// awsCredentialExport setting, a command that asks Collie over the agent's
// tools socket (`collie aws-credentials`). Collie answers for the user and
// project the socket belongs to, with the account that user chose for that
// project or its paddock: nothing in the request decides it.

// Notices for a session whose account can't get AWS credentials.
const (
	noticeAWSSignInEnded = "The AWS sign-in of this project's Claude account has ended, so the agent can't use Amazon Bedrock. Sign in again under Settings → Agent accounts."
	noticeAWSSignedOut   = "This project's Claude account signs in to AWS but is not signed in. Sign in under Settings → Agent accounts."
	noticeAWSNoTools     = "This project's container was started before it could get AWS credentials from Collie. Collie restarts it once nothing else runs in it (other sessions, terminals); then send your message again."
)

// awsCredentialsMethod is the tools socket's method for the helper.
const awsCredentialsMethod = "collie/aws-credentials"

// AWSSSO hands out the role credentials of accounts that sign in to AWS
// (nil without containers: the accounts live with them).
func (m *Manager) AWSSSO() *awssso.Broker { return m.aws }

// AWSElsewhere answers for Bedrock accounts whose AWS sign-in lives on
// another server: this one has a copy of the account (its settings, not
// its sign-in), and asks there for the role's credentials. A build that
// runs agents for another server's users sets one.
type AWSElsewhere interface {
	// Status is the sign-in's status there (awssso.Status*); ok is false
	// when the account doesn't sign in to AWS there either.
	Status(uid, accountID string) (status string, ok bool)
	// Credentials gets the role's credentials from there: an error
	// wrapping awssso.ErrSignIn when the account has to sign in (again).
	Credentials(ctx context.Context, uid, accountID string) (awssso.Credentials, error)
	// Remind has the account's owner told once that it needs a sign-in, as
	// awssso.Broker.Remind does.
	Remind(uid, accountID string)
}

// SetAWSElsewhere sets where the sign-ins of accounts copied from another
// server are (before the server serves).
func (m *Manager) SetAWSElsewhere(x AWSElsewhere) { m.awsFar = x }

// ssoAccount is the account the user's agents use in a project when it
// signs in to AWS, with its sign-in's status; far says the sign-in lives
// on another server (AWSElsewhere).
func (m *Manager) ssoAccount(projectID, uid string) (id, status string, far, ok bool) {
	if m.sb == nil {
		return "", "", false, false
	}
	if a, st, ok := m.sb.SSOAccount(projectID, uid); ok {
		return a.ID, st.Status(), false, true
	}
	if m.awsFar == nil {
		return "", "", false, false
	}
	a, ok := m.sb.ProjectAccount(projectID, uid)
	if !ok || a.Kind != sandbox.KindBedrock {
		return "", "", false, false
	}
	status, ok = m.awsFar.Status(uid, a.ID)
	if !ok {
		return "", "", false, false
	}
	return a.ID, status, true, true
}

// awsSignInNotice says why a session's agent can't get AWS credentials
// ("" when its account doesn't sign in to AWS or is signed in).
func (m *Manager) awsSignInNotice(projectID, uid string) string {
	_, status, _, ok := m.ssoAccount(projectID, uid)
	if !ok {
		return ""
	}
	switch status {
	case awssso.StatusEnded:
		return noticeAWSSignInEnded
	case awssso.StatusSignedOut:
		return noticeAWSSignedOut
	}
	return ""
}

// awsClaudeSettings prepares a Claude agent whose account signs in to AWS:
// the settings that make Claude Code ask Collie for credentials (nil when
// the account doesn't sign in), or why it can't start.
func (m *Manager) awsClaudeSettings(p model.Project, uid, toolCmd string, toolArgs []string) (map[string]any, error) {
	if _, _, _, ok := m.ssoAccount(p.ID, uid); !ok {
		return nil, nil
	}
	if note := m.awsSignInNotice(p.ID, uid); note != "" {
		return nil, errors.New(note)
	}
	if toolCmd == "" || len(toolArgs) < 2 {
		return nil, errors.New(noticeAWSNoTools)
	}
	// toolArgs is the bridge's: mcp-bridge SOCKET SESSION.
	return map[string]any{"awsCredentialExport": shellQuote(toolCmd) + " aws-credentials " + shellQuote(toolArgs[1])}, nil
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// renewForAWS reports whether the agent is to be restarted before the next
// message: a turn failed for want of AWS credentials, and the account is
// signed in again. Claude Code may keep a failed awsCredentialExport for
// up to an hour (a credential error from the API usually clears it), so
// a fresh process makes sure. Not while background tasks run, which would
// end with it.
func (r *Runtime) renewForAWS() bool {
	r.mu.Lock()
	stale := r.awsStale
	r.mu.Unlock()
	if !stale {
		return false
	}
	sess, ok := r.m.st.Session(r.id)
	if !ok || len(sess.Tasks) > 0 || r.m.awsSignInNotice(sess.ProjectID, sess.Owner) != "" {
		return false
	}
	r.mu.Lock()
	r.awsStale = false
	r.mu.Unlock()
	return true
}

// awsSecretPairs are the role credentials Collie handed out lately for the
// user's accounts that sign in to AWS, as variables for the redactor: their agents'
// output is masked of them like of the user's env values (redact.go).
func (m *Manager) awsSecretPairs(uid string) [][2]string {
	if m.aws == nil || uid == "" {
		return nil
	}
	var out [][2]string
	for _, c := range m.aws.Issued(uid) {
		out = append(out, [2]string{"AWS_ACCESS_KEY_ID", c.AccessKeyID},
			[2]string{"AWS_SECRET_ACCESS_KEY", c.SecretAccessKey}, [2]string{"AWS_SESSION_TOKEN", c.SessionToken})
	}
	return out
}

// remaskAWS has the user's running agents in a project (the container the
// credentials go to) mask them from now on. The redactor of a run is
// otherwise made when its agent starts, and credentials come later.
func (m *Manager) remaskAWS(uid, projectID string) {
	m.mu.Lock()
	rts := make(map[string]*Runtime, len(m.rts))
	for id, r := range m.rts {
		rts[id] = r
	}
	m.mu.Unlock()
	for id, r := range rts {
		s, ok := m.st.Session(id)
		if !ok || s.Owner != uid || s.ProjectID != projectID {
			continue
		}
		red := m.redactorFor(s) // reads files: not with r.mu held
		r.mu.Lock()
		if r.cur != nil {
			r.cur.red = red
		}
		r.mu.Unlock()
	}
}

// awsCredentials answers the helper on a tools socket.
func (m *Manager) awsCredentials(sc toolScope) (map[string]any, error) {
	if m.sb == nil || m.aws == nil {
		return nil, errors.New("accounts that sign in to AWS need containers on this server")
	}
	if m.UserActive != nil && !m.UserActive(sc.uid) {
		return nil, errors.New("this user can no longer use Collie")
	}
	pid := sc.project
	if pid == "" {
		h, ok := m.homeOf(sc.uid, sc.paddock)
		if !ok {
			return nil, errors.New("no Home")
		}
		pid = h.ID
	}
	p, ok := m.st.Project(pid)
	if !ok || !m.ProjectVisible(sc.uid, p) {
		return nil, errors.New("no such project")
	}
	id, _, far, ok := m.ssoAccount(pid, sc.uid)
	if !ok {
		return nil, errors.New("this project's Claude account doesn't sign in to AWS")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	var cr awssso.Credentials
	var err error
	if far {
		cr, err = m.awsFar.Credentials(ctx, sc.uid, id)
		if err == nil {
			m.aws.NoteIssued(sc.uid, id, cr) // masked here, where the agent runs
		}
	} else {
		cr, err = m.aws.Credentials(ctx, sc.uid, id)
	}
	if err != nil {
		if !errors.Is(err, awssso.ErrSignIn) {
			log.Printf("aws sign-in: credentials for %s's account %s: %v", sc.uid, id, err)
		}
		return nil, err
	}
	// Masked before the agent can print them.
	m.remaskAWS(sc.uid, pid)
	return cr.Export(), nil
}

// scheduleAWSSkipped is why a scheduled run of a Claude agent didn't start.
const scheduleAWSSkipped = "This project's Claude account needs an AWS sign-in. Sign in under Settings → Agent accounts."

// awsSkip reports whether a scheduled run is skipped for want of an AWS
// sign-in, and if so reminds the schedule's owner once (one push per ended
// sign-in, however many runs it skips).
func (m *Manager) awsSkip(sc model.Schedule) bool {
	if sc.Agent != "claude" || m.awsSignInNotice(sc.ProjectID, sc.Owner) == "" {
		return false
	}
	switch id, _, far, ok := m.ssoAccount(sc.ProjectID, sc.Owner); {
	case !ok:
	case far:
		m.awsFar.Remind(sc.Owner, id)
	case m.aws != nil:
		m.aws.Remind(sc.Owner, id)
	}
	return true
}

// watchAWS renews AWS sign-ins ahead of need, so that one that ended is
// noticed (and its owner told) within minutes, not when an agent next
// needs it, and warns before an expected end.
func (m *Manager) watchAWS() {
	t := time.NewTicker(m.aws.CheckEvery())
	defer t.Stop()
	stop := m.bg.stopped()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		select {
		case <-stop:
			cancel()
		case <-ctx.Done():
		}
	}()
	for {
		select {
		case <-t.C:
		case <-stop:
			return
		}
		m.aws.CheckAll(ctx)
	}
}
