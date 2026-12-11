package sandbox

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/awssso"
	"github.com/tattsun/collie/internal/egress"
	"github.com/tattsun/collie/internal/mountguard"
)

var ssoCfg = awssso.Config{StartURL: "https://d-1234567890.awsapps.com/start", Region: "eu-west-1", AccountID: "123456789012", RoleName: "BedrockUser"}

func TestSSOAccountKeepsTokensOutOfEnvAndView(t *testing.T) {
	m := newTestManager(t)
	in := ssoCfg
	in.AccountID = " 1234-5678-9012 "
	id, err := m.SaveAccount("u1", AccountInput{Name: "Work SSO", Kind: KindBedrock, SSO: &in,
		Values: map[string]string{"AWS_REGION": "us-east-1", "AWS_ACCESS_KEY_ID": "AKIAOLD"}})
	if err != nil {
		t.Fatal(err)
	}
	env := readEnv(m.AccountEnvPath("u1", id))
	if env[EnvUseBedrock] != "1" || env["AWS_REGION"] != "us-east-1" || env["AWS_ACCESS_KEY_ID"] != "" {
		t.Fatalf("env: %v", env)
	}
	// A Bedrock API key from the global or personal environment would win
	// over the role's credentials: the account's file blanks it.
	if v, ok := env["AWS_BEARER_TOKEN_BEDROCK"]; !ok || v != "" {
		t.Fatalf("bearer token not blanked: %v", env)
	}
	_ = os.WriteFile(m.UserEnvPath("u1"), []byte("AWS_BEARER_TOKEN_BEDROCK=personal-key\nMY_APP_KEY=x\n"), 0o600)
	_ = m.SetProjectAccount("u1", "p1", id)
	// Later values win (as in containers, where the account's file comes
	// later too).
	last := map[string]string{}
	for _, kv := range m.HostEnv("p1", "u1") {
		k, v, _ := strings.Cut(kv, "=")
		last[k] = v
	}
	if last["AWS_BEARER_TOKEN_BEDROCK"] != "" || last["MY_APP_KEY"] != "x" {
		t.Fatalf("host env: %v", last)
	}
	fi, err := os.Stat(m.AccountSSOPath("u1", id))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("sso file: %v %v", fi, err)
	}
	// A sign-in, as the broker stores it.
	st, err := m.LoadSSO("u1", id)
	if err != nil || st.AccountID != "123456789012" {
		t.Fatalf("load: %+v %v", st, err)
	}
	st.Registration = &awssso.Registration{Region: st.Region, ClientID: "cid", ClientSecret: "CLIENT-SECRET", ExpiresAt: time.Now().Add(time.Hour)}
	st.Token = &awssso.Token{AccessToken: "ACCESS-TOKEN", RefreshToken: "REFRESH-TOKEN", ExpiresAt: time.Now().Add(time.Hour)}
	st.SignedInAt = time.Now()
	if err := m.SaveSSO("u1", id, st); err != nil {
		t.Fatal(err)
	}
	v, err := m.Accounts("u1")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(v)
	for _, secret := range []string{"ACCESS-TOKEN", "REFRESH-TOKEN", "CLIENT-SECRET"} {
		if strings.Contains(string(b), secret) {
			t.Fatalf("the view has %s: %s", secret, b)
		}
	}
	if s := v.Accounts[0].SSO; s == nil || s.Status != awssso.StatusSignedIn || s.RoleName != "BedrockUser" || s.SignedInAt == 0 {
		t.Fatalf("view: %+v", v.Accounts[0])
	}
	if b, _ := os.ReadFile(m.AccountEnvPath("u1", id)); strings.Contains(string(b), "TOKEN=ACCESS") || strings.Contains(string(b), "SECRET") {
		t.Fatalf("env file: %s", b)
	}

	// Another role keeps the sign-in.
	in = ssoCfg
	in.RoleName = "Other"
	if _, err := m.SaveAccount("u1", AccountInput{ID: id, Name: "Work SSO", SSO: &in}); err != nil {
		t.Fatal(err)
	}
	if st, _ := m.LoadSSO("u1", id); st.Status() != awssso.StatusSignedIn || st.RoleName != "Other" {
		t.Fatalf("role change: %+v", st)
	}
	// The broker's save keeps the settings as they are now.
	if err := m.SaveSSO("u1", id, st); err != nil {
		t.Fatal(err)
	}
	if st, _ := m.LoadSSO("u1", id); st.RoleName != "Other" {
		t.Fatal("SaveSSO reverted the role")
	}
	// Another start URL needs a new sign-in, and a sign-in for the old one
	// is refused.
	in.StartURL = "https://other.awsapps.com/start"
	if _, err := m.SaveAccount("u1", AccountInput{ID: id, Name: "Work SSO", SSO: &in}); err != nil {
		t.Fatal(err)
	}
	if got, _ := m.LoadSSO("u1", id); got.Status() != awssso.StatusSignedOut || got.Token != nil {
		t.Fatalf("start URL change: %+v", got)
	}
	if err := m.SaveSSO("u1", id, st); err == nil {
		t.Fatal("a sign-in for the old start URL was stored")
	}

	// Switching to keys drops the SSO file.
	if _, err := m.SaveAccount("u1", AccountInput{ID: id, Name: "Work SSO", Values: map[string]string{"AWS_BEARER_TOKEN_BEDROCK": "tok"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(m.AccountSSOPath("u1", id)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("sso file left: %v", err)
	}
	if _, err := m.LoadSSO("u1", id); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("load after switch: %v", err)
	}
}

func TestConsoleSignInAccount(t *testing.T) {
	m := newTestManager(t)
	login := awssso.Config{Method: awssso.MethodLogin, SignInRegion: "us-east-1", RoleARN: "arn:aws:iam::123456789012:role/BedrockUser"}
	id, err := m.SaveAccount("u1", AccountInput{Name: "Console", Kind: KindBedrock, SSO: &login,
		Values: map[string]string{"AWS_REGION": "eu-central-1", "AWS_SECRET_ACCESS_KEY": "old"}})
	if err != nil {
		t.Fatal(err)
	}
	env := readEnv(m.AccountEnvPath("u1", id))
	if v, ok := env["AWS_BEARER_TOKEN_BEDROCK"]; !ok || v != "" || env["AWS_SECRET_ACCESS_KEY"] != "" || env["AWS_REGION"] != "eu-central-1" {
		t.Fatalf("env: %v", env)
	}
	if got := m.SignIns(); len(got) != 1 || got[0] != [2]string{"u1", id} {
		t.Fatalf("SignIns: %v", got)
	}
	st, err := m.LoadSSO("u1", id)
	if err != nil || !st.IsLogin() || st.StartURL != "" || st.BedrockRegion != "eu-central-1" {
		t.Fatalf("load: %+v %v", st, err)
	}
	st.Login = &awssso.LoginToken{RefreshToken: "LOGIN-REFRESH", DPoPKey: "-----BEGIN EC PRIVATE KEY-----\nDPOP-KEY\n",
		Creds:    awssso.Credentials{AccessKeyID: "ASIALOGIN", SecretAccessKey: "LOGIN-SECRET", SessionToken: "LOGIN-SESSION"},
		Identity: "arn:aws:iam::123456789012:user/alice"}
	st.SignedInAt = time.Now()
	st.RoleError, st.RoleSession = "AccessDenied: User: arn:aws:iam::123456789012:user/alice is not authorized to perform: sts:AssumeRole", "alice"
	if err := m.SaveSSO("u1", id, st); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(m.AccountSSOPath("u1", id)); strings.Contains(string(b), "eu-central-1") {
		t.Fatalf("the Bedrock region is the env file's, not kept twice: %s", b)
	}
	v, _ := m.Accounts("u1")
	b, _ := json.Marshal(v)
	for _, secret := range []string{"LOGIN-REFRESH", "DPOP-KEY", "LOGIN-SECRET", "LOGIN-SESSION", "ASIALOGIN"} {
		if strings.Contains(string(b), secret) {
			t.Fatalf("the view has %s: %s", secret, b)
		}
	}
	sv := v.Accounts[0].SSO
	if sv == nil || sv.Method != "login" || sv.Status != awssso.StatusSignedIn || sv.Identity != "arn:aws:iam::123456789012:user/alice" || sv.RoleError != st.RoleError || sv.RoleSession != "alice" ||
		sv.EndsAt != 0 {
		t.Fatalf("view: %+v", sv)
	}
	// An expected end only from how long the last sign-in lasted.
	st.LengthSec = int64(7 * 24 * time.Hour / time.Second)
	if err := m.SaveSSO("u1", id, st); err != nil {
		t.Fatal(err)
	}
	if v, _ := m.Accounts("u1"); v.Accounts[0].SSO.EndsAt != st.SignedInAt.Add(7*24*time.Hour).UnixMilli() {
		t.Fatalf("view with a learned length: %+v", v.Accounts[0].SSO)
	}
	// Another role or external ID keeps the sign-in; another region doesn't.
	login.ExternalID = "ext-1"
	if _, err := m.SaveAccount("u1", AccountInput{ID: id, Name: "Console", SSO: &login}); err != nil {
		t.Fatal(err)
	}
	if got, _ := m.LoadSSO("u1", id); got.Status() != awssso.StatusSignedIn || got.ExternalID != "ext-1" {
		t.Fatalf("external ID change: %+v", got)
	}
	login.SignInRegion = "eu-west-1"
	if _, err := m.SaveAccount("u1", AccountInput{ID: id, Name: "Console", SSO: &login}); err != nil {
		t.Fatal(err)
	}
	if got, _ := m.LoadSSO("u1", id); got.Status() != awssso.StatusSignedOut || got.Login != nil {
		t.Fatalf("region change: %+v", got)
	}
	if err := m.SaveSSO("u1", id, st); err == nil {
		t.Fatal("a sign-in for the old region was stored")
	}
	// Switching to Identity Center drops the console sign-in too.
	st, _ = m.LoadSSO("u1", id)
	st.Login, st.SignedInAt = &awssso.LoginToken{RefreshToken: "x"}, time.Now()
	_ = m.SaveSSO("u1", id, st)
	sso := ssoCfg
	if _, err := m.SaveAccount("u1", AccountInput{ID: id, Name: "Console", SSO: &sso}); err != nil {
		t.Fatal(err)
	}
	if got, _ := m.LoadSSO("u1", id); got.Login != nil || got.Status() != awssso.StatusSignedOut || got.IsLogin() {
		t.Fatalf("method change: %+v", got)
	}
	// A role is required.
	if _, err := m.SaveAccount("u1", AccountInput{ID: id, Name: "Console", SSO: &awssso.Config{Method: "login", SignInRegion: "us-east-1"}}); err == nil {
		t.Fatal("saved without a role")
	}
}

func TestSSOAccountValidationAndDelete(t *testing.T) {
	m := newTestManager(t)
	bad := ssoCfg
	bad.Region = "evil.example.com/"
	if _, err := m.SaveAccount("u1", AccountInput{Name: "x", Kind: KindBedrock, SSO: &bad}); err == nil {
		t.Fatal("accepted a bad region")
	}
	if v, _ := m.Accounts("u1"); len(v.Accounts) != 0 {
		t.Fatal("a failed save created the account")
	}
	// Only Bedrock accounts take SSO settings.
	sub, _ := m.SaveSubscriptionToken("u1", "", "", "sk-ant-oat01-x", false)
	if _, err := m.LoadSSO("u1", sub); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("subscription account: %v", err)
	}
	cfg := ssoCfg
	id, err := m.SaveAccount("u1", AccountInput{Name: "SSO", Kind: KindBedrock, SSO: &cfg})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.SetProjectAccount("u1", "p1", id); err != nil {
		t.Fatal(err)
	}
	if a, st, ok := m.SSOAccount("p1", "u1"); !ok || a.ID != id || st.Region != "eu-west-1" {
		t.Fatalf("SSOAccount: %v %+v %v", a, st, ok)
	}
	if _, _, ok := m.SSOAccount("p2", "u1"); ok {
		t.Fatal("p2 uses the default (the subscription)")
	}
	if m.AccountName("u1", id) != "SSO" {
		t.Fatal("name")
	}
	if err := m.DeleteAccount("u1", id); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(m.AccountSSOPath("u1", id)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("sso file left after delete")
	}
	if err := m.SaveSSO("u1", id, awssso.State{Config: ssoCfg}); err == nil {
		t.Fatal("saved a sign-in for a deleted account")
	}
}

func TestBedrockHostsOnAnAllowlist(t *testing.T) {
	m := newTestManager(t)
	cfg := ssoCfg
	sso, _ := m.SaveAccount("u1", AccountInput{Name: "SSO", Kind: KindBedrock, SSO: &cfg, Values: map[string]string{"AWS_REGION": "ap-northeast-1"}})
	keys, _ := m.SaveAccount("u1", AccountInput{Name: "Keys", Kind: KindBedrock, Values: map[string]string{"AWS_ACCESS_KEY_ID": "AKIA", "AWS_SECRET_ACCESS_KEY": "s"}})
	custom, _ := m.SaveAccount("u1", AccountInput{Name: "Custom", Kind: KindCustom, Raw: "CLAUDE_CODE_USE_BEDROCK=1\nAWS_REGION=\"eu-central-1\"\nANTHROPIC_SMALL_FAST_MODEL_AWS_REGION=us-west-2\n"})
	sub, _ := m.SaveSubscriptionToken("u2", "", "", "sk-ant-oat01-x", false)
	_ = sub
	for _, c := range []struct {
		account string
		want    []string
	}{
		{sso, []string{"bedrock-runtime.ap-northeast-1.amazonaws.com:443", "bedrock.ap-northeast-1.amazonaws.com:443"}},
		{keys, []string{"bedrock-runtime.us-east-1.amazonaws.com:443", "bedrock.us-east-1.amazonaws.com:443"}}, // Claude Code's default region
		{custom, []string{"bedrock-runtime.eu-central-1.amazonaws.com:443", "bedrock.eu-central-1.amazonaws.com:443",
			"bedrock-runtime.us-west-2.amazonaws.com:443", "bedrock.us-west-2.amazonaws.com:443"}},
	} {
		if err := m.SetProjectAccount("u1", "p1", c.account); err != nil {
			t.Fatal(err)
		}
		if got := m.bedrockHosts("p1", "u1"); !slices.Equal(got, c.want) {
			t.Errorf("%s: got %v, want %v", m.AccountName("u1", c.account), got, c.want)
		}
	}
	if got := m.bedrockHosts("p1", "u2"); got != nil {
		t.Errorf("a subscription account: %v", got)
	}
	// The proxy lets the container of u1 (not u2's) reach them.
	m.egress = egress.NewProxy()
	m.SetNetRules(nil)
	_ = m.SetProjectAccount("u1", "p1", sso)
	hosts := m.egress.Extra("p1", "u1")
	if !egress.Allowed(hosts, "bedrock-runtime.ap-northeast-1.amazonaws.com", 443) ||
		egress.Allowed(hosts, "bedrock-runtime.ap-northeast-1.amazonaws.com", 80) ||
		egress.Allowed(hosts, "s3.ap-northeast-1.amazonaws.com", 443) {
		t.Errorf("rules: %v", hosts)
	}
	if len(m.egress.Extra("p1", "u2")) != 0 {
		t.Error("u2 gets no Bedrock hosts")
	}
}

// Containers started inside a project's container (Allow containers
// inside) can't mount what the credential helper uses: the tools socket
// and the settings that name it.
func TestNestedContainersCantReachTheCredentialHelper(t *testing.T) {
	for _, src := range []string{CollieRunDir, CollieRunDir + "/collie.sock", ProfileDir + "/" + collieSettings, "/run"} {
		spec := fmt.Sprintf(`{"root":{"path":"/var/lib/inner/rootfs"},"mounts":[{"type":"bind","source":%q,"destination":"/x","options":["rbind"]}]}`, src)
		var out, errb bytes.Buffer
		if mountguard.Run(strings.NewReader(spec), &out, &errb, NestedDenied, NestedAllowed) == 0 {
			t.Errorf("a nested container may mount %s", src)
		}
	}
}

// An SSO account is a Bedrock account for the project-secrets rule: its
// user gets none of the project's AWS_* variables, so nothing there steers
// which credentials Claude Code uses (the role's, from Collie).
func TestSSOMemberGetsNoProjectAWSVariables(t *testing.T) {
	m := newTestManager(t)
	_ = os.MkdirAll(m.UserDir("bob"), 0o700)
	if err := os.MkdirAll(filepath.Dir(m.ProjectEnvPath("pt")), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(m.ProjectEnvPath("pt"), []byte("AWS_ACCESS_KEY_ID=AKIAPROJECTKEY000000\nAWS_SECRET_ACCESS_KEY=project-secret-key-0000\n"+
		"AWS_BEARER_TOKEN_BEDROCK=project-bedrock-key\nAWS_PROFILE=prod\nAWS_REGION=eu-west-3\nS3_BUCKET=app-assets\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Bob's own environment has a Bedrock key of his: the role still wins.
	if err := os.WriteFile(m.UserEnvPath("bob"), []byte("AWS_BEARER_TOKEN_BEDROCK=bobs-own-key\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := ssoCfg
	id, err := m.SaveAccount("bob", AccountInput{Name: "SSO", Kind: KindBedrock, SSO: &cfg, Values: map[string]string{"AWS_REGION": "ap-northeast-1"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.SetProjectAccount("bob", "pt", id); err != nil {
		t.Fatal(err)
	}
	if !m.usesBedrock("pt", "bob") {
		t.Fatal("an SSO account is a Bedrock account")
	}
	last := map[string]string{}
	for _, f := range m.envFiles("pt", "bob") { // what podman --env-file reads, later files winning
		for k, v := range readEnv(f) {
			last[k] = v
		}
	}
	for _, k := range []string{"AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY", "AWS_PROFILE"} {
		if _, ok := last[k]; ok {
			t.Errorf("bob gets the project's %s", k)
		}
	}
	if last["AWS_BEARER_TOKEN_BEDROCK"] != "" || last["AWS_REGION"] != "ap-northeast-1" || last["S3_BUCKET"] != "app-assets" {
		t.Fatalf("bob's environment: %v", last)
	}
	if keys, _ := m.ProjectEnvKeys("pt", "bob"); slices.ContainsFunc(keys, func(k string) bool { return strings.HasPrefix(k, "AWS_") }) {
		t.Fatalf("listed for bob: %v", keys)
	}
	// The allowlist follows the account's region, not the project's.
	if got := m.bedrockHosts("pt", "bob"); len(got) != 2 || !strings.Contains(got[0], "ap-northeast-1") {
		t.Fatalf("hosts: %v", got)
	}
}
