package app

import (
	"fmt"
	"slices"
	"time"

	"progress-bar-3000/internal/config"
	fmtx "progress-bar-3000/internal/format"
	"progress-bar-3000/internal/input"
	"progress-bar-3000/internal/progress"
)

// A legacy bar keeps its progress and gets the name main when another bar joins.
func (m *Model) enableNames() {
	if m.named {
		return
	}
	m.named = true
	if len(m.cfg.Bars) == 0 && (m.cfg.Format == "%p %{percent}" || m.cfg.Format == "%p %{percent} %{phase}") {
		m.template, _ = fmtx.Parse(config.NamedFormat)
	}
	if len(m.cfg.DetailFormats) == 0 && len(m.detail) == 0 {
		if _, ok := m.template.TokenWidth("progress"); ok {
			phases, _ := fmtx.Parse("%{phases}")
			m.detailFormats = []fmtx.Template{phases}
			m.hasPhases = true
		}
	}
}

// Resolve against a temporary list first. A rejected batch must not change
// progress, including when a preceding event removed or inserted a bar.
func (m *Model) planEvents(events []input.Event) ([]int, error) {
	names := make([]string, len(m.bars))
	for i := range m.bars {
		names[i] = m.bars[i].name
	}
	targets := make([]int, len(events))
	for i, e := range events {
		if e.Kind == input.KindOnComplete {
			continue
		}
		index := slices.Index(names, e.Bar)
		if e.Kind == input.KindAddBar {
			if index >= 0 {
				return nil, fmt.Errorf("duplicate bar name %q", e.Bar)
			}
			names = append(names, e.Bar)
			continue
		}
		if e.BarIndex != nil {
			index = *e.BarIndex
			if index < 0 || index >= len(names) {
				return nil, fmt.Errorf("unknown bar index %d", index)
			}
		} else if e.Bar == "" {
			if len(names) != 1 {
				return nil, fmt.Errorf("specify a bar name or index when %d bars are active", len(names))
			}
			index = 0
		} else if index < 0 {
			return nil, fmt.Errorf("unknown bar %q", e.Bar)
		}
		targets[i] = index
		if e.Kind == input.KindRemoveBar {
			if names[index] == m.cfg.CompleteOn {
				return nil, fmt.Errorf("cannot remove completion bar %q", e.Bar)
			}
			names = slices.Delete(names, index, index+1)
		}
	}
	if m.cfg.ResizePane != nil && len(names) != len(m.bars) {
		rows := max(1, len(names)*(1+len(m.detail)+len(m.detailFormats)))
		if err := m.cfg.ResizePane(rows); err != nil {
			return nil, err
		}
	}
	return targets, nil
}

func (m *Model) applyEvents(events []input.Event, at time.Time) ([]string, error) {
	targets, err := m.planEvents(events)
	if err != nil {
		return nil, err
	}
	// A batch can add work after completing an earlier bar. Evaluate named
	// runs against the final set, preserving single-bar reset/hook ordering.
	aggregate := m.named || slices.ContainsFunc(events, func(e input.Event) bool { return e.Kind == input.KindAddBar || e.Kind == input.KindRemoveBar })
	var commands []string
	for i, e := range events {
		index := targets[i]
		switch e.Kind {
		case input.KindOnComplete:
			m.cfg.OnComplete = e.Command
		case input.KindAddBar:
			m.enableNames()
			var state progress.State
			e.Kind = input.KindReset
			state.Apply(e, at)
			m.bars = append(m.bars, bar{name: e.Bar, state: state})
			if m.cfg.CompleteOn == "" {
				m.completionFired = false
			}
		case input.KindRemoveBar:
			m.bars = slices.Delete(m.bars, index, index+1)
		default:
			m.applyEvent(&m.bars[index], e, at)
		}
		if !aggregate || i == len(events)-1 {
			if command := m.takeCompletionCommand(); command != "" {
				commands = append(commands, command)
			}
		}
	}
	return commands, nil
}

func (m *Model) applyEvent(b *bar, evt input.Event, at time.Time) {
	if evt.Kind == input.KindReset {
		if m.cfg.CompleteOn == "" || m.cfg.CompleteOn == b.name {
			m.completionFired = false
		}
		b.phasesOffset, b.phasesTarget = 0, 0
	}
	previousValue, previousDisplay := b.state.Value, b.state.DisplayValue
	b.state.Apply(evt, at)
	m.recordAnimationEvent(b, evt, at, previousValue)
	if affectsProgressValue(evt.Kind) {
		b.state.DisplayValue = previousDisplay
	}
}
