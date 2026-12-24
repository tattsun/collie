//go:build unix

package ops

import (
	"io/fs"
	"syscall"
)

// onDisk is the space a file takes (its allocated blocks), its identity
// and its number of names.
func onDisk(fi fs.FileInfo) (int64, [2]uint64, uint64) {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return fi.Size(), [2]uint64{}, 1
	}
	return int64(st.Blocks) * 512, [2]uint64{uint64(st.Dev), uint64(st.Ino)}, uint64(st.Nlink)
}
