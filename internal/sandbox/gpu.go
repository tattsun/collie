package sandbox

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/tattsun/collie/internal/model"
)

// GPUs: a project's containers, or a Home's, can get a GPU of the
// server's, which Podman passes in by its CDI name ("nvidia.com/gpu=all").
// The GPU's toolkit describes its devices in CDI spec files (the NVIDIA
// Container Toolkit: `nvidia-ctk cdi generate --output=/etc/cdi/nvidia.yaml`),
// which Collie reads to offer them.

// CDIDirs are where Podman looks for CDI specs (a variable for tests).
var CDIDirs = []string{"/etc/cdi", "/var/run/cdi"}

var cdiNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*/[a-zA-Z0-9][a-zA-Z0-9._-]*=[a-zA-Z0-9][a-zA-Z0-9_.:-]*$`)

// ValidDeviceName reports whether s is a fully qualified CDI device name.
func ValidDeviceName(s string) bool { return cdiNameRe.MatchString(s) }

// GPUs lists the devices the server's CDI specs describe, GPUs first, as
// Podman's --device takes them.
func GPUs() []string {
	var out []string
	for _, dir := range CDIDirs {
		ents, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range ents {
			ext := filepath.Ext(e.Name())
			if e.IsDir() || (ext != ".yaml" && ext != ".yml" && ext != ".json") {
				continue
			}
			b, err := os.ReadFile(filepath.Join(dir, e.Name()))
			if err != nil || len(b) > 4<<20 {
				continue
			}
			for _, d := range cdiDevices(b, ext == ".json") {
				if ValidDeviceName(d) && !slices.Contains(out, d) {
					out = append(out, d)
				}
			}
		}
	}
	gpu := func(d string) bool { return strings.Contains(strings.SplitN(d, "=", 2)[0], "gpu") }
	slices.SortStableFunc(out, func(a, b string) int {
		switch {
		case gpu(a) && !gpu(b):
			return -1
		case gpu(b) && !gpu(a):
			return 1
		}
		return strings.Compare(a, b)
	})
	return out
}

// HasGPU reports whether the server's CDI specs describe the device.
func HasGPU(device string) bool { return slices.Contains(GPUs(), device) }

// errGPUGone: a project's or a Home's GPU is no longer described on the
// server. A Home's is its user's to turn off, admin or not, where its
// setting is (a paddock's Home has it on the paddock's page).
func errGPUGone(p model.Project) error {
	whose, off := "the project's GPU", "an admin turns the GPU off in Project → Settings"
	if p.Home {
		whose, off = "Home's GPU", "turn the GPU off in Settings → How agents work → GPU for Home"
		if p.Paddock != "" {
			off = "turn GPU for Home off on this paddock's page in Settings → Paddocks"
		}
	}
	return fmt.Errorf("%s %s is not on this server (no CDI spec describes it): regenerate the spec (nvidia-ctk cdi generate), or %s", whose, p.GPU, off)
}

// cdiDevices reads the device names out of a CDI spec ("kind=name").
// JSON specs are decoded; YAML ones, as the toolkits write them, are read
// line by line: the top-level kind, and the name of each item of the
// top-level devices list.
func cdiDevices(b []byte, isJSON bool) []string {
	if isJSON || bytes.HasPrefix(bytes.TrimSpace(b), []byte("{")) {
		var spec struct {
			Kind    string `json:"kind"`
			Devices []struct {
				Name string `json:"name"`
			} `json:"devices"`
		}
		if json.Unmarshal(b, &spec) != nil || spec.Kind == "" {
			return nil
		}
		var out []string
		for _, d := range spec.Devices {
			out = append(out, spec.Kind+"="+d.Name)
		}
		return out
	}
	var kind string
	var names []string
	inDevices := false
	item := -1 // the column of the devices list's item marker
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), " \t\r")
		trimmed := strings.TrimLeft(line, " ")
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		indent := len(line) - len(trimmed)
		if indent == 0 && !strings.HasPrefix(trimmed, "- ") {
			key, val, _ := strings.Cut(trimmed, ":")
			inDevices = key == "devices"
			item = -1
			if key == "kind" {
				kind = unquote(val)
			}
			continue
		}
		if !inDevices {
			continue
		}
		if strings.HasPrefix(trimmed, "- ") && (item < 0 || indent == item) {
			item = indent
			trimmed, indent = trimmed[2:], indent+2
		}
		if item >= 0 && indent == item+2 {
			if v, ok := strings.CutPrefix(trimmed, "name:"); ok {
				names = append(names, unquote(v))
			}
		}
	}
	if kind == "" {
		return nil
	}
	out := make([]string, 0, len(names))
	for _, n := range names {
		out = append(out, kind+"="+n)
	}
	return out
}

func unquote(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.Index(s, " #"); i >= 0 {
		s = strings.TrimSpace(s[:i])
	}
	if len(s) >= 2 && (s[0] == '"' || s[0] == '\'') && s[len(s)-1] == s[0] {
		s = s[1 : len(s)-1]
	}
	return s
}
