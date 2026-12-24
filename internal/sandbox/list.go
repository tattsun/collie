package sandbox

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// List names every collie container and whether it runs (without the
// usage numbers All reports).
func (m *Manager) List() []ContainerInfo {
	if !m.available {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return m.containers(ctx, "")
}

// RunningList lists collie's running containers, or says why Podman
// couldn't.
func (m *Manager) RunningList() ([]ContainerInfo, error) {
	if !m.available {
		return nil, errors.New("podman isn't available")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	list, err := m.containersErr(ctx, "")
	if err != nil {
		return nil, err
	}
	run := list[:0]
	for _, c := range list {
		if c.Running {
			run = append(run, c)
		}
	}
	return run, nil
}

// RunningByUser counts the running containers of each user (by ID; those
// of no one under ""), or says why Podman couldn't.
func (m *Manager) RunningByUser() (map[string]int, error) {
	list, err := m.RunningList()
	if err != nil {
		return nil, err
	}
	n := map[string]int{}
	for _, c := range list {
		n[c.UserID]++
	}
	return n, nil
}

// ReadOnlyMounts lists where a user's container for a project has
// read-only mounts (for Home: the projects it may read).
func (m *Manager) ReadOnlyMounts(projectID, userID string) ([]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	out, err := m.podman(ctx, "container", "inspect", "--format", "{{json .Mounts}}", Name(projectID, userID))
	if err != nil {
		return nil, err
	}
	var ms []struct {
		Destination string
		RW          bool
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &ms); err != nil {
		return nil, err
	}
	var ro []string
	for _, x := range ms {
		if !x.RW {
			ro = append(ro, x.Destination)
		}
	}
	return ro, nil
}
