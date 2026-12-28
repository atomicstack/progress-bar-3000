package cli

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"progress-bar-3000/internal/config"
)

func TestStartupInputSettings(t *testing.T) {
	for _, args := range [][]string{{"--current", "1.5"}, {"--input-mode", "literal"}, {"--reduced-motion", "--hide-empty", "--max-rows", "3", "--stale-after", "2s", "--strict"}} {
		var c config.Config
		cmd := NewRootCommand(func(got config.Config) error { c = got; return nil })
		cmd.SetArgs(args)
		if err := cmd.Execute(); err != nil {
			t.Error(err)
			continue
		}
		if args[0] == "--current" && float64(c.Current) != 1.5 {
			t.Fatal(c.Current)
		}
	}
}

func configFile(t *testing.T, data string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "workers.json")
	if err := os.WriteFile(p, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	return p
}

const workersFile = `{"format":"%{bar}","complete_on":"run","pin_top":["run"],"bar_sort":"newest-first","defaults":{"unit":"moves","total":85},"bars":[{"name":"run","value":56,"total":92,"format":"run %p %{percent:2:7}","detail_format":[]},{"name":"worker-a","value":10,"label":"move","phase_mode":"manual","phase":"play","phases":["load","play","save"],"format":"%{label} %{value}/%{total}","detail_format":[]}]}`

func TestConfigFileWithOverrides(t *testing.T) {
	var c config.Config
	cmd := NewRootCommand(func(got config.Config) error { c = got; return nil })
	cmd.SetArgs([]string{"--config", configFile(t, workersFile), "--format", "custom"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if c.Format != "custom" || c.CompleteOn != "run" || len(c.Bars) != 2 || c.BarSort != "newest-first" {
		t.Fatalf("bad startup settings: %+v", c)
	}
}
func TestTmuxConfigValidatesBeforeSplit(t *testing.T) {
	for _, bad := range []string{`{"bars":[{"name":"a","value":"bad"}]}`, `{"bars":[{"name":"x","format":"%{"}]}`, `{"bars":[{"name":"x","phases":[""]}]}`, `{"on_complete":"no"}`, `{"bars":[{"name":"x","appearance":{"style":"bogus"}}]}`, `{"bars":[{"name":"x","phase":"build","phases":["test"]}]}`} {
		f := newFakeTmux(t)
		cmd := newTmuxStartCommandWith(f.dependencies())
		cmd.SetOut(io.Discard)
		cmd.SetArgs([]string{"--config", configFile(t, bad)})
		if cmd.Execute() == nil || f.command("split-window") != nil {
			t.Errorf("accepted invalid config %s", bad)
		}
	}
}
func TestTmuxConfigHeightStyleAndCleanup(t *testing.T) {
	f := newFakeTmux(t)
	cmd := newTmuxStartCommandWith(f.dependencies())
	cmd.SetOut(io.Discard)
	cmd.SetArgs([]string{"--config", configFile(t, workersFile), "--ascii", "--reduced-motion", "--fps", "30", "--timeout", "500ms"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	args := f.command("split-window")
	if args[4] != "2" {
		t.Fatalf("wrong height %s", args[4])
	}
	for _, tok := range []string{"--ascii", "--reduced-motion", "--fps", "--config", "--tmux-auto-close"} {
		if !strings.Contains(args[len(args)-1], tok) {
			t.Errorf("missing %s", tok)
		}
	}
	for _, line := range f.events {
		if strings.HasPrefix(line, "@on-complete") {
			t.Fatal("cleanup occupies user hook")
		}
	}
}

func TestHeadlessCommands(t *testing.T) {
	for _, tc := range []struct {
		args           []string
		mode           string
		strict, stderr bool
	}{
		{[]string{"--output", "json"}, "json", false, false},
		{[]string{"--output", "plain", "--stderr"}, "plain", false, true},
		{[]string{"preview", "--columns", "37"}, "preview", false, false},
		{[]string{"check"}, "check", true, false},
	} {
		var c config.Config
		cmd := NewRootCommand(func(got config.Config) error { c = got; return nil })
		cmd.SetArgs(tc.args)
		if err := cmd.Execute(); err != nil {
			t.Error(err)
			continue
		}
		if c.Output != tc.mode || c.Strict != tc.strict || c.ToStderr != tc.stderr || (tc.mode == "preview" && c.PreviewWidth != 37) {
			t.Fatalf("bad mode %v", tc.args)
		}
	}
}
func TestRejectInvalidHeadlessFlags(t *testing.T) {
	for _, args := range [][]string{{"check", "--format", "%{typo}"}, {"preview", "--columns", "0"}, {"--output", "csv"}, {"--socket-path", "/tmp/socket", "--input-mode", "literal"}, {"--output", "plain", "--socket-path", "/tmp/socket"}} {
		cmd := NewRootCommand(func(config.Config) error { return nil })
		cmd.SetArgs(args)
		if err := cmd.Execute(); err == nil {
			t.Errorf("accepted %v", args)
		}
	}
}

func TestTmuxInitialPlanWithConditionalDetails(t *testing.T) {
	for _, args := range [][]string{{"--phases", "build,verify", "--hide-empty"}, {"--phase-file", "../../testdata/phase-files/phases.txt", "--phase", "test", "--current", "1.5"}} {
		f := newFakeTmux(t)
		cmd := newTmuxStartCommandWith(f.dependencies())
		cmd.SetOut(io.Discard)
		cmd.SetArgs(append(args, "--timeout", "500ms"))
		if err := cmd.Execute(); err != nil {
			t.Errorf("%v: %v", args, err)
			continue
		}
		split := f.command("split-window")
		if split[4] != "2" {
			t.Errorf("phase row dropped at startup: %v", split)
		}
	}
}
func TestCheckRejectsUnknownGradient(t *testing.T) {
	cmd := NewRootCommand(func(config.Config) error { return nil })
	cmd.SetArgs([]string{"check", "--gradient-end", "no"})
	if cmd.Execute() == nil {
		t.Fatal("invalid gradient accepted")
	}
}
