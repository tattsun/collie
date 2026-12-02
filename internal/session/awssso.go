package session

import (
	"context"
	"errors"
	"log"
	"strings"
	"time"

	"github.com/tattsun/collie/internal/awssso"
	"github.com/tattsun/collie/internal/model"
)

// Claude Code on Amazon Bedrock with an account that signs in with AWS IAM
// Identity Center. The SSO tokens stay in Collie (package awssso); Claude
// Code gets the role's short-lived credentials through its
// awsCredentialExport setting, a command that asks Collie over the agent's
// tools socket (`collie aws-credentials`). Collie answers for the user and
// project the socket belongs to, with the account that user chose for that
// project: nothing in the request decides it.

// Notices for a session whose account can't get AWS credentials.
const (
	noticeAWSSignInEnded = "The AWS sign-in of this project's Claude account has ended, so the agent can't use Amazon Bedrock. Sign in again under Account → Agent accounts."
	noticeAWSSignedOut   = "This project's Claude account uses AWS SSO but is not signed in. Sign in under Account → Agent accounts."
	noticeAWSNoTools     = "This project's container was started before it could get AWS credentials from Collie. Collie restarts it once nothing else runs in it (other sessions, terminals); then send your message again."
)

// awsCredentialsMethod is the tools socket's method for the helper.
const awsCredentialsMethod = "collie/aws-credentials"

// AWSSSO hands out the role credentials of accounts that sign in with AWS
// SSO (nil without containers: the accounts live with them).
func (m *Manager) AWSSSO() *awssso.Broker { return m.aws }

// awsSignInNotice says why a session's agent can't get AWS credentials
// ("" when its account doesn't use SSO or is signed in).
func (m *Manager) awsSignInNotice(projectID, uid string) string {
	if m.sb == nil {
		return ""
	}
	_, st, ok := m.sb.SSOAccount(projectID, uid)
	if !ok {
		return ""
	}
	switch st.Status() {
	case awssso.StatusEnded:
		return noticeAWSSignInEnded
	case awssso.StatusSignedOut:
		return noticeAWSSignedOut
	}
	return ""
}

// awsClaudeSettings prepares a Claude agent whose account signs in with AWS
// SSO: the settings that make Claude Code ask Collie for credentials (nil
// when the account doesn't use SSO), or why it can't start.
func (m *Manager) awsClaudeSettings(p model.Project, uid, toolCmd string, toolArgs []string) (map[string]any, error) {
	if m.sb == nil {
		return nil, nil
	}
	if _, _, ok := m.sb.SSOAccount(p.ID, uid); !ok {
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

// awsCredentials answers the helper on a tools socket.
func (m *Manager) awsCredentials(sc toolScope) (map[string]any, error) {
	if m.sb == nil || m.aws == nil {
		return nil, errors.New("AWS SSO accounts need containers on this server")
	}
	if m.UserActive != nil && !m.UserActive(sc.uid) {
		return nil, errors.New("this user can no longer use Collie")
	}
	pid := sc.project
	if pid == "" {
		h, ok := m.homeOf(sc.uid)
		if !ok {
			return nil, errors.New("no Home")
		}
		pid = h.ID
	}
	p, ok := m.st.Project(pid)
	if !ok || !m.ProjectVisible(sc.uid, p) {
		return nil, errors.New("no such project")
	}
	a, _, ok := m.sb.SSOAccount(pid, sc.uid)
	if !ok {
		return nil, errors.New("this project's Claude account doesn't sign in with AWS SSO")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cr, err := m.aws.Credentials(ctx, sc.uid, a.ID)
	if err != nil {
		if !errors.Is(err, awssso.ErrSignIn) {
			log.Printf("aws sso: credentials for %s's account %s: %v", sc.uid, a.ID, err)
		}
		return nil, err
	}
	return cr.Export(), nil
}
