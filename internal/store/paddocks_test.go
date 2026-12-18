package store

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/tattsun/collie/internal/model"
)

// A state from before paddocks loads with everything in the default
// paddock; paddocks and the folders kept from the default Home are saved.
func TestPaddocksPersistAndOldStateLoads(t *testing.T) {
	dir := t.TempDir()
	old := `{"projects":[{"id":"p","name":"demo","path":"/tmp/demo","ownerUser":"alice"}],"schedules":[]}`
	if err := os.WriteFile(filepath.Join(dir, "state.json"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	oldIssues := `{"issues":[],"epics":[{"id":"e","name":"E","ownerUser":"alice"}]}`
	if err := os.WriteFile(filepath.Join(dir, IssuesFile), []byte(oldIssues), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if p, ok := st.Project("p"); !ok || p.Paddock != "" || p.Name != "demo" {
		t.Fatalf("old project: %+v, %v", p, ok)
	}
	if e, ok := st.Epic("e"); !ok || e.Paddock != "" {
		t.Fatalf("old epic: %+v, %v", e, ok)
	}
	if len(st.Paddocks()) != 0 || len(st.Walled()) != 0 {
		t.Fatalf("paddocks from nowhere: %v %v", st.Paddocks(), st.Walled())
	}

	st.PutPaddock(model.Paddock{ID: "pd", Name: "Acme", OwnerUser: "alice", NetAllow: []string{"api.acme.example"}})
	st.UpdateProject("p", func(x *model.Project) { x.Paddock = "pd" })
	st.SetWalled([]string{"/tmp/left"})
	if err := st.Flush(); err != nil {
		t.Fatal(err)
	}
	st2, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if pd, ok := st2.Paddock("pd"); !ok || pd.Name != "Acme" || !slices.Equal(pd.NetAllow, []string{"api.acme.example"}) {
		t.Errorf("paddock: %+v, %v", pd, ok)
	}
	if p, _ := st2.Project("p"); p.Paddock != "pd" {
		t.Errorf("project's paddock: %q", p.Paddock)
	}
	if !slices.Equal(st2.Walled(), []string{"/tmp/left"}) {
		t.Errorf("walled: %v", st2.Walled())
	}
	// A copy, not the store's own.
	pd, _ := st2.Paddock("pd")
	pd.NetAllow[0] = "x"
	if again, _ := st2.Paddock("pd"); again.NetAllow[0] != "api.acme.example" {
		t.Error("Paddock hands out the store's slice")
	}
}
