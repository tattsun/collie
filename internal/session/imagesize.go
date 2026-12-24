package session

import (
	"encoding/binary"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"

	"github.com/tattsun/collie/internal/model"
)

// The size of the images the agent shows goes with them on the timeline, so
// that the page can keep the room for one before it has loaded: otherwise
// the chat moves under the reader's finger as they arrive.

// imageSize is an image's size in pixels, read from the start of the upload
// (0, 0 for one it can't tell, and for what isn't a png, jpeg, gif or webp).
func (m *Manager) imageSize(name string) (int, int) {
	p, ok := m.UploadPath(name)
	if !ok {
		return 0, 0
	}
	var config func(io.Reader) (image.Config, error)
	switch filepath.Ext(name) {
	case ".png":
		config = png.DecodeConfig
	case ".jpg", ".jpeg":
		config = jpeg.DecodeConfig
	case ".gif":
		config = gif.DecodeConfig
	case ".webp":
		config = webpConfig
	default:
		return 0, 0
	}
	f, err := os.Open(p)
	if err != nil {
		return 0, 0
	}
	defer f.Close()
	// (A jpeg may carry a lot before its size: a color profile, a preview.)
	c, err := config(io.LimitReader(f, 4<<20))
	if err != nil || c.Width <= 0 || c.Height <= 0 {
		return 0, 0
	}
	return c.Width, c.Height
}

// webpConfig reads a WebP image's size from its first chunk: VP8 (lossy),
// VP8L (lossless) or VP8X (with animation, a profile…).
func webpConfig(r io.Reader) (image.Config, error) {
	var b [30]byte
	if _, err := io.ReadFull(r, b[:]); err != nil {
		return image.Config{}, err
	}
	if string(b[:4]) != "RIFF" || string(b[8:12]) != "WEBP" {
		return image.Config{}, image.ErrFormat
	}
	u16 := func(i int) int { return int(binary.LittleEndian.Uint16(b[i:])) }
	u24 := func(i int) int { return u16(i) | int(b[i+2])<<16 }
	switch string(b[12:16]) {
	case "VP8 ":
		if b[23] == 0x9d && b[24] == 0x01 && b[25] == 0x2a {
			return image.Config{Width: u16(26) & 0x3fff, Height: u16(28) & 0x3fff}, nil
		}
	case "VP8L":
		if b[20] == 0x2f {
			v := binary.LittleEndian.Uint32(b[21:])
			return image.Config{Width: int(v&0x3fff) + 1, Height: int(v>>14&0x3fff) + 1}, nil
		}
	case "VP8X":
		return image.Config{Width: u24(24) + 1, Height: u24(27) + 1}, nil
	}
	return image.Config{}, image.ErrFormat
}

// sizeMedia fills in the size of the images on a timeline from before
// Collie kept it.
func (m *Manager) sizeMedia(items []*model.Item) {
	for _, it := range items {
		for i := range it.Media {
			if md := &it.Media[i]; md.Width == 0 {
				md.Width, md.Height = m.imageSize(md.ID)
			}
		}
	}
}
