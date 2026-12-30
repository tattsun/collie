// Package app is the collie command: the server and its subcommands. The
// main package only calls Main, so other builds of Collie can start the
// same program with their own Options.
package app

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/tattsun/collie/docs"
	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/auth"
	"github.com/tattsun/collie/internal/awake"
	"github.com/tattsun/collie/internal/awssso"
	"github.com/tattsun/collie/internal/backup"
	"github.com/tattsun/collie/internal/cfaccess"
	supervisor "github.com/tattsun/collie/internal/desktop"
	"github.com/tattsun/collie/internal/egress"
	"github.com/tattsun/collie/internal/fsutil"
	"github.com/tattsun/collie/internal/github"
	"github.com/tattsun/collie/internal/gitutil"
	"github.com/tattsun/collie/internal/healthcheck"
	"github.com/tattsun/collie/internal/help"
	"github.com/tattsun/collie/internal/metrics"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/mountcheck"
	"github.com/tattsun/collie/internal/mountguard"
	"github.com/tattsun/collie/internal/netprobe"
	"github.com/tattsun/collie/internal/ops"
	"github.com/tattsun/collie/internal/pluginpin"
	"github.com/tattsun/collie/internal/preview"
	"github.com/tattsun/collie/internal/push"
	"github.com/tattsun/collie/internal/relnotes"
	"github.com/tattsun/collie/internal/sandbox"
	"github.com/tattsun/collie/internal/seal"
	"github.com/tattsun/collie/internal/server"
	"github.com/tattsun/collie/internal/session"
	"github.com/tattsun/collie/internal/store"
	"github.com/tattsun/collie/internal/term"
	"github.com/tattsun/collie/internal/update"
	"github.com/tattsun/collie/internal/version"
	"github.com/tattsun/collie/web"
	"golang.org/x/crypto/acme/autocert"
)

// defaultUpdateRepo is where releases (and so updates) come from.
const defaultUpdateRepo = "tattsun/collie"

// Options are what a build of Collie sets for itself. The zero value is the
// collie command in this repository.
type Options struct {
	// Update is where the build's updates come from. Unset fields mean this
	// repository's releases ("off" as Repo turns update checks off), the
	// release keys in internal/update/release.pub, the asset named by
	// update.AssetName and api.github.com. --update-repo and
	// COLLIE_UPDATE_REPO still choose the repository.
	Update update.Source
	// Web is the web UI the server serves (nil: the one built into this
	// binary).
	Web fs.FS
	// Extend, when set, runs once the server's parts exist and before it
	// serves. What it returns is added to the server; an error stops
	// Collie.
	Extend func(Parts) (Extension, error)
	// Docs are pages the build adds to Collie's docs, for its own
	// features: Help shows them next to the manual, and Home agents get
	// them with it (see help.Pages).
	Docs help.Pages
	// Notes are the release notes users are shown, in place of Collie's
	// own (docs/releases) when Notes.FS is set. Who read what is kept by
	// their versions' names (see relnotes.Source).
	Notes relnotes.Source
}

// Parts are the pieces of a starting server that Options.Extend gets.
type Parts struct {
	DataDir  string
	Store    *store.Store
	Sandbox  *sandbox.Manager
	Sessions *session.Manager
	Users    *auth.Store
	Audit    *audit.Log
	Push     *push.Service // nil: no Web Push
	// GitHub is the server's GitHub connections. A build may set where
	// Sessions' GitHub choices and Sandbox's GitHub tokens come from
	// itself (the server then keeps those), passing on to this what it
	// doesn't handle.
	GitHub *github.Service
	// Notify tells a user something on their devices and open pages (see
	// server.Notice). It does nothing until the server serves.
	Notify func(userID string, n server.Notice)
	// ServeAs serves a request as u's (see server.Server.ServeAs). It
	// answers 503 until the server serves.
	ServeAs func(w http.ResponseWriter, r *http.Request, u auth.User, confirmed bool)
	// NotifySession and NotifyComment tell users about sessions as the
	// server does (see server.Server.NotifySession): a build that sets
	// Sessions.Notify or NotifyComment itself passes on what it doesn't
	// handle. They do nothing until the server serves.
	NotifySession func(sess model.Session, project, event string)
	NotifyComment func(sess model.Session, project, by string, to map[string]string)
	// NotifySchedule is server.Server.NotifySchedule, likewise: a build
	// that sets Sessions.NotifySchedule passes on what it doesn't handle.
	NotifySchedule func(sc model.Schedule, project, event string)
	// PreviewDial and PreviewTouch are server.Server's, for previews of
	// this server's sessions from another one. They fail until the server
	// serves.
	PreviewDial  func(ctx context.Context, uid, sid string, port int) (net.Conn, error)
	PreviewTouch func(uid, sid string) error
	// PushTerms is server.Server.PushTerms, for Extension.Terms. It does
	// nothing until the server serves.
	PushTerms func(uid string)
	// PushClaudeMissing is server.Server.PushClaudeMissing, for a build
	// that changes users' account files itself, or for
	// Extension.ClaudeMissing. It does nothing until the server serves.
	PushClaudeMissing func(uids ...string)
	// PushCodex is server.Server.PushCodex, for a build that changes how
	// users' Codex logins stand itself. It does nothing until the server
	// serves.
	PushCodex func(uids ...string)
	// PushAgentAccounts is server.Server.PushAgentAccounts, for a build
	// that changes users' Antigravity or OpenCode sign-ins itself. It
	// does nothing until the server serves.
	PushAgentAccounts func(uids ...string)
	// Updater keeps the server up to date (see update.Updater.Pin).
	Updater *update.Updater
}

// errStarting is what Parts' calls into the server say before it serves.
var errStarting = errors.New("the server is starting")

// Collie's own GitHub connections know paddocks: a paddock's Home and its
// projects get the connection chosen there. (A build's own source that
// doesn't leaves paddocks without GitHub, and one without GitHubAuthors has
// the profile's name and email in every commit.)
var (
	_ sandbox.PaddockHomeTokens = (*github.Service)(nil)
	_ sandbox.GitHubAuthors     = (*github.Service)(nil)
	_ session.GitHubPaddocks    = (*github.Service)(nil)
)

// Extension is what Options.Extend adds to the server.
type Extension struct {
	Routes []server.Route                   // see server.Route
	State  func(u auth.User) map[string]any // see server.Options.State
	// Intercept, see server.Options.Intercept.
	Intercept func(w http.ResponseWriter, r *http.Request) bool
	// Preview, see server.Options.PreviewElsewhere.
	Preview server.PreviewElsewhere
	// Terms, see server.Options.TermsElsewhere.
	Terms func(uid string) []term.Info
	// ClaudeMissing, see server.Options.ClaudeMissingElsewhere.
	ClaudeMissing func(uid string) []string
	// Metrics, see server.Options.MetricsElsewhere.
	Metrics func(ctx context.Context, u auth.User, q server.MetricsQuery) []server.ServerMetrics
	// Close runs at shutdown, before the sessions stop.
	Close func()
}

// notes are the release notes the server shows.
func (o Options) notes() *relnotes.Notes {
	src := o.Notes
	if src.FS == nil {
		src = relnotes.Source{FS: docs.Releases()}
	}
	n, err := relnotes.Load(src)
	if err != nil {
		log.Printf("release notes: %v", err)
	}
	return n
}

func (o Options) web() fs.FS {
	if o.Web != nil {
		return o.Web
	}
	return web.FS()
}

// updateRepoDefault is the repository updates come from unless
// --update-repo or COLLIE_UPDATE_REPO says otherwise.
func (o Options) updateRepoDefault() string {
	if o.Update.Repo != "" {
		return o.Update.Repo
	}
	return defaultUpdateRepo
}

// updateSource is o.Update with its defaults filled in and repo, as chosen
// on the command line ("off" or "" turns update checks off), as the
// repository.
func (o Options) updateSource(repo string) update.Source {
	src := o.Update
	src.Repo = updateRepo(repo)
	if src.Keys == nil {
		src.Keys = update.Keys()
	}
	return src
}

func envInt(k string, def int) int {
	if n, err := strconv.Atoi(os.Getenv(k)); err == nil {
		return n
	}
	return def
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

// Main runs the collie command with os.Args. It returns only when the
// server shuts down, and exits the process for subcommands and errors.
func Main(o Options) {
	// Run by the Home agent (inside its container): connects the agent's MCP
	// stdio to Collie's tools socket.
	if (len(os.Args) == 3 || len(os.Args) == 4) && os.Args[1] == "mcp-bridge" {
		os.Exit(mcpBridge(os.Args[2], os.Args[3:]...))
	}
	// Claude Code's awsCredentialExport for an account that signs in with
	// AWS SSO (run in the agent's container): asks Collie, over the tools
	// socket, for the role's short-lived credentials.
	if len(os.Args) == 3 && os.Args[1] == "aws-credentials" {
		os.Exit(awsCredentials(os.Args[2], os.Stdout, os.Stderr))
	}
	// The main process of a container on a network allowlist: offers
	// Collie's proxy (its socket) on the container's loopback.
	if len(os.Args) == 4 && os.Args[1] == "net-bridge" {
		err := egress.Bridge(os.Args[2], os.Args[3])
		fmt.Fprintln(os.Stderr, "collie net-bridge:", err)
		os.Exit(1)
	}
	// The main process of a container that runs containers itself (Allow
	// containers inside): runs their health checks, which Podman leaves to
	// systemd, and on an allowlist also the net-bridge.
	if len(os.Args) > 1 && os.Args[1] == "healthchecks" {
		os.Exit(healthchecks(os.Args[2:]))
	}
	// Run by Podman inside such a container (a precreate hook) for every
	// container it creates: refuses mounts of what the agent has.
	if len(os.Args) > 1 && os.Args[1] == "mount-guard" {
		os.Exit(mountguard.Run(os.Stdin, os.Stdout, os.Stderr, sandbox.NestedDenied, sandbox.NestedAllowed))
	}
	// Run by Collie in a container (podman exec): carries Collie's
	// connections to the servers listening there (package preview).
	if len(os.Args) > 1 && os.Args[1] == "port-bridge" {
		os.Exit(portBridge(os.Args[2:]))
	}
	// Run by Collie in a throwaway container with the agents' network: is
	// the server's firewall there? (sandbox.CheckFirewall)
	if len(os.Args) > 1 && os.Args[1] == "net-probe" {
		os.Exit(netprobe.Main(os.Args[2:], os.Stdout))
	}
	// Run by Collie in a throwaway container with the agents' network:
	// pins Claude Code plugins to what their marketplaces list now
	// (sandbox/pins.go).
	if len(os.Args) == 2 && os.Args[1] == "plugin-pin" {
		os.Exit(pluginpin.Main(os.Stdin, os.Stdout, os.Stderr))
	}
	// Run by Collie inside an isolated project's container, in front of a
	// sealed session's agent: runs it in a view of the container without
	// what its other sessions left there (package seal). It runs itself
	// again, as its inner part, in the new namespaces.
	if len(os.Args) > 1 && seal.IsCommand(os.Args[1]) {
		os.Exit(seal.Main(os.Args[1:], os.Stderr))
	}
	// Run by Collie in a throwaway container, in front of its command:
	// does it have the folders Collie checked? (sandbox.RunOnce)
	if len(os.Args) > 1 && os.Args[1] == mountcheck.Command {
		os.Exit(mountcheck.Main(os.Args[2:], os.Stderr))
	}
	// Run by Collie inside an isolated project's container: the git
	// operations Collie needs on the project's files (gitutil.Helper).
	if len(os.Args) == 2 && os.Args[1] == "git-helper" {
		os.Exit(gitutil.ServeHelper(os.Stdin, os.Stdout))
	}
	if len(os.Args) > 1 && os.Args[1] == supervisor.Command {
		os.Exit(supervisor.Supervise(os.Args[2:]))
	}
	home, _ := os.UserHomeDir()
	if len(os.Args) > 1 && os.Args[1] == "update" {
		os.Exit(update.Main(os.Args[2:], update.Config{
			Source:  o.updateSource(env("COLLIE_UPDATE_REPO", o.updateRepoDefault())),
			DataDir: env("COLLIE_DATA", filepath.Join(home, ".collie")),
			Current: version.Version,
		}))
	}
	if len(os.Args) > 1 && os.Args[1] == "backup" {
		os.Exit(backupCmd(os.Args[2:], env("COLLIE_DATA", filepath.Join(home, ".collie"))))
	}
	// Subcommands for the server owner (run on the server, as Collie's user).
	if len(os.Args) > 1 && !strings.HasPrefix(os.Args[1], "-") {
		os.Exit(subcommand(os.Args[1], os.Args[2:]))
	}
	addr := flag.String("addr", env("COLLIE_ADDR", ":7878"), "listen address (e.g. 127.0.0.1:7878 behind `tailscale serve` or a reverse proxy; default with --domain: :443)")
	domain := flag.String("domain", os.Getenv("COLLIE_DOMAIN"), "serve HTTPS for this domain name with a certificate from Let's Encrypt (needs ports 443 and 80 reachable from the internet)")
	dataDir := flag.String("data", env("COLLIE_DATA", filepath.Join(home, ".collie")), "data directory")
	root := flag.String("root", env("COLLIE_ROOT", filepath.Join(home, "projects")), "directory where new projects are created")
	token := flag.String("token", os.Getenv("COLLIE_TOKEN"), "setup token for the first sign-in, before any passkey exists (default: generated once and stored in <data>/token)")
	noAuth := flag.Bool("no-auth", os.Getenv("COLLIE_NO_AUTH") == "1", "disable sign-in, for development on this machine only (needs a loopback --addr; requests through proxies are refused)")
	desktop := flag.Bool("desktop", os.Getenv("COLLIE_DESKTOP") == "1", "run for the desktop app: for one person, on this machine only (needs a loopback --addr), signed in with the setup token; passkeys, invitations and sign-in links are off, so the token keeps working; agents run on this machine, without containers")
	claudeBin := flag.String("claude", env("COLLIE_CLAUDE", "claude"), "Claude Code executable")
	codexBin := flag.String("codex", env("COLLIE_CODEX", "codex"), "Codex executable")
	agyBin := flag.String("agy", env("COLLIE_AGY", "agy"), "Antigravity CLI executable")
	openCodeBin := flag.String("opencode", env("COLLIE_OPENCODE", "opencode"), "OpenCode executable")
	podmanBin := flag.String("podman", env("COLLIE_PODMAN", "podman"), "Podman executable (for isolated projects)")
	ctrMemory, ctrCPUs, ctrPids := containerFlags(flag.CommandLine, os.Getenv, sandbox.MachineMemory(), runtime.NumCPU())
	_ = flag.Int("trusted-proxy-uid", 0, "deprecated and ignored: Tailscale identity no longer signs anyone in")
	idle := flag.Duration("idle-timeout", 30*time.Minute, "stop idle agent processes after this long (they resume on the next message; 0 = never)")
	showToken := flag.Bool("print-token", false, "print the access token and exit")
	loginURL := flag.Bool("login-url", false, "print sign-in links (containing the access token) and exit")
	buildImage := flag.Bool("build-image", false, "build (or update) the agent container images (Collie's and the admins' custom ones) and exit")
	prepareImage := flag.Bool("prepare-image", false, "build the agent container image if it is missing and exit (used by updates)")
	repo := flag.String("update-repo", env("COLLIE_UPDATE_REPO", o.updateRepoDefault()), "GitHub repository (owner/name) whose releases Collie updates to; \"off\" to disable")
	showVersion := flag.Bool("version", false, "print the version and exit")
	publicURL := flag.String("public-url", os.Getenv("COLLIE_PUBLIC_URL"), "URL users open (passkeys are bound to it; default: the host of the first registration)")
	previewAddr := flag.String("preview-addr", os.Getenv("COLLIE_PREVIEW_ADDR"), "listen address of the first preview port for the agents' servers (default: the port after --addr's, or :8443 with --domain; \"off\" turns previews off)")
	previewURL := flag.String("preview-url", os.Getenv("COLLIE_PREVIEW_URL"), "where users open previews, on other origins than Collie's: :PORT for other ports of Collie's own host name (e.g. :8443, :8443-8446 or :8443,10000; needed behind a reverse proxy or tailscale serve), or a wildcard such as https://*.example-preview.com, under a domain other than Collie's, for a host name of its own per project container")
	previewCount := flag.Int("preview-ports", envInt("COLLIE_PREVIEW_PORTS", 4), "how many preview ports, in a row from --preview-addr's: a browser can have one preview open on each")
	cfTeam := flag.String("cf-access-team-domain", os.Getenv("COLLIE_CF_ACCESS_TEAM_DOMAIN"), "behind Cloudflare Access: your team domain (<team>.cloudflareaccess.com); every request, previews included, must then carry a valid Access token for --cf-access-aud")
	cfAUD := flag.String("cf-access-aud", os.Getenv("COLLIE_CF_ACCESS_AUD"), "behind Cloudflare Access: the Application Audience (AUD) tag of the Access application in front of Collie (several separated by commas)")
	firewallCheck := flag.String("firewall-check", os.Getenv("COLLIE_FIREWALL_CHECK"), "check hourly that the firewall from deploy/setup-host.sh keeps agents off the instance metadata, LAN, tailnet and this server: \"enforce\" (isolated projects don't start while an agent could get through), \"warn\" (only tell admins) or \"off\" (default: enforce; warn with --no-auth; off in the desktop app)")
	flag.Usage = usage
	flag.Parse()
	if *showVersion {
		fmt.Println(version.Version)
		return
	}
	if *domain != "" {
		*domain = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(*domain), "."))
		if !addrSet() {
			*addr = ":443"
		}
		if *publicURL == "" {
			*publicURL = "https://" + *domain
		}
	}
	if *noAuth {
		// Without sign-in, whoever reaches Collie controls this server.
		if *domain != "" || !loopbackAddr(*addr) {
			log.Fatalf("--no-auth is only for development on this machine: use --addr 127.0.0.1:PORT (and no --domain)")
		}
	}
	if *desktop {
		if err := desktopCheck(*addr, *domain, *cfTeam, *noAuth); err != nil {
			log.Fatal(err)
		}
	}
	switch *firewallCheck {
	case "":
		*firewallCheck = server.FirewallEnforce
		if *noAuth {
			*firewallCheck = server.FirewallWarn
		}
	case server.FirewallEnforce, server.FirewallWarn, server.FirewallOff:
	default:
		log.Fatalf("--firewall-check: enforce, warn or off")
	}
	if *desktop {
		// No containers, so no agents' network to check: the agents are
		// you, on your own computer (on Linux in WSL, the check would run).
		*firewallCheck = server.FirewallOff
	}
	pv, err := previewSetup(*addr, *domain, *publicURL, *previewAddr, *previewURL, *previewCount, *noAuth || *desktop)
	if err != nil {
		log.Fatal(err)
	}
	access, err := accessSetup(*cfTeam, *cfAUD, *publicURL, *noAuth)
	if err != nil {
		log.Fatal(err)
	}

	st, err := store.Open(*dataDir)
	if err != nil {
		log.Fatalf("open data dir: %v", err)
	}
	if *token == "" {
		*token, err = loadToken(filepath.Join(*dataDir, "token"))
		if err != nil {
			log.Fatalf("token: %v", err)
		}
	}
	if *showToken {
		fmt.Println(*token)
		return
	}
	if *loginURL {
		ta, err := net.ResolveTCPAddr("tcp", *addr)
		if err != nil {
			log.Fatalf("addr: %v", err)
		}
		for _, u := range signInURLs(ta, *publicURL, *token, *noAuth, true) {
			fmt.Println(u)
		}
		return
	}
	absRoot, _ := filepath.Abs(*root)

	sb := sandbox.New(sandbox.Config{
		Podman: *podmanBin, DataDir: *dataDir, Memory: *ctrMemory, CPUs: *ctrCPUs, Pids: *ctrPids,
		// The desktop app has no containers, as on a Mac, also where
		// podman is installed (Linux in WSL): it is for one person, and its
		// Admin has no containers to manage.
		Off: *desktop,
	})
	if *desktop {
		log.Printf("note: in the desktop app, agents run directly on this machine")
	} else if !sandbox.Supported() {
		log.Printf("note: isolated projects need Linux for now — agents run directly on this machine (%s)", runtime.GOOS)
	} else if !sb.Available() {
		log.Printf("note: podman not found — new projects will run agents directly on this host")
	} else if !sb.LimitsSupported() {
		log.Printf("warning: no systemd user session — memory/CPU/process limits for isolated projects are NOT enforced (run `loginctl enable-linger %s` and start collie as a user service)", os.Getenv("USER"))
	}
	if *buildImage || *prepareImage {
		if *desktop {
			log.Fatal("the desktop app has no containers")
		}
		if !sandbox.Supported() {
			log.Fatalf("isolated projects need Linux for now (this is %s)", runtime.GOOS)
		}
		if !sb.Available() {
			log.Fatal("podman is not installed")
		}
		build := sb.BuildSync
		if *prepareImage {
			build = sb.BuildIfMissing
		} else {
			log.Printf("building %s …", sb.Status().Image)
		}
		if err := build(os.Stderr); err != nil {
			log.Fatal(err)
		}
		return
	}
	users, err := auth.Open(*dataDir)
	if err != nil {
		log.Fatalf("users: %v", err)
	}
	if *desktop && users.PasskeysExist() {
		// Their owners sign in with them, and the setup token no longer
		// does: this is a server's data.
		log.Fatalf("--desktop: %s has passkeys, so it is the data of a Collie that people sign in to with them; give the desktop app a --data of its own", *dataDir)
	}
	auditLog, err := audit.Open(*dataDir)
	if err != nil {
		log.Fatalf("audit log: %v", err)
	}
	owner, err := users.EnsureBootstrapAdmin(os.Getenv("USER"))
	if err != nil {
		log.Fatalf("users: %v", err)
	}
	if ou, ok := users.User(owner); ok {
		_ = sb.SeedPersonal(ou.ID, ou.Name, ou.DisplayName)
	}
	hub := session.NewHub()
	mgr := session.NewManager(session.Config{
		ClaudeBin: *claudeBin, CodexBin: *codexBin, AgyBin: *agyBin, OpenCodeBin: *openCodeBin,
		ProjectRoot: absRoot, IdleTimeout: *idle, HostOwner: owner,
	}, st, hub, sb)
	mgr.SetAccess(users)
	notes := o.notes()
	helpDocs := help.New(docs.FS(), o.Docs, help.Pages{Dir: relnotes.PagesDir, FS: notes.Pages()})
	mgr.SetHelp(helpDocs)
	terms := term.NewManager()
	podman := ""
	if sb.Available() {
		podman = *podmanBin
	}
	updCfg := update.Config{
		Source: o.updateSource(*repo), DataDir: *dataDir, Current: version.Version, Podman: podman,
		// What a restart would interrupt: agents at work (or asking something
		// in the last day) and terminals in use in the last half hour.
		Busy: func() int {
			return mgr.BusySessions(24*time.Hour) + terms.Active(30*time.Minute) + mgr.PreviewsInUse(10*time.Minute)
		},
	}
	if *desktop {
		// `collie desktop` runs it, and installs updates (internal/desktop).
		if pipe := supervisor.Pipe(); pipe != nil {
			updCfg.Unit = "desktop"
			updCfg.Launch = func(args []string) error { return supervisor.Request(pipe, args) }
		} else {
			updCfg.NoApply = "Collie installs updates itself when the desktop app runs it (`collie desktop`)"
		}
		// The Mac doesn't go to sleep on its own while agents work. (The
		// Windows app keeps Windows awake itself: see desktopAwake.)
		go awake.Run(context.Background(), mgr.AtWork, 15*time.Second)
	}
	upd := update.New(updCfg)
	// COLLIE_GITHUB_URL / COLLIE_GITHUB_API_URL: a stand-in GitHub, for testing.
	// The server hands it to the sandbox, which asks it for each project's
	// token and is told when they change.
	gh := github.New(github.Config{DataDir: *dataDir, UserDir: sb.UserDir, Changed: sb.SyncGitHub, PaddockOf: mgr.ProjectPaddock, PaddockFits: mgr.PaddockGitHubFits,
		Active: func(uid string) bool { u, ok := users.User(uid); return ok && !u.Disabled },
		Web:    os.Getenv("COLLIE_GITHUB_URL"), API: os.Getenv("COLLIE_GITHUB_API_URL")})
	// Free disk space: admins are warned at 85%; at 95% nothing new starts.
	disk := &ops.DiskWatch{Paths: []string{*dataDir, absRoot, sandbox.StoragePath()}}
	disk.Check()
	mgr.DiskFull = disk.FullErr
	// /healthz: what must work for Collie to do its job. (Other parts, such
	// as a firewall self-check, add theirs with ops.RegisterCheck.)
	ops.RegisterCheck("disk", func(context.Context) error { return disk.FullErr() })
	ops.RegisterCheck("data", func(context.Context) error {
		if err := st.SaveError(); err != nil {
			return err
		}
		f, err := os.CreateTemp(*dataDir, ".healthz-*")
		if err != nil {
			return err
		}
		f.Close()
		return os.Remove(f.Name())
	})
	if sb.Available() {
		ops.RegisterCheck("podman", sb.Ping)
	}
	go func() {
		for {
			time.Sleep(time.Minute)
			disk.Check()
		}
	}()
	// How loaded the server is and how much Collie is used (#/metrics),
	// kept across restarts.
	sampler := metrics.New(metrics.Config{File: filepath.Join(*dataDir, "metrics.json"), Disk: disk,
		Usage: func() metrics.Usage {
			u := metrics.Usage{People: len(mgr.Hub().Users())}
			for _, a := range mgr.ActivityByOwner() {
				u.Working += a.Working
				u.Waiting += a.Waiting
			}
			return u
		},
		Containers: func() (int, bool) {
			if !sb.Available() {
				return 0, false // (no containers to count: no chart)
			}
			by, err := sb.RunningByUser()
			if err != nil {
				return 0, false // (a gap, not a drop to none)
			}
			n := 0
			for _, c := range by {
				n += c
			}
			return n, true
		}})
	go sampler.Run()
	pushSvc, err := push.Open(*dataDir)
	if err != nil {
		log.Printf("notifications while Collie is closed are off: %v", err)
	}
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatalf("listen: %v", err)
	}
	// The preview ports: as many of them in a row as can be had.
	var plns []net.Listener
	var previewPorts []int
	if pv.addr != "" {
		host, first, _ := net.SplitHostPort(pv.addr)
		base, _ := strconv.Atoi(first)
		for i := range pv.n {
			a := net.JoinHostPort(host, strconv.Itoa(base+i))
			l, err := net.Listen("tcp", a)
			if err != nil {
				// If Tailscale or a proxy forwards a port to this one, whatever
				// listens here instead is served on Collie's name, and browsers
				// send it Collie's cookies.
				log.Printf("warning: previews of the agents' servers get %d port(s), not %d: %v. "+
					"Free that port, or lower --preview-ports and the ports your Tailscale or proxy forwards.", i, pv.n, err)
				break
			}
			plns = append(plns, l)
			previewPorts = append(previewPorts, l.Addr().(*net.TCPAddr).Port)
		}
		if len(plns) == 0 {
			pv.url = "off"
		}
		if pv.public != nil {
			pv.public = pv.public[:len(plns)]
		}
	}
	ownPorts := append([]int{ln.Addr().(*net.TCPAddr).Port}, previewPorts...)
	if *domain != "" {
		ownPorts = append(ownPorts, 80)
	}
	var ext Extension
	var notify atomic.Pointer[server.Server]
	if o.Extend != nil {
		ext, err = o.Extend(Parts{DataDir: *dataDir, Store: st, Sandbox: sb, Sessions: mgr, Users: users, Audit: auditLog, Push: pushSvc, GitHub: gh, Updater: upd,
			Notify: func(uid string, n server.Notice) {
				if s := notify.Load(); s != nil {
					s.Notify(uid, n)
				}
			},
			ServeAs: func(w http.ResponseWriter, r *http.Request, u auth.User, confirmed bool) {
				if s := notify.Load(); s != nil {
					s.ServeAs(w, r, u, confirmed)
					return
				}
				http.Error(w, "starting", http.StatusServiceUnavailable)
			},
			NotifySession: func(sess model.Session, project, event string) {
				if s := notify.Load(); s != nil {
					s.NotifySession(sess, project, event)
				}
			},
			NotifyComment: func(sess model.Session, project, by string, to map[string]string) {
				if s := notify.Load(); s != nil {
					s.NotifyComment(sess, project, by, to)
				}
			},
			NotifySchedule: func(sc model.Schedule, project, event string) {
				if s := notify.Load(); s != nil {
					s.NotifySchedule(sc, project, event)
				}
			},
			PreviewDial: func(ctx context.Context, uid, sid string, port int) (net.Conn, error) {
				if s := notify.Load(); s != nil {
					return s.PreviewDial(ctx, uid, sid, port)
				}
				return nil, errStarting
			},
			PreviewTouch: func(uid, sid string) error {
				if s := notify.Load(); s != nil {
					return s.PreviewTouch(uid, sid)
				}
				return errStarting
			},
			PushTerms: func(uid string) {
				if s := notify.Load(); s != nil {
					s.PushTerms(uid)
				}
			},
			PushClaudeMissing: func(uids ...string) {
				if s := notify.Load(); s != nil {
					s.PushClaudeMissing(uids...)
				}
			},
			PushCodex: func(uids ...string) {
				if s := notify.Load(); s != nil {
					s.PushCodex(uids...)
				}
			},
			PushAgentAccounts: func(uids ...string) {
				if s := notify.Load(); s != nil {
					s.PushAgentAccounts(uids...)
				}
			}})
		if err != nil {
			log.Fatalf("extend: %v", err)
		}
	}
	readNotes, err := relnotes.Open(*dataDir, notes, time.Now())
	if err != nil {
		log.Printf("release notes: %v", err)
	}
	notesAPI := readNotes.Handler(server.Current)
	routes := append(slices.Clip(ext.Routes),
		server.Route{Pattern: "GET /api/release-notes", Handler: notesAPI},
		server.Route{Pattern: "POST /api/release-notes/read", Handler: notesAPI})
	srv := server.New(mgr, terms, users, server.Options{Token: *token, NoAuth: *noAuth, Desktop: *desktop, Web: o.web(),
		PublicURL: *publicURL, Owner: owner, Updater: upd, Push: pushSvc, GitHub: gh,
		PreviewURL: pv.url, PreviewPorts: previewPorts, PreviewPublic: pv.public, OwnPorts: ownPorts, Access: access, Disk: disk, Audit: auditLog,
		Routes: routes, State: ext.State, Intercept: ext.Intercept, PreviewElsewhere: ext.Preview, TermsElsewhere: ext.Terms, ClaudeMissingElsewhere: ext.ClaudeMissing, Help: helpDocs,
		Metrics: sampler, MetricsElsewhere: ext.Metrics})
	notify.Store(srv)
	// Now that the server and a build's parts hear of it (a build's also
	// pass on to the server).
	mgr.ReportRestart()
	mgr.StartSchedules()
	go gh.Run(context.Background(), 10*time.Minute) // once the server has handed it to the sandbox
	// Before serving: every request reads the firewall check's state.
	srv.StartFirewallCheck(*firewallCheck)
	if o.web() == nil {
		log.Printf("warning: web UI is not built (run `mise run build`); only the API is available")
	}

	var handler http.Handler = srv.Handler()
	if pv.wild != "" {
		// The containers' own preview names, on Collie's HTTPS port.
		handler = byHost{suffix: pv.wild, match: srv.PreviewHandler(0), other: handler}
	}
	hs := &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 64 << 10}
	var phs []*http.Server
	for i := range plns {
		phs = append(phs, &http.Server{Handler: srv.PreviewHandler(i), ReadHeaderTimeout: 10 * time.Second,
			IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 64 << 10})
	}
	var certs *autocert.Manager
	if *domain != "" {
		certs = &autocert.Manager{
			Prompt: autocert.AcceptTOS,
			HostPolicy: func(_ context.Context, host string) error {
				// Collie's name, and the preview names of containers in use.
				if strings.EqualFold(host, *domain) || srv.PreviewHost(host) {
					return nil
				}
				return fmt.Errorf("acme/autocert: host %q not configured", host)
			},
			Cache: autocert.DirCache(filepath.Join(*dataDir, "acme")),
		}
		for _, s := range append([]*http.Server{hs}, phs...) {
			s.TLSConfig = certs.TLSConfig()
			s.TLSConfig.MinVersion = tls.VersionTLS12
			// HTTP/1.1 only: the terminal, live updates and dev servers' hot
			// reload are WebSockets.
			var http1 http.Protocols
			http1.SetHTTP1(true)
			s.Protocols = &http1
			// Scanners probe every public address; their failed handshakes are noise.
			s.ErrorLog = log.New(quietHandshakes{}, "", log.LstdFlags)
		}
	}

	// The token is only shown on an interactive terminal, never written to a
	// persistent log (e.g. the systemd journal).
	interactive := isTerminal(os.Stderr)
	log.Printf("collie %s listening on %s", version.Version, ln.Addr())
	if users.PasskeysExist() {
		for _, u := range signInURLs(ln.Addr().(*net.TCPAddr), *publicURL, "", true, false) {
			log.Printf("  open: %s", u)
		}
		log.Printf("  sign in with a passkey (lost them? run `collie link` on the server)")
	} else {
		for _, u := range signInURLs(ln.Addr().(*net.TCPAddr), *publicURL, *token, *noAuth, interactive) {
			log.Printf("  open: %s", u)
		}
		switch {
		case *desktop:
			log.Printf("  the desktop app signs in with the setup token in %s", filepath.Join(*dataDir, "token"))
		case !interactive && !*noAuth:
			log.Printf("  sign in with the token from `collie --print-token` (or get links with `collie --login-url`), then add a passkey")
		}
	}
	log.Printf("projects root: %s · data: %s", absRoot, *dataDir)
	if certs == nil && !loopbackAddr(*addr) && !strings.HasPrefix(*publicURL, "https://") {
		// Fine for trying Collie out on your own network; for a team, keep
		// it off the network and put HTTPS in front (docs/setup.md).
		log.Printf("note: serving plain HTTP on %s, reachable from the network. For people other than you, use --domain, "+
			"or --addr 127.0.0.1:PORT (or your tailnet address) behind tailscale serve or your reverse proxy, and keep that port closed", ln.Addr())
	}
	if access != nil {
		log.Printf("only requests through Cloudflare Access are served (team %s, application %s)",
			strings.TrimPrefix(access.Issuer(), "https://"), strings.Join(access.Audiences(), ", "))
		go func() {
			if err := access.Prefetch(context.Background()); err != nil {
				log.Printf("warning: %v; requests are refused until the keys can be fetched", err)
			}
		}()
	}
	switch {
	case pv.url == "off":
	case len(plns) > 0 && pv.url != "":
		log.Printf("previews of the agents' servers: %s, %d port(s) (served from %s)", pv.url, len(plns), plns[0].Addr())
	case len(plns) > 0:
		log.Printf("previews of the agents' servers: ports %d-%d of the address Collie is opened at", previewPorts[0], previewPorts[len(previewPorts)-1])
	case pv.wild != "":
		log.Printf("previews of the agents' servers: %s", pv.url)
	}

	serve := func(hs *http.Server, ln net.Listener) {
		var err error
		if certs != nil {
			err = hs.ServeTLS(ln, "", "")
		} else {
			err = hs.Serve(ln)
		}
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("serve: %v", err)
		}
	}
	go serve(hs, ln)
	for i, h := range phs {
		go serve(h, plns[i])
	}
	if certs != nil {
		go serveHTTPRedirect(certs)
	}
	// Up and serving: an update waiting for this version to start can finish.
	if err := update.MarkRunning(*dataDir, version.Version); err != nil {
		log.Printf("update marker: %v", err)
	}
	// Says so if the previous run didn't end with a clean shutdown.
	if err := ops.MarkStarted(*dataDir, version.Version); err != nil {
		log.Printf("run marker: %v", err)
	}
	upd.Start()
	go func() {
		sb.PruneImages()
		sb.BuildStale() // e.g. a custom image whose build failed while this version was being prepared
	}()

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	<-sig
	log.Printf("shutting down…")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	_ = hs.Shutdown(ctx)
	for _, h := range phs {
		_ = h.Shutdown(ctx)
	}
	cancel()
	terms.CloseAll()
	if ext.Close != nil {
		ext.Close()
	}
	mgr.Shutdown()
	users.Flush()
	if err := sampler.Save(); err != nil {
		log.Printf("metrics: save: %v", err)
	}
	ops.MarkStopped(*dataDir)
}

// accessSetup makes the Cloudflare Access check from the flags (nil when
// they aren't given).
func accessSetup(team, aud, publicURL string, noAuth bool) (*cfaccess.Verifier, error) {
	if team == "" && aud == "" {
		return nil, nil
	}
	if team == "" || aud == "" {
		return nil, errors.New("behind Cloudflare Access, give both --cf-access-team-domain and --cf-access-aud")
	}
	if noAuth {
		return nil, errors.New("--no-auth is for development on this machine, not behind Cloudflare Access")
	}
	if u, err := url.Parse(publicURL); err != nil || u.Scheme != "https" || u.Host == "" {
		// Passkeys are bound to it, and Cloudflare serves HTTPS.
		return nil, errors.New("behind Cloudflare Access, give --public-url https://… (the address people open)")
	}
	return cfaccess.New(team, strings.Split(aud, ","))
}

// addrSet reports whether --addr / COLLIE_ADDR was given.
func addrSet() bool {
	set := os.Getenv("COLLIE_ADDR") != ""
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "addr" {
			set = true
		}
	})
	return set
}

// desktopCheck refuses --desktop with what would let anyone but this
// machine reach Collie: the setup token stays the way in there.
func desktopCheck(addr, domain, cfTeam string, noAuth bool) error {
	switch {
	case noAuth:
		return errors.New("--desktop signs you in with the setup token: leave out --no-auth")
	case domain != "" || cfTeam != "" || !loopbackAddr(addr):
		return errors.New("--desktop is for this machine only: use --addr 127.0.0.1:PORT, and no --domain or Cloudflare Access")
	}
	return nil
}

// loopbackAddr reports whether a listen address only accepts connections
// from this machine.
func loopbackAddr(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// previewConf is where previews of the agents' servers are served.
type previewConf struct {
	// addr is the first preview port's listener ("": none); the others
	// follow on the next ports, n in all.
	addr string
	n    int
	url  string // for server.Options.PreviewURL
	// public are the ports browsers use, one per listener (nil: the
	// listeners' own).
	public []int
	// wild is the host name suffix of per-container preview names served
	// on Collie's main (HTTPS) listener (--domain), e.g. ".example-preview.com".
	wild string
}

// maxPreviewPorts bounds --preview-ports.
const maxPreviewPorts = 16

// previewSetup works out the preview origins from the flags. Previews get
// a few ports next to Collie's by default (with --domain: from 8443), which
// works the same on a LAN, over Tailscale and on a domain, with the same
// certificate; each port is an origin, and a browser can have one preview
// open on each. A wildcard --preview-url (https://*.example-preview.com)
// gives every container a host name, and so an origin, of its own. One
// other host name for previews is refused: the browser wouldn't send
// Collie's cookie there, which is how previews on Collie's name check that
// a link is opened by the browser it was made for (see package preview).
func previewSetup(addr, domain, publicURL, pAddr, pURL string, n int, local bool) (previewConf, error) {
	if pAddr == "off" || pURL == "off" {
		return previewConf{url: "off"}, nil
	}
	if n < 1 || n > maxPreviewPorts {
		return previewConf{}, fmt.Errorf("--preview-ports %d: give 1 to %d", n, maxPreviewPorts)
	}
	c := previewConf{addr: pAddr, url: pURL, n: n}
	bad := fmt.Errorf("--preview-url %q: give :PORT (other ports of Collie's own name, e.g. :8443, :8443-8446 or :8443,10000), "+
		"a URL on Collie's own name with a port of its own, or a wildcard such as https://*.example-preview.com", pURL)
	own, ownPort := domain, ""
	if domain != "" {
		ownPort = "443"
	} else if pu, err := url.Parse(publicURL); err == nil && pu.Host != "" {
		own, ownPort = strings.ToLower(pu.Hostname()), pu.Port()
		if ownPort == "" {
			ownPort = map[string]string{"https": "443", "http": "80"}[pu.Scheme]
		}
	}
	switch {
	case strings.HasPrefix(pURL, ":"):
		ports, err := parsePorts(pURL[1:])
		if err != nil {
			return c, bad
		}
		c.url = ":"
		if c.public, err = followOn(ports, n); err != nil {
			return c, bad
		}
		c.n = len(c.public)
	case pURL != "":
		u, err := url.Parse(pURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.User != nil {
			return c, bad
		}
		c.url = u.Scheme + "://" + strings.ToLower(u.Host)
		name := strings.ToLower(u.Hostname())
		if suffix, ok := strings.CutPrefix(name, "*"); ok {
			if !strings.HasPrefix(suffix, ".") || strings.Contains(suffix[1:], "*") || strings.Count(suffix, ".") < 2 {
				return c, bad
			}
			if own != "" && (strings.HasSuffix(own, suffix) || own == suffix[1:]) {
				// Collie's own name would be one of the previews', or their parent.
				return c, fmt.Errorf("--preview-url %q: the preview names must not include Collie's own (%s); use names under another domain", pURL, own)
			}
			c.n = 1 // an origin per container already
			if domain != "" && u.Scheme == "https" && (u.Port() == "" || u.Port() == "443") {
				// On Collie's own HTTPS port, by name: no listener of their
				// own unless asked for one.
				c.wild = suffix
				if pAddr == "" {
					c.n = 0
					return c, nil
				}
			}
			break
		}
		// Collie's own name, on ports of its own.
		port, _ := strconv.Atoi(u.Port())
		if !strings.EqualFold(name, own) || port == 0 || u.Port() == ownPort {
			return c, bad
		}
		if c.public, err = followOn([]int{port}, n); err != nil {
			return c, bad
		}
	}
	if c.addr == "" {
		c.addr = nextPort(addr)
		if domain != "" {
			c.addr = ":8443"
		}
	}
	_, first, err := net.SplitHostPort(c.addr)
	base, _ := strconv.Atoi(first)
	if err != nil || base < 0 || base+c.n-1 > 65535 {
		return c, fmt.Errorf("--preview-addr %q: no room for %d ports there", c.addr, c.n)
	}
	if base == 0 && c.n > 1 {
		return c, fmt.Errorf("--preview-addr %q: give a port (the next %d ports are used too)", c.addr, c.n-1)
	}
	if domain != "" && c.url == "" {
		c.url = "https://" + net.JoinHostPort(domain, first)
	}
	if local && !loopbackAddr(c.addr) {
		return c, fmt.Errorf("with --no-auth or --desktop, --preview-addr must be a loopback address too")
	}
	return c, nil
}

// parsePorts reads "8443", "8443-8446" or "8443,10000".
func parsePorts(v string) ([]int, error) {
	var out []int
	for _, part := range strings.Split(v, ",") {
		a, b, isRange := strings.Cut(part, "-")
		lo, err := strconv.Atoi(strings.TrimSpace(a))
		if err != nil {
			return nil, err
		}
		hi := lo
		if isRange {
			if hi, err = strconv.Atoi(strings.TrimSpace(b)); err != nil {
				return nil, err
			}
		}
		if lo < 1 || hi > 65535 || hi < lo || len(out)+hi-lo+1 > maxPreviewPorts {
			return nil, errors.New("bad ports")
		}
		for p := lo; p <= hi; p++ {
			out = append(out, p)
		}
	}
	return out, nil
}

// followOn turns one port into n consecutive ones; a list is kept as it is.
func followOn(ports []int, n int) ([]int, error) {
	if len(ports) != 1 {
		return ports, nil
	}
	if ports[0]+n-1 > 65535 {
		return nil, errors.New("bad ports")
	}
	out := make([]int, n)
	for i := range out {
		out[i] = ports[0] + i
	}
	return out, nil
}

// nextPort is the listen address with the port after addr's.
func nextPort(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return ""
	}
	n, err := strconv.Atoi(port)
	if err != nil || n <= 0 || n >= 65535 {
		return net.JoinHostPort(host, "0")
	}
	return net.JoinHostPort(host, strconv.Itoa(n+1))
}

// byHost sends requests for host names ending in suffix to their own
// handler.
type byHost struct {
	suffix       string
	match, other http.Handler
}

func (b byHost) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := r.Host
	if hn, _, err := net.SplitHostPort(h); err == nil {
		h = hn
	}
	if strings.HasSuffix(strings.ToLower(h), b.suffix) {
		b.match.ServeHTTP(w, r)
		return
	}
	b.other.ServeHTTP(w, r)
}

// portBridge is `collie port-bridge [--skip PORT]…`.
func portBridge(args []string) int {
	f := preview.Filter{UID: -1}
	for i := 0; i < len(args); i++ {
		n := 0
		if args[i] == "--skip" && i+1 < len(args) {
			n, _ = strconv.Atoi(args[i+1])
			i++
		}
		if !preview.ValidPort(n) {
			fmt.Fprintln(os.Stderr, "usage: collie port-bridge [--skip PORT]…")
			return 2
		}
		f.SkipPorts = append(f.SkipPorts, n)
	}
	if err := preview.ServeStdio(f); err != nil {
		fmt.Fprintln(os.Stderr, "collie port-bridge:", err)
		return 1
	}
	return 0
}

// healthchecks is `collie healthchecks [net-bridge SOCK ADDR]`, the main
// process of a container with Allow containers inside. It doesn't end by
// itself.
func healthchecks(args []string) int {
	switch {
	case len(args) == 0:
		healthcheck.Run(context.Background())
		return 0
	case len(args) == 3 && args[0] == "net-bridge":
		go healthcheck.Run(context.Background())
		err := egress.Bridge(args[1], args[2])
		fmt.Fprintln(os.Stderr, "collie net-bridge:", err)
		return 1
	}
	fmt.Fprintln(os.Stderr, "usage: collie healthchecks [net-bridge SOCK ADDR]")
	return 2
}

// quietHandshakes drops "TLS handshake error" lines from the server log.
type quietHandshakes struct{}

func (quietHandshakes) Write(p []byte) (int, error) {
	if strings.Contains(string(p), "TLS handshake error") {
		return len(p), nil
	}
	return os.Stderr.Write(p)
}

// serveHTTPRedirect answers plain HTTP on port 80 for --domain: Let's
// Encrypt's HTTP challenge, and a redirect to HTTPS for everything else.
// The certificate also works without it (through the TLS challenge on 443).
func serveHTTPRedirect(m *autocert.Manager) {
	hs := &http.Server{Addr: ":80", Handler: m.HTTPHandler(nil), ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout: time.Minute, MaxHeaderBytes: 16 << 10}
	if err := hs.ListenAndServe(); err != nil {
		log.Printf("note: no HTTP→HTTPS redirect on port 80 (%v); open Collie with https://", err)
	}
}

func updateRepo(s string) string {
	if s == "off" || s == "none" {
		return ""
	}
	return s
}

func loadToken(path string) (string, error) {
	if b, err := os.ReadFile(path); err == nil {
		if t := strings.TrimSpace(string(b)); t != "" {
			return t, nil
		}
	}
	var b [18]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	t := hex.EncodeToString(b[:])
	return t, fsutil.WriteFile(path, []byte(t+"\n"), 0o600)
}

// containerFlags defines on fs the flags of the server's default limits
// for project containers: a flag's value, else its COLLIE_CONTAINER_*
// variable (getenv), else what suits a machine with memory bytes and cpus
// CPUs. An admin's default (Settings → Containers and storage) and a
// project's own come before them (see sandbox.Limits).
func containerFlags(fs *flag.FlagSet, getenv func(string) string, memory int64, cpus int) (*string, *string, *int) {
	or := func(k, def string) string {
		if v := getenv(k); v != "" {
			return v
		}
		return def
	}
	return fs.String("container-memory", or("COLLIE_CONTAINER_MEMORY", defaultMemory(memory)), "default memory limit per project container, unless an admin sets one under Settings → Containers and storage → Default limits per container (default: half of the server's memory beyond 2 GB, from 2 to 6 GB)"),
		fs.String("container-cpus", or("COLLIE_CONTAINER_CPUS", defaultCPUs(cpus)), "default CPU limit per project container, unless an admin sets one under Settings → Containers and storage → Default limits per container (default: half of the server's CPUs)"),
		fs.Int("container-pids", 4096, "default process limit per project container, unless an admin sets one under Settings → Containers and storage → Default limits per container")
}

// defaultMemory is a project container's memory limit unless set: half of
// what the server has beyond 2 GB for itself, from 2 to 6 GB (4 GB when
// the server's memory is unknown). A server's other limit, on everything
// Collie's user runs together, comes from setup-host.sh.
func defaultMemory(total int64) string {
	const gib = 1 << 30
	if total <= 0 {
		return "4g"
	}
	m := min(max((total-2*gib)/2, 2*gib), 6*gib)
	return fmt.Sprintf("%dm", m>>20/512*512)
}

// defaultCPUs gives each project container half of a machine's cpus (at
// least 1).
func defaultCPUs(cpus int) string {
	return fmt.Sprint(max(cpus/2, 1))
}

func isTerminal(f *os.File) bool {
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

// signInURLs lists the URLs the server can be reached on, optionally with the
// setup token (opening such a link signs the device in).
func signInURLs(a *net.TCPAddr, publicURL, token string, noAuth, withToken bool) []string {
	q := "/"
	if withToken && !noAuth {
		q = "/?token=" + token
	}
	if publicURL != "" {
		return []string{strings.TrimSuffix(publicURL, "/") + q}
	}
	var hosts []string
	if a.IP == nil || a.IP.IsUnspecified() {
		ifaces, _ := net.InterfaceAddrs()
		for _, ia := range ifaces {
			ipn, ok := ia.(*net.IPNet)
			if !ok || ipn.IP.To4() == nil || ipn.IP.IsLoopback() {
				continue
			}
			hosts = append(hosts, ipn.IP.String())
		}
		hosts = append(hosts, "127.0.0.1")
	} else {
		hosts = append(hosts, a.IP.String())
	}
	var out []string
	for _, h := range hosts {
		tag := ""
		if ip := net.ParseIP(h); ip != nil && isTailscale(ip) {
			tag = "  ← tailscale"
		}
		out = append(out, "http://"+net.JoinHostPort(h, fmt.Sprint(a.Port))+q+tag)
	}
	return out
}

// isTailscale reports whether ip is in the CGNAT range Tailscale uses.
func isTailscale(ip net.IP) bool {
	_, cgnat, _ := net.ParseCIDR("100.64.0.0/10")
	return cgnat.Contains(ip)
}

func usage() {
	fmt.Fprintf(os.Stderr, `Usage:
  collie [flags]                 run the server
  collie desktop [flags]         run it for the desktop app: started again if it stops, updates installed (implies --desktop)
  collie link [--user NAME]      print a one-time link to add a passkey (recovery)
  collie users                   list users
  collie make-admin NAME         make a user an admin
  collie disable NAME            disable a user (signs them out, stops their agents and terminals)
  collie enable NAME             enable a disabled user again
  collie reset-passkeys --yes    forget every passkey and sign-in (to move Collie to a new address)
  collie update                  show the running and the latest release
  collie update --rollback       go back to the version before the last update (see docs/setup.md)
  collie backup DIR              copy Collie's state files into a new folder in DIR (see docs/operations.md)

Flags:
`)
	flag.PrintDefaults()
}

// subcommand implements the owner's recovery tools. They edit
// <data>/auth.json directly (under its file lock); a running server picks
// the change up immediately.
func subcommand(name string, args []string) int {
	home, _ := os.UserHomeDir()
	fs := flag.NewFlagSet(name, flag.ExitOnError)
	dataDir := fs.String("data", env("COLLIE_DATA", filepath.Join(home, ".collie")), "data directory")
	user := fs.String("user", "", "user name (default: the first admin)")
	yes := fs.Bool("yes", false, "confirm (reset-passkeys)")
	_ = fs.Parse(args)
	users, err := auth.Open(*dataDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	switch name {
	case "users":
		for _, u := range users.Users() {
			role := "member"
			if u.Admin {
				role = "admin"
			}
			if u.Disabled {
				role += ", disabled"
			}
			fmt.Printf("%-20s %-24s %-16s %d passkey(s)\n", u.Name, u.DisplayName, role, len(u.Passkeys))
		}
		return 0
	case "link":
		var target auth.User
		if *user != "" {
			u, ok := users.UserByName(*user)
			if !ok {
				fmt.Fprintf(os.Stderr, "no user %q\n", *user)
				return 1
			}
			target = u
		} else {
			for _, u := range users.Users() {
				if u.Admin && !u.Disabled {
					target = u
					break
				}
			}
		}
		if target.ID == "" {
			fmt.Fprintln(os.Stderr, "no users yet: start the server first")
			return 1
		}
		secret, err := users.CreateInvite(auth.Invite{UserID: target.ID, Note: "cli recovery", Kind: auth.KindServer}, auth.LinkTTL)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		cliRecord(*dataDir, audit.Entry{Action: audit.RecoveryLink, Scope: audit.ScopeUsers, User: target.ID, UserName: target.Name})
		_, origin := users.RP()
		if origin == "" {
			origin = "https://<your collie address>"
		}
		fmt.Printf("Open within %d minutes to add a passkey for %s:\n\n  %s/?invite=%s\n\n", int(auth.LinkTTL.Minutes()), target.Name, origin, secret)
		return 0
	case "make-admin":
		if fs.NArg() != 1 {
			fmt.Fprintln(os.Stderr, "usage: collie make-admin NAME")
			return 2
		}
		u, ok := users.UserByName(fs.Arg(0))
		if !ok {
			fmt.Fprintf(os.Stderr, "no user %q\n", fs.Arg(0))
			return 1
		}
		yes := true
		if _, err := users.UpdateUser(u.ID, nil, &yes, nil); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		if !u.Admin {
			cliEvent("user.admin_granted", "Made "+u.Name+" an admin", u)
			cliRecord(*dataDir, audit.Entry{Action: audit.UserAdmin, Scope: audit.ScopeUsers, User: u.ID, UserName: u.Name,
				Detail: map[string]any{"admin": true}})
		}
		fmt.Printf("%s is now an admin\n", u.Name)
		return 0
	case "disable", "enable":
		// For when the web UI can't be reached. A running server notices
		// within seconds and stops the user's agents, terminals and
		// containers, and signs them out everywhere.
		if fs.NArg() != 1 {
			fmt.Fprintf(os.Stderr, "usage: collie %s NAME\n", name)
			return 2
		}
		u, ok := users.UserByName(fs.Arg(0))
		if !ok {
			fmt.Fprintf(os.Stderr, "no user %q\n", fs.Arg(0))
			return 1
		}
		off := name == "disable"
		if _, err := users.UpdateUser(u.ID, nil, nil, &off); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		switch {
		case off && !u.Disabled:
			cliEvent("user.disabled", "Disabled "+u.Name, u)
			cliRecord(*dataDir, audit.Entry{Action: audit.UserDisable, Scope: audit.ScopeUsers, User: u.ID, UserName: u.Name})
		case !off && u.Disabled:
			cliEvent("user.enabled", "Enabled "+u.Name, u)
			cliRecord(*dataDir, audit.Entry{Action: audit.UserEnable, Scope: audit.ScopeUsers, User: u.ID, UserName: u.Name})
		}
		if off {
			fmt.Printf("%s is disabled: signed out everywhere, and a running Collie stops their agents and terminals within a few seconds\n", u.Name)
		} else {
			fmt.Printf("%s is enabled\n", u.Name)
		}
		return 0
	case "reset-passkeys":
		// Passkeys only work on the address they were created on.
		if !*yes {
			fmt.Fprintln(os.Stderr, "This removes every user's passkeys and signs everyone out, so Collie can move to a new address.\n"+
				"Until you create a new passkey, the setup token (`collie --print-token`) signs in as the first admin.\n"+
				"Run again with --yes to do it.")
			return 1
		}
		if err := users.ResetRP(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		cliRecord(*dataDir, audit.Entry{Action: audit.PasskeysReset, Scope: audit.ScopeUsers})
		fmt.Println("Done. Open Collie at its new address, sign in with the setup token (`collie --print-token`) and create your passkey right away.\n" +
			"Then give everyone else a link to add theirs: Settings → Users, in each one's row.")
		return 0
	}
	usage()
	return 2
}

// cliRecord puts what a command run on the server did in the audit log.
func cliRecord(dataDir string, e audit.Entry) {
	al, err := audit.Open(dataDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "audit log:", err)
		return
	}
	e.Via, e.ActorName = "cli", os.Getenv("USER")
	al.Record(e)
}

// awsCredentials prints the credentials Collie hands out on the tools
// socket sock, in the shape awsCredentialExport and credential_process
// read.
func awsCredentials(sock string, stdout, stderr io.Writer) int {
	fail := func(msg string) int {
		fmt.Fprintln(stderr, "collie aws-credentials:", msg)
		return 1
	}
	c, err := net.DialTimeout("unix", sock, 10*time.Second)
	if err != nil {
		return fail(err.Error())
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(2 * time.Minute))
	if _, err := io.WriteString(c, `{"jsonrpc":"2.0","id":1,"method":"collie/aws-credentials"}`+"\n"); err != nil {
		return fail(err.Error())
	}
	line, err := bufio.NewReader(io.LimitReader(c, 64<<10)).ReadBytes('\n')
	if err != nil && len(line) == 0 {
		return fail("no answer from Collie: " + err.Error())
	}
	var resp struct {
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(line, &resp); err != nil {
		return fail("unreadable answer from Collie")
	}
	if resp.Error != nil {
		return fail(resp.Error.Message)
	}
	if _, err := awssso.ParseExport(resp.Result); err != nil {
		return fail("Collie sent no credentials")
	}
	_, _ = stdout.Write(append(resp.Result, '\n'))
	return 0
}

// backupCmd is `collie backup [--data DIR] DEST`.
func backupCmd(args []string, defaultData string) int {
	fs := flag.NewFlagSet("backup", flag.ExitOnError)
	dataDir := fs.String("data", defaultData, "data directory")
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: collie backup [--data DIR] DEST\n\nCopies Collie's state files into a new folder in DEST, also while Collie runs.")
		fs.PrintDefaults()
	}
	_ = fs.Parse(args)
	if fs.NArg() != 1 {
		fs.Usage()
		return 2
	}
	out, n, err := backup.Run(*dataDir, fs.Arg(0), time.Now())
	if err != nil {
		fmt.Fprintln(os.Stderr, "collie backup:", err)
		if out != "" {
			fmt.Fprintf(os.Stderr, "(the incomplete copy is in %s)\n", out)
		}
		return 1
	}
	fmt.Printf("Copied Collie's state files (%s) to %s\n\nNot included; back these up with the file system or a disk snapshot:\n", ops.FormatBytes(uint64(n)), out)
	for _, s := range backup.Skipped {
		fmt.Printf("  %-40s %s\n", s.Path, s.Why)
	}
	fmt.Println("  the projects' folders (--root, default ~/projects)")
	return 0
}

// cliEvent reports a change made with a subcommand, as the web UI's are
// (package ops), marked as made on the command line.
func cliEvent(kind, text string, u auth.User) {
	ops.Emit(ops.Event{Kind: kind, Text: text, Attrs: map[string]any{"user": u.Name, "user_id": u.ID, "via": "cli"}})
}

// mcpBridge copies stdin to the Unix socket and the socket to stdout until
// Collie's side is done (it finishes after the agent closes stdin). Given
// a session, it first tells Collie which session's agent it serves.
func mcpBridge(sock string, session ...string) int {
	c, err := net.Dial("unix", sock)
	if err != nil {
		fmt.Fprintln(os.Stderr, "collie mcp-bridge:", err)
		return 1
	}
	defer c.Close()
	if len(session) > 0 && session[0] != "" {
		hello, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": "collie/session", "params": map[string]string{"id": session[0]}})
		if _, err := c.Write(append(hello, '\n')); err != nil {
			fmt.Fprintln(os.Stderr, "collie mcp-bridge:", err)
			return 1
		}
	}
	go func() {
		_, _ = io.Copy(c, os.Stdin)
		if uc, ok := c.(*net.UnixConn); ok {
			_ = uc.CloseWrite()
		}
	}()
	_, _ = io.Copy(os.Stdout, c)
	return 0
}
