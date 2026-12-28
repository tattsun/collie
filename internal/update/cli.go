package update

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"
)

// Main implements `collie update`: show the running and the latest
// version, or with --rollback go back to the version before the last
// update. (`collie update apply` is the internal apply step.)
// Main is `collie update`: cfg holds the defaults its flags change.
func Main(args []string, cfg Config) int {
	if len(args) > 0 && args[0] == "apply" {
		return runApply(args[1:])
	}
	for _, a := range args {
		if a == "--rollback" || a == "-rollback" {
			return runRollback(args, cfg.Current, cfg.DataDir)
		}
	}
	fs := flag.NewFlagSet("update", flag.ExitOnError)
	data := fs.String("data", cfg.DataDir, "data directory")
	repo := fs.String("update-repo", cfg.Repo, "GitHub repository (owner/name) releases come from")
	_ = fs.Bool("rollback", false, "go back to the version before the last update (its options: collie update --rollback --help)")
	_ = fs.Parse(args)
	cfg.Repo, cfg.DataDir = *repo, *data
	u := New(cfg)
	fmt.Printf("collie %s\n", cfg.Current)
	if *repo == "" {
		fmt.Println("update checks are turned off (--update-repo)")
		return 0
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := u.Check(ctx); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	st := u.Status()
	if !st.Available {
		fmt.Printf("up to date (latest release: %s)\n", st.Latest)
		return 0
	}
	fmt.Printf("update available: %s (%s)\n", st.Latest, st.URL)
	fmt.Println("install it from Settings → Updates in the web UI")
	if st.Last != nil && !st.Last.OK {
		fmt.Printf("last update attempt (%s → %s) failed: %s\n", st.Last.From, st.Last.To, st.Last.Error)
	}
	return 0
}
