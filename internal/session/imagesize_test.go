package session

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color/palette"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/tattsun/collie/internal/model"
)

func TestImageSize(t *testing.T) {
	m := newHomeTestManager(t)
	img := image.NewPaletted(image.Rect(0, 0, 37, 21), palette.Plan9)
	var p, j, g bytes.Buffer
	if err := png.Encode(&p, img); err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(&j, img, nil); err != nil {
		t.Fatal(err)
	}
	if err := gif.Encode(&g, img, nil); err != nil {
		t.Fatal(err)
	}
	b64 := func(s string) []byte {
		b, err := base64.StdEncoding.DecodeString(s)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	for _, c := range []struct {
		name string
		data []byte
		w, h int
	}{
		{"0000000000000001.png", p.Bytes(), 37, 21},
		{"0000000000000002.jpg", j.Bytes(), 37, 21},
		{"0000000000000003.gif", g.Bytes(), 37, 21},
		// libwebp's own: lossy 1×1, lossless 1×1, and the extended form.
		{"0000000000000004.webp", b64("UklGRiIAAABXRUJQVlA4IBYAAAAwAQCdASoBAAEADsD+JaQAA3AAAAAA"), 1, 1},
		{"0000000000000005.webp", b64("UklGRhoAAABXRUJQVlA4TA0AAAAvAAAAEAcQERGIiP4HAA=="), 1, 1},
		{"0000000000000006.webp", append([]byte("RIFF\x16\x00\x00\x00WEBPVP8X\x0a\x00\x00\x00\x00\x00\x00\x00"), 0x8f, 0x01, 0, 0x2b, 0x01, 0), 400, 300},
		// Not told: other kinds, and files that aren't what they are called.
		{"0000000000000007.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"/>`), 0, 0},
		{"0000000000000008.png", []byte("no image"), 0, 0},
		{"0000000000000009.webp", []byte("RIFF, but nothing of WebP's in it"), 0, 0},
	} {
		if err := os.WriteFile(filepath.Join(m.st.UploadsDir(), c.name), c.data, 0o600); err != nil {
			t.Fatal(err)
		}
		if w, h := m.imageSize(c.name); w != c.w || h != c.h {
			t.Errorf("%s: %d×%d, want %d×%d", c.name, w, h, c.w, c.h)
		}
	}
	if w, h := m.imageSize("00000000000000aa.png"); w != 0 || h != 0 {
		t.Errorf("an upload that is gone: %d×%d", w, h)
	}

	// A timeline from before the size was kept gets it as it is loaded.
	m.st.PutProject(model.Project{ID: "p1", Name: "web", Path: t.TempDir(), OwnerUser: "root"})
	m.st.PutSession(model.Session{ID: "s1", ProjectID: "p1", Owner: "root"})
	old := &model.Item{ID: "m-1", Kind: model.KindMedia, Done: true, Media: []model.Media{{ID: "0000000000000001.png", Mime: "image/png"}, {ID: "00000000000000aa.png", Mime: "image/png"}}}
	if err := m.st.AppendItem("s1", old); err != nil {
		t.Fatal(err)
	}
	items, _, err := m.Items(Actor{ID: "root", Admin: true}, "s1", 0, 10)
	if err != nil || len(items) != 1 {
		t.Fatalf("timeline: %v %v", items, err)
	}
	if md := items[0].Media; md[0].Width != 37 || md[0].Height != 21 || md[1].Width != 0 {
		t.Errorf("sizes: %+v", md)
	}
}
