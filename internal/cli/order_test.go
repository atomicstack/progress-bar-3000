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
		"index":          "zulu\nalpha\nbeta",
		"name":           "alpha\nbeta\nzulu",
		"age-ascending":  "beta\nalpha\nzulu",
		"age-descending": "zulu\nalpha\nbeta",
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
	for _, mode := range []string{"name", "age-ascending", "age-descending"} {
		t.Run(mode, func(t *testing.T) {
			fake := newFakeTmux(t)
			deps := fake.dependencies()
			run := deps.run
			deps.run = func(ctx context.Context, args ...string) (string, error) {
				if slices.Contains(args, "#{pane_height}") {
					return "4", nil
				}
				if slices.Contains(args, "capture-pane") {
					if mode == "age-descending" {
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
		if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "age-ascending") || !strings.Contains(err.Error(), "age-descending") {
			t.Fatalf("bad sort error: %v", err)
		}
	}
	if len(f.commands) > 0 {
		t.Fatal("called tmux before validation")
	}
}
