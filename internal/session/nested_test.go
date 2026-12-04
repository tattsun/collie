package session

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
)

func TestNestedContainersAreAnAdminDecision(t *testing.T) {
	m, _ := newTestManager(t)
	m.st.PutProject(model.Project{ID: "pa", OwnerUser: "alice", Runtime: "container"})
	m.st.PutProject(model.Project{ID: "pr", OwnerUser: "root", Runtime: "container"})
	on, off := true, false
	if _, err := m.PatchProject(Actor{ID: "alice", Name: "alice"}, "pa", PatchProjectReq{Nested: &on}); err == nil {
		t.Error("a member allowed containers inside their project")
	}
	root := Actor{ID: "root", Name: "root", Admin: true}
	p, err := m.PatchProject(root, "pr", PatchProjectReq{Nested: &on})
	if err != nil || !p.Nested {
		t.Fatalf("admin could not turn it on: %v", err)
	}
	host := "host"
	if p, err = m.PatchProject(root, "pr", PatchProjectReq{Runtime: &host, Nested: &on}); err == nil {
		t.Error("nested containers on a host project")
	}
	if p, err = m.PatchProject(root, "pr", PatchProjectReq{Runtime: &host}); err != nil || p.Nested {
		t.Errorf("moving to the host kept nested (%v, %v)", p.Nested, err)
	}
	if p, err = m.PatchProject(root, "pr", PatchProjectReq{Nested: &off}); err != nil || p.Nested {
		t.Errorf("turning it off: %v", err)
	}
}

func TestGPUIsAnAdminDecision(t *testing.T) {
	dir := t.TempDir()
	was := sandbox.CDIDirs
	sandbox.CDIDirs = []string{dir}
	t.Cleanup(func() { sandbox.CDIDirs = was })
	_ = os.WriteFile(filepath.Join(dir, "nvidia.yaml"), []byte("kind: nvidia.com/gpu\ndevices:\n- name: all\n"), 0o644)
	m, _ := newTestManager(t)
	m.st.PutProject(model.Project{ID: "pa", OwnerUser: "alice", Runtime: "container"})
	m.st.PutProject(model.Project{ID: "pr", OwnerUser: "root", Runtime: "container"})
	m.st.PutProject(model.Project{ID: "hr", OwnerUser: "root", Runtime: "container", Home: true})
	gpu, none, other := "nvidia.com/gpu=all", "", "nvidia.com/gpu=3"
	if _, err := m.PatchProject(Actor{ID: "alice", Name: "alice"}, "pa", PatchProjectReq{GPU: &gpu}); err == nil {
		t.Error("a member gave their project a GPU")
	}
	root := Actor{ID: "root", Name: "root", Admin: true}
	if _, err := m.PatchProject(root, "pr", PatchProjectReq{GPU: &other}); err == nil {
		t.Error("took a GPU the server doesn't have")
	}
	if _, err := m.PatchProject(root, "hr", PatchProjectReq{GPU: &gpu}); err == nil {
		t.Error("Home got a GPU")
	}
	p, err := m.PatchProject(root, "pr", PatchProjectReq{GPU: &gpu})
	if err != nil || p.GPU != gpu {
		t.Fatalf("admin could not give it the GPU: %q %v", p.GPU, err)
	}
	host := "host"
	if p, err = m.PatchProject(root, "pr", PatchProjectReq{Runtime: &host, GPU: &gpu}); err == nil {
		t.Error("a GPU on a host project")
	}
	if p, err = m.PatchProject(root, "pr", PatchProjectReq{Runtime: &host}); err != nil || p.GPU != "" {
		t.Errorf("moving to the host kept the GPU (%q, %v)", p.GPU, err)
	}
	m.st.PutProject(model.Project{ID: "pg", OwnerUser: "root", Runtime: "container", GPU: gpu})
	if p, err = m.PatchProject(root, "pg", PatchProjectReq{GPU: &none}); err != nil || p.GPU != "" {
		t.Errorf("turning it off: %q %v", p.GPU, err)
	}
}
