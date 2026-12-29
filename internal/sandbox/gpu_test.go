package sandbox

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/model"
)

// What `nvidia-ctk cdi generate` writes (shortened).
const nvidiaSpec = `---
cdiVersion: 0.5.0
containerEdits:
  deviceNodes:
  - path: /dev/nvidia-modeset
  - path: /dev/nvidiactl
  env:
  - NVIDIA_VISIBLE_DEVICES=void
  hooks:
  - args:
    - nvidia-cdi-hook
    - create-symlinks
    hookName: createContainer
    path: /usr/bin/nvidia-cdi-hook
  mounts:
  - containerPath: /usr/bin/nvidia-smi
    hostPath: /usr/bin/nvidia-smi
    options:
    - ro
devices:
- containerEdits:
    deviceNodes:
    - path: /dev/nvidia0
  name: "0"
- containerEdits:
    deviceNodes:
    - path: /dev/nvidia0
  name: GPU-6f1d0c9e-2a4b-4c3e-9a1b-0d2e3f4a5b6c
- containerEdits:
    deviceNodes:
    - path: /dev/nvidia0
  name: all
kind: nvidia.com/gpu
`

func TestCDIDevices(t *testing.T) {
	want := []string{"nvidia.com/gpu=0", "nvidia.com/gpu=GPU-6f1d0c9e-2a4b-4c3e-9a1b-0d2e3f4a5b6c", "nvidia.com/gpu=all"}
	if got := cdiDevices([]byte(nvidiaSpec), false); !slices.Equal(got, want) {
		t.Errorf("nvidia-ctk's YAML: %q", got)
	}
	indented := "kind: 'amd.com/gpu'  # AMD\ndevices:\n  - name: all\n    containerEdits:\n      deviceNodes:\n        - path: /dev/kfd\n  - name: \"1\"\n"
	if got := cdiDevices([]byte(indented), false); !slices.Equal(got, []string{"amd.com/gpu=all", "amd.com/gpu=1"}) {
		t.Errorf("indented list: %q", got)
	}
	js := `{"cdiVersion":"0.6.0","kind":"intel.com/gpu","devices":[{"name":"card0","containerEdits":{}}]}`
	if got := cdiDevices([]byte(js), true); !slices.Equal(got, []string{"intel.com/gpu=card0"}) {
		t.Errorf("JSON: %q", got)
	}
	if got := cdiDevices([]byte("devices:\n- name: x\n"), false); got != nil {
		t.Errorf("no kind: %q", got)
	}

	dir := t.TempDir()
	was := CDIDirs
	CDIDirs = []string{filepath.Join(dir, "none"), dir}
	t.Cleanup(func() { CDIDirs = was })
	_ = os.WriteFile(filepath.Join(dir, "nvidia.yaml"), []byte(nvidiaSpec), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "a-other.json"), []byte(`{"kind":"example.com/fpga","devices":[{"name":"x"}]}`), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("kind: no.com/gpu\ndevices:\n- name: a\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "bad.yaml"), []byte("kind: bad kind/gpu\ndevices:\n- name: a b\n"), 0o644)
	if got := GPUs(); !slices.Equal(got, append(want, "example.com/fpga=x")) {
		t.Errorf("GPUs() = %q", got)
	}
	if !HasGPU("nvidia.com/gpu=all") || HasGPU("nvidia.com/gpu=7") {
		t.Error("HasGPU")
	}
}

func TestGPUArgs(t *testing.T) {
	m := newTestManager(t)
	args := m.runArgs(Spec{Project: model.Project{ID: "p1", Path: "/x/p", GPU: "nvidia.com/gpu=all"}, UserID: "u1"}, nil)
	if !strings.Contains(strings.Join(args, " "), "--device nvidia.com/gpu=all") {
		t.Errorf("no GPU in %q", args)
	}
	if args := m.runArgs(Spec{Project: model.Project{ID: "p1", Path: "/x/p"}, UserID: "u1"}, nil); slices.Contains(args, "--device") {
		t.Errorf("a device without a GPU: %q", args)
	}
	if _, err := m.runOnceArgs(RunSpec{Cmd: []string{"true"}, Devices: []string{"--privileged"}}, "x", ""); err == nil {
		t.Error("took an option for a device")
	}
}

// A Home's container gets its GPU as a project's does. One the server no
// longer describes keeps the container from starting, and the reason says
// where whoever may do so turns it off.
func TestHomeGPU(t *testing.T) {
	was := CDIDirs
	CDIDirs = []string{t.TempDir()}
	t.Cleanup(func() { CDIDirs = was })
	const gpu = "nvidia.com/gpu=0"
	_ = os.WriteFile(filepath.Join(CDIDirs[0], "nvidia.yaml"), []byte("kind: nvidia.com/gpu\ndevices:\n- name: \"0\"\n"), 0o644)
	m := newTestManager(t)
	home := model.Project{ID: "h1", Path: t.TempDir(), Home: true, GPU: gpu}
	args := m.runArgs(Spec{Project: home, UserID: "u1"}, nil)
	if i := slices.Index(args, "--device"); i < 0 || args[i+1] != gpu {
		t.Errorf("no GPU in %q", args)
	}
	home.GPU = ""
	if without := m.runArgs(Spec{Project: home, UserID: "u1"}, nil); slices.Contains(without, "--device") || len(without) != len(args)-2 {
		t.Errorf("without a GPU: %q", without)
	}

	m.cfg.Podman, m.available = fakePodman(t, "0"), true
	for _, c := range []struct {
		p         model.Project
		whose, at string
	}{
		{model.Project{ID: "p1"}, "the project's GPU ", "an admin turns the GPU off in Project → Settings"},
		{model.Project{ID: "h1", Home: true}, "Home's GPU ", "or turn the GPU off in Settings → How agents work → GPU for Home"},
		{model.Project{ID: "h2", Home: true, Paddock: "pd"}, "Home's GPU ", "or turn GPU for Home off on this paddock's page in Settings → Paddocks"},
	} {
		c.p.Path = t.TempDir()
		c.p.GPU = gpu
		if err := m.Ensure(Spec{Project: c.p, UserID: "u1"}, true); err != nil {
			t.Errorf("%s with its GPU there: %v", c.p.ID, err)
		}
		c.p.GPU = "nvidia.com/gpu=7"
		err := m.Ensure(Spec{Project: c.p, UserID: "u1"}, true)
		if err == nil || !strings.HasPrefix(err.Error(), c.whose+c.p.GPU+" is not on this server") || !strings.HasSuffix(err.Error(), c.at) {
			t.Errorf("%s without: %v", c.p.ID, err)
		}
	}
}

// TestGPURealPodman passes a CDI device to a real container: a stand-in
// "GPU" whose spec sets a variable and mounts a file (rootless Podman
// binds device nodes at their own path, so a made-up one can't be used),
// read by Podman from a temporary spec folder.
func TestGPURealPodman(t *testing.T) {
	if os.Getenv("COLLIE_PODMAN_E2E") == "" {
		t.Skip("set COLLIE_PODMAN_E2E=1 to run in a real container")
	}
	dir := t.TempDir()
	info := filepath.Join(dir, "info")
	_ = os.WriteFile(info, []byte("fake gpu\n"), 0o644)
	spec := "cdiVersion: 0.5.0\nkind: example.com/gpu\ndevices:\n- name: all\n  containerEdits:\n    env:\n    - FAKE_GPU=yes\n    mounts:\n    - hostPath: " + info + "\n      containerPath: /run/fakegpu\n      options: [ro, bind]\n"
	if err := os.WriteFile(filepath.Join(dir, "fake.yaml"), []byte(spec), 0o644); err != nil {
		t.Fatal(err)
	}
	conf := filepath.Join(dir, "containers.conf")
	_ = os.WriteFile(conf, []byte("[engine]\ncdi_spec_dirs = [\""+dir+"\"]\n"), 0o644)
	t.Setenv("CONTAINERS_CONF_OVERRIDE", conf)
	was := CDIDirs
	CDIDirs = []string{dir}
	t.Cleanup(func() { CDIDirs = was })

	m := newTestManager(t)
	m.cfg.Podman, m.available, m.tag = "podman", true, "localhost/collie-agent:latest"
	if got := m.Status().GPUs; !slices.Equal(got, []string{"example.com/gpu=all"}) {
		t.Fatalf("status lists %q", got)
	}
	r, err := m.RunOnce(context.Background(), RunSpec{Cmd: []string{"/bin/sh", "-c", "echo $FAKE_GPU; cat /run/fakegpu"},
		Devices: []string{"example.com/gpu=all"}, Timeout: time.Minute, Name: "collie-e2e-gpu-"})
	if err != nil || strings.Fields(r.Stdout) == nil || strings.Join(strings.Fields(r.Stdout), " ") != "yes fake gpu" {
		t.Errorf("in the container: %q %q %v", r.Stdout, r.Stderr, err)
	}
}
