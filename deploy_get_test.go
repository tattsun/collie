package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// deploy/get.sh, the quick installer: these run its functions (the script
// sourced, as tests do), with its files in a temporary folder and the
// system's commands stubbed. A real install needs root and systemd.

// getHarness is prepended to each test's code. $T is the folder; out
// writes a result to $T/out, and stubs log their calls to $T/log.
const getHarness = `set -euo pipefail
source deploy/get.sh
T=$1
init_state
conf=$T/install.conf lowports_conf=$T/60-collie.conf tunnel_unit=$T/collie-tunnel.service
tunnel_token_file=$T/collie-tunnel.token dns_file=$T/dns firewall_json=$T/firewall.json
out() { printf '%s\n' "$*" >> "$T/out"; }
log() { printf '%s\n' "$*" >> "$T/log"; }
systemctl() {
  log "systemctl $*"
  case $1 in
    is-enabled) [[ -e $T/tunnel-enabled ]] ;;
    is-active) return 1 ;;
  esac
}
getent() { return 2; }
sysctl() { log "sysctl $*"; }
ufw() {
  log "ufw $*"
  if [[ "$*" == "show added" ]]; then
    echo "Added user rules (see 'ufw status' for running firewall):"
    cat "$T/ufw" 2>/dev/null || echo "(None)"
  fi
}
firewall-cmd() { log "firewall-cmd $*"; [[ $1 != --state ]] || [[ -e $T/firewalld ]]; }
tok=eyJhIjoiMTIzNDU2Nzg5MDEyMzQ1Njc4OTAxMjM0NTY3ODkwMTIiLCJ0IjoieCJ9
`

type getRun struct {
	out, log, output string
	err              error
}

func runGet(t *testing.T, dir, code, stdin string) getRun {
	t.Helper()
	cmd := exec.Command("bash", "-c", getHarness+code, "bash", dir)
	cmd.Stdin = strings.NewReader(stdin)
	b, err := cmd.CombinedOutput()
	o, _ := os.ReadFile(filepath.Join(dir, "out"))
	l, _ := os.ReadFile(filepath.Join(dir, "log"))
	_ = os.Remove(filepath.Join(dir, "out"))
	_ = os.Remove(filepath.Join(dir, "log"))
	return getRun{out: strings.TrimRight(string(o), "\n"), log: string(l), output: string(b), err: err}
}

func mustGet(t *testing.T, dir, code, stdin string) getRun {
	t.Helper()
	r := runGet(t, dir, code, stdin)
	if r.err != nil {
		t.Fatalf("%v\n%s", r.err, r.output)
	}
	return r
}

// A run again offers what the last one chose; secrets never go there.
func TestGetSavesAnswers(t *testing.T) {
	needBash4(t)
	dir := t.TempDir()
	mustGet(t, dir, `
s_mode=cloudflare s_url=https://collie.example.com s_cf_team=team.cloudflareaccess.com s_cf_aud=abc,def
s_preview='https://*.preview.example.com' s_memory=12G s_version=v0.7.2
s_allow=(192.168.1.20/32 10.9.0.0/16) s_dns=(1.1.1.1 2606:4700::1111) added=("ufw allow 80/tcp" "firewalld port 8443-8446/tcp")
save_settings`, "")
	conf := filepath.Join(dir, "install.conf")
	st, err := os.Stat(conf)
	if err != nil || st.Mode().Perm() != 0o644 {
		t.Fatalf("install.conf: %v %v", st, err)
	}
	b, _ := os.ReadFile(conf)
	if strings.Contains(string(b), "eyJ") {
		t.Errorf("the tunnel token went into install.conf:\n%s", b)
	}
	r := mustGet(t, dir, `load_settings
out "$s_mode|$s_url|$s_cf_team|$s_cf_aud|$s_preview|$s_memory|$s_version"
out "${s_allow[*]}|${s_dns[*]}"
out "${added[0]}|${added[1]}"`, "")
	want := "cloudflare|https://collie.example.com|team.cloudflareaccess.com|abc,def|https://*.preview.example.com|12G|v0.7.2\n" +
		"192.168.1.20/32 10.9.0.0/16|1.1.1.1 2606:4700::1111\n" +
		"ufw allow 80/tcp|firewalld port 8443-8446/tcp"
	if r.out != want {
		t.Errorf("loaded:\n%s\nwant:\n%s", r.out, want)
	}

	// What isn't valid is left out (it never reaches a command line).
	writeFiles(t, dir, map[string]string{"install.conf": "mode=evil\nurl=https://collie.example.com\nallow=10.0.0.0/33\n" +
		"allow=10.1.0.0/16\nadded=ufw allow 22/tcp; rm -rf /\nadded=firewalld service https\npreview_url=https://*.x\n"})
	r = mustGet(t, dir, `load_settings; out "$s_mode|$s_url|${s_allow[*]}|${added[*]}|$s_preview"`, "")
	if r.out != "|https://collie.example.com|10.1.0.0/16|firewalld service https|" {
		t.Errorf("loaded %q", r.out)
	}
	if !strings.Contains(r.output, "left out what isn't valid: mode allow added preview_url") {
		t.Errorf("no warning about the invalid lines:\n%s", r.output)
	}

	// A file others could write isn't used.
	_ = os.Chmod(conf, 0o664)
	r = mustGet(t, dir, `load_settings; out "[$s_url]"`, "")
	if r.out != "[]" || !strings.Contains(r.output, "isn't a file only root can write") {
		t.Errorf("used a group-writable install.conf: %q\n%s", r.out, r.output)
	}
}

// On a server installed before install.conf, --allow and --dns come from
// setup-host.sh's own record of them.
func TestGetTakesOverSetupHostOptions(t *testing.T) {
	needBash4(t)
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"dns":           "1.1.1.1\n9.9.9.9\n",
		"firewall.json": `{"version":2,"dns":["1.1.1.1"],"allow":["192.168.1.20/32","10.9.0.0/16"]}` + "\n",
	})
	r := mustGet(t, dir, `load_settings; use_saved; out "${allow_list[*]}|${dns_list[*]}|$(kept_options)"`, "")
	if r.out != "192.168.1.20/32 10.9.0.0/16|1.1.1.1 9.9.9.9|--allow 192.168.1.20/32 --allow 10.9.0.0/16 --dns 1.1.1.1 --dns 9.9.9.9" {
		t.Errorf("got %q", r.out)
	}
	// Options given again replace them; - drops them.
	r = mustGet(t, dir, `parse_args --allow 10.0.0.5 --dns - --memory-max 8G; load_settings; use_saved
out "${allow_list[*]}|${dns_list[*]}|$memory|[$(kept_options)]"`, "")
	if r.out != "10.0.0.5||8G|[]" {
		t.Errorf("got %q", r.out)
	}
	// --fresh starts over.
	r = mustGet(t, dir, `parse_args --fresh; load_settings; use_saved; out "[${allow_list[*]}|${dns_list[*]}]"`, "")
	if r.out != "[|]" {
		t.Errorf("--fresh kept %q", r.out)
	}
}

const savedCloudflare = `printf '%s\n' mode=cloudflare url=https://collie.example.com cf_team=team.cloudflareaccess.com cf_aud=abc \
  'preview_url=https://*.example-preview.com' version=v0.7.2 > "$conf"
printf '%s' "$tok" > "$tunnel_token_file"
load_settings; use_saved
`

func TestGetRerunOffersTheLastAnswers(t *testing.T) {
	needBash4(t)
	result := `out "$mode|$cf_url|$cf_team|$cf_aud|$preview_url|[$token]"`
	cases := []struct {
		name, code, stdin, want string
	}{
		// The menu, the address, team domain, AUD tag, token, previews.
		{"Enter keeps each", "interactive=1; choose", "\n\n\n\n\n\n",
			"cloudflare|https://collie.example.com|team.cloudflareaccess.com|abc|https://*.example-preview.com|[]"},
		{"- drops the previews", "interactive=1; choose", "\n\n\n\n\n-\n",
			"cloudflare|https://collie.example.com|team.cloudflareaccess.com|abc||[]"},
		{"new answers", "interactive=1; choose", "5\nhttps://c2.example.com\nother\nxyz\n\nhttps://*.p2-preview.com\n",
			"cloudflare|https://c2.example.com|other.cloudflareaccess.com|xyz|https://*.p2-preview.com|[]"},
		{"--yes without a terminal", "interactive=0 assume_yes=1; choose", "",
			"cloudflare|https://collie.example.com|team.cloudflareaccess.com|abc|https://*.example-preview.com|[]"},
		{"--yes with a terminal asks nothing", "interactive=1 assume_yes=1; choose", "",
			"cloudflare|https://collie.example.com|team.cloudflareaccess.com|abc|https://*.example-preview.com|[]"},
		{"an option still wins", "interactive=0 assume_yes=1; parse_args --cf-access-aud new --preview-url -; choose", "",
			"cloudflare|https://collie.example.com|team.cloudflareaccess.com|new||[]"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := mustGet(t, t.TempDir(), savedCloudflare+c.code+"\n"+result, c.stdin)
			if r.out != c.want {
				t.Errorf("got  %s\nwant %s\n%s", r.out, c.want, r.output)
			}
		})
	}

	t.Run("another way", func(t *testing.T) {
		dir := t.TempDir()
		// Tailscale: no address or preview questions; the address stays
		// noted for a switch back, and is the default of the next way.
		r := mustGet(t, dir, savedCloudflare+`interactive=1; choose; out "$mode|$preview_url|$def_url"`, "1\n")
		if r.out != "serve||https://collie.example.com" {
			t.Errorf("got %q", r.out)
		}
		r = mustGet(t, dir, savedCloudflare+`interactive=1; choose; out "$mode|$domain|$preview_url"`, "3\n\n\n")
		if r.out != "domain|collie.example.com|" {
			t.Errorf("got %q\n%s", r.out, r.output)
		}
	})

	t.Run("previews per way", func(t *testing.T) {
		dir := t.TempDir()
		// Asked for the reverse proxy too, and names under Collie's own are refused.
		r := mustGet(t, dir, `interactive=1; parse_args --proxy https://collie.example.com; choose; out "$preview_url"`,
			"https://*.example.com\n:8443\n")
		if r.out != ":8443" || !strings.Contains(r.output, "which must not cover collie.example.com") {
			t.Errorf("got %q\n%s", r.out, r.output)
		}
		r = mustGet(t, dir, `interactive=1; parse_args --domain collie.example.com; choose; out "[$preview_url]"`, "\n")
		if r.out != "[]" || !strings.Contains(r.output, "ports 8443-8446 of Collie's") {
			t.Errorf("got %q\n%s", r.out, r.output)
		}
		r = runGet(t, dir, `interactive=0; parse_args --cloudflare https://collie.example.com --cf-access-team-domain t --cf-access-aud a --preview-url :8443
printf '%s' "$tok" > "$tunnel_token_file"; choose`, "")
		if r.err == nil || !strings.Contains(r.output, "behind Cloudflare Tunnel, give names of their own") {
			t.Errorf("took ports behind Cloudflare:\n%s", r.output)
		}
	})

	t.Run("names under Collie's own domain", func(t *testing.T) {
		dir := t.TempDir()
		// The menu, the address, team domain, AUD tag and token kept.
		cf, keep := savedCloudflare+`interactive=1; choose; out "$preview_url"`, "\n\n\n\n\n"
		// Said why, and asked again unless taken anyway.
		r := mustGet(t, dir, cf, keep+"https://*.preview.example.com\n\nhttps://*.example-preview.com\n")
		if r.out != "https://*.example-preview.com" || !strings.Contains(r.output, "Advanced Certificate") ||
			!strings.Contains(r.output, "under example.com, Collie's own domain") {
			t.Errorf("got %q\n%s", r.out, r.output)
		}
		r = mustGet(t, dir, cf, keep+"https://*.preview.example.com\ny\n")
		if r.out != "https://*.preview.example.com" {
			t.Errorf("taken anyway: got %q\n%s", r.out, r.output)
		}
		r = mustGet(t, dir, cf, keep+"\n")
		if r.out != "https://*.example-preview.com" || strings.Contains(r.output, "Collie's own domain") {
			t.Errorf("a domain of their own: got %q\n%s", r.out, r.output)
		}
		// Elsewhere, only the cookies; given as an option, a warning.
		r = mustGet(t, dir, `interactive=1; parse_args --domain collie.example.com; choose; out "$preview_url"`,
			"https://*.preview.example.com\ny\n")
		if r.out != "https://*.preview.example.com" || !strings.Contains(r.output, "could set cookies") ||
			strings.Contains(r.output, "Advanced Certificate") {
			t.Errorf("own domain: got %q\n%s", r.out, r.output)
		}
		r = mustGet(t, dir, `interactive=0; parse_args --domain collie.example.com --preview-url 'https://*.preview.example.com'; choose; out "$preview_url"`, "")
		if r.out != "https://*.preview.example.com" || !strings.Contains(r.output, "warning: the preview names are under Collie's own domain") {
			t.Errorf("as an option: got %q\n%s", r.out, r.output)
		}
	})
}

func TestGetPreviewNear(t *testing.T) {
	needBash4(t)
	cases := []struct {
		url, host string
		near      bool
	}{
		{"https://*.preview.example.com", "collie.example.com", true},
		{"https://*.Preview.Example.com", "COLLIE.example.com", true},
		{"https://*.preview.example.com", "example.com", true},
		{"https://*.example-preview.com", "collie.example.com", false},
		{"https://*.example-preview.com", "example.com", false},
		{"https://*.notexample.com", "collie.example.com", false},
		{"https://*.p.other.com", "collie.example.com", false},
		{":8443", "collie.example.com", false},
		{"", "collie.example.com", false},
		{"https://*.preview.example.com", "", false},
	}
	dir := t.TempDir()
	var code strings.Builder
	for _, c := range cases {
		code.WriteString("if preview_near '" + c.url + "' '" + c.host + "'; then out y; else out n; fi\n")
	}
	r := mustGet(t, dir, code.String(), "")
	got := strings.Split(r.out, "\n")
	for i, c := range cases {
		if i >= len(got) || (got[i] == "y") != c.near {
			t.Errorf("preview_near %q %q: want %v", c.url, c.host, c.near)
		}
	}
}

func TestGetPreviewURLs(t *testing.T) {
	needBash4(t)
	cases := []struct {
		mode, url, host string
		ok              bool
	}{
		{"domain", "", "collie.example.com", true},
		{"domain", "off", "collie.example.com", true},
		{"domain", "https://*.example-preview.com", "collie.example.com", true},
		{"domain", "https://*.example.com", "collie.example.com", false},
		{"domain", "https://*.collie.example.com", "collie.example.com", false},
		{"proxy", ":8443", "collie.example.com", true},
		{"proxy", ":8443-8446", "collie.example.com", true},
		{"proxy", ":8443,10000", "collie.example.com", true},
		{"proxy", "8443", "collie.example.com", false},
		{"proxy", "https://preview.example.com", "collie.example.com", false},
		{"cloudflare", ":8443", "collie.example.com", false},
		{"cloudflare", "https://*.preview.example.com", "collie.example.com", true},
		{"cloudflare", "https://*.Preview.Example.com", "COLLIE.example.com", true},
		{"cloudflare", "https://*.com", "collie.example.com", false},
		{"cloudflare", "https://*.preview.example.com; rm", "collie.example.com", false},
	}
	dir := t.TempDir()
	var code strings.Builder
	for _, c := range cases {
		code.WriteString("if valid_preview '" + c.mode + "' '" + c.url + "' '" + c.host + "'; then out y; else out n; fi\n")
	}
	r := mustGet(t, dir, code.String(), "")
	got := strings.Split(r.out, "\n")
	for i, c := range cases {
		if i >= len(got) || (got[i] == "y") != c.ok {
			t.Errorf("valid_preview %s %q %s: want %v", c.mode, c.url, c.host, c.ok)
		}
	}
}

// Switching to another way offers to take down what the old one set up,
// and only what the installer made.
func TestGetUndoesTheOldWay(t *testing.T) {
	needBash4(t)
	setup := `printf '%s\n' mode=domain url=https://collie.example.com 'added=ufw allow 80/tcp' 'added=ufw allow 443/tcp' \
  'added=firewalld port 8443-8446/tcp' > "$conf"
echo 'net.ipv4.ip_unprivileged_port_start = 80' > "$lowports_conf"
printf '# Managed by collie deploy/setup-host.sh --cloudflared.\n[Unit]\n' > "$tunnel_unit"
touch "$T/tunnel-enabled"
load_settings; use_saved; interactive=0; assume_yes=1
`
	plan := `choose; out "$undo_tunnel$undo_lowports$undo_rules"`
	for _, c := range []struct{ name, code, want string }{
		{"to Tailscale", "parse_args --serve", "111"},
		// (the proxy may serve on those ports itself)
		{"to a reverse proxy", "parse_args --proxy https://collie.example.com", "110"},
		{"staying", "parse_args --domain collie.example.com", "100"},
		{"someone else's tunnel unit", "echo '[Unit]' > \"$tunnel_unit\"; parse_args --serve", "011"},
		{"tunnel already off", "rm \"$T/tunnel-enabled\"; parse_args --serve", "011"},
		{"low ports set by someone else", "echo 'net.ipv4.ip_unprivileged_port_start = 0' > \"$lowports_conf\"; parse_args --serve", "101"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := mustGet(t, t.TempDir(), setup+c.code+"\n"+plan, "")
			if r.out != c.want {
				t.Errorf("undo tunnel/low ports/rules: got %s, want %s\n%s", r.out, c.want, r.output)
			}
		})
	}

	t.Run("asks", func(t *testing.T) {
		r := mustGet(t, t.TempDir(), setup+"interactive=1; parse_args --serve\n"+plan, "n\ny\nn\n")
		if r.out != "010" {
			t.Errorf("got %s\n%s", r.out, r.output)
		}
	})

	t.Run("taking it down", func(t *testing.T) {
		dir := t.TempDir()
		// ufw has 443 twice over: once noted as the installer's, once
		// (8443:8446) from an install before notes, which stays.
		writeFiles(t, dir, map[string]string{"ufw": "ufw allow 22/tcp\nufw allow 80/tcp\nufw allow 443/tcp\nufw allow 8443:8446/tcp\n", "firewalld": ""})
		r := mustGet(t, dir, setup+`parse_args --serve; choose; undo_old; save_settings; init_state; load_settings; out "${#added[@]}"`, "")
		if r.out != "0" {
			t.Errorf("left %s rules noted", r.out)
		}
		for _, want := range []string{
			"systemctl disable --now collie-tunnel.service",
			"sysctl -q -w net.ipv4.ip_unprivileged_port_start=1024",
			"ufw --force delete allow 80/tcp", "ufw --force delete allow 443/tcp",
			"firewall-cmd --permanent --remove-port=8443-8446/tcp", "firewall-cmd --reload",
		} {
			if !strings.Contains(r.log, want+"\n") {
				t.Errorf("no %q in:\n%s", want, r.log)
			}
		}
		if strings.Contains(r.log, "delete allow 22/tcp") || strings.Contains(r.log, "delete allow 8443:8446/tcp") {
			t.Errorf("removed a rule the installer didn't note:\n%s", r.log)
		}
		if !strings.Contains(r.output, "sudo ufw delete allow 8443:8446/tcp") {
			t.Errorf("didn't say how to remove the older rule:\n%s", r.output)
		}
		if _, err := os.Stat(filepath.Join(dir, "60-collie.conf")); !os.IsNotExist(err) {
			t.Errorf("the low ports setting stays: %v", err)
		}
	})
}

// The rules a run of setup-host.sh --public added are noted; earlier ones
// (the owner's) aren't, and those gone are forgotten.
func TestGetNotesAddedRules(t *testing.T) {
	needBash4(t)
	r := mustGet(t, t.TempDir(), `added=("ufw allow 8443:8446/tcp" "ufw allow 80/tcp")
note_added $'ufw allow 22/tcp\nufw allow 80/tcp\nfirewalld service ssh' \
  $'ufw allow 22/tcp\nufw allow 80/tcp\nufw allow 443/tcp\nfirewalld service ssh\nfirewalld service https\nfirewalld port 8443-8446/tcp'
out "${added[@]}"`, "")
	if r.out != "ufw allow 80/tcp ufw allow 443/tcp firewalld service https firewalld port 8443-8446/tcp" {
		t.Errorf("noted %q", r.out)
	}
}

// --setup-host runs setup-host.sh of the version installed (never older
// than the one the installer installed) with the last run's options, and
// doesn't install Collie.
func TestGetSetupHostAgain(t *testing.T) {
	needBash4(t)
	fake := `curl() {
  local o="" u=""
  while [[ $# -gt 0 ]]; do case $1 in -o) o=$2; shift ;; https://*) u=$1 ;; esac; shift; done
  log "curl $u"
  cat > "$o" <<EOF
echo "args: \$*" >> "$T/log"
read -r tok; echo "token: [\$tok]" >> "$T/log"
echo "ufw allow 80/tcp" >> "$T/ufw"
echo "== packages"
echo
echo "Done. Next, as the 'collie' user:"
echo "  sudo machinectl shell collie@"
EOF
}
printf '%s\n' mode=domain url=https://collie.example.com allow=10.0.0.0/8 version=v0.7.2 > "$conf"
interactive=0 assume_yes=1
`
	for _, c := range []struct{ installed, flags, tag string }{
		{"0.7.3", "", "v0.7.3"},
		{"0.6.0", "", "v0.7.2"},
		{"0.7.2-3-gabc1234", "", "v0.7.2"},
		{"unknown version", "", "v0.7.2"},
		{"0.7.3", "--version v0.8.0", "v0.8.0"},
	} {
		dir := t.TempDir()
		r := mustGet(t, dir, fake+`installed='`+c.installed+`'; parse_args --setup-host --memory-max 12G `+c.flags+`
load_settings; use_saved; setup_host_again`, "")
		if !strings.Contains(r.log, "curl https://raw.githubusercontent.com/tattsun/collie/refs/tags/"+c.tag+"/deploy/setup-host.sh\n") {
			t.Errorf("installed %s: not setup-host.sh of %s:\n%s", c.installed, c.tag, r.log)
		}
		if !strings.Contains(r.log, "args: --public --allow 10.0.0.0/8 --memory-max 12G\ntoken: []\n") {
			t.Errorf("setup-host.sh got:\n%s", r.log)
		}
		if strings.Contains(r.output, "machinectl") || !strings.Contains(r.output, "== packages") {
			t.Errorf("output:\n%s", r.output)
		}
		b, _ := os.ReadFile(filepath.Join(dir, "install.conf"))
		for _, want := range []string{"mode=domain\n", "memory_max=12G\n", "allow=10.0.0.0/8\n", "version=v0.7.2\n", "added=ufw allow 80/tcp\n"} {
			if !strings.Contains(string(b), want) {
				t.Errorf("install.conf has no %q:\n%s", want, b)
			}
		}
	}

	r := runGet(t, t.TempDir(), fake+`parse_args --setup-host --serve; load_settings; use_saved; setup_host_again`, "")
	if r.err == nil || !strings.Contains(r.output, "--setup-host keeps how Collie is reached") {
		t.Errorf("took a new way with --setup-host:\n%s", r.output)
	}
	r = runGet(t, t.TempDir(), `parse_args --setup-host; load_settings; use_saved; setup_host_again`, "")
	if r.err == nil || !strings.Contains(r.output, "no Collie release is installed here") {
		t.Errorf("ran without an installed Collie:\n%s", r.output)
	}
}
