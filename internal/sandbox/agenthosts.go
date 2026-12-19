package sandbox

import (
	"strings"
	"sync"
	"time"

	"github.com/tattsun/collie/internal/egress"
)

// What a container on an allowlist reaches besides its list and the
// agents' always-allowed services (egress.AgentHosts): what its user's
// accounts need.
func (m *Manager) extraHosts(projectID, uid string) []string {
	return append(m.bedrockHosts(projectID, uid), m.googleHosts(projectID, uid)...)
}

// googleHosts are egress.GoogleHosts for a container whose user's agents
// use Google there: Antigravity signed in (or with a Gemini API key) for
// the project's paddock, or Claude Code on Vertex AI. Google's front
// serves all of Google's services at each of those names, by what a
// request says inside the encryption (Cloud Storage, Apps Script…), so a
// tunnel to one reaches them all: no container gets them that doesn't
// need them. A walled Home that is off the internet gets them only while
// an Antigravity sign-in runs there (GoogleForSignIn): Antigravity can't
// run there otherwise.
func (m *Manager) googleHosts(projectID, uid string) []string {
	if m.signingIn(projectID, uid) {
		return egress.GoogleHosts
	}
	if m.isWalled(projectID) && !m.isOpen(projectID) {
		return nil
	}
	s := m.SignInsOf(projectID, uid)
	if _, ok := m.AntigravityLoginFor(s); ok {
		return egress.GoogleHosts
	}
	env := m.agentEnv(projectID, uid, nil)
	if env["GEMINI_API_KEY"] != "" || env["GOOGLE_API_KEY"] != "" {
		return egress.GoogleHosts
	}
	if v := strings.ToLower(env["CLAUDE_CODE_USE_VERTEX"]); v == "1" || v == "true" {
		return egress.GoogleHosts
	}
	return nil
}

// How long after an Antigravity sign-in starts in a container it may
// reach Google's sign-in (signing in takes the user a few minutes).
const googleSignInWindow = 15 * time.Minute

var signIns struct {
	sync.Mutex
	until map[string]time.Time // by project/user
}

// GoogleForSignIn lets the user's container for the project reach
// Google's names for a while: an Antigravity sign-in runs in it.
func (m *Manager) GoogleForSignIn(projectID, uid string) {
	signIns.Lock()
	defer signIns.Unlock()
	if signIns.until == nil {
		signIns.until = map[string]time.Time{}
	}
	now := time.Now()
	for k, t := range signIns.until {
		if now.After(t) {
			delete(signIns.until, k)
		}
	}
	signIns.until[m.cfg.DataDir+"\x00"+projectID+"/"+uid] = now.Add(googleSignInWindow)
}

func (m *Manager) signingIn(projectID, uid string) bool {
	signIns.Lock()
	defer signIns.Unlock()
	return time.Now().Before(signIns.until[m.cfg.DataDir+"\x00"+projectID+"/"+uid])
}

// browserPolicy is the managed policy of Chromium and Chrome (the
// browsers of the Playwright MCP, which uses Chrome for Testing, and of
// agents' own) in containers on an allowlist: no Encrypted Client Hello.
// Chromium offers a decoy one even where no site has ECH, and the proxy
// can't tell it from a real one, which hides where a tunnel goes; so it
// refuses both (egress), and without this Chromium couldn't reach a host
// on the list by name. (Its headless shell reads no policy: it can't.)
var browserPolicy = struct{ dir, name, content string }{
	"browser", "collie.json", `{"EncryptedClientHelloEnabled": false}` + "\n",
}

// browserPolicyMounts are where the browsers look for it.
var browserPolicyMounts = []string{
	"/etc/opt/chrome_for_testing/policies/managed",
	"/etc/opt/chrome/policies/managed",
	"/etc/chromium/policies/managed",
}

// browserPolicyArgs mount the browser policy, read-only and whole.
func (m *Manager) browserPolicyArgs() []string {
	var args []string
	for _, d := range browserPolicyMounts {
		args = append(args, "-v", m.walledPolicyDir(browserPolicy.dir)+":"+d+":ro")
	}
	return args
}

func (m *Manager) writeBrowserPolicy() error {
	walledPolicyMu.Lock()
	defer walledPolicyMu.Unlock()
	return writePolicyFile(m.walledPolicyDir(browserPolicy.dir), browserPolicy.name, browserPolicy.content)
}
