package main

import (
	"io"
	"strings"
	"testing"
)

func TestRun_NoArgs(t *testing.T) {
	err := run(nil, io.Discard)
	if err == nil {
		t.Fatal("run(nil) = nil, want usage error")
	}
	if !strings.Contains(err.Error(), "usage") {
		t.Errorf("run(nil) error = %q, want it to mention usage", err.Error())
	}
}

func TestRun_UnknownSubcommand(t *testing.T) {
	err := run([]string{"frobnicate"}, io.Discard)
	if err == nil {
		t.Fatal("run([frobnicate]) = nil, want error")
	}
	if !strings.Contains(err.Error(), "frobnicate") {
		t.Errorf("run error = %q, want it to name the bad subcommand", err.Error())
	}
}
