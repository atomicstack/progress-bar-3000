package cli

import (
	"io"
	"strings"
	"testing"

	"progress-bar-3000/internal/config"
)

func TestNamedBarFlags(t *testing.T) {
	cmd := NewRootCommand(func(cfg config.Config) error { return nil })
	cmd.SetArgs([]string{"--bar", "api=build,test", "--bar", "web=bundle,deploy"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
}

func TestTmuxResizeOptIn(t *testing.T) {
	cmd := NewRootCommand(func(cfg config.Config) error {
		if cfg.ResizePane == nil {
			t.Fatal("missing resize function")
		}
		return nil
	})
	cmd.SetArgs([]string{"--tmux-resize", "--bar", "api", "--bar", "web"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
}

func TestTmuxNamedBarDefaultTemplate(t *testing.T) {
	f := newFakeTmux(t)
	cmd := newTmuxStartCommandWith(f.dependencies())
	cmd.SetOut(io.Discard)
	cmd.SetArgs([]string{"--bar", "run=build,test"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	split := f.command("split-window")
	if !strings.Contains(split[len(split)-1], "'--format' '%{bar} %p %{percent}'") {
		t.Fatal("missing default bar name")
	}
}

func TestWorkerCLI(t *testing.T) {
	cmd := NewRootCommand(func(cfg config.Config) error {
		if cfg.CompleteOn != "run" || len(cfg.Bars) != 2 || cfg.Bars[1].Name != "worker" || !cfg.WidthFull {
			t.Fatal("missing worker settings")
		}
		return nil
	})
	cmd.SetArgs([]string{"--bar", "run", "--bar", "worker", "--complete-on", "run", "--format", "%{label} move %{value}/%{total}", "--detail-format", ""})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
}

func TestRejectInvalidBars(t *testing.T) {
	for _, args := range [][]string{
		{"--bar", "x=a", "--bar", "x=b"}, {"--bar", "bad name=a"}, {"--bar", "api=one,,two"},
	} {
		cmd := NewRootCommand(func(cfg config.Config) error { return nil })
		cmd.SetArgs(args)
		if err := cmd.Execute(); err == nil {
			t.Errorf("accepted %q", args)
		}
	}
}
