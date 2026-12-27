package cli

import (
	"context"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"progress-bar-3000/internal/app"
	"progress-bar-3000/internal/config"
	"progress-bar-3000/internal/progress"
)

func TestBarSortFlag(t *testing.T) {
	for mode, want := range map[string]string{
		"index":        "zulu\nalpha\nbeta",
		"name":         "alpha\nbeta\nzulu",
		"newest-first": "beta\nalpha\nzulu",
		"oldest-first": "zulu\nalpha\nbeta",
	} {
		t.Run(mode, func(t *testing.T) {
			cmd := NewRootCommand(func(cfg config.Config) error {
				m := app.NewModel(cfg, progress.State{})
				if got := m.View().Content; got != want {
					t.Fatalf("got %q, want %q", got, want)
				}
				return nil
			})
			cmd.SetArgs([]string{"--bar", "zulu", "--bar", "alpha", "--bar", "beta", "--bar-sort", mode, "--format", "%{bar}"})
			if err := cmd.Execute(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestBarSortTmuxInitialFrame(t *testing.T) {
	for _, mode := range []string{"name", "newest-first", "oldest-first"} {
		t.Run(mode, func(t *testing.T) {
			fake := newFakeTmux(t)
			deps := fake.dependencies()
			run := deps.run
			deps.run = func(ctx context.Context, args ...string) (string, error) {
				if slices.Contains(args, "#{pane_height}") {
					return "4", nil
				}
				if slices.Contains(args, "capture-pane") {
					if mode == "oldest-first" {
						return "web 0%\ntest\napi 0%\n\n", nil
					}
					return "api 0%\n\nweb 0%\ntest\n", nil
				}
				return run(ctx, args...)
			}
			cmd := newTmuxStartCommandWith(deps)
			cmd.SetOut(io.Discard)
			cmd.SetArgs([]string{"--bar", "web=test", "--bar", "api", "--bar-sort", mode, "--timeout", "250ms"})
			if err := cmd.Execute(); err != nil {
				t.Fatal(err)
			}
			split := fake.command("split-window")
			renderer := split[len(split)-1]
			if !strings.Contains(renderer, "'--bar-sort' '"+mode+"'") || strings.Index(renderer, "'web=test'") > strings.Index(renderer, "'api'") {
				t.Fatal(renderer)
			}
		})
	}
}

func TestRejectInvalidBarSort(t *testing.T) {
	f := newFakeTmux(t)
	for _, cmd := range []*cobra.Command{newTmuxStartCommandWith(f.dependencies()), NewRootCommand(func(config.Config) error { t.Fatal("started renderer"); return nil })} {
		cmd.SetArgs([]string{"--bar", "api", "--bar-sort", "random"})
		if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "newest-first") || !strings.Contains(err.Error(), "oldest-first") {
			t.Fatalf("bad sort error: %v", err)
		}
	}
	if len(f.commands) > 0 {
		t.Fatal("called tmux before validation")
	}
}

func TestBarPinsStartup(t *testing.T) {
	cmd := NewRootCommand(func(cfg config.Config) error {
		m := app.NewModel(cfg, progress.State{})
		if got, want := m.View().Content, "run\napi\nb\na\nz\nx"; got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
		return nil
	})
	cmd.SetArgs([]string{"--bar", "a", "--bar", "api", "--bar", "run", "--bar", "b", "--bar", "x", "--bar", "z",
		"--bar-sort", "newest-first", "--pin-top", "run", "--pin-top", "api", "--pin-bottom", "z", "--pin-bottom", "x", "--format", "%{bar}"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
}

func TestBarPinsTmux(t *testing.T) {
	fake := newFakeTmux(t)
	deps := fake.dependencies()
	run := deps.run
	deps.run = func(ctx context.Context, args ...string) (string, error) {
		if slices.Contains(args, "#{pane_height}") {
			return "6", nil
		}
		if slices.Contains(args, "capture-pane") {
			return "run 0%\ntest\nworker 0%\n\napi 0%\n\n", nil
		}
		return run(ctx, args...)
	}
	cmd := newTmuxStartCommandWith(deps)
	cmd.SetOut(io.Discard)
	cmd.SetArgs([]string{"--bar", "worker", "--bar", "api", "--bar", "run=test", "--bar-sort", "name", "--pin-top", "run", "--pin-bottom", "api", "--timeout", "250ms"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	split := fake.command("split-window")
	renderer := split[len(split)-1]
	if !strings.Contains(renderer, "'--pin-top' 'run'") || !strings.Contains(renderer, "'--pin-bottom' 'api'") {
		t.Fatal(renderer)
	}
}

func TestBarPinsInvalid(t *testing.T) {
	for _, args := range [][]string{
		{"--pin-top", "missing"}, {"--pin-bottom", "main"}, {"--pin-top", "api", "--pin-bottom", "api"}, {"--pin-top", "api", "--pin-top", "api"},
	} {
		f := newFakeTmux(t)
		for _, cmd := range []*cobra.Command{newTmuxStartCommandWith(f.dependencies()), NewRootCommand(func(config.Config) error { t.Fatal("started renderer"); return nil })} {
			cmd.SetArgs(append([]string{"--bar", "api"}, args...))
			if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "pin") || strings.Contains(err.Error(), "unknown flag") {
				t.Fatalf("bad pin error for %v: %v", args, err)
			}
		}
		if len(f.commands) > 0 {
			t.Fatal("called tmux before validation")
		}
	}
}
