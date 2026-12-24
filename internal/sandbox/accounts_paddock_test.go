package sandbox

import (
	"os"
	"slices"
	"testing"

	"github.com/tattsun/collie/internal/awssso"
)

// accountsFor gives u1 three accounts: Personal, the default (a
// subscription); Acme, on Amazon Bedrock with a sign-in to AWS; and Beta,
// a custom one with a variable that stays out of paddocks.
func accountsFor(t *testing.T, m *Manager) (personal, acme, beta string) {
	t.Helper()
	save := func(in AccountInput) string {
		t.Helper()
		id, err := m.SaveAccount("u1", in)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	personal = save(AccountInput{Name: "Personal", Kind: KindSubscription, Values: map[string]string{EnvOAuthToken: "sk-ant-oat01-personal"}})
	acme = save(AccountInput{Name: "Acme", Kind: KindBedrock, Values: map[string]string{"AWS_REGION": "eu-west-1"},
		SSO: &awssso.Config{StartURL: "https://acme.awsapps.com/start", Region: "eu-west-1", AccountID: "123456789012", RoleName: "Bedrock"}})
	beta = save(AccountInput{Name: "Beta", Kind: KindCustom, Raw: "ANTHROPIC_API_KEY=sk-ant-beta\nBETA_TOKEN=beta-token-123\n"})
	return personal, acme, beta
}

// everywhere checks that every place that needs to know which account
// u1's agents use in the project says it is want ("" for none).
func everywhere(t *testing.T, m *Manager, when, pid, want, personal, acme, beta string) {
	t.Helper()
	a, ok := m.ProjectAccount(pid, "u1")
	if a.ID != want || ok != (want != "") {
		t.Errorf("%s: %s: the account is %q (%v), want %q", when, pid, a.ID, ok, want)
	}
	path := ""
	if want != "" {
		path = m.AccountEnvPath("u1", want)
	}
	if got := m.accountPath(pid, "u1"); got != path {
		t.Errorf("%s: %s: accountPath %q", when, pid, got)
	}
	// What its processes get.
	env := envOf(m, pid, "u1")
	for id, kv := range map[string][2]string{personal: {EnvOAuthToken, "sk-ant-oat01-personal"}, acme: {EnvUseBedrock, "1"}, beta: {"ANTHROPIC_API_KEY", "sk-ant-beta"}} {
		if got := env[kv[0]] == kv[1]; got != (id == want) {
			t.Errorf("%s: %s: %s=%q reached its processes", when, pid, kv[0], env[kv[0]])
		}
	}
	// What is masked in what others see of it.
	if got := slices.Contains(m.EnvValues(pid, "u1"), "beta-token-123"); got != (want == beta) {
		t.Errorf("%s: %s: Beta's values masked: %v", when, pid, got)
	}
	// AWS: the role, the project's own AWS_* left out, the hosts, the
	// models' ids.
	s, _, ok := m.SSOAccount(pid, "u1")
	if ok != (want == acme) || ok && s.ID != acme {
		t.Errorf("%s: %s: signs in to AWS as %q (%v)", when, pid, s.ID, ok)
	}
	if got := m.usesBedrock(pid, "u1"); got != (want == acme) {
		t.Errorf("%s: %s: usesBedrock %v", when, pid, got)
	}
	if got := slices.Contains(m.bedrockHosts(pid, "u1"), "bedrock-runtime.eu-west-1.amazonaws.com:443"); got != (want == acme) {
		t.Errorf("%s: %s: Bedrock's hosts %v", when, pid, m.bedrockHosts(pid, "u1"))
	}
	if got := m.TakesBedrockModelIDs(pid, "u1", nil); got != (want == acme) {
		t.Errorf("%s: %s: TakesBedrockModelIDs %v", when, pid, got)
	}
	if got := m.ClaudeReady(pid, "u1"); got != (want != "") {
		t.Errorf("%s: %s: ClaudeReady %v", when, pid, got)
	}
}

// The account chosen for a project comes first, then its paddock's, then
// the default; the paddock's Home has the paddock's. Every place that
// needs the account goes by that.
func TestPaddockAccount(t *testing.T) {
	m := fenceManager(t) // pb and the Home hb in pdA, pc in pdB, pa and the Home hd in neither
	personal, acme, beta := accountsFor(t, m)
	check := func(when string, want map[string]string) {
		t.Helper()
		for pid, id := range want {
			everywhere(t, m, when, pid, id, personal, acme, beta)
		}
	}
	check("nothing chosen", map[string]string{"pa": personal, "hd": personal, "pb": personal, "hb": personal, "pc": personal})
	if left := m.AccountKeysLeft("u1", "pdA"); len(left) != 0 {
		t.Errorf("Personal's keys left out: %v", left)
	}

	if err := m.SetPaddockAccount("u1", "pdA", acme); err != nil {
		t.Fatal(err)
	}
	check("Acme for pdA", map[string]string{"pa": personal, "hd": personal, "pb": acme, "hb": acme, "pc": personal})

	if err := m.SetProjectAccount("u1", "pb", beta); err != nil {
		t.Fatal(err)
	}
	check("Beta for pb", map[string]string{"pa": personal, "pb": beta, "hb": acme, "pc": personal})
	if err := m.SetProjectAccount("u1", "pb", ""); err != nil {
		t.Fatal(err)
	}
	check("pb back to pdA's", map[string]string{"pb": acme, "hb": acme})

	// The page names the keys that stay out of the account used there.
	if err := m.SetPaddockAccount("u1", "pdB", beta); err != nil {
		t.Fatal(err)
	}
	if left := m.AccountKeysLeft("u1", "pdB"); !slices.Equal(left, []string{"BETA_TOKEN"}) {
		t.Errorf("Beta's keys left out in pdB: %v", left)
	}
	if left := m.AccountKeysLeft("u1", "pdA"); slices.Contains(left, "BETA_TOKEN") {
		t.Errorf("keys left out in pdA: %v", left)
	}

	// Another default changes nothing where one is chosen.
	if err := m.SetDefaultAccount("u1", beta); err != nil {
		t.Fatal(err)
	}
	check("Beta the default", map[string]string{"pa": beta, "pb": acme, "hb": acme, "pc": beta})
	if err := m.SetPaddockAccount("u1", "pdA", ""); err != nil {
		t.Fatal(err)
	}
	check("pdA back to the default", map[string]string{"pb": beta, "hb": beta})

	// Only one's own accounts, and only paddocks.
	if err := m.SetPaddockAccount("u2", "pdA", acme); err == nil {
		t.Error("u2 chose u1's account")
	}
	for _, pd := range []string{"", "\x00gone", "../x"} {
		if err := m.SetPaddockAccount("u1", pd, acme); err == nil {
			t.Errorf("an account for the paddock %q", pd)
		}
	}
}

// An account chosen in a paddock and deleted since gives way to no other:
// the user has none there until they choose again. Outside paddocks, the
// default takes over, as before.
func TestPaddockAccountDeleted(t *testing.T) {
	m := fenceManager(t)
	personal, acme, beta := accountsFor(t, m)
	set := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	set(m.SetPaddockAccount("u1", "pdA", acme))
	set(m.SetProjectAccount("u1", "pb", beta)) // in pdA, which has Acme
	set(m.SetProjectAccount("u1", "pc", beta)) // in pdB, which has none
	set(m.SetProjectAccount("u1", "pa", beta))
	set(m.DeleteAccount("u1", beta))
	for pid, want := range map[string]string{"pb": acme, "pc": "", "pa": personal} {
		everywhere(t, m, "Beta deleted", pid, want, personal, acme, beta)
		if got := m.AccountLost(pid, "u1"); got != (want == "") {
			t.Errorf("Beta deleted: %s: lost %v", pid, got)
		}
	}
	set(m.DeleteAccount("u1", acme))
	for pid, want := range map[string]string{"pb": "", "hb": "", "pc": "", "pa": personal, "hd": personal} {
		everywhere(t, m, "Acme deleted", pid, want, personal, acme, beta)
	}
	if left := m.AccountKeysLeft("u1", "pdA"); len(left) != 0 {
		t.Errorf("keys left out of no account: %v", left)
	}
	// The page tells such a choice by an id that is none of the accounts'.
	v, err := m.Accounts("u1")
	if err != nil || v.Paddocks["pdA"] != acme || v.Projects["pc"] != beta || v.Projects["pa"] != "" {
		t.Errorf("the choices: %+v (%v)", v, err)
	}

	// Choosing for the paddock settles its projects too, for good.
	set(m.SetPaddockAccount("u1", "pdB", personal))
	set(m.SetPaddockAccount("u1", "pdB", ""))
	// So does the default, once it is what the user chooses.
	set(m.SetPaddockAccount("u1", "pdA", ""))
	for _, pid := range []string{"pb", "hb", "pc"} {
		everywhere(t, m, "chosen again", pid, personal, personal, acme, beta)
	}
}

// A choice for the paddock takes the place of one made for the Home there
// itself (Collie took those before it had the paddock's).
func TestPaddockAccountOverItsHomes(t *testing.T) {
	m := fenceManager(t)
	personal, acme, beta := accountsFor(t, m)
	if err := m.SetProjectAccount("u1", "hb", beta); err != nil {
		t.Fatal(err)
	}
	if err := m.SetProjectAccount("u1", "pb", beta); err != nil {
		t.Fatal(err)
	}
	everywhere(t, m, "Beta for hb", "hb", beta, personal, acme, beta)
	if err := m.SetPaddockAccount("u1", "pdA", acme); err != nil {
		t.Fatal(err)
	}
	everywhere(t, m, "Acme for pdA", "hb", acme, personal, acme, beta)
	everywhere(t, m, "Acme for pdA", "pb", beta, personal, acme, beta) // its own stays
}

// What a user chose for a paddock is theirs alone, and goes with the
// paddock, or with them.
func TestPaddockAccountForgotten(t *testing.T) {
	m := fenceManager(t)
	_, acme, beta := accountsFor(t, m)
	theirs, err := m.SaveAccount("u2", AccountInput{Name: "Mine", Kind: KindAPIKey, Values: map[string]string{"ANTHROPIC_API_KEY": "sk-u2"}})
	if err != nil {
		t.Fatal(err)
	}
	chosen := func(uid, pid string) string { a, _ := m.ProjectAccount(pid, uid); return a.Name }
	set := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	set(m.SetPaddockAccount("u1", "pdA", acme))
	set(m.SetPaddockAccount("u1", "pdB", beta))
	set(m.SetProjectAccount("u1", "pa", beta))
	if chosen("u2", "pb") != "Mine" || chosen("u1", "pb") != "Acme" {
		t.Fatalf("u1's choice: %q, u2's: %q", chosen("u1", "pb"), chosen("u2", "pb"))
	}
	set(m.SetProjectAccount("u2", "pb", theirs))
	if got := m.PaddockUsers("pdA", "pb"); !slices.Equal(got, []string{"u1", "u2"}) {
		t.Errorf("who has something for pdA: %v", got)
	}
	if got := m.PaddockUsers("pdB", "pc"); !slices.Equal(got, []string{"u1"}) {
		t.Errorf("who has something for pdB: %v", got)
	}

	// u1 leaves the group of pdA; u2 stays.
	m.DropPaddockUser("u1", "pdA", []string{"pb", "hb"})
	if got := m.PaddockUsers("pdA", "pb"); !slices.Equal(got, []string{"u2"}) {
		t.Errorf("who has something for pdA after u1 left: %v", got)
	}
	if chosen("u1", "pb") != "Personal" || chosen("u1", "pc") != "Beta" || chosen("u1", "pa") != "Beta" {
		t.Errorf("u1 after leaving: pb %q, pc %q, pa %q", chosen("u1", "pb"), chosen("u1", "pc"), chosen("u1", "pa"))
	}

	m.RemovePaddock("pdB")
	v, _ := m.Accounts("u1")
	if len(v.Paddocks) != 0 || v.Projects["pa"] != beta {
		t.Errorf("after pdB was deleted: %+v", v)
	}
	// Looking for who chose makes nothing for those who have no accounts.
	if _, err := os.Stat(m.claudeDir("u3")); !os.IsNotExist(err) {
		t.Errorf("u3's folder: %v", err)
	}
}
