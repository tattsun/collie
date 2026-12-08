//go:build !linux

package seal

import (
	"fmt"
	"io"
)

func outer(_ string, _ []string, stderr io.Writer) int {
	fmt.Fprintln(stderr, "collie seal: sealing an agent off needs Linux")
	return 125
}

func inner(_ Spec, _ []string, stderr io.Writer) int { return outer("", nil, stderr) }
