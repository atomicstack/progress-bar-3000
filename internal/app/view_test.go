package app

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"progress-bar-3000/internal/config"
	"progress-bar-3000/internal/input"
	"progress-bar-3000/internal/progress"
)

func TestViewportPreservesPinsAndTargets(t *testing.T) {
	t.Parallel()
	cfg := config.Config{
		Format:  "%{bar-index} %{bar} %{value}",
		Bars:    []config.Bar{{Name: "a"}, {Name: "b"}, {Name: "run"}, {Name: "c"}, {Name: "end"}},
		BarPins: config.BarPins{Top: []string{"run"}, Bottom: []string{"end"}},
		MaxRows: 4,
	}
	m := NewModel(cfg, progress.State{Total: 10})
	requireOrder(t, &m, "0 run 0\n1 a 0\n+2 hidden workers\n4 end 0")
	next, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 3})
	m = next.(Model)
	requireOrder(t, &m, "0 run 0\n+3 hidden workers\n4 end 0", "@bar-index 2 @tick")
	m.cfg.MaxRows = 0
	requireOrder(t, &m, "0 run 0\n+3 hidden workers\n4 end 0")
	m.termHeight = 1
	requireOrder(t, &m, "0 run 0")
	m.termHeight = 2
	requireOrder(t, &m, "0 run 0\n4 end 0")
	m.termHeight = 5
	requireOrder(t, &m, "0 run 0\n1 a 0\n2 b 1\n3 c 0\n4 end 0")
}

func TestViewportReservesFirstRowOfEachWorker(t *testing.T) {
	t.Parallel()
	cfg := config.Config{Format: "%{bar}", Bars: []config.Bar{{Name: "a"}, {Name: "b"}}, DetailFormats: []string{"first", "second"}, MaxRows: 3}
	m := NewModel(cfg, progress.State{})
	requireOrder(t, &m, "a\nfirst\nb")
	m.cfg.MaxRows = 2
	requireOrder(t, &m, "a\nb")
	m = NewModel(config.Config{Format: "one\ntwo\nthree", MaxRows: 2}, progress.State{})
	requireOrder(t, &m, "one\ntwo")
}

func TestHideEmptyDetailRows(t *testing.T) {
	t.Parallel()
	cfg := config.Config{
		Format: "main", Detail: "phase,label,value", DetailFormats: []string{"%{phases}", "%8{label}", "%{meta:host}", "keep"},
		HideEmpty: true,
	}
	m := NewModel(cfg, progress.State{Total: 10})
	requireOrder(t, &m, "main\nvalue: 0/10\nkeep")
	requireOrder(t, &m, "main\nvalue: 0/10\nlabel: text\ntext    \nhost\nkeep", "@label text", "@meta host=host")
	m.cfg.HideEmpty = false
	requireOrder(t, &m, "main\nphase: \nvalue: 0/10\nlabel: text\n\ntext    \nhost\nkeep")
}

func TestReducedMotionDisablesPhaseAndBarAnimation(t *testing.T) {
	t.Parallel()
	cfg := phasesConfig("%24{progress}\n%12{phases}")
	cfg.ReducedMotion = true
	cfg.TintAnimation = "pulse,cycle,interference,shimmer,edge-glow,milestone-ripple"
	cfg.ColorMode = config.ColorModeTrueColor
	start := time.Unix(100, 0)
	state := progress.State{Total: 10, Value: 5, DisplayValue: 0, Phases: []string{"alpha", "bravo", "charlie", "delta", "last"}, PhaseIndex: 4, PhaseChangedAt: start}
	m := NewModel(cfg, state)
	m.now = start
	got := m.View().Content
	if !strings.Contains(stripANSI(got), "last") {
		t.Errorf("first frame omits current phase: %q", got)
	}
	next, _ := m.Update(frameMsg{Now: start.Add(1500 * time.Millisecond)})
	if after := next.(Model).View().Content; after != got {
		t.Error("reduced motion changed the displayed bar or phase strip between frames")
	}
}

func TestFullWidthTextAndCrossBarCounters(t *testing.T) {
	t.Parallel()
	cfg := config.Config{Format: "%5{label} %p %{bar:run:value}/%{bar:run:total}", WidthFull: true, ColorMode: config.ColorModeNone,
		Bars: []config.Bar{{Name: "run"}, {Name: "job"}}, DetailFormats: []string{""}}
	m := NewModel(cfg, progress.State{Total: 92})
	m.termWidth = 25
	if err := barBatch(t, &m, "@bar run @value 56", "@bar job @label 界面文字"); err != nil {
		t.Fatal(err)
	}
	line := strings.Split(m.View().Content, "\n")[1]
	if ansi.StringWidth(line) != 25 || !strings.HasPrefix(line, "界面… ") || !strings.HasSuffix(line, " 56/92") {
		t.Fatalf("full width row = %q", line)
	}
	if err := barBatch(t, &m, "@remove-bar run"); err != nil {
		t.Fatal(err)
	}
	if got := m.View().Content; !strings.HasSuffix(got, " —/—") {
		t.Errorf("removed reference = %q", got)
	}
}

func TestWorkerTimeAndRateFields(t *testing.T) {
	t.Parallel()
	start := time.Unix(10, 0)
	s := progress.State{Total: 131072, StartedAt: start}
	s.Apply(input.Event{Kind: input.KindValue, Value: 0}, start.Add(3600*time.Second))
	s.Apply(input.Event{Kind: input.KindValue, Value: 2048}, start.Add(3601*time.Second))
	m := NewModel(config.Config{Format: "%{status} %{remaining} %{timer:clock} %{idle} %{eta:short} %{eta:clock} %{rate:bytes} %{rate:items}", StaleAfter: 5 * time.Second}, s)
	m.now = start.Add(3604 * time.Second)
	requireOrder(t, &m, "running 129024 01:00:04 3s 1m3s 00:01:03 2.0 KiB/s 2048 items/s")
	m.bars[0].state.Apply(input.Event{Kind: input.KindLabel, Label: "heartbeat"}, start.Add(3605*time.Second))
	m.now = start.Add(3606 * time.Second)
	requireOrder(t, &m, "running 129024 01:00:06 1s — — — —")
}

func TestUnavailableETAAndRemaining(t *testing.T) {
	t.Parallel()
	m := NewModel(config.Config{Format: "%e %{eta:short} %{remaining:2} %{rate:0:5}", StaleAfter: time.Minute}, progress.State{})
	requireOrder(t, &m, "— — —   0/s")
	m.bars[0].state.Total = 10
	requireOrder(t, &m, "— — 10.00   0/s")
	m.bars[0].state.Value = 11
	requireOrder(t, &m, "0s 0s 0.00   0/s")
}

func BenchmarkWorkerView(b *testing.B) {
	for _, n := range []int{1, 10, 50} {
		b.Run(fmt.Sprintf("%d", n), func(b *testing.B) {
			cfg := phasesConfig("%12{bar} %p %{value}/%{total} %{percent:1:6} %{status}")
			cfg.WidthFull = true
			cfg.ColorMode = config.ColorModeTrueColor
			for i := range n {
				cfg.Bars = append(cfg.Bars, config.Bar{Name: fmt.Sprintf("worker-%d", i), Phases: []string{"load", "play", "save"}})
			}
			m := NewModel(cfg, progress.State{Total: 100, Value: 50, DisplayValue: 50})
			m.termWidth = 80
			b.ReportAllocs()
			for b.Loop() {
				_ = m.View()
			}
		})
	}
}

func TestAggregatesIncludeHiddenWorkersByUnit(t *testing.T) {
	t.Parallel()
	cfg := config.Config{
		Format: "%{bar} %{unit} %{sum:value}/%{sum:total} %{count:done} done %{count:failed} failed",
		Bars:   []config.Bar{{Name: "run"}, {Name: "a"}, {Name: "b"}, {Name: "c"}}, MaxRows: 3,
	}
	m := NewModel(cfg, progress.State{Total: 10})
	for i, unit := range []string{"games", "moves", "moves", "moves"} {
		s := &m.bars[i].state
		s.Apply(input.Event{Kind: input.KindUpdate, HasUnit: true, Unit: unit}, time.Unix(1, 0))
		s.Apply(input.Event{Kind: input.KindValue, Value: []float64{2, 3, 10, 4}[i]}, time.Unix(2, 0))
	}
	m.bars[3].state.Apply(input.Event{Kind: input.KindFail}, time.Unix(3, 0))
	requireOrder(t, &m, "run games 2/10 1 done 1 failed\na moves 17/30 1 done 1 failed\n+2 hidden workers · 1 failed")
}

func TestDurationFieldsRoundEstimates(t *testing.T) {
	t.Parallel()
	start := time.Unix(10, 0)
	s := progress.State{Total: 7, StartedAt: start}
	s.Apply(input.Event{Kind: input.KindValue, Value: 0}, start)
	s.Apply(input.Event{Kind: input.KindValue, Value: 4}, start.Add(time.Second))
	m := NewModel(config.Config{Format: "%e %{eta:short} %{eta:clock} %{timer:short} %{idle:clock}"}, s)
	m.now = start.Add(2800 * time.Millisecond)
	requireOrder(t, &m, "750ms 1s 00:00:01 2s 00:00:01")
}

func TestHiddenSummaryReportsFailedAndStalledWorkers(t *testing.T) {
	t.Parallel()
	cfg := config.Config{Format: "%{bar}", Bars: []config.Bar{{Name: "run"}, {Name: "a"}, {Name: "b"}, {Name: "c"}},
		MaxRows: 2, StaleAfter: 5 * time.Second}
	start := time.Unix(42, 0)
	m := NewModel(cfg, progress.State{Total: 10, StartedAt: start})
	m.bars[1].state.Apply(input.Event{Kind: input.KindFail}, start)
	m.bars[2].state.Apply(input.Event{Kind: input.KindPause}, start)
	m.now = start.Add(6 * time.Second)
	requireOrder(t, &m, "run\n+3 hidden workers · 1 failed · 1 stalled")
	m.cfg.ASCII = true
	requireOrder(t, &m, "run\n+3 hidden workers | 1 failed | 1 stalled")
}

func TestViewportPreventsRowsWrappingOverPin(t *testing.T) {
	t.Parallel()
	m := NewModel(config.Config{
		Format: "%{bar} %{label}", Detail: "label",
		Bars: []config.Bar{{Name: "run"}, {Name: "job"}}, BarPins: config.BarPins{Top: []string{"run"}},
	}, progress.State{})
	m.bars[0].state.Label = "very long name"
	m.termWidth, m.termHeight = 9, 3
	lines := strings.Split(m.View().Content, "\n")
	for _, line := range lines {
		if width := ansi.StringWidth(line); width > m.termWidth {
			t.Errorf("line width %d wraps %q beyond %d columns", width, line, m.termWidth)
		}
	}
}

func TestASCIIFieldsUsePlainPunctuation(t *testing.T) {
	t.Parallel()
	m := NewModel(config.Config{ASCII: true, Format: "%5{label} %e %{bar:gone:value} %{remaining} %1{label}"}, progress.State{Label: "abcdef"})
	requireOrder(t, &m, "abc.. - - - .")
}

func TestRefreshFPSFollowsVisibleFields(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, template string
		color          config.ColorMode
		animation      config.TintAnimation
		reduced        bool
		want           int
	}{
		{"static", "%{value}", config.ColorModeTrueColor, "pulse", false, 0},
		{"static bar", "%p", config.ColorModeTrueColor, "", false, 0},
		{"colorless pulse", "%p", config.ColorModeNone, "pulse", false, 0},
		{"tint", "%p", config.ColorModeTrueColor, "cycle", false, 30},
		{"event only", "%p", config.ColorModeTrueColor, "milestone-ripple", false, 0},
		{"timer", "%{timer:clock}", config.ColorModeTrueColor, "cycle", false, 1},
		{"idle", "%{idle:short}", config.ColorModeNone, "", false, 1},
		{"estimate", "%e", config.ColorModeNone, "", false, 1},
		{"phase motion", "%{phases}", config.ColorModeTrueColor, "", false, 30},
		{"colorless phases", "%{phases}", config.ColorModeNone, "", false, 0},
		{"reduced motion", "%p %{phases}", config.ColorModeTrueColor, "cycle", true, 0},
		{"reduced motion clock", "%p %t", config.ColorModeTrueColor, "cycle", true, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			start := time.Unix(1, 0)
			m := NewModel(config.Config{Format: tc.template, FPS: 30, ColorMode: tc.color, TintAnimation: tc.animation, ReducedMotion: tc.reduced, StaleAfter: time.Minute}, progress.State{Total: 10, StartedAt: start, Phases: []string{"a", "b"}})
			m.now = start
			if got := m.refreshFPS(); got != tc.want {
				t.Errorf("refresh rate = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestRefreshFPSStopsWhenSettled(t *testing.T) {
	t.Parallel()
	start := time.Unix(1, 0)
	m := NewModel(config.Config{Format: "%p", TintAnimation: "milestone-ripple", ColorMode: config.ColorModeTrueColor}, progress.State{Value: 2, Total: 10})
	m.now = start
	if got := m.refreshFPS(); got != 60 {
		t.Errorf("pending fill refresh rate = %d, want 60", got)
	}
	m.bars[0].state.DisplayValue = 2
	m.bars[0].animations.rippleAt = start
	if got := m.refreshFPS(); got != 60 {
		t.Errorf("active ripple refresh rate = %d, want 60", got)
	}
	m.now = start.Add(time.Minute)
	if got := m.refreshFPS(); got != 0 {
		t.Errorf("expired ripple refresh rate = %d, want 0", got)
	}
	m = NewModel(config.Config{Format: "%{bar}", DetailFormats: []string{"%t"}, MaxRows: 2, Bars: []config.Bar{{Name: "run"}, {Name: "job"}, {Name: "extra"}}}, progress.State{Total: 10, StartedAt: start})
	m.now = start
	if got := m.refreshFPS(); got != 0 {
		t.Errorf("hidden clock refresh rate = %d, want 0", got)
	}
	m.cfg.StaleAfter = time.Minute
	if got := m.refreshFPS(); got != 1 {
		t.Errorf("active hidden summary refresh rate = %d, want 1", got)
	}
	m.now = start.Add(time.Minute)
	if got := m.refreshFPS(); got != 0 {
		t.Errorf("stalled hidden summary refresh rate = %d, want 0", got)
	}
}

func TestRefreshFPSFollowsConditionalDetails(t *testing.T) {
	t.Parallel()
	start := time.Unix(42, 0)
	m := NewModel(config.Config{
		Format: "%{bar}", DetailFormats: []string{"%{label}", "%t"}, MaxRows: 2, HideEmpty: true,
	}, progress.State{Total: 10, StartedAt: start, Label: "working"})
	m.now = start
	if got := m.refreshFPS(); got != 0 {
		t.Errorf("clipped timer refresh rate = %d, want 0", got)
	}
	m.bars[0].state.Label = ""
	if got := m.refreshFPS(); got != 1 {
		t.Errorf("revealed timer refresh rate = %d, want 1", got)
	}
	m.bars[0].state.Apply(input.Event{Kind: input.KindPause}, start)
	if got := m.refreshFPS(); got != 0 {
		t.Errorf("paused timer refresh rate = %d, want 0", got)
	}
	m = NewModel(config.Config{Format: "%{bar}", Detail: "label", DetailFormats: []string{"%{idle}"}, MaxRows: 2, HideEmpty: true}, progress.State{StartedAt: start, Label: "working"})
	if got := m.refreshFPS(); got != 0 {
		t.Errorf("idle clock behind keyed row refresh rate = %d, want 0", got)
	}
}

func TestUnknownTotalActivity(t *testing.T) {
	m := NewModel(config.Config{ASCII: true, ReducedMotion: true, Format: "%6{progress} %{percent}"}, progress.State{})
	requireOrder(t, &m, " ...   waiting", `@appearance {"indeterminate":true}`)
	requireOrder(t, &m, " ...   paused", "@pause")
	if err := barBatch(t, &m, "@resume", "@set-total 2", "@value 1"); err != nil {
		t.Fatal(err)
	}
	if got := m.View().Content; !strings.HasSuffix(got, "50%") {
		t.Fatal(got)
	}
}
