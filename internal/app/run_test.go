package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/colorprofile"

	"progress-bar-3000/internal/config"
	"progress-bar-3000/internal/input"
	"progress-bar-3000/internal/render"
)

func TestBootstrapStateUsesPhaseFileAndCurrentValue(t *testing.T) {
	cfg := config.Config{
		Current:   2,
		Phase:     "test",
		PhaseFile: filepath.Join("..", "..", "testdata", "phase-files", "phases.txt"),
	}

	state, err := bootstrapState(cfg)
	if err != nil {
		t.Fatalf("bootstrapState() error = %v", err)
	}
	if state.EffectiveTotal() != 3 {
		t.Fatalf("effective total = %d, want 3", state.EffectiveTotal())
	}
	if state.Value != 2 {
		t.Fatalf("Value = %v, want 2", state.Value)
	}
	if state.CurrentPhase() != "test" {
		t.Fatalf("CurrentPhase = %q, want test", state.CurrentPhase())
	}
}

func TestNewSourceReturnsReaderSourceByDefault(t *testing.T) {
	source, err := newSource(config.Config{}, strings.NewReader("@tick\n"))
	if err != nil {
		t.Fatalf("newSource() error = %v", err)
	}
	defer func() { _ = source.Close() }()

	if err := source.Run(context.Background(), func(line string) error {
		if line != "@tick" {
			t.Fatalf("line = %q, want %q", line, "@tick")
		}
		return nil
	}); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
}

func TestNewSourceReturnsUnixSocketSource(t *testing.T) {
	path := filepath.Join(os.TempDir(), fmt.Sprintf("pb3-%d.sock", time.Now().UnixNano()))
	_ = os.Remove(path)
	t.Cleanup(func() { _ = os.Remove(path) })
	source, err := newSource(config.Config{SocketPath: path}, strings.NewReader(""))
	if err != nil {
		t.Fatalf("newSource() error = %v", err)
	}
	if err := source.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("socket file should be removed, stat err = %v", err)
	}
}

func TestBootstrapStateRecordsStartTime(t *testing.T) {
	previous := now
	t.Cleanup(func() { now = previous })
	fixed := time.Unix(1234, 0)
	now = func() time.Time { return fixed }

	state, err := bootstrapState(config.Config{Total: 3})
	if err != nil {
		t.Fatalf("bootstrapState() error = %v", err)
	}
	if !state.StartedAt.Equal(fixed) {
		t.Fatalf("StartedAt = %v, want %v", state.StartedAt, fixed)
	}
}

var _ input.Source = (*stubSource)(nil)

type stubSource struct{}

func (stubSource) Run(context.Context, func(string) error) error { return nil }
func (stubSource) Close() error                                  { return nil }

func TestFinalizeRenderedBlockRestoresMultiRowView(t *testing.T) {
	var out bytes.Buffer
	view := "==.. 50%\nphase: test"

	finalizeRenderedBlock(&out, view, false)

	// cursor up over the surviving row, then every row rewritten with an
	// erase-to-end-of-line; no erase-to-end-of-screen, which tmux treats as
	// a full clear from the home position and scrolls into history.
	want := "\x1b[1A" + "==.. 50%\x1b[K\n" + "phase: test\x1b[K\n"
	if got := out.String(); got != want {
		t.Fatalf("finalizeRenderedBlock() wrote %q, want %q", got, want)
	}
}

func TestFinalizeRenderedBlockClearsMultiRowView(t *testing.T) {
	var out bytes.Buffer

	finalizeRenderedBlock(&out, "==.. 50%\nphase: test", true)

	// erase the last row in place, then step up and erase each surviving
	// row, ending on the block's top row.
	want := "\x1b[2K" + "\x1b[1A\x1b[2K"
	if got := out.String(); got != want {
		t.Fatalf("finalizeRenderedBlock() wrote %q, want %q", got, want)
	}
}

func TestFinalizeRenderedBlockSingleRowSkipsCursorUp(t *testing.T) {
	var out bytes.Buffer
	view := "==.. 50%"

	finalizeRenderedBlock(&out, view, false)

	want := view + "\x1b[K\n"
	if got := out.String(); got != want {
		t.Fatalf("finalizeRenderedBlock() wrote %q, want %q", got, want)
	}
}

func TestFinalizeRenderedBlockSingleRowClear(t *testing.T) {
	var out bytes.Buffer

	finalizeRenderedBlock(&out, "==.. 50%", true)

	want := "\x1b[2K"
	if got := out.String(); got != want {
		t.Fatalf("finalizeRenderedBlock() wrote %q, want %q", got, want)
	}
}

func TestFinalizeRenderedBlockEmptyViewSkipsCursorUp(t *testing.T) {
	var out bytes.Buffer

	finalizeRenderedBlock(&out, "", false)

	want := "\x1b[K\n"
	if got := out.String(); got != want {
		t.Fatalf("finalizeRenderedBlock() wrote %q, want %q", got, want)
	}
}

func TestTeaProfileMatchesResolvedColorMode(t *testing.T) {
	// The renderer downsamples frames to this profile, so it must match the
	// resolved mode exactly; a lower profile would override --color-mode.
	for _, tc := range []struct {
		mode render.Profile
		want colorprofile.Profile
	}{
		{render.ProfileTrueColor, colorprofile.TrueColor},
		{render.Profile256, colorprofile.ANSI256},
		{render.Profile16, colorprofile.ANSI},
		{render.ProfileNone, colorprofile.ASCII},
	} {
		if got := teaProfile(tc.mode); got != tc.want {
			t.Fatalf("teaProfile(%q) = %v, want %v", tc.mode, got, tc.want)
		}
	}
}

func TestDerivedPhaseFileTotalFollowsPlan(t *testing.T) {
	for _, total := range []int{0, 92} {
		s, err := bootstrapState(config.Config{Total: total, PhaseFile: "../../testdata/phase-files/phases.txt"})
		if err != nil {
			t.Fatal(err)
		}
		s.Apply(input.Event{Kind: input.KindReset, Phases: []string{"a", "b", "c", "d"}}, time.Now())
		if got, want := s.EffectiveTotal(), max(4, total); got != want {
			t.Errorf("after replacement, total = %v, want %v", got, want)
		}
	}
}
func TestFirstPhaseExplicitAtStartup(t *testing.T) {
	c := config.Config{Phase: "build", Current: 3, PhaseFile: "../../testdata/phase-files/phases.txt"}
	s, err := bootstrapState(c)
	if err != nil {
		t.Fatal(err)
	}
	if got := NewModel(c, s).bars[0].state.CurrentPhase(); got != "build" {
		t.Fatalf("explicit phase replaced with %q", got)
	}
}

func TestRedirectedJSONOutput(t *testing.T) {
	var stdout, stderr bytes.Buffer
	cfg := config.Config{Output: "json", Total: 2, ToStderr: true}
	if err := Run(cfg, strings.NewReader("a\nb\n"), &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	if stdout.Len() > 0 || !strings.Contains(stderr.String(), `"value":2`) || strings.Contains(stderr.String(), "\x1b") {
		t.Fatalf("out=%q err=%q", stdout.String(), stderr.String())
	}
}
