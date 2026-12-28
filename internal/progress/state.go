package progress

import (
	"maps"
	"math"
	"slices"
	"time"

	"progress-bar-3000/internal/input"
)

const rateSampleLimit = 8

type State struct {
	Total        int
	Value        float64
	DisplayValue float64
	Phases       []string
	PhaseIndex   int
	PhaseMode    string
	Unit         string
	// PreviousPhaseIndex and PhaseChangedAt describe the most recent phase
	// transition so renderers can crossfade between the two phases.
	PreviousPhaseIndex int
	PhaseChangedAt     time.Time
	Label              string
	Meta               map[string]string
	// StartedAt anchors the %{timer} token: the moment the state was
	// bootstrapped or last reset. A zero value renders as "0s".
	StartedAt time.Time

	updatedAt  time.Time
	progressAt time.Time
	status     string
	stoppedAt  time.Time
	pausedFor  time.Duration
	samples    []sample
	subphases  map[int]subphaseState
}

type subphaseState struct {
	names []string
	index int
}

type sample struct {
	at    time.Time
	value float64
}

// Clone copies all mutable state for speculative batch application.
func (s State) Clone() State {
	s.Phases = slices.Clone(s.Phases)
	s.samples = slices.Clone(s.samples)
	s.Meta = maps.Clone(s.Meta)
	s.subphases = maps.Clone(s.subphases)
	for parent, children := range s.subphases {
		children.names = slices.Clone(children.names)
		s.subphases[parent] = children
	}
	return s
}

// Plan returns a snapshot that callers may edit independently.
func (s *State) Plan() input.PhasePlan {
	plan := input.PhasePlan{Names: slices.Clone(s.Phases)}
	if len(s.subphases) > 0 {
		plan.Subphases = make(map[int][]string, len(s.subphases))
		for parent, children := range s.subphases {
			plan.Subphases[parent] = slices.Clone(children.names)
		}
	}
	return plan
}

func (s *State) Apply(evt input.Event, now time.Time) {
	if s.PhaseMode == "" {
		s.PhaseMode = "step"
	}
	switch evt.Kind {
	case input.KindPause, input.KindResume, input.KindFinish, input.KindFail, input.KindCancel:
		s.changeStatus(evt.Kind, now)
	case input.KindTick, input.KindIncrement:
		delta := evt.Amount
		if evt.Kind == input.KindTick && delta == 0 {
			delta = 1
		}
		evt.Value = s.Value + delta
		fallthrough
	case input.KindValue:
		evt.HasValue = true
		fallthrough
	case input.KindUpdate, input.KindAddBar:
		s.update(evt, now)
	case input.KindSetTotal:
		s.Total = evt.Total
	case input.KindPhase:
		index := evt.PhaseIndex
		if evt.PhaseName != "" {
			index = slices.Index(s.Phases, evt.PhaseName)
		}
		// an invalid parent must not redirect a combined child selection.
		if index < 0 || index >= len(s.Phases) {
			break
		}
		s.setPhaseIndex(index, now)
		if evt.SubphaseName != "" {
			s.selectSubphase(s.PhaseIndex, evt.SubphaseName, 0)
		}
	case input.KindSetSubphases:
		s.setSubphases(s.parentIndex(evt.ParentPhase), evt.Subphases)
	case input.KindSubphase:
		s.selectSubphase(s.parentIndex(evt.ParentPhase), evt.SubphaseName, evt.SubphaseIndex)
	case input.KindLabel:
		s.Label = evt.Label
	case input.KindMeta:
		s.mergeMeta(evt)
	case input.KindReset:
		s.reset(evt, now)
	}

	s.updatedAt = now
}

// EffectiveTotal is the denominator every progress calculation shares: the
// explicit Total when one is set, otherwise the phase count, otherwise 0.
func (s *State) EffectiveTotal() int {
	if s.Total > 0 {
		return s.Total
	}
	if len(s.Phases) > 0 {
		return len(s.Phases)
	}
	return 0
}

func (s *State) Percent() float64 {
	total := s.EffectiveTotal()
	if total <= 0 {
		return 0
	}
	return (s.Value / float64(total)) * 100
}

func (s *State) CurrentPhase() string {
	if len(s.Phases) == 0 {
		return ""
	}

	index := s.PhaseIndex
	if index < 0 || index >= len(s.Phases) {
		index = phaseIndexForValue(s.Value, len(s.Phases))
	}
	if index < 0 || index >= len(s.Phases) {
		return ""
	}
	return s.Phases[index]
}

// CurrentSubphase is the selected child of the active parent, if it has a plan.
func (s *State) CurrentSubphase() string {
	children := s.subphases[s.PhaseIndex]
	if s.PhaseIndex < 0 || s.PhaseIndex >= len(s.Phases) || children.index < 0 || children.index >= len(children.names) {
		return ""
	}
	return children.names[children.index]
}

// PhaseLabel appends the active child while keeping CurrentPhase a plain identity.
func (s *State) PhaseLabel() string {
	name := s.CurrentPhase()
	if child := s.CurrentSubphase(); child != "" {
		name += " [" + child + "]"
	}
	return name
}

func (s *State) parentIndex(name string) int {
	if name != "" {
		return slices.Index(s.Phases, name)
	}
	if s.PhaseIndex >= 0 && s.PhaseIndex < len(s.Phases) {
		return s.PhaseIndex
	}
	return -1
}

func (s *State) setSubphases(parent int, names []string) {
	if parent < 0 || parent >= len(s.Phases) {
		return
	}
	if len(names) == 0 {
		delete(s.subphases, parent)
		return
	}
	if s.subphases == nil {
		s.subphases = make(map[int]subphaseState)
	}
	s.subphases[parent] = subphaseState{names: slices.Clone(names)}
}

func (s *State) selectSubphase(parent int, name string, index int) {
	children, ok := s.subphases[parent]
	if !ok {
		return
	}
	if name != "" {
		index = slices.Index(children.names, name)
	}
	if index >= 0 && index < len(children.names) {
		children.index = index
		s.subphases[parent] = children
	}
}

func (s *State) RatePerSecond() float64 {
	if len(s.samples) < 2 {
		return 0
	}

	// Use the oldest retained sample and the newest retained sample; the window is bounded
	// so stale history cannot keep influencing rate/ETA after a reset or long run.
	first := s.samples[0]
	last := s.samples[len(s.samples)-1]
	elapsed := last.at.Sub(first.at).Seconds()
	if elapsed <= 0 {
		return 0
	}

	return (last.value - first.value) / elapsed
}

func (s *State) ETA() time.Duration {
	rate := s.RatePerSecond()
	if rate <= 0 {
		return 0
	}

	remaining := float64(s.EffectiveTotal()) - s.Value
	if remaining <= 0 {
		return 0
	}

	return time.Duration((remaining / rate) * float64(time.Second))
}

// update resolves the final parent only once, even when a plan edit, a
// new value and an explicit selection arrive in the same event.
func (s *State) update(evt input.Event, now time.Time) {
	parent := s.PhaseIndex
	if evt.PhaseMode != "" {
		s.PhaseMode = evt.PhaseMode
	}
	if evt.Phases != nil {
		parent = s.editPlan(evt)
	}
	if evt.HasTotal || evt.Total > 0 {
		s.Total = evt.Total
	}
	if evt.HasUnit || evt.Unit != "" {
		s.Unit = evt.Unit
	}
	// A literal blank line clears the label, while an unlabelled tick
	// keeps the previous label.
	if evt.HasLabel || evt.Label != "" {
		s.Label = evt.Label
	}
	s.mergeMeta(evt)
	if evt.HasValue || evt.Value != 0 {
		s.Value, s.DisplayValue = evt.Value, evt.Value
		if s.PhaseMode != "manual" {
			parent = phaseIndexForValue(s.Value, len(s.Phases))
		}
		s.recordSample(s.Value, now)
	}
	validParent := true
	if evt.ParentPhase != "" {
		index := s.parentIndex(evt.ParentPhase)
		validParent = index >= 0
		if validParent {
			parent = index
		}
	}
	s.setPhaseIndex(parent, now)
	if validParent && evt.SubphaseName != "" {
		s.selectSubphase(parent, evt.SubphaseName, 0)
	}
}

func (s *State) replacePlan(evt input.Event) {
	s.Phases = slices.Clone(evt.Phases)
	s.subphases = nil
	for parent, names := range evt.PhaseSubphases {
		s.setSubphases(parent, names)
	}
}

func (s *State) editPlan(evt input.Event) int {
	current := s.CurrentPhase()
	// Keep child selections by name as well as the current parent.
	selected := make(map[string]string, len(s.subphases))
	for parent, children := range s.subphases {
		selected[s.Phases[parent]] = children.names[children.index]
	}
	s.replacePlan(evt)
	for parent := range s.subphases {
		if name, ok := selected[s.Phases[parent]]; ok {
			s.selectSubphase(parent, name, 0)
		}
	}
	if index := slices.Index(s.Phases, current); index >= 0 {
		return index
	}
	if s.PhaseMode == "manual" {
		return 0
	}
	return phaseIndexForValue(s.Value, len(s.Phases))
}

// setPhaseIndex is the single place PhaseIndex changes, so every transition
// (name, index, value-driven or reset) records where it came from and when.
// A no-op assignment leaves the previous transition untouched so an
// in-progress crossfade is not restarted.
func (s *State) setPhaseIndex(index int, now time.Time) {
	if index == s.PhaseIndex {
		return
	}
	s.PreviousPhaseIndex = s.PhaseIndex
	s.PhaseIndex = index
	s.PhaseChangedAt = now
}

func (s *State) mergeMeta(evt input.Event) {
	for _, key := range evt.DeleteMeta {
		delete(s.Meta, key)
	}
	if len(evt.Meta) == 0 {
		return
	}
	if s.Meta == nil {
		s.Meta = make(map[string]string, len(evt.Meta))
	}
	maps.Copy(s.Meta, evt.Meta)
}

func (s *State) reset(evt input.Event, now time.Time) {
	s.Value = 0
	s.DisplayValue = 0
	s.Label = ""
	s.Meta = nil
	s.samples = nil
	s.StartedAt = now
	s.progressAt = now
	s.status, s.stoppedAt, s.pausedFor = "", time.Time{}, 0

	if evt.Total > 0 {
		s.Total = evt.Total
	}
	// A nil phase list means "keep the current plan"; an explicit empty slice clears it.
	if evt.Phases != nil {
		s.replacePlan(evt)
	} else {
		for parent, children := range s.subphases {
			children.index = 0
			s.subphases[parent] = children
		}
	}
	s.setPhaseIndex(phaseIndexForValue(s.Value, len(s.Phases)), now)

	s.updatedAt = now
}

func (s *State) recordSample(value float64, now time.Time) {
	s.progressAt = now
	s.samples = append(s.samples, sample{at: s.activeTime(now), value: value})
	if len(s.samples) > rateSampleLimit {
		s.samples = append([]sample(nil), s.samples[len(s.samples)-rateSampleLimit:]...)
	}
}

func phaseIndexForValue(value float64, phaseCount int) int {
	if phaseCount <= 0 {
		return 0
	}

	// Value 1 maps to phase 0, value 2 maps to phase 1, and so on; clamp to the
	// available range so the final phase stays selected once the value runs past it.
	index := int(math.Floor(value))
	if index > 0 {
		index--
	}
	if index < 0 {
		index = 0
	}
	if index >= phaseCount {
		index = phaseCount - 1
	}
	return index
}
