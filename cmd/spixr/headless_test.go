package main

import (
	"testing"

	"spixr/internal/config"
)

func TestHeadlessStartArg(t *testing.T) {
	cfg := config.Default()

	// No roots and no path: normal start_dir resolution applies.
	if got := headlessStartArg("", cfg); got != "" {
		t.Fatalf("headlessStartArg(\"\", default) = %q, want empty", got)
	}
	// An explicit positional path always wins over configured roots.
	if got := headlessStartArg("photos", cfg); got != "photos" {
		t.Fatalf("explicit path = %q, want photos", got)
	}

	cfg.Web.Roots = []string{"~/Pictures", "~/Downloads"}
	if got := headlessStartArg("", cfg); got != "~/Pictures" {
		t.Fatalf("with roots = %q, want first root ~/Pictures", got)
	}
	if got := headlessStartArg(".", cfg); got != "." {
		t.Fatalf("explicit path with roots = %q, want .", got)
	}

	// Empty/whitespace entries are skipped; the first non-empty root wins.
	cfg.Web.Roots = []string{"  ", "  .  ", "~/other"}
	if got := headlessStartArg("", cfg); got != "." {
		t.Fatalf("first non-empty root = %q, want .", got)
	}
	cfg.Web.Roots = []string{"", "   "}
	if got := headlessStartArg("", cfg); got != "" {
		t.Fatalf("all-empty roots = %q, want empty", got)
	}
}
