package main

import (
	"fmt"
	"io"
	"os"

	"github.com/Jpgomesf/agent-skill-registry/internal/config"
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
		cfg, err := config.Load()
		if err != nil {
			return err
		}
		logger := newLogger(logOut, cfg.LogLevel)
		return serve(cfg, logger)
	default:
		return fmt.Errorf("unknown subcommand %q (want serve|migrate|keys)", args[0])
	}
}
