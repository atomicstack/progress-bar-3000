package app

import (
	"encoding/json"
	"fmt"
	"os"
	"time"

	"progress-bar-3000/internal/input"
)

type statusMsg struct {
	bar   string
	reply func([]byte, error) error
	done  chan struct{}
}

type phaseInfo struct {
	Name      string   `json:"name"`
	Subphases []string `json:"subphases,omitempty"`
}

type barInfo struct {
	Name            string            `json:"name"`
	Index           int               `json:"bar_index"`
	Generation      uint64            `json:"generation"`
	Pin             string            `json:"pin,omitempty"`
	Value           float64           `json:"value"`
	Total           int               `json:"total"`
	TotalSource     string            `json:"total_source"`
	Unit            string            `json:"unit,omitempty"`
	Status          string            `json:"status"`
	Label           string            `json:"label"`
	Meta            map[string]string `json:"meta,omitempty"`
	Phase           string            `json:"phase"`
	Subphase        string            `json:"subphase"`
	Phases          []phaseInfo       `json:"phases"`
	PhaseMode       string            `json:"phase_mode"`
	Started         time.Time         `json:"started_at"`
	Updated         time.Time         `json:"updated_at"`
	Progress        time.Time         `json:"last_progress_at"`
	Elapsed         float64           `json:"elapsed_seconds"`
	Format          string            `json:"format"`
	Detail          []string          `json:"detail_format"`
	OverrideFormat  bool              `json:"overrides_format"`
	OverrideDetails bool              `json:"overrides_details"`
}

// Serialize on the model loop. No mutable state, transport paths or shell
// hook contents are shared with the connection reader.
func (m Model) snapshot(name string, at time.Time) ([]byte, error) {
	order := string(m.by)
	if order == "" {
		order = "manual"
	}
	result := struct {
		PID   int       `json:"pid"`
		Sort  string    `json:"bar_sort"`
		Owner string    `json:"complete_on"`
		Bars  []barInfo `json:"bars"`
	}{os.Getpid(), order, m.cfg.CompleteOn, []barInfo{}}
	for i, slot := range m.bars {
		if name != "" && name != slot.name {
			continue
		}
		s := &slot.state
		l := slot.overrides.inherit(m.global.inherit(m.startup))
		b := barInfo{
			Name: slot.name, Index: i, Generation: slot.started,
			Value: s.Value, Total: s.EffectiveTotal(), TotalSource: "unknown",
			Unit: s.Unit, Status: s.Status(), Label: s.Label, Meta: s.Meta,
			Phase: s.CurrentPhase(), Subphase: s.CurrentSubphase(), PhaseMode: s.PhaseMode,
			Started: s.StartedAt, Updated: s.LastUpdate(), Progress: s.LastProgress(),
			Elapsed: s.Elapsed(at).Seconds(), Format: l.first.String(), Detail: []string{},
			OverrideFormat: slot.overrides.first != nil, OverrideDetails: slot.overrides.details != nil,
		}
		if b.PhaseMode == "" {
			b.PhaseMode = "step"
		}
		switch m.pinAt(i) {
		case input.KindPinTop:
			b.Pin = "top"
		case input.KindPinBottom:
			b.Pin = "bottom"
		}
		switch {
		case s.Total > 0:
			b.TotalSource = "explicit"
		case b.Total > 0:
			b.TotalSource = "phases"
		}
		plan := s.Plan()
		b.Phases = make([]phaseInfo, len(plan.Names))
		for j, phase := range plan.Names {
			b.Phases[j] = phaseInfo{phase, plan.Subphases[j]}
		}
		for _, t := range l.details {
			b.Detail = append(b.Detail, t.String())
		}
		result.Bars = append(result.Bars, b)
	}
	if name != "" && len(result.Bars) == 0 {
		return nil, fmt.Errorf("unknown bar %q", name)
	}
	return json.Marshal(result)
}
