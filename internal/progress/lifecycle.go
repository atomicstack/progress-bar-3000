package progress

import (
	"time"

	"progress-bar-3000/internal/input"
)

// Status derives ordinary completion from the current total. This lets a
// raised total reopen a run without overriding an explicit lifecycle event.
func (s *State) Status() string {
	if s.status != "" {
		return s.status
	}
	if total := s.EffectiveTotal(); total > 0 && s.Value >= float64(total) {
		return "done"
	}
	return "running"
}

func (s *State) Complete() bool {
	return s.Status() == "done"
}

func (s *State) LastUpdate() time.Time {
	if s.updatedAt.IsZero() {
		return s.StartedAt
	}
	return s.updatedAt
}

// LastProgress ignores label and plan edits so these cannot revive stale rates.
func (s *State) LastProgress() time.Time {
	if s.progressAt.IsZero() {
		return s.StartedAt
	}
	return s.progressAt
}

func (s *State) Elapsed(now time.Time) time.Duration {
	if s.StartedAt.IsZero() {
		return 0
	}
	return max(0, s.activeTime(now).Sub(s.StartedAt))
}

// Samples and elapsed time share a clock that excludes paused intervals.
func (s *State) activeTime(now time.Time) time.Time {
	if !s.stoppedAt.IsZero() {
		now = s.stoppedAt
	}
	return now.Add(-s.pausedFor)
}

func (s *State) changeStatus(kind input.Kind, now time.Time) {
	switch kind {
	case input.KindResume:
		if s.status == "paused" {
			s.pausedFor += max(0, now.Sub(s.stoppedAt))
			s.status, s.stoppedAt = "", time.Time{}
		}
		return
	case input.KindPause:
		if s.status != "" {
			return
		}
		s.status = "paused"
	case input.KindFinish:
		if total := s.EffectiveTotal(); total > 0 {
			s.update(input.Event{HasValue: true, Value: float64(total)}, now)
		}
		s.status = "done"
	case input.KindFail:
		s.status = "failed"
	case input.KindCancel:
		s.status = "cancelled"
	}
	if s.stoppedAt.IsZero() {
		s.stoppedAt = now
	}
}
