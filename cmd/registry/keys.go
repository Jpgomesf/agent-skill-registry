package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/Jpgomesf/agent-skill-registry/internal/auth"
	"github.com/Jpgomesf/agent-skill-registry/internal/config"
	"github.com/Jpgomesf/agent-skill-registry/internal/registry"
)

// keyCreator is the subset of *registry.Service the subcommand needs.
type keyCreator interface {
	CreateKey(ctx context.Context, req registry.CreateKeyRequest) (registry.CreateKeyResult, error)
}

// runKeys dispatches `registry keys <sub>`. Only `create` is supported.
func runKeys(args []string, out io.Writer) error {
	if len(args) < 1 || args[0] != "create" {
		return errors.New("usage: registry keys create --owner <name> [--name <label>] [--scopes reader,publisher,admin]")
	}
	ctx := context.Background()
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	db, err := openStore(ctx, cfg)
	if err != nil {
		return err
	}
	defer db.Close()
	// CreateKey touches only owners+keys; blob store and metrics are unused here.
	svc := newService(db, nil, nil, cfg)
	return runKeysCreate(ctx, svc, args[1:], out)
}

// runKeysCreate parses `keys create` flags, mints a key, and prints the
// one-time plaintext.
func runKeysCreate(ctx context.Context, svc keyCreator, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("keys create", flag.ContinueOnError)
	owner := fs.String("owner", "", "owner name (created if new)")
	name := fs.String("name", "default", "human label for the key")
	scopes := fs.String("scopes", "reader", "comma-separated scopes: reader,publisher,admin")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *owner == "" {
		return errors.New("keys create: --owner is required")
	}
	parsed := make([]auth.Scope, 0)
	for _, s := range strings.Split(*scopes, ",") {
		if s = strings.TrimSpace(s); s != "" {
			parsed = append(parsed, auth.Scope(s))
		}
	}
	res, err := svc.CreateKey(ctx, registry.CreateKeyRequest{
		OwnerName: *owner, Name: *name, Scopes: parsed,
	})
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "API key created (store securely — shown once):\n  id:  %s\n  key: %s\n", res.KeyID, res.Plaintext)
	return err
}
