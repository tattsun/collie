package sandbox

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// Times in the reconcile tests: when OpenCode took in auth.json, and long
// after.
const (
	ocTook  = int64(1_000_000)
	ocLater = int64(5_000_000)
)

// ocState is the user's credentials: the entries, all written at.
func ocState(at int64, entries map[string]string) *openCodeState {
	all := map[string]json.RawMessage{}
	for id, v := range entries {
		all[id] = json.RawMessage(v)
	}
	return newOpenCodeState(all, time.UnixMilli(at), nil)
}

// ocApply does to d what the script does.
func ocApply(d openCodeDB, ed openCodeEdit, now int64) openCodeDB {
	d.Rows = slices.DeleteFunc(slices.Clone(d.Rows), func(r openCodeRow) bool { return slices.Contains(ed.Drop, r.ID) })
	zero, one := 0, 1
	for _, p := range ed.Put {
		b, _ := json.Marshal(p.Value)
		at := -1
		for i := range d.Rows {
			if d.Rows[i].ID == p.Was || d.Rows[i].ID == p.ID {
				d.Rows[i].ID, at = p.ID, i
			}
			if p.Active && d.Rows[i].Provider == p.Provider {
				d.Rows[i].Active = &zero
			}
		}
		if at < 0 {
			d.Rows = append(d.Rows, openCodeRow{ID: p.ID, Provider: p.Provider, Label: p.Label, Created: now})
			at = len(d.Rows) - 1
		}
		d.Rows[at].Value, d.Rows[at].Updated = b, now
		if p.Active {
			d.Rows[at].Active = &one
		}
	}
	if ed.Sources != nil {
		d.Sources = ed.Sources
	}
	d.Notes = ed.Notes
	return d
}

// ocUsed is what OpenCode uses for each provider: the key, or the access
// token.
func ocUsed(d openCodeDB) map[string]string {
	best := map[string]openCodeRow{}
	for _, r := range d.Rows {
		if b, ok := best[r.Provider]; !ok || r.after(b) {
			best[r.Provider] = r
		}
	}
	out := map[string]string{}
	for id, r := range best {
		var v openCodeValue
		_ = json.Unmarshal(r.Value, &v)
		out[id] = v.Key
		if v.Access != nil {
			out[id] = *v.Access
		}
	}
	return out
}

func ocWant(t *testing.T, step string, got map[string]string, want ...string) {
	t.Helper()
	var g []string
	for k, v := range got {
		g = append(g, k+"="+v)
	}
	slices.Sort(g)
	slices.Sort(want)
	if !slices.Equal(g, want) {
		t.Errorf("%s: %v, want %v", step, g, want)
	}
}

func ocKey(k string) string { return `{"type":"api","key":"` + k + `"}` }

func ocOAuth(access, refresh string) string {
	return fmt.Sprintf(`{"type":"oauth","access":%q,"refresh":%q,"expires":9}`, access, refresh)
}

func ocRow(id, provider, label, value string, created int64) openCodeRow {
	return openCodeRow{ID: id, Provider: provider, Label: label, Value: json.RawMessage(value), Created: created, Updated: created}
}

// What the user adds, changes and removes in Account is what OpenCode 2
// uses, whether Collie put it in its database or OpenCode took it in.
func TestOpenCodeReconcileFollowsAccount(t *testing.T) {
	d := openCodeDB{DB: true, Took: ocTook, Rows: []openCodeRow{
		ocRow("cred_1", "deepinfra", "API key", `{"type":"key","key":"old"}`, ocTook+20),
		ocRow("cred_2", "openai", "API key", `{"type":"key","key":"sk"}`, ocTook+20),
	}}
	st := ocState(ocTook-1000, map[string]string{"deepinfra": ocKey("old"), "openai": ocKey("sk")})
	d = ocApply(d, st.reconcile(d, false), ocLater)
	ocWant(t, "taken in", ocUsed(d), "deepinfra=old", "openai=sk")

	st.set("deepinfra", json.RawMessage(ocKey("new")), ocLater+1)
	st.set("groq", json.RawMessage(ocKey("gsk")), ocLater+1)
	st.set("openai", nil, ocLater+1)
	d = ocApply(d, st.reconcile(d, false), ocLater+2)
	ocWant(t, "changed, added, removed", ocUsed(d), "deepinfra=new", "groq=gsk")
	if len(d.Rows) != 2 {
		t.Errorf("left behind: %+v", d.Rows)
	}
	if ed := st.reconcile(d, false); len(ed.Drop)+len(ed.Put) != 0 || ed.Sources != nil {
		t.Errorf("in step, and yet it changes %+v", ed)
	}

	st.set("deepinfra", nil, ocLater+3)
	st.set("groq", nil, ocLater+3)
	d = ocApply(d, st.reconcile(d, false), ocLater+4)
	if len(d.Rows) != 0 {
		t.Errorf("removed, and still there: %+v", d.Rows)
	}

	// Removed before Collie ever looked: what OpenCode took in goes too.
	d = openCodeDB{DB: true, Took: ocTook, Rows: []openCodeRow{ocRow("cred_1", "deepinfra", "API key", `{"type":"key","key":"old"}`, ocTook+20)}}
	st = ocState(0, nil)
	if ed := st.reconcile(d, false); !slices.Equal(ed.Drop, []string{"cred_1"}) {
		t.Errorf("drop %v", ed.Drop)
	}
}

// A sign-in made in OpenCode itself becomes the user's when it is the
// newest, and is never removed when it isn't.
func TestOpenCodeReconcileOwnSignIn(t *testing.T) {
	one := 1
	own := ocRow("cred_own", "deepinfra", "DeepInfra", `{"type":"key","key":"mine"}`, ocLater)
	own.Active = &one
	d := openCodeDB{DB: true, Took: ocTook, Rows: []openCodeRow{own}}

	st := ocState(0, nil)
	ed := st.reconcile(d, false)
	if got := string(st.all["deepinfra"]); !strings.Contains(got, "mine") {
		t.Errorf("not shared: %q", got)
	}
	after := ocApply(d, ed, ocLater+1)
	ocWant(t, "shared", ocUsed(after), "deepinfra=mine")
	// Then it follows Account like any other.
	st.set("deepinfra", nil, ocLater+2)
	if after = ocApply(after, st.reconcile(after, false), ocLater+3); len(after.Rows) != 0 {
		t.Errorf("removed in Account, and still there: %+v", after.Rows)
	}

	// A key saved in Account later is used; the older sign-in stays.
	st = ocState(ocLater+5, map[string]string{"deepinfra": ocKey("account")})
	after = ocApply(d, st.reconcile(d, false), ocLater+6)
	ocWant(t, "newer in Account", ocUsed(after), "deepinfra=account")
	if !slices.ContainsFunc(after.Rows, func(r openCodeRow) bool { return r.ID == "cred_own" }) {
		t.Error("the user's own sign-in was removed")
	}
	st.set("deepinfra", nil, ocLater+7)
	after = ocApply(after, st.reconcile(after, false), ocLater+8)
	ocWant(t, "removed in Account", ocUsed(after), "deepinfra=mine")
	if len(st.all) != 0 {
		t.Errorf("came back to Account: %v", st.all)
	}

	// One that doesn't fit auth.json stays the project's own.
	d.Rows[0].Value = json.RawMessage(`{"type":"external","source":"gh"}`)
	st = ocState(0, nil)
	if ed := st.reconcile(d, false); len(ed.Drop)+len(ed.Put) != 0 || len(st.all) != 0 {
		t.Errorf("changed a kind Collie doesn't know: %+v, %v", ed, st.all)
	}
}

// MCP servers' sign-ins and those the configuration names are no model
// providers: they stay where they are, but for a home of another paddock.
func TestOpenCodeReconcileNotProviders(t *testing.T) {
	d := openCodeDB{DB: true, Took: ocTook, Rows: []openCodeRow{
		ocRow("cred_m", "mcp_0123456789abcdef", "linear", `{"type":"oauth","methodID":"mcp_0123456789abcdef","access":"a","refresh":"r","expires":1}`, ocLater),
		ocRow("cred_i", "identity:corp", "Corp", `{"type":"oauth","methodID":"oidc","access":"a","refresh":"r","expires":1}`, ocLater),
	}}
	st := ocState(0, nil)
	if ed := st.reconcile(d, false); len(ed.Drop)+len(ed.Put) != 0 || len(st.all) != 0 {
		t.Errorf("touched: %+v, %v", ed, st.all)
	}
	ed := ocState(ocTook, map[string]string{"groq": ocKey("b")}).reconcile(d, true)
	if len(ed.Drop) != 2 || len(ed.Put) != 1 {
		t.Errorf("in another paddock: %+v", ed)
	}
}

// Tokens OpenCode renewed reach the user's credentials; a newer sign-in
// there wins over them; a refused one is not shared.
func TestOpenCodeReconcileOAuth(t *testing.T) {
	st := ocState(ocTook-1000, map[string]string{"openai": `{"type":"oauth","access":"a1","refresh":"r1","expires":9,"accountId":"acc"}`})
	d := openCodeDB{DB: true, Took: ocTook, Rows: []openCodeRow{
		ocRow("cred_1", "openai", "OAuth", `{"type":"oauth","methodID":"chatgpt-browser","access":"a1","refresh":"r1","expires":9,"metadata":{"accountID":"acc"}}`, ocTook+20),
	}}
	d = ocApply(d, st.reconcile(d, false), ocLater)
	renewed := func(a, r string) {
		d.Rows[0].Value = json.RawMessage(`{"type":"oauth","methodID":"chatgpt-browser","access":"` + a + `","refresh":"` + r + `","expires":99,"metadata":{"accountID":"acc","plan":"pro"}}`)
		d.Rows[0].Updated = ocLater + 10
	}
	renewed("a2", "r2")
	d = ocApply(d, st.reconcile(d, false), ocLater+11)
	var e openCodeEntryV1
	if err := json.Unmarshal(st.all["openai"], &e); err != nil || *e.Access != "a2" || *e.Refresh != "r2" || *e.Expires != 99 || e.AccountID != "acc" {
		t.Errorf("renewed tokens: %s", st.all["openai"])
	}
	if e.OpenCode2 == nil || e.OpenCode2.Metadata["plan"] != "pro" {
		t.Errorf("what OpenCode 2 keeps besides: %s", st.all["openai"])
	}
	if !strings.Contains(string(d.Rows[0].Value), `"plan":"pro"`) {
		t.Errorf("lost in the database: %s", d.Rows[0].Value)
	}

	// Renewed in another project since: that is the one that works.
	st.set("openai", json.RawMessage(ocOAuth("a3", "r3")), ocLater+20)
	d = ocApply(d, st.reconcile(d, false), ocLater+21)
	ocWant(t, "renewed elsewhere", ocUsed(d), "openai=a3")

	// Refused: OpenCode empties it. The user's stays as it was.
	d.Rows[0].Value = json.RawMessage(`{"type":"oauth","methodID":"chatgpt-browser","access":"","refresh":"","expires":0}`)
	st.reconcile(d, false)
	if !strings.Contains(string(st.all["openai"]), "r3") {
		t.Errorf("a refused sign-in was shared: %s", st.all["openai"])
	}
}

// Signed out by hand, in that project's OpenCode: it stays so until the
// user changes the provider in Account.
func TestOpenCodeReconcileSignedOutThere(t *testing.T) {
	st := ocState(ocTook-1000, map[string]string{"groq": ocKey("k1")})
	d := openCodeDB{DB: true, Took: ocTook, Rows: []openCodeRow{ocRow("cred_1", "groq", "API key", `{"type":"key","key":"k1"}`, ocTook+5)}}
	d = ocApply(d, st.reconcile(d, false), ocLater)
	d.Rows = nil
	d = ocApply(d, st.reconcile(d, false), ocLater+1)
	ocWant(t, "signed out", ocUsed(d))
	if len(st.all) != 1 {
		t.Error("signed out of the other projects too")
	}
	st.set("groq", json.RawMessage(ocKey("k2")), ocLater+2)
	d = ocApply(d, st.reconcile(d, false), ocLater+3)
	ocWant(t, "changed since", ocUsed(d), "groq=k2")
}

// An organization's sign-in goes with its address, which OpenCode asks
// for models.
func TestOpenCodeReconcileOrganization(t *testing.T) {
	st := ocState(ocLater, map[string]string{"https://ai.example.com/": `{"type":"wellknown","key":"TOKEN","token":"t1"}`})
	d := openCodeDB{DB: true, Took: ocTook, Sources: []string{"https://own.example.com"}}
	d = ocApply(d, st.reconcile(d, false), ocLater+1)
	ocWant(t, "added", ocUsed(d), "https://ai.example.com=t1")
	if !slices.Equal(d.Sources, []string{"https://own.example.com", "https://ai.example.com"}) {
		t.Errorf("addresses: %v", d.Sources)
	}
	st.set("https://ai.example.com/", nil, ocLater+2)
	d = ocApply(d, st.reconcile(d, false), ocLater+3)
	if len(d.Rows) != 0 || !slices.Equal(d.Sources, []string{"https://own.example.com"}) {
		t.Errorf("removed: %+v, %v", d.Rows, d.Sources)
	}
}

// ocContainer is a manager whose "container" for u1 in project px is the
// home itself: podman runs what it is told there, with an opencode that
// only says its version (so the script runs on Node).
type ocContainer struct {
	t        *testing.T
	m        *Manager
	dir, db  string
	projects map[string]bool
}

// The tables of OpenCode 2's database that Collie reads, as it makes them.
const ocTables = `
CREATE TABLE migration (id text PRIMARY KEY, time_completed integer NOT NULL);
CREATE TABLE credential (id text PRIMARY KEY, integration_id text, label text NOT NULL, value text NOT NULL, connector_id text, method_id text, active integer, time_created integer NOT NULL, time_updated integer NOT NULL);
CREATE TABLE kv (key text PRIMARY KEY, value text NOT NULL, time_created integer NOT NULL, time_updated integer NOT NULL);
CREATE TABLE session (id text PRIMARY KEY);`

func newOCContainer(t *testing.T, px *string) *ocContainer {
	t.Helper()
	skipUnlessSupported(t)
	if err := exec.Command("node", "--no-warnings", "-e", `require("node:sqlite")`).Run(); err != nil {
		t.Skip("needs a Node with node:sqlite")
	}
	c := &ocContainer{t: t, m: signInsManager(t, px), dir: t.TempDir()}
	home := c.m.HomeDir("px", "u1")
	c.db = filepath.Join(home, ".local/share/opencode/opencode.db")
	if err := os.MkdirAll(filepath.Dir(c.db), 0o700); err != nil {
		t.Fatal(err)
	}
	c.write("podman", `#!/bin/sh
echo "$*" >> `+c.dir+`/log
[ -e `+c.dir+`/broken ] && exit 1
while [ $# -gt 0 ] && [ "$1" != collie-exec ]; do shift; done
[ $# -gt 0 ] || exit 0
shift 2
export HOME=`+home+` PATH=`+c.dir+`:"$PATH"
unset XDG_DATA_HOME OPENCODE_DB
exec "$@"
`)
	c.write("opencode", "#!/bin/sh\n[ -n \"$BUN_BE_BUN\" ] && exit 1\ncat "+c.dir+"/version\n")
	c.write("version", "opencode v2.6.7")
	c.m.cfg.Podman = filepath.Join(c.dir, "podman")
	return c
}

func (c *ocContainer) write(name, s string) {
	c.t.Helper()
	if err := os.WriteFile(filepath.Join(c.dir, name), []byte(s), 0o755); err != nil {
		c.t.Fatal(err)
	}
}

// sql runs statements on the database, and returns the last one's rows.
func (c *ocContainer) sql(q string) string {
	c.t.Helper()
	cmd := exec.Command("node", "--no-warnings", "-e", `const {DatabaseSync}=require("node:sqlite"),db=new DatabaseSync(process.argv[1]),q=process.argv[2];
		if(/^\s*select/i.test(q))console.log(db.prepare(q).all().map(r=>Object.values(r).join("|")).join("\n"));else db.exec(q)`, c.db, q)
	out, err := cmd.CombinedOutput()
	if err != nil {
		c.t.Fatalf("%s: %v\n%s", q, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (c *ocContainer) sync(step string) bool {
	c.t.Helper()
	changed, err := c.m.SyncOpenCode("px", "u1")
	if err != nil {
		c.t.Fatalf("%s: %v", step, err)
	}
	return changed
}

func (c *ocContainer) rows() string {
	return c.sql("SELECT integration_id, json_extract(value,'$.key'), active FROM credential ORDER BY 1, 3")
}

// The whole way: Account, the script and OpenCode 2's database.
func TestSyncOpenCode(t *testing.T) {
	px := ""
	c := newOCContainer(t, &px)
	save := func(p, k string) {
		t.Helper()
		if err := c.m.SaveOpenCodeKey("u1", p, k); err != nil {
			t.Fatal(err)
		}
	}
	// Before OpenCode 2 first ran there is nothing to do.
	save("groq", "k1")
	c.sync("no database")
	if pathThere(c.db) {
		t.Fatal("made a database")
	}
	now := time.Now().UnixMilli()
	c.sql(ocTables + fmt.Sprintf(`
		INSERT INTO migration VALUES ('20260805200742_import_legacy_credentials', %d);
		INSERT INTO credential VALUES ('cred_1','groq','API key','{"type":"key","key":"k1"}',NULL,NULL,NULL,%d,%d);
		INSERT INTO session VALUES ('a'),('b'),('c');`, now, now, now))
	c.sync("taken in")
	if got := c.rows(); got != "groq|k1|" && got != "groq|k1|1" {
		t.Errorf("taken in: %q", got)
	}

	save("groq", "k2")
	save("deepinfra", "d1")
	c.sync("changed")
	if got := c.rows(); got != "deepinfra|d1|1\ngroq|k2|1" {
		t.Errorf("changed: %q", got)
	}
	if err := c.m.RemoveOpenCodeProvider("u1", "groq"); err != nil {
		t.Fatal(err)
	}
	c.sync("removed")
	if got := c.rows(); got != "deepinfra|d1|1" {
		t.Errorf("removed: %q", got)
	}
	for _, n := range []string{"", "-wal"} {
		if b, _ := os.ReadFile(c.db + n); strings.Contains(string(b), `"k2"`) || strings.Contains(string(b), `"k1"`) {
			t.Errorf("a removed key is still in opencode.db%s", n)
		}
	}
	// No key is in a command line.
	if b, _ := os.ReadFile(filepath.Join(c.dir, "log")); strings.Contains(string(b), "d1\"") || strings.Contains(string(b), "k2\"") {
		t.Error("a key in podman's arguments")
	}

	// Signed in in OpenCode: the user's, in all of their projects.
	later := time.Now().Add(time.Minute).UnixMilli()
	c.sql(fmt.Sprintf(`INSERT INTO credential VALUES ('cred_9','xai','xAI','{"type":"key","key":"x1"}',NULL,NULL,1,%d,%d)`, later, later))
	if !c.sync("signed in there") {
		t.Error("it doesn't say the user's credentials changed")
	}
	if got := c.m.OpenCodeAuthOf("u1").Providers; len(got) != 2 || got[1].ID != "xai" {
		t.Errorf("Account shows %v", got)
	}

	// The conversations left to take over.
	left := func(want int) {
		t.Helper()
		if n, err := c.m.OpenCodeLeft("px", "u1"); err != nil || n != want {
			t.Errorf("left = %d, %v, want %d", n, err, want)
		}
	}
	left(3)
	c.sql(`INSERT INTO kv VALUES ('migration.v1-v2','{"phase":"sessions","cursor":"b"}',1,1)`)
	left(1)
	c.sql(`UPDATE kv SET value = '{"phase":"completed"}' WHERE key = 'migration.v1-v2'`)
	left(0)

	// In another paddock, what is there isn't taken along.
	px = "pdA"
	if err := c.m.SaveOpenCodeKeyFor(inA, "groq", "a1", nil); err != nil {
		t.Fatal(err)
	}
	c.sync("moved")
	if got := c.rows(); got != "groq|a1|1" {
		t.Errorf("moved: %q", got)
	}
	if got := c.m.OpenCodeAuthFor(inA).Providers; len(got) != 1 {
		t.Errorf("pdA got %v", got)
	}
}

// OpenCode 1 reads auth.json: its database is left alone.
func TestSyncOpenCodeVersion1(t *testing.T) {
	px := ""
	c := newOCContainer(t, &px)
	c.write("version", "1.19.6")
	c.sql(ocTables)
	if err := c.m.SaveOpenCodeKey("u1", "groq", "k1"); err != nil {
		t.Fatal(err)
	}
	c.sync("version 1")
	if got := c.rows(); got != "" {
		t.Errorf("changed: %q", got)
	}
	if n, err := c.m.OpenCodeLeft("px", "u1"); n != 0 || err != nil {
		t.Errorf("left = %d, %v", n, err)
	}
	if b, err := os.ReadFile(filepath.Join(c.m.OpenCodeAuthDir("u1"), "auth.json")); err != nil || !strings.Contains(string(b), "k1") {
		t.Errorf("auth.json: %s, %v", b, err)
	}
}

// OpenCode doesn't start with a key the user removed: when Collie can't
// bring the change to its database, it says so. With nothing changed, it
// starts.
func TestSyncOpenCodeStale(t *testing.T) {
	px := ""
	c := newOCContainer(t, &px)
	c.sql(ocTables + fmt.Sprintf(`INSERT INTO migration VALUES ('20260805200742_import_legacy_credentials', %d);`, time.Now().UnixMilli()))
	if err := c.m.SaveOpenCodeKey("u1", "groq", "k1"); err != nil {
		t.Fatal(err)
	}
	c.sync("first")
	// A later OpenCode that keeps them otherwise.
	c.sql(`ALTER TABLE credential RENAME COLUMN active TO chosen`)
	c.sync("unknown, nothing changed")
	if err := c.m.RemoveOpenCodeProvider("u1", "groq"); err != nil {
		t.Fatal(err)
	}
	var stale *StaleOpenCodeError
	if _, err := c.m.SyncOpenCode("px", "u1"); !errors.As(err, &stale) {
		t.Fatalf("removed, and not brought there: %v", err)
	}
	c.sql(`ALTER TABLE credential RENAME COLUMN chosen TO active`)
	c.sync("known again")
	if got := c.rows(); got != "" {
		t.Errorf("still there: %q", got)
	}
	// A container that can't even say its version is as before (it may be
	// OpenCode 1, or have none).
	c.write("broken", "")
	if err := c.m.SaveOpenCodeKey("u1", "groq", "k3"); err != nil {
		t.Fatal(err)
	}
	c.sync("no answer")
}
