// Command collie is a small self-hosted web UI for running and steering many
// Claude Code / Codex sessions from any device on your tailnet.
package main

import "github.com/tattsun/collie/internal/app"

func main() {
	app.Main(app.Options{})
}
