package app

import (
	"fmt"
	"slices"
	"time"

	"progress-bar-3000/internal/config"
	"progress-bar-3000/internal/input"
)

// Resolve each event to a stable bar before changing any progress. Only the
// slots are copied. A bad target or failed resize discards the entire plan.
func (m *Model) planEvents(events []input.Event) ([]*bar, error) {
	plan := m.display
	plan.bars = slices.Clone(m.bars)
	targets := make([]*bar, len(events))
	restarted, layoutChanged := false, false
	for i, e := range events {
		switch e.Kind {
		case input.KindOnComplete:
			continue
		case input.KindFormat, input.KindDetailFormat, input.KindResetFormat:
			layout := &plan.global
			if e.Bar != "" || e.BarIndex != nil {
				index, err := plan.target(e)
				if err != nil {
					return nil, err
				}
				layout = &plan.bars[index].overrides
			}
			layout.apply(e)
			layoutChanged = true
			continue
		case input.KindSortBars:
			plan.sort(e.SortBy)
			continue
		case input.KindAddBar:
			if plan.index(e.Bar) >= 0 {
				return nil, fmt.Errorf("duplicate bar name %q", e.Bar)
			}
			targets[i] = &bar{name: e.Bar}
			plan.add(targets[i])
			plan.enableNames(m.cfg, len(m.detail))
			layoutChanged = true
			continue
		}
		index, err := plan.target(e)
		if err != nil {
			return nil, err
		}
		targets[i] = plan.bars[index].bar
		switch e.Kind {
		case input.KindPinTop, input.KindPinBottom, input.KindUnpin:
			plan.pin(index, e.Kind)
		case input.KindMoveBar:
			if err := plan.move(index, e.MoveTo); err != nil {
				return nil, err
			}
		case input.KindRemoveBar:
			if targets[i].name == m.cfg.CompleteOn {
				return nil, fmt.Errorf("cannot remove completion bar %q", e.Bar)
			}
			plan.remove(index)
			layoutChanged = true
		case input.KindReset:
			plan.sequence++
			plan.bars[index].started = plan.sequence
			restarted = true
		}
	}
	// Keep a reset and the following updates from send --bar-index together.
	if restarted && (plan.by == config.SortNewestFirst || plan.by == config.SortOldestFirst) {
		plan.sort(plan.by)
	}
	if layoutChanged {
		plan.refreshLayout(len(m.detail))
		if m.cfg.ResizePane != nil && plan.height != m.height {
			if err := m.cfg.ResizePane(plan.height); err != nil {
				return nil, err
			}
		}
	}
	m.display = plan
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
		target := targets[i]
		switch e.Kind {
		case input.KindOnComplete:
			m.cfg.OnComplete = e.Command
		case input.KindAddBar:
			e.Kind = input.KindReset
			target.state.Apply(e, at)
			if m.cfg.CompleteOn == "" {
				m.completionFired = false
			}
		case input.KindRemoveBar, input.KindSortBars, input.KindMoveBar, input.KindPinTop, input.KindPinBottom, input.KindUnpin,
			input.KindFormat, input.KindDetailFormat, input.KindResetFormat:
			// Already handled by planEvents.
		default:
			m.applyEvent(target, e, at)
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
