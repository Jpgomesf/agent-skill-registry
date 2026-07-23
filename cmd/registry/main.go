package main

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/Jpgomesf/agent-skill-registry/internal/config"
)

// Build info, overridden at link time via
// -ldflags "-X main.version=... -X main.commit=...". Defaults keep `go run`
// and unstamped builds honest.
var (
	version = "dev"
	commit  = "none"
)

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "registry: "+err.Error())
		os.Exit(1)
	}
}

// run dispatches a subcommand. logOut is where the structured logger writes
// (os.Stdout in main; io.Discard in tests). Later milestones add "migrate" and
// "keys" arms to this switch — no cobra, just os.Args.
func run(args []string, logOut io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: registry <serve|migrate|keys>")
	}
	switch args[0] {
	case "serve":
		return runServe(context.Background())
	case "keys":
		return runKeys(args[1:], logOut)
	case "migrate":
		cfg, err := config.Load()
		if err != nil {
			return err
		}
		return runMigrate(context.Background(), args[1:], cfg.DatabaseURL)
	default:
		return fmt.Errorf("unknown subcommand %q (want serve|migrate|keys)", args[0])
	}
}
