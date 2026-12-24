//go:build !unix

package ops

import "io/fs"

func onDisk(fi fs.FileInfo) (int64, [2]uint64, uint64) { return fi.Size(), [2]uint64{}, 1 }
