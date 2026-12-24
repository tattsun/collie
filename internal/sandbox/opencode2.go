package sandbox

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"
)

// OpenCode 2 keeps its providers' keys and sign-ins in its database, next
// to the conversations, in each container home. It reads auth.json, which
// Collie shares between a user's containers (opencode.go), only once: when
// it first opens the database. A key changed or removed later would go on
// being used, and a sign-in made there would stay in that one project.
//
// So auth.json stays what the user's credentials are, for OpenCode 1 and 2
// alike, and Collie brings the database in step with it before OpenCode
// starts (and when the credentials change, and after a terminal closes):
//
//   - What Collie puts in has IDs of its own (openCodeRowID). Those, and
//     what OpenCode took in from auth.json itself, follow auth.json: they
//     change and go with it.
//   - A sign-in the user made there (`opencode auth login`) joins
//     auth.json, if it is newer than what that has for the provider. Until
//     then, and where it doesn't fit there, it is the user's: Collie never
//     removes it.
//   - A sign-in whose token OpenCode renewed goes to auth.json too: the old
//     one may be good only once.
//   - What isn't a model provider's (an MCP server's sign-in) stays the
//     project's own, as with OpenCode 1.
//
// (A project that moves to another paddock leaves the database behind:
// renew.go.)
//
// The database is the agent's to write, and OpenCode's to change: a script
// (opencode-db.js) reads and writes it inside the container, with the
// agent's own rights, and what it says is taken like auth.json itself.

//go:embed opencode-version.js
var openCodeVersionJS string

//go:embed opencode-db.js
var openCodeDBJS string

var openCodeDBScript = openCodeVersionJS + openCodeDBJS

// openCodeRuntimes run the script: OpenCode's own runtime, which reads its
// database as it does itself, or Node.
var openCodeRuntimes = [][]string{
	{"env", "BUN_BE_BUN=1", "opencode", "-e"},
	{"node", "--no-warnings", "-e"},
}

// The most the script may say in a line, and how long it may take.
const (
	maxOpenCodeDB     = 4 << 20
	openCodeDBTimeout = 30 * time.Second
)

// openCodeRow is a credential in OpenCode 2's database.
type openCodeRow struct {
	ID       string          `json:"id"`
	Provider string          `json:"provider"`
	Label    string          `json:"label"`
	Value    json.RawMessage `json:"value"`
	Active   *int            `json:"active"`
	Created  int64           `json:"created"` // ms
	Updated  int64           `json:"updated"`
}

// openCodeDB is what the script says.
type openCodeDB struct {
	Version string `json:"version"`
	V2      bool   `json:"v2"`
	// Left is how many of OpenCode 1's conversations OpenCode 2 hasn't
	// taken over yet.
	Left int `json:"left"`
	// DB: there is a database OpenCode 2 has opened, and this is in it.
	DB bool `json:"db"`
	// Unknown: there is, but not as Collie knows it.
	Unknown bool `json:"unknown"`
	// Took is when OpenCode took in auth.json (ms).
	Took int64 `json:"took"`
	// Notes are what Collie noted there last: for each provider it put in,
	// the auth.json entry it came from (openCodeSum).
	Notes   map[string]string `json:"notes"`
	Rows    []openCodeRow     `json:"rows"`
	Sources []string          `json:"sources"` // organizations signed in to
}

// openCodeEdit is what the script is to change.
type openCodeEdit struct {
	Drop    []string          `json:"drop,omitempty"`
	Put     []openCodePut     `json:"put,omitempty"`
	Sources []string          `json:"sources"` // null: as they are
	Notes   map[string]string `json:"notes"`
}

type openCodePut struct {
	ID       string        `json:"id"`
	Was      string        `json:"was,omitempty"` // the row's ID until now
	Provider string        `json:"provider"`
	Label    string        `json:"label"`
	Value    openCodeValue `json:"value"`
	Active   bool          `json:"active"`
}

// openCodeValue is a credential as OpenCode 2 keeps it.
type openCodeValue struct {
	Type     string         `json:"type"` // key | oauth
	Key      string         `json:"key,omitempty"`
	Method   string         `json:"methodID,omitempty"`
	Refresh  *string        `json:"refresh,omitempty"`
	Access   *string        `json:"access,omitempty"`
	Expires  *int64         `json:"expires,omitempty"`
	Metadata map[string]any `json:"metadata,omitempty"`
}

// openCodeEntryV1 is an entry of auth.json, as OpenCode 1 writes it.
// OpenCode2 is Collie's: what OpenCode 2 keeps of it besides, which both
// versions leave alone.
type openCodeEntryV1 struct {
	Type       string          `json:"type"` // api | oauth | wellknown
	Key        string          `json:"key,omitempty"`
	Token      string          `json:"token,omitempty"`
	Refresh    *string         `json:"refresh,omitempty"`
	Access     *string         `json:"access,omitempty"`
	Expires    *int64          `json:"expires,omitempty"`
	AccountID  string          `json:"accountId,omitempty"`
	Enterprise string          `json:"enterpriseUrl,omitempty"`
	Metadata   map[string]any  `json:"metadata,omitempty"`
	OpenCode2  *openCodeOnlyV2 `json:"opencode2,omitempty"`
}

type openCodeOnlyV2 struct {
	Method   string         `json:"methodID,omitempty"`
	Metadata map[string]any `json:"metadata,omitempty"`
}

// openCodeMethod is the way of signing in that OpenCode 2 takes a sign-in
// of OpenCode 1 for.
func openCodeMethod(provider string) string {
	switch provider {
	case "openai":
		return "chatgpt-browser"
	case "github-copilot", "opencode", "xai":
		return "device"
	}
	return "oauth"
}

// openCodeToV2 is an entry of auth.json as OpenCode 2 keeps it.
func openCodeToV2(provider string, raw json.RawMessage) (openCodeValue, bool) {
	var e openCodeEntryV1
	if json.Unmarshal(raw, &e) != nil {
		return openCodeValue{}, false
	}
	switch e.Type {
	case "api":
		return openCodeValue{Type: "key", Key: e.Key, Metadata: e.Metadata}, e.Key != ""
	case "wellknown":
		return openCodeValue{Type: "key", Key: e.Token}, e.Token != ""
	case "oauth":
		if e.Refresh == nil || e.Access == nil || e.Expires == nil {
			return openCodeValue{}, false
		}
		v := openCodeValue{Type: "oauth", Method: openCodeMethod(provider), Refresh: e.Refresh, Access: e.Access, Expires: e.Expires}
		md := map[string]any{}
		if e.OpenCode2 != nil {
			maps.Copy(md, e.OpenCode2.Metadata)
			if e.OpenCode2.Method != "" {
				v.Method = e.OpenCode2.Method
			}
		}
		if e.AccountID != "" {
			md["accountID"] = e.AccountID
		}
		if e.Enterprise != "" {
			md["enterpriseUrl"] = e.Enterprise
		}
		if len(md) > 0 {
			v.Metadata = md
		}
		return v, true
	}
	return openCodeValue{}, false
}

// openCodeFromV2 is a credential of OpenCode 2 as an entry of auth.json;
// false for one that doesn't fit there (it refers to another program's
// sign-in, say) or is of no use (OpenCode empties a sign-in that was
// refused).
func openCodeFromV2(provider string, raw json.RawMessage) (json.RawMessage, bool) {
	var v openCodeValue
	if json.Unmarshal(raw, &v) != nil {
		return nil, false
	}
	var e openCodeEntryV1
	switch v.Type {
	case "key":
		if v.Key == "" {
			return nil, false
		}
		e = openCodeEntryV1{Type: "api", Key: v.Key, Metadata: v.Metadata}
	case "oauth":
		if v.Refresh == nil || v.Access == nil || v.Expires == nil || *v.Refresh == "" && *v.Access == "" || v.Metadata["rejected"] == true {
			return nil, false
		}
		e = openCodeEntryV1{Type: "oauth", Refresh: v.Refresh, Access: v.Access, Expires: v.Expires}
		only := openCodeOnlyV2{}
		if v.Method != openCodeMethod(provider) {
			only.Method = v.Method
		}
		for k, x := range v.Metadata {
			s, isText := x.(string)
			switch {
			case k == "accountID" && isText:
				e.AccountID = s
			case k == "enterpriseUrl" && isText:
				e.Enterprise = s
			default:
				if only.Metadata == nil {
					only.Metadata = map[string]any{}
				}
				only.Metadata[k] = x
			}
		}
		if only.Method != "" || only.Metadata != nil {
			e.OpenCode2 = &only
		}
	default:
		return nil, false
	}
	b, err := json.Marshal(e)
	return b, err == nil
}

// openCodeRowID is the ID of the row Collie keeps for a provider.
func openCodeRowID(provider string) string { return "cred_collie_" + provider }

// openCodeRowLabel is what OpenCode calls that account.
const openCodeRowLabel = "Collie"

// openCodeModels: the name is that of a model provider, not of an MCP
// server ("mcp_" and a hash) or a sign-in the user's configuration names
// ("identity:…"), which OpenCode 2 keeps in the same table.
func openCodeModels(name string) bool {
	return !openCodeMCPRe.MatchString(name) && !strings.HasPrefix(name, "identity:")
}

var openCodeMCPRe = regexp.MustCompile(`^mcp_[0-9a-f]{16}$`)

// tookIn: OpenCode took the row in from auth.json itself.
func (d openCodeDB) tookIn(r openCodeRow) bool {
	return (r.Label == "API key" || r.Label == "OAuth") && max(r.Created-d.Took, d.Took-r.Created) <= 10_000
}

// after: OpenCode uses the row rather than o.
func (r openCodeRow) after(o openCodeRow) bool {
	rank := func(x openCodeRow) int {
		if x.Active == nil {
			return -1
		}
		return *x.Active
	}
	if a, b := rank(r), rank(o); a != b {
		return a > b
	}
	if r.Created != o.Created {
		return r.Created > o.Created
	}
	return r.ID > o.ID
}

// reconcile brings the user's credentials (st) and a database of OpenCode 2
// (d) in step: it changes st, and says what to change there. moved: what
// is there is another paddock's.
func (st *openCodeState) reconcile(d openCodeDB, moved bool) openCodeEdit {
	ed := openCodeEdit{Notes: map[string]string{}}
	rows, notes, sources := d.Rows, d.Notes, slices.Clone(d.Sources)
	if moved {
		// Like the other sign-ins left in the home, none of these comes
		// along (dropSignIns).
		for _, r := range rows {
			ed.Drop = append(ed.Drop, r.ID)
		}
		rows, notes, sources = nil, nil, nil
	}

	// The entries by OpenCode 2's name for the provider: an organization's
	// address may end in a slash in auth.json.
	keys := map[string]string{}
	for id := range st.all {
		keys[strings.TrimRight(id, "/")] = id
	}
	type have struct{ ours, users, used *openCodeRow }
	by := map[string]*have{}
	for id := range keys {
		by[id] = &have{}
	}
	for i := range rows {
		r := &rows[i]
		if !openCodeModels(r.Provider) {
			continue
		}
		h := by[r.Provider]
		if h == nil {
			h = &have{}
			by[r.Provider] = h
		}
		if h.used == nil || r.after(*h.used) {
			h.used = r
		}
		switch ours := r.ID == openCodeRowID(r.Provider); {
		case !ours && !d.tookIn(*r):
			if h.users == nil || r.after(*h.users) {
				h.users = r
			}
		case h.ours == nil:
			h.ours = r
		case ours:
			ed.Drop = append(ed.Drop, h.ours.ID)
			h.ours = r
		default:
			ed.Drop = append(ed.Drop, r.ID)
		}
	}

	for _, id := range slices.Sorted(maps.Keys(by)) {
		h := by[id]
		key, shared := keys[id]
		if !shared {
			key = id
		}
		at := max(st.at(id), st.at(id+"/"))
		source := slices.Contains(sources, id)

		// The user signed in here, after what is shared.
		if u := h.users; u != nil && u == h.used && u.Created > at && !source {
			if raw, ok := openCodeFromV2(id, u.Value); ok {
				st.set(key, raw, u.Updated)
				if h.ours != nil {
					ed.Drop = append(ed.Drop, h.ours.ID)
				}
				h.ours, h.users, shared = u, nil, true
				notes = maps.Clone(notes)
				if notes == nil {
					notes = map[string]string{}
				}
				notes[id] = openCodeSum(st.all[key])
			}
		}
		if !shared {
			// Removed (or never there).
			if h.ours != nil {
				ed.Drop = append(ed.Drop, h.ours.ID)
			}
			if _, noted := notes[id]; source && (noted || h.ours != nil) {
				sources = slices.DeleteFunc(sources, func(s string) bool { return s == id })
			}
			continue
		}

		// same: what is shared is still what this row came from.
		note, noted := notes[id]
		same := noted && note == openCodeSum(st.all[key]) || !noted && h.ours != nil && at <= d.Took
		if h.ours != nil && same {
			var v openCodeValue
			if raw, ok := openCodeFromV2(id, h.ours.Value); ok && json.Unmarshal(h.ours.Value, &v) == nil && v.Type == "oauth" {
				if cur, ok := openCodeToV2(id, st.all[key]); ok && cur.Type == "oauth" && !reflect.DeepEqual(cur, v) {
					st.set(key, raw, h.ours.Updated) // renewed here
				}
			}
		}
		want, ok := openCodeToV2(id, st.all[key])
		if !ok {
			// Nothing OpenCode 2 can use (nor would it have taken it in).
			if h.ours != nil {
				ed.Drop = append(ed.Drop, h.ours.ID)
			}
			continue
		}
		ed.Notes[id] = openCodeSum(st.all[key])
		if h.ours == nil && same {
			continue // signed out here, in OpenCode, and not changed since
		}
		p := openCodePut{ID: openCodeRowID(id), Provider: id, Label: openCodeRowLabel, Value: want, Active: !same}
		var cur openCodeValue
		if h.ours != nil {
			if h.ours.ID != p.ID {
				p.Was = h.ours.ID
			}
			_ = json.Unmarshal(h.ours.Value, &cur)
		}
		if h.ours == nil || p.Was != "" || !same || !reflect.DeepEqual(cur, want) {
			ed.Put = append(ed.Put, p)
		}
		var e openCodeEntryV1
		if json.Unmarshal(st.all[key], &e) == nil && e.Type == "wellknown" && !source {
			sources = append(sources, id)
		}
	}
	if !slices.Equal(sources, d.Sources) {
		ed.Sources = append([]string{}, sources...)
	}
	return ed
}

// errOpenCodeSilent: the script didn't say anything (the image has no
// OpenCode, or one that can't run it).
var errOpenCodeSilent = errors.New("no answer")

// talkOpenCodeDB runs the script with a command line that runs it, and
// has it look, or, with decide, make the changes that says.
func talkOpenCodeDB(argv, env []string, decide func(openCodeDB) openCodeEdit) (openCodeDB, error) {
	var d openCodeDB
	ctx, cancel := context.WithTimeout(context.Background(), openCodeDBTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Env = env
	cmd.WaitDelay = 2 * time.Second
	errb := &cappedBuffer{max: 4 << 10}
	cmd.Stderr = errb
	in, err := cmd.StdinPipe()
	if err != nil {
		return d, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return d, err
	}
	if err := cmd.Start(); err != nil {
		return d, fmt.Errorf("%w: %v", errOpenCodeSilent, err)
	}
	defer func() {
		_ = in.Close()
		cancel()
		_ = cmd.Wait()
	}()
	failed := func(err error) error {
		if ctx.Err() != nil {
			return errors.New("it took too long")
		}
		_ = in.Close()
		_ = cmd.Wait()
		if s := strings.TrimSpace(errb.String()); s != "" {
			return fmt.Errorf("%w: %s", err, clipText(s, 300))
		}
		return err
	}
	r := bufio.NewReader(io.LimitReader(out, maxOpenCodeDB))
	do := "look"
	if decide != nil {
		do = "sync"
	}
	if _, err := fmt.Fprintf(in, "{\"do\":%q}\n", do); err != nil {
		return d, failed(errOpenCodeSilent)
	}
	line, err := r.ReadBytes('\n')
	if err != nil {
		if len(line) > 0 {
			return d, errors.New("it said more than Collie reads")
		}
		return d, failed(errOpenCodeSilent)
	}
	if json.Unmarshal(line, &d) != nil {
		return openCodeDB{}, errOpenCodeSilent
	}
	if decide == nil || !d.DB {
		return d, nil
	}
	b, err := json.Marshal(decide(d))
	if err != nil {
		return d, err
	}
	if _, err := in.Write(append(b, '\n')); err != nil {
		return d, failed(err)
	}
	line, _ = r.ReadBytes('\n')
	if !bytes.Contains(line, []byte(`"done":true`)) {
		return d, failed(errors.New("its database didn't take the change"))
	}
	return d, nil
}

// openCodeInside has the script run in the user's container for the
// project, as OpenCode itself would (with the same environment).
func (m *Manager) openCodeInside(projectID, userID string, decide func(openCodeDB) openCodeEdit) (openCodeDB, error) {
	var d openCodeDB
	err := errOpenCodeSilent
	for _, rt := range openCodeRuntimes {
		argv, _ := m.Exec(projectID, userID, Home, "opencode-"+randomHex(6), false, nil, append(slices.Clone(rt), openCodeDBScript))
		d, err = talkOpenCodeDB(argv, nil, decide)
		if !errors.Is(err, errOpenCodeSilent) {
			break
		}
	}
	return d, err
}

// OpenCodeLeft is how many conversations made with OpenCode 1 the OpenCode
// 2 in the user's container for the project still has to take over: it
// does so as it starts, and doesn't know one before it got there.
func (m *Manager) OpenCodeLeft(projectID, userID string) (int, error) {
	d, err := m.openCodeInside(projectID, userID, nil)
	return d.Left, err
}

// HostOpenCodeLeft is OpenCodeLeft for the OpenCode (bin) that runs on the
// server itself, with env.
func HostOpenCodeLeft(bin string, env []string) (int, error) {
	d, err := talkOpenCodeDB([]string{"env", "BUN_BE_BUN=1", bin, "-e", openCodeDBScript}, env, nil)
	return d.Left, err
}

// StaleOpenCodeError: OpenCode 2 in a container may still have a key the
// user removed or changed, as Collie couldn't bring its database in step.
type StaleOpenCodeError struct{ Err error }

func (e *StaleOpenCodeError) Error() string {
	return "OpenCode wasn't started: your providers changed, and Collie couldn't bring the change to OpenCode in this project's container (" +
		e.Err.Error() + "), so it might still use a key you removed or replaced. Send your message again to try once more. If it keeps happening, update Collie, or stop the project's container and try again."
}

func (e *StaleOpenCodeError) Unwrap() error { return e.Err }

// openCodeSynced is the note of which credentials OpenCode 2's database in
// a home was last brought in step with: outside the home, where its agents
// can't write it.
type openCodeSynced struct {
	Paddock string `json:"paddock"`
	Has     string `json:"has"` // openCodeAllSum
}

// openCodeAllSum tells the user's OpenCode credentials apart from any other.
func (m *Manager) openCodeAllSum(s SignIns) string {
	all, _ := m.readOpenCodeAuth(s)
	var b strings.Builder
	for _, id := range slices.Sorted(maps.Keys(all)) {
		fmt.Fprintf(&b, "%q %s\n", id, openCodeSum(all[id]))
	}
	h := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(h[:8])
}

func (m *Manager) openCodeSyncedPath(projectID, userID string) string {
	return filepath.Join(m.UserDir(userID), "opencode-synced", projectID+".json")
}

// SyncOpenCode readies the user's container home for the project for the
// next OpenCode start: the link to their credentials for the project's
// paddock (linkOpenCodeAuth), and, if the OpenCode in the container is
// version 2, its database in step with them. It reports whether it changed
// those (a sign-in made or renewed there). A *StaleOpenCodeError means that
// OpenCode mustn't start.
func (m *Manager) SyncOpenCode(projectID, userID string) (changed bool, err error) {
	home := m.HomeDir(projectID, userID)
	if err := os.MkdirAll(home, 0o700); err != nil {
		return false, err
	}
	root, err := os.OpenRoot(home)
	if err != nil {
		return false, err
	}
	defer root.Close()
	err = m.withSignIns(root, projectID, userID, func(s SignIns) error {
		if err := m.linkOpenCodeAuth(root, s); err != nil {
			return err
		}
		changed, err = m.syncOpenCodeDB(root, projectID, userID, s)
		return err
	})
	return changed, err
}

func (m *Manager) syncOpenCodeDB(home *os.Root, projectID, userID string, s SignIns) (changed bool, err error) {
	path := m.openCodeSyncedPath(projectID, userID)
	was := openCodeSynced{Paddock: s.Paddock} // (never: with nothing)
	if b, e := os.ReadFile(path); e == nil {
		_ = json.Unmarshal(b, &was)
	}
	var unread error
	d, err := m.openCodeInside(projectID, userID, func(d openCodeDB) openCodeEdit {
		l := m.openCodeLock(s)
		l.Lock()
		defer l.Unlock()
		var ed openCodeEdit
		unread = m.changeOpenCodeAuth(s, func(st *openCodeState) {
			before := maps.Clone(st.all)
			ed = st.reconcile(d, was.Paddock != s.Paddock)
			changed = !reflect.DeepEqual(before, st.all)
		})
		if unread != nil {
			// (As it is: what the user has can't be told.)
			return openCodeEdit{Notes: d.Notes}
		}
		return ed
	})
	if unread != nil {
		err = unread
	} else if d.Unknown {
		err = fmt.Errorf("OpenCode %s keeps them in a way this Collie doesn't know", d.Version)
	}
	now := openCodeSynced{Paddock: s.Paddock, Has: m.openCodeAllSum(s)}
	if err == nil {
		if d.V2 {
			if b, e := json.Marshal(now); e == nil && os.MkdirAll(filepath.Dir(path), 0o700) == nil {
				if e := os.WriteFile(path, b, 0o600); e != nil {
					log.Printf("opencode credentials of %s: %v", userID, e)
				}
			}
		}
		return changed, nil
	}
	if errors.Is(err, errOpenCodeSilent) {
		// Not even which version it is. Only OpenCode 2 has a database
		// that needs it.
		if !m.openCodeIsV2(projectID, userID) {
			return changed, nil
		}
	}
	_, e := home.Lstat(filepath.Join(filepath.Dir(openCodeAuthName), "opencode.db"))
	if was == now || was.Has == "" && errors.Is(e, fs.ErrNotExist) {
		// Nothing changed since it was in step; or OpenCode never ran
		// there: it takes them in itself.
		log.Printf("opencode credentials of %s in %s: %v (unchanged since the last time)", userID, projectID, err)
		return changed, nil
	}
	return changed, &StaleOpenCodeError{Err: err}
}

// openCodeIsV2 asks the OpenCode in the user's container for the project
// for its version.
func (m *Manager) openCodeIsV2(projectID, userID string) bool {
	argv, _ := m.Exec(projectID, userID, Home, "opencode-"+randomHex(6), false, nil, []string{"opencode", "--version"})
	ctx, cancel := context.WithTimeout(context.Background(), openCodeDBTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	out := &cappedBuffer{max: 4 << 10}
	cmd.Stdout = out
	_ = cmd.Run()
	v := strings.TrimSpace(out.String())
	return strings.HasPrefix(v, "opencode v") || strings.HasPrefix(v, "2.")
}

// SyncOpenCodeRunning brings OpenCode 2's databases in the user's running
// containers of the sign-ins' paddock in step with their credentials, when
// those changed: an OpenCode started in a terminal there uses them too.
func (m *Manager) SyncOpenCodeRunning(s SignIns) {
	list, err := m.RunningList()
	if err != nil {
		return
	}
	for _, c := range list {
		if c.UserID != s.User || c.ProjectID == "" || m.paddock(c.ProjectID) != s.Paddock {
			continue
		}
		if _, err := os.Lstat(m.openCodeSyncedPath(c.ProjectID, c.UserID)); err != nil {
			continue // (no OpenCode 2 there so far)
		}
		if _, err := m.SyncOpenCode(c.ProjectID, c.UserID); err != nil {
			log.Printf("opencode credentials of %s in %s: %v", s.User, c.ProjectID, err)
		}
	}
}

// OpenCodeTokens tells the sign-ins (not the API keys) in the user's
// OpenCode credentials apart from later ones, by their tokens: "" when
// there are none. OpenCode 2 renews them in its own database.
func (m *Manager) OpenCodeTokens(s SignIns) string {
	all, _ := m.readOpenCodeAuth(s)
	var b strings.Builder
	for _, id := range slices.Sorted(maps.Keys(all)) {
		var e openCodeEntryV1
		if json.Unmarshal(all[id], &e) == nil && e.Type == "oauth" {
			b.WriteString(openCodeSum(all[id]))
		}
	}
	return b.String()
}
