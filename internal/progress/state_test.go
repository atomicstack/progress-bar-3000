package progress

import (
	"math"
	"testing"
	"time"

	"progress-bar-3000/internal/input"
)

func TestStateApplyTickDerivesPercentAndPhase(t *testing.T) {
	t.Parallel()

	state := State{
		Total:  3,
		Phases: []string{"build", "test", "package"},
	}

	state.Apply(input.Event{Kind: input.KindTick, Amount: 1}, time.Unix(100, 0))

	if state.Value != 1 {
		t.Fatalf("Value = %v, want 1", state.Value)
	}

	if diff := math.Abs(state.Percent() - 33.333333333333336); diff > 0.01 {
		t.Fatalf("Percent() = %v, want about 33.33", state.Percent())
	}

	if got := state.CurrentPhase(); got != "build" {
		t.Fatalf("CurrentPhase() = %q, want %q", got, "build")
	}
}

func TestStateApplyIncrementUsesAmount(t *testing.T) {
	t.Parallel()

	state := State{Total: 4}

	state.Apply(input.Event{Kind: input.KindIncrement, Amount: 2}, time.Unix(100, 0))

	if state.Value != 2 {
		t.Fatalf("Value = %v, want 2", state.Value)
	}

	if state.DisplayValue != 2 {
		t.Fatalf("DisplayValue = %v, want 2", state.DisplayValue)
	}

	if diff := math.Abs(state.Percent() - 50); diff > 0.01 {
		t.Fatalf("Percent() = %v, want about 50", state.Percent())
	}
}

func TestStateApplyValueReplacesValueAndDisplayValue(t *testing.T) {
	t.Parallel()

	state := State{Total: 10}

	state.Apply(input.Event{Kind: input.KindTick, Amount: 1}, time.Unix(100, 0))
	state.Apply(input.Event{Kind: input.KindValue, Value: 4}, time.Unix(101, 0))

	if state.Value != 4 {
		t.Fatalf("Value = %v, want 4", state.Value)
	}

	if state.DisplayValue != 4 {
		t.Fatalf("DisplayValue = %v, want 4", state.DisplayValue)
	}
}

func TestStateApplyPhaseUsesNameOrIndex(t *testing.T) {
	t.Parallel()

	t.Run("name wins", func(t *testing.T) {
		t.Parallel()

		state := State{Phases: []string{"build", "test", "package"}}
		state.Apply(input.Event{Kind: input.KindPhase, PhaseIndex: 0, PhaseName: "test"}, time.Unix(100, 0))

		if state.PhaseIndex != 1 {
			t.Fatalf("PhaseIndex = %d, want 1", state.PhaseIndex)
		}
		if got := state.CurrentPhase(); got != "test" {
			t.Fatalf("CurrentPhase() = %q, want %q", got, "test")
		}
	})

	t.Run("index fallback", func(t *testing.T) {
		t.Parallel()

		state := State{Phases: []string{"build", "test", "package"}}
		state.Apply(input.Event{Kind: input.KindPhase, PhaseIndex: 2}, time.Unix(100, 0))

		if state.PhaseIndex != 2 {
			t.Fatalf("PhaseIndex = %d, want 2", state.PhaseIndex)
		}
		if got := state.CurrentPhase(); got != "package" {
			t.Fatalf("CurrentPhase() = %q, want %q", got, "package")
		}
	})
}

func TestStateResetReplacesPlanAndResetsRateWindow(t *testing.T) {
	t.Parallel()

	state := State{
		Total:  3,
		Phases: []string{"build", "test", "package"},
	}

	state.Apply(input.Event{Kind: input.KindTick, Amount: 1}, time.Unix(100, 0))
	state.Apply(input.Event{
		Kind:   input.KindReset,
		Total:  5,
		Phases: []string{"fetch", "compile"},
	}, time.Unix(101, 0))

	if state.Total != 5 {
		t.Fatalf("Total = %d, want 5", state.Total)
	}

	if len(state.Phases) != 2 || state.Phases[0] != "fetch" || state.Phases[1] != "compile" {
		t.Fatalf("Phases = %#v, want %#v", state.Phases, []string{"fetch", "compile"})
	}

	if state.Value != 0 {
		t.Fatalf("Value = %v, want 0", state.Value)
	}

	if state.DisplayValue != 0 {
		t.Fatalf("DisplayValue = %v, want 0", state.DisplayValue)
	}

	if rate := state.RatePerSecond(); rate != 0 {
		t.Fatalf("RatePerSecond() = %v, want 0", rate)
	}
}

func TestStateResetWithNilPhasesKeepsExistingPlan(t *testing.T) {
	t.Parallel()

	state := State{
		Total:  3,
		Phases: []string{"build", "test", "package"},
	}

	state.Apply(input.Event{Kind: input.KindReset, Total: 5}, time.Unix(101, 0))

	if state.Total != 5 {
		t.Fatalf("Total = %d, want 5", state.Total)
	}

	if len(state.Phases) != 3 || state.Phases[0] != "build" || state.Phases[1] != "test" || state.Phases[2] != "package" {
		t.Fatalf("Phases = %#v, want existing plan to remain", state.Phases)
	}
}

func TestStateRatePerSecondUsesBoundedSampleWindow(t *testing.T) {
	t.Parallel()

	state := State{Total: 80}

	for i := 0; i < 8; i++ {
		state.Apply(input.Event{Kind: input.KindValue, Value: 0}, time.Unix(int64(i), 0))
	}
	state.Apply(input.Event{Kind: input.KindValue, Value: 80}, time.Unix(8, 0))

	if len(state.samples) != 8 {
		t.Fatalf("len(samples) = %d, want 8", len(state.samples))
	}

	if got := state.samples[0].at; !got.Equal(time.Unix(1, 0)) {
		t.Fatalf("oldest retained sample = %v, want %v", got, time.Unix(1, 0))
	}

	if got := state.samples[len(state.samples)-1].at; !got.Equal(time.Unix(8, 0)) {
		t.Fatalf("newest retained sample = %v, want %v", got, time.Unix(8, 0))
	}

	if diff := math.Abs(state.RatePerSecond() - (80.0 / 7.0)); diff > 0.01 {
		t.Fatalf("RatePerSecond() = %v, want about %v", state.RatePerSecond(), 80.0/7.0)
	}
}

func TestStateETAUsesFallbackTotalFromPhases(t *testing.T) {
	t.Parallel()

	state := State{
		Phases: []string{"build", "test", "package"},
	}

	state.Apply(input.Event{Kind: input.KindValue, Value: 1}, time.Unix(100, 0))
	state.Apply(input.Event{Kind: input.KindValue, Value: 2}, time.Unix(101, 0))

	if got := state.ETA(); got != time.Second {
		t.Fatalf("ETA() = %v, want 1s", got)
	}
}

func TestStateApplyTickAndIncrementSetLabelWhenPresent(t *testing.T) {
	t.Parallel()

	state := State{Total: 4, Label: "initial"}

	state.Apply(input.Event{Kind: input.KindTick, Amount: 1, Label: "compiling"}, time.Unix(100, 0))
	if state.Label != "compiling" {
		t.Fatalf("Label = %q after tick, want %q", state.Label, "compiling")
	}

	state.Apply(input.Event{Kind: input.KindTick, Amount: 1}, time.Unix(101, 0))
	if state.Label != "compiling" {
		t.Fatalf("Label = %q after unlabelled tick, want existing label kept", state.Label)
	}

	state.Apply(input.Event{Kind: input.KindIncrement, Amount: 1, Label: "linking"}, time.Unix(102, 0))
	if state.Label != "linking" {
		t.Fatalf("Label = %q after increment, want %q", state.Label, "linking")
	}

	state.Apply(input.Event{Kind: input.KindIncrement, Amount: 1}, time.Unix(103, 0))
	if state.Label != "linking" {
		t.Fatalf("Label = %q after unlabelled increment, want existing label kept", state.Label)
	}
}

func TestStateEffectiveTotalFallsBackToPhaseCount(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		state State
		want  int
	}{
		{name: "explicit total wins", state: State{Total: 7, Phases: []string{"a", "b"}}, want: 7},
		{name: "phase count fallback", state: State{Phases: []string{"a", "b", "c"}}, want: 3},
		{name: "nothing known", state: State{}, want: 0},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := tc.state.EffectiveTotal(); got != tc.want {
				t.Fatalf("EffectiveTotal() = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestStateResetRestartsTimer(t *testing.T) {
	t.Parallel()

	state := State{Total: 3, StartedAt: time.Unix(100, 0)}

	state.Apply(input.Event{Kind: input.KindReset}, time.Unix(250, 0))

	if !state.StartedAt.Equal(time.Unix(250, 0)) {
		t.Fatalf("StartedAt = %v after reset, want %v", state.StartedAt, time.Unix(250, 0))
	}
}

func TestStatePhaseTransitionsRecordPreviousIndexAndTime(t *testing.T) {
	t.Parallel()

	phases := []string{"build", "test", "package", "ship"}
	tests := []struct {
		name         string
		start        State
		event        input.Event
		wantIndex    int
		wantPrevious int
	}{
		{
			name:         "by name",
			start:        State{Phases: phases, PhaseIndex: 1},
			event:        input.Event{Kind: input.KindPhase, PhaseName: "ship"},
			wantIndex:    3,
			wantPrevious: 1,
		},
		{
			name:         "by index",
			start:        State{Phases: phases, PhaseIndex: 2},
			event:        input.Event{Kind: input.KindPhase, PhaseIndex: 0},
			wantIndex:    0,
			wantPrevious: 2,
		},
		{
			name:         "value driven",
			start:        State{Phases: phases, Value: 1, PhaseIndex: 0},
			event:        input.Event{Kind: input.KindValue, Value: 3},
			wantIndex:    2,
			wantPrevious: 0,
		},
		{
			name:         "tick driven",
			start:        State{Phases: phases, Value: 1, PhaseIndex: 0},
			event:        input.Event{Kind: input.KindTick},
			wantIndex:    1,
			wantPrevious: 0,
		},
		{
			name:         "reset",
			start:        State{Phases: phases, Value: 4, PhaseIndex: 3},
			event:        input.Event{Kind: input.KindReset},
			wantIndex:    0,
			wantPrevious: 3,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			state := tt.start
			now := time.Unix(500, 0)
			state.Apply(tt.event, now)

			if state.PhaseIndex != tt.wantIndex {
				t.Fatalf("PhaseIndex = %d, want %d", state.PhaseIndex, tt.wantIndex)
			}
			if state.PreviousPhaseIndex != tt.wantPrevious {
				t.Fatalf("PreviousPhaseIndex = %d, want %d", state.PreviousPhaseIndex, tt.wantPrevious)
			}
			if !state.PhaseChangedAt.Equal(now) {
				t.Fatalf("PhaseChangedAt = %v, want %v", state.PhaseChangedAt, now)
			}
		})
	}
}

func TestStateUnchangedPhaseKeepsChangeTime(t *testing.T) {
	t.Parallel()

	state := State{Phases: []string{"build", "test"}, Value: 1, PhaseIndex: 0}
	state.Apply(input.Event{Kind: input.KindPhase, PhaseName: "test"}, time.Unix(100, 0))
	// A value within the same phase must not restart the crossfade.
	state.Apply(input.Event{Kind: input.KindValue, Value: 2.5}, time.Unix(200, 0))

	if state.PhaseIndex != 1 {
		t.Fatalf("PhaseIndex = %d, want 1", state.PhaseIndex)
	}
	if !state.PhaseChangedAt.Equal(time.Unix(100, 0)) {
		t.Fatalf("PhaseChangedAt = %v, want the original transition time", state.PhaseChangedAt)
	}
	if state.PreviousPhaseIndex != 0 {
		t.Fatalf("PreviousPhaseIndex = %d, want 0", state.PreviousPhaseIndex)
	}
}

func TestMissingPhaseNamePreservesSelection(t *testing.T) {
	t.Parallel()
	s := State{Phases: []string{"load", "play", "save"}}
	s.Apply(input.Event{Kind: input.KindPhase, PhaseName: "play"}, time.Unix(1, 0))
	s.Apply(input.Event{Kind: input.KindPhase, PhaseName: "missing"}, time.Unix(2, 0))
	if got := s.CurrentPhase(); got != "play" {
		t.Fatalf("phase after unknown name = %q, want play", got)
	}
	if !s.PhaseChangedAt.Equal(time.Unix(1, 0)) {
		t.Error("missing phase restarted the transition")
	}
}

func applyLine(t *testing.T, s *State, at int64, line string) {
	t.Helper()
	event, err := input.ParseLine("auto", line)
	if err != nil {
		t.Fatal(err)
	}
	s.Apply(event, time.Unix(at, 0))
}

func TestManualPhaseAndAtomicUpdate(t *testing.T) {
	t.Parallel()
	s := State{}
	applyLine(t, &s, 1, `{"type":"update","phase_mode":"manual","total":85,"value":10.25,"phase":"play","subphase":"move","phases":["load",{"name":"play","subphases":["open","move"]},"save"]}`)
	applyLine(t, &s, 2, "@tick")
	applyLine(t, &s, 3, "@inc 0.5")
	applyLine(t, &s, 4, "@value 20")
	if s.PhaseLabel() != "play [move]" || s.Value != 20 || s.EffectiveTotal() != 85 || !s.PhaseChangedAt.Equal(time.Unix(1, 0)) {
		t.Fatalf("manual phase changed on progress: %+v", s)
	}
	applyLine(t, &s, 5, `{"type":"update","phase_mode":"step","value":2,"phase":"load"}`)
	if s.CurrentPhase() != "load" || s.PreviousPhaseIndex != 1 {
		t.Fatalf("explicit phase did not win: %+v", s)
	}
	applyLine(t, &s, 6, "@tick")
	if s.CurrentPhase() != "save" {
		t.Fatal("switching to step mode did not restore automatic selection")
	}
}

func TestPlanEditPreservesWork(t *testing.T) {
	t.Parallel()
	s := State{StartedAt: time.Unix(1, 0), Total: 92}
	applyLine(t, &s, 2, `{"type":"reset","phases":["load",{"name":"play","subphases":["open","move"]},"save"]}`)
	applyLine(t, &s, 3, "@value 7")
	applyLine(t, &s, 4, `{"type":"value","value":8,"phase":"play","subphase":"move"}`)
	applyLine(t, &s, 5, "@label test")
	applyLine(t, &s, 6, "@meta game=56")
	applyLine(t, &s, 7, `{"type":"update","phases":[{"name":"play","subphases":["open","close","move"]},"save"]}`)
	if s.Value != 8 || s.DisplayValue != 8 || s.Label != "test" || s.Meta["game"] != "56" || s.Total != 92 || s.RatePerSecond() != 1 || !s.StartedAt.Equal(time.Unix(2, 0)) {
		t.Fatalf("plan edit affected work: %+v", s)
	}
	if s.PhaseIndex != 0 || s.PhaseLabel() != "play [move]" {
		t.Fatalf("plan edit lost selection: %q", s.PhaseLabel())
	}
	applyLine(t, &s, 8, `{"type":"update","total":0,"value":0,"label":"","meta":{"game":null,"keep":""}}`)
	_, removed := s.Meta["game"]
	_, kept := s.Meta["keep"]
	if removed || !kept || s.Label != "" || s.Value != 0 || s.Total != 0 || s.EffectiveTotal() != 2 {
		t.Fatalf("explicit zero values and metadata removal: %+v", s)
	}
	applyLine(t, &s, 9, `{"type":"update","phases":[]}`)
	if s.CurrentPhase() != "" || s.EffectiveTotal() != 0 {
		t.Fatalf("plan not cleared: %+v", s)
	}
}

func TestMetadataRemoval(t *testing.T) {
	t.Parallel()
	s := State{Meta: map[string]string{"x": "1", "y": "2"}}
	applyLine(t, &s, 1, `{"type":"meta","meta":{"x":null,"z":""}}`)
	_, present := s.Meta["x"]
	if present || s.Meta["y"] != "2" || len(s.Meta) != 2 {
		t.Fatalf("metadata = %#v", s.Meta)
	}
}

func TestResetRetainsExplicitTotalAndLegacyTickShortcuts(t *testing.T) {
	t.Parallel()
	s := State{Total: 92, Label: "old"}
	applyLine(t, &s, 1, `{"type":"reset","total":0,"phases":["a","b"]}`)
	applyLine(t, &s, 2, "@tick 0")
	applyLine(t, &s, 3, "@inc 0")
	if s.EffectiveTotal() != 92 || s.Value != 1 || s.Label != "" {
		t.Fatalf("legacy reset or tick behavior changed: %+v", s)
	}
	applyLine(t, &s, 4, `{"type":"tick","amount":0}`)
	if s.Value != 2 || s.CurrentPhase() != "b" {
		t.Fatalf("legacy JSON tick shortcut changed: %+v", s)
	}
}

func TestBlankLiteralCountsAndClearsLabel(t *testing.T) {
	t.Parallel()
	s := State{Label: "old"}
	event, err := input.ParseLine("literal", "")
	if err != nil {
		t.Fatal(err)
	}
	s.Apply(event, time.Unix(1, 0))
	if s.Value != 1 || s.Label != "" {
		t.Fatalf("blank line left value %v and label %q", s.Value, s.Label)
	}
}
