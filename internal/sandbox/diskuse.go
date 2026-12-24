package sandbox

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"strings"
	"time"
)

// PodmanUse is the disk space Podman's own storage takes for Collie's
// user: images, the containers' own files (what they wrote outside the
// folders mounted into them) and volumes.
type PodmanUse struct {
	Images            int64 `json:"images"`
	ImagesReclaimable int64 `json:"imagesReclaimable"` // unused by any container
	ImageCount        int   `json:"imageCount"`
	Containers        int64 `json:"containers"`
	Volumes           int64 `json:"volumes"`
	// ByContainer is each project container's own files, by
	// "project/user".
	ByContainer map[string]int64 `json:"-"`
}

// DiskUse asks Podman how much space its storage takes.
func (m *Manager) DiskUse(ctx context.Context) (PodmanUse, error) {
	var u PodmanUse
	if !m.available {
		return u, ErrUnavailable
	}
	out, err := m.podman(ctx, "system", "df", "--format", "json")
	if err != nil {
		return u, err
	}
	var df []struct {
		Type           string `json:"Type"`
		Total          int    `json:"Total"`
		RawSize        int64  `json:"RawSize"`
		RawReclaimable int64  `json:"RawReclaimable"`
	}
	if err := json.Unmarshal([]byte(out), &df); err != nil {
		return u, err
	}
	for _, x := range df {
		switch {
		case x.Type == "Images":
			u.Images, u.ImagesReclaimable, u.ImageCount = x.RawSize, x.RawReclaimable, x.Total
		case x.Type == "Containers":
			u.Containers = x.RawSize
		case strings.Contains(x.Type, "Volumes"):
			u.Volumes = x.RawSize
		}
	}
	u.ByContainer = map[string]int64{}
	out, err = m.podman(ctx, "ps", "-a", "--size", "--format", "json", "--filter", "label=collie.project")
	if err != nil {
		return u, nil
	}
	var ps []struct {
		Labels map[string]string `json:"Labels"`
		Size   *struct {
			RW int64 `json:"rwSize"`
		} `json:"Size"`
	}
	if json.Unmarshal([]byte(out), &ps) == nil {
		for _, c := range ps {
			if c.Size != nil {
				u.ByContainer[c.Labels["collie.project"]+"/"+c.Labels["collie.user"]] += c.Size.RW
			}
		}
	}
	return u, nil
}

// SizeAsContainers is the disk space a folder takes, measured in Podman's
// user namespace, where files a container's root or other users made can
// be read (`podman unshare du`).
func (m *Manager) SizeAsContainers(dir string) (int64, error) {
	if !m.available {
		return 0, ErrUnavailable
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	out, err := m.podman(ctx, "unshare", "du", "-s", "-B1", "--", dir)
	if err != nil {
		return 0, err
	}
	f := strings.Fields(out)
	if len(f) == 0 {
		return 0, errors.New("du said nothing")
	}
	return strconv.ParseInt(f[0], 10, 64)
}

// RemoveAll deletes a folder with everything in it, also files a
// container's root or other users made there (in Podman's user namespace).
func (m *Manager) RemoveAll(dir string) error {
	if m.available {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		_, _ = m.podman(ctx, "unshare", "rm", "-rf", "--", dir)
		cancel()
	}
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if _, err := os.Lstat(dir); err == nil {
		return errors.New("some files could not be deleted")
	}
	return nil
}

// StoragePath is where rootless Podman keeps images and containers by
// default ("" if there is no such folder).
func StoragePath() string {
	base := os.Getenv("XDG_DATA_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		base = home + "/.local/share"
	}
	p := base + "/containers/storage"
	if _, err := os.Stat(p); err != nil {
		return ""
	}
	return p
}

// Ping checks that Podman answers.
func (m *Manager) Ping(ctx context.Context) error {
	if !m.available {
		return ErrUnavailable
	}
	_, err := m.podman(ctx, "version", "--format", "{{.Client.Version}}")
	return err
}
