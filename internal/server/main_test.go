package server

import (
	"os"
	"testing"

	"github.com/tattsun/collie/internal/sandbox"
	"github.com/tattsun/collie/internal/testguard"
)

// Nothing where a container mounts the sign-ins, nor in the credentials of
// the HOME the tests run with, may change (testguard).
func TestMain(m *testing.M) {
	os.Exit(testguard.Run(m, append(testguard.Under(sandbox.Home), "/opt/collie/github")...))
}
