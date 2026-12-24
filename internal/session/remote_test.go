package session

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/model"
)

type fakeRemote struct {
	mu        sync.Mutex
	calls     []string
	connected []*Client
}

func (f *fakeRemote) log(s string) {
	f.mu.Lock()
	f.calls = append(f.calls, s)
	f.mu.Unlock()
}

func (f *fakeRemote) Projects(uid string) []model.Project {
	if uid != "alice" {
		return nil
	}
	return []model.Project{{ID: "rp1", Name: "remote project", OwnerUser: "alice"}}
}

func (f *fakeRemote) Sessions(uid string) []model.Session {
	if uid != "alice" {
		return nil
	}
	return []model.Session{{ID: "rs1", ProjectID: "rp1", Owner: "alice"}}
}

func (f *fakeRemote) Connected(c *Client) {
	f.mu.Lock()
	f.connected = append(f.connected, c)
	f.mu.Unlock()
}

func (f *fakeRemote) Subscribe(c *Client, sid string) (bool, error) {
	f.log("sub " + sid)
	return sid == "rs1", nil
}
func (f *fakeRemote) Unsubscribe(c *Client, sid string) { f.log("unsub " + sid) }
func (f *fakeRemote) Seen(a Actor, sid string)          { f.log("seen " + sid + " " + a.ID) }
func (f *fakeRemote) CommentsSeen(a Actor, sid string)  { f.log("cseen " + sid + " " + a.ID) }

func drain(c *Client) []string {
	var out []string
	for {
		select {
		case b := <-c.Send:
			var m struct {
				T  string `json:"t"`
				ID string `json:"id"`
			}
			_ = json.Unmarshal(b, &m)
			out = append(out, strings.TrimSpace(m.T+" "+m.ID))
		default:
			return out
		}
	}
}

func TestRemoteProjectsAndSessions(t *testing.T) {
	m, _ := newTestManager(t)
	local := model.Project{ID: "lp1", Name: "local", OwnerUser: "alice"}
	m.st.PutProject(local)
	m.st.PutSession(model.Session{ID: "ls1", ProjectID: "lp1", Owner: "alice"})
	f := &fakeRemote{}
	m.SetRemote(f)

	ids := func(ps []model.Project, ss []model.Session) string {
		var out []string
		for _, p := range ps {
			out = append(out, p.ID)
		}
		for _, s := range ss {
			out = append(out, s.ID)
		}
		return strings.Join(out, " ")
	}
	if got := ids(m.ClientProjects("alice"), m.ClientSessions("alice")); got != "lp1 rp1 ls1 rs1" {
		t.Fatalf("alice's view: %q", got)
	}
	if got := ids(m.ClientProjects("bob"), m.ClientSessions("bob")); got != "" {
		t.Fatalf("bob's view: %q", got)
	}
	// Collie's own lists (Home's tools and so on) stay local.
	if got := ids(m.VisibleProjects("alice"), m.VisibleSessions("alice")); got != "lp1 ls1" {
		t.Fatalf("visible: %q", got)
	}

	c := NewClient("alice", "", func() {})
	other := NewClient("bob", "", func() {})
	m.hub.Add(c)
	m.hub.Add(other)
	if len(f.connected) != 2 || f.connected[0] != c {
		t.Fatalf("connected: %v", f.connected)
	}
	c.Init(m.ClientProjects("alice"), m.ClientSessions("alice"))

	// Remote IDs go to the Remote; local ones don't.
	if err := m.Subscribe(c, "rs1"); err != nil {
		t.Fatal(err)
	}
	m.Unsubscribe(c, "rs1")
	m.Seen(Actor{ID: "alice"}, "rs1")
	m.CommentsSeen(Actor{ID: "alice"}, "rs1")
	m.Seen(Actor{ID: "alice"}, "ls1")
	m.Unsubscribe(c, "ls1")
	if err := m.Subscribe(c, "nope"); err == nil {
		t.Fatal("subscribed to an unknown session")
	}
	want := "sub rs1,unsub rs1,seen rs1 alice,cseen rs1 alice,sub nope"
	if got := strings.Join(f.calls, ","); got != want {
		t.Fatalf("remote calls %q, want %q", got, want)
	}
	drain(c)

	// Changes go to the user's own pages; a removal only where it was known.
	m.PushRemoteSession("alice", "rs2", &model.Session{ID: "rs2", Owner: "alice"})
	m.PushRemoteSession("alice", "rs2", nil)
	m.PushRemoteSession("alice", "rs3", nil)
	m.PushRemoteProject("alice", "rp1", nil)
	if got := strings.Join(drain(c), ","); got != "session,session_del rs2,project_del rp1" {
		t.Fatalf("alice got %q", got)
	}
	if got := drain(other); len(got) != 0 {
		t.Fatalf("bob got %v", got)
	}

	m.hub.Remove(c)
	select {
	case <-c.Done():
	case <-time.After(time.Second):
		t.Fatal("Done not closed")
	}
	m.hub.Remove(c) // twice is fine
}

// schedRemote also has schedules elsewhere.
type schedRemote struct{ fakeRemote }

func (f *schedRemote) Schedules(uid string) []model.Schedule {
	if uid != "alice" {
		return nil
	}
	return []model.Schedule{{ID: "rsc1", ProjectID: "rp1", Owner: "alice"}}
}

func TestRemoteSchedules(t *testing.T) {
	m, _ := newTestManager(t)
	m.st.PutSchedule(model.Schedule{ID: "lsc1", ProjectID: "lp1", Owner: "alice"})
	ids := func(list []model.Schedule) string {
		var out []string
		for _, sc := range list {
			out = append(out, sc.ID)
		}
		return strings.Join(out, " ")
	}
	m.SetRemote(&fakeRemote{}) // without schedules
	if got := ids(m.ClientSchedules("alice")); got != "lsc1" {
		t.Fatalf("without remote schedules: %q", got)
	}
	m.SetRemote(&schedRemote{})
	if got := ids(m.ClientSchedules("alice")); got != "lsc1 rsc1" {
		t.Fatalf("alice's: %q", got)
	}
	if got := ids(m.ClientSchedules("bob")); got != "" {
		t.Fatalf("bob's: %q", got)
	}
	if got := ids(m.Schedules("alice")); got != "lsc1" {
		t.Fatalf("Collie's own list: %q", got)
	}
	c := NewClient("alice", "", func() {})
	other := NewClient("bob", "", func() {})
	m.hub.Add(c)
	m.hub.Add(other)
	drain(c)
	drain(other)
	m.PushRemoteSchedule("alice", "rsc1", &model.Schedule{ID: "rsc1", Owner: "alice"})
	m.PushRemoteSchedule("alice", "rsc1", nil)
	if got := strings.Join(drain(c), ","); got != "schedule,schedule_del rsc1" {
		t.Fatalf("alice got %q", got)
	}
	if got := drain(other); len(got) != 0 {
		t.Fatalf("bob got %v", got)
	}
}
