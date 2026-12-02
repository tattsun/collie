package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func needBash4(t *testing.T) {
	t.Helper()
	out, err := exec.Command("bash", "-c", "echo ${BASH_VERSINFO[0]}").Output()
	if err != nil || strings.TrimSpace(string(out)) < "4" {
		t.Skip("needs bash 4 or later")
	}
}

func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// setup-host.sh lets agents use DNS only with the resolvers in use: the
// containers' (never Tailscale's MagicDNS) and the server's own.
func TestSetupHostResolvers(t *testing.T) {
	needBash4(t)
	cases := []struct {
		name                         string
		explicit                     string
		resolv, resolved, backup     string
		wantContainers, wantFirewall string
	}{
		{name: "EC2 with systemd-resolved",
			resolv:   "nameserver 127.0.0.53\noptions edns0 trust-ad\nsearch ec2.internal\n",
			resolved: "nameserver 172.31.0.2\nsearch ec2.internal\n",
			// The server itself asks resolved, on its loopback.
			wantContainers: "172.31.0.2", wantFirewall: "172.31.0.2"},
		{name: "Tailscale with systemd-resolved",
			resolv:         "nameserver 127.0.0.53\nsearch tail1234.ts.net\n",
			resolved:       "nameserver 192.168.1.1\nnameserver 100.100.100.100\nnameserver fe80::1%eth0\n",
			wantContainers: "192.168.1.1,fe80::1", wantFirewall: "192.168.1.1,fe80::1"},
		{name: "Tailscale wrote resolv.conf itself",
			resolv: "nameserver 100.100.100.100\nsearch tail1234.ts.net\n", backup: "nameserver 10.0.0.1\n",
			// Collie itself still needs MagicDNS there.
			wantContainers: "10.0.0.1", wantFirewall: "10.0.0.1,100.100.100.100"},
		{name: "plain resolv.conf",
			resolv: "nameserver 10.0.0.1\nnameserver 1.1.1.1\n", wantContainers: "10.0.0.1,1.1.1.1", wantFirewall: "10.0.0.1,1.1.1.1"},
		{name: "--dns", explicit: "1.1.1.1,9.9.9.9", resolv: "nameserver 127.0.0.53\n", resolved: "nameserver 172.31.0.2\n",
			wantContainers: "1.1.1.1,9.9.9.9", wantFirewall: "1.1.1.1,9.9.9.9"},
		{name: "nothing but MagicDNS",
			resolv: "nameserver 100.100.100.100\n", wantContainers: "", wantFirewall: "100.100.100.100"},
	}
	for _, c := range cases {
		dir := t.TempDir()
		writeFiles(t, dir, map[string]string{"resolv.conf": c.resolv})
		if c.resolved != "" {
			writeFiles(t, dir, map[string]string{"resolved.conf": c.resolved})
		}
		if c.backup != "" {
			writeFiles(t, dir, map[string]string{"backup.conf": c.backup})
		}
		cmd := exec.Command("bash", "-c", `source deploy/setup-host.sh && collie_dns "$1" "$2/resolv.conf" "$2/resolved.conf" "$2/backup.conf"`,
			"x", c.explicit, dir)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v %s", c.name, err, out)
		}
		lines := strings.Split(strings.TrimRight(string(out), "\n"), "\n")
		if len(lines) != 2 || lines[0] != c.wantContainers || lines[1] != c.wantFirewall {
			t.Errorf("%s: got %q, want containers %q, firewall %q", c.name, lines, c.wantContainers, c.wantFirewall)
		}
	}
}

// The script setup-host.sh installs fills the DNS sets and tells Collie
// which resolvers containers use and what --allow lets through.
func TestSetupHostRefreshScript(t *testing.T) {
	needBash4(t)
	b, err := os.ReadFile("deploy/setup-host.sh")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	start := strings.Index(src, "# Fills the onlink sets")
	end := strings.Index(src, `onlink_start="ExecStartPost=`)
	if start < 0 || end < 0 {
		t.Fatal("the refresh script's part of setup-host.sh moved")
	}
	dir := t.TempDir()
	etc := filepath.Join(dir, "etc")
	_ = os.MkdirAll(etc, 0o755)
	writeFiles(t, dir, map[string]string{
		"resolv.conf":   "nameserver 127.0.0.53\n",
		"resolved.conf": "nameserver 172.31.0.2\nnameserver 100.100.100.100\nnameserver fd00::2\n",
		"nft":           "#!/bin/sh\ncat >> " + filepath.Join(dir, "nft.log") + "\n",
		"ip":            "#!/bin/sh\ncase \"$*\" in *-4*) echo '172.31.0.0/16 dev ens5 proto kernel scope link src 172.31.5.5' ;; *) ;; esac\n",
	})
	_ = os.Chmod(filepath.Join(dir, "nft"), 0o755)
	_ = os.Chmod(filepath.Join(dir, "ip"), 0o755)
	part := src[start:end]
	for from, to := range map[string]string{
		"/etc/collie":                           etc,
		`"$(command -v nft)"`:                   `"` + filepath.Join(dir, "nft") + `"`,
		`"$(command -v ip || true)"`:            `"` + filepath.Join(dir, "ip") + `"`,
		"/etc/resolv.conf":                      filepath.Join(dir, "resolv.conf"),
		"/run/systemd/resolve/resolv.conf":      filepath.Join(dir, "resolved.conf"),
		"/etc/resolv.pre-tailscale-backup.conf": filepath.Join(dir, "none"),
	} {
		part = strings.ReplaceAll(part, from, to)
	}
	fn := src[strings.Index(src, "collie_dns() {"):strings.Index(src, "# Sourced (by tests)")]
	for from, to := range map[string]string{
		"/etc/resolv.conf":                 filepath.Join(dir, "resolv.conf"),
		"/run/systemd/resolve/resolv.conf": filepath.Join(dir, "resolved.conf"),
	} {
		fn = strings.ReplaceAll(fn, from, to)
	}
	gen := "set -euo pipefail\n" + fn + "\ndns=()\nallow=(192.168.1.20/32 10.9.0.0/16)\n" + part
	out, err := exec.Command("bash", "-c", gen).CombinedOutput()
	if err != nil {
		t.Fatalf("generating: %v %s", err, out)
	}
	if !strings.Contains(string(out), "containers resolve names with 172.31.0.2") {
		t.Errorf("setup said: %s", out)
	}
	if out, err := exec.Command(filepath.Join(etc, "onlink.sh")).CombinedOutput(); err != nil {
		t.Fatalf("running the refresh script: %v %s", err, out)
	}
	log, _ := os.ReadFile(filepath.Join(dir, "nft.log"))
	for _, want := range []string{"flush set inet collie dns4", "add element inet collie dns4 { 172.31.0.2 }",
		"add element inet collie dns6 { fd00::2 }", "add element inet collie onlink4 { 172.31.0.0/16 }"} {
		if !strings.Contains(string(log), want) {
			t.Errorf("nft didn't get %q:\n%s", want, log)
		}
	}
	if strings.Contains(string(log), "100.100.100.100") {
		t.Errorf("MagicDNS is allowed:\n%s", log)
	}
	var fc struct {
		Version int      `json:"version"`
		DNS     []string `json:"dns"`
		Allow   []string `json:"allow"`
	}
	j, err := os.ReadFile(filepath.Join(etc, "firewall.json"))
	if err != nil || json.Unmarshal(j, &fc) != nil {
		t.Fatalf("firewall.json: %v %s", err, j)
	}
	if fc.Version != 2 || strings.Join(fc.DNS, ",") != "172.31.0.2,fd00::2" || strings.Join(fc.Allow, ",") != "192.168.1.20/32,10.9.0.0/16" {
		t.Errorf("firewall.json: %s", j)
	}
	if st, _ := os.Stat(filepath.Join(etc, "firewall.json")); st.Mode().Perm() != 0o644 {
		t.Errorf("firewall.json mode %v: Collie's user must read it", st.Mode())
	}
}
