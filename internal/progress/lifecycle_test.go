package progress

import (
	"testing"
	"time"
)

func TestStatePauseAndResume(t *testing.T) {
	t.Parallel()
	s := State{StartedAt: time.Unix(1, 0), Total: 8}
	if s.LastUpdate() != s.StartedAt || s.LastProgress() != s.StartedAt || s.Status() != "running" {
		t.Fatalf("unexpected initial state: %+v", s)
	}
	applyLine(t, &s, 2, "@value 2")
	applyLine(t, &s, 3, "@pause")
	applyLine(t, &s, 5, "@pause")
	applyLine(t, &s, 6, "@label waiting")
	if s.Status() != "paused" || s.Elapsed(time.Unix(9, 0)) != 2*time.Second || s.LastProgress() != time.Unix(2, 0) || s.LastUpdate() != time.Unix(6, 0) {
		t.Fatalf("pause did not freeze the clock: %+v", s)
	}
	applyLine(t, &s, 9, "@resume")
	applyLine(t, &s, 10, "@value 4")
	if s.Elapsed(time.Unix(10, 0)) != 3*time.Second || s.Status() != "running" || s.RatePerSecond() != 1 {
		t.Fatalf("resume did not exclude pause: %+v", s)
	}
}

func TestStateExplicitLifecycleAndReset(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, event, status string
		total               int
		wantValue           float64
	}{
		{"finish", "@finish", "done", 9, 9},
		{"finish unknown", "@finish", "done", 0, 4},
		{"failure", "@fail", "failed", 4, 4},
		{"cancelled", "@cancel", "cancelled", 4, 4},
		{"paused", "@pause", "paused", 4, 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := State{StartedAt: time.Unix(1, 0), Total: tc.total}
			applyLine(t, &s, 2, "@value 4")
			if s.Complete() != (tc.total == 4) {
				t.Fatal("automatic completion ignored effective total")
			}
			applyLine(t, &s, 3, tc.event)
			if s.Status() != tc.status || s.Complete() != (tc.status == "done") || s.Value != tc.wantValue || s.Elapsed(time.Unix(6, 0)) != 2*time.Second {
				t.Fatalf("status = %s, value = %v, elapsed = %s", s.Status(), s.Value, s.Elapsed(time.Unix(6, 0)))
			}
			applyLine(t, &s, 7, "@reset")
			if s.Status() != "running" || s.Value != 0 || s.Complete() || s.Elapsed(time.Unix(8, 0)) != time.Second {
				t.Fatalf("reset kept explicit state: %+v", s)
			}
		})
	}
}

func TestPlanAndCloneAreIndependent(t *testing.T) {
	t.Parallel()
	s := State{}
	applyLine(t, &s, 1, `{"type":"update","value":2,"meta":{"game":"1"},"unit":"games","phases":[{"name":"play","subphases":["move","end"]}]}`)
	if s.Unit != "games" || s.PhaseMode != "step" {
		t.Fatalf("expected games and step, got %q and %q", s.Unit, s.PhaseMode)
	}
	plan := s.Plan()
	plan.Names[0], plan.Subphases[0][0] = "changed", "changed"
	clone := s.Clone()
	clone.Phases[0], clone.Meta["game"] = "new", "2"
	applyLine(t, &clone, 2, "@subphase 1")
	if s.PhaseLabel() != "play [move]" || s.Meta["game"] != "1" || clone.PhaseLabel() != "new [end]" {
		t.Fatal("clone or plan shares mutable data")
	}
}
