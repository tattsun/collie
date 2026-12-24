//go:build !unix

package ops

import "errors"

func statfs(string) (fsStat, error) {
	return fsStat{}, errors.New("free space is not known on this system")
}
