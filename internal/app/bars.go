package app

import (
	"fmt"
	"slices"
	"time"

	"progress-bar-3000/internal/config"
	fmtx "progress-bar-3000/internal/format"
	"progress-bar-3000/internal/input"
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

// Resolve each event to a stable bar before changing any progress. Only the
// slots are copied. A bad target or failed resize discards the entire plan.
func (m *Model) planEvents(events []input.Event) ([]*bar, error) {
	order := m.barOrder
	order.bars = slices.Clone(m.bars)
	targets := make([]*bar, len(events))
	restarted := false
	for i, e := range events {
		switch e.Kind {
		case input.KindOnComplete:
			continue
		case input.KindSortBars:
			order.sort(e.SortBy)
			continue
		case input.KindAddBar:
			if order.index(e.Bar) >= 0 {
				return nil, fmt.Errorf("duplicate bar name %q", e.Bar)
			}
			targets[i] = &bar{name: e.Bar}
			order.add(targets[i])
			continue
		}
		index, err := order.target(e)
		if err != nil {
			return nil, err
		}
		targets[i] = order.bars[index].bar
		switch e.Kind {
		case input.KindPinTop, input.KindPinBottom, input.KindUnpin:
			order.pin(index, e.Kind)
		case input.KindMoveBar:
			if err := order.move(index, e.MoveTo); err != nil {
				return nil, err
			}
		case input.KindRemoveBar:
			if targets[i].name == m.cfg.CompleteOn {
				return nil, fmt.Errorf("cannot remove completion bar %q", e.Bar)
			}
			order.remove(index)
		case input.KindReset:
			order.sequence++
			order.bars[index].started = order.sequence
			restarted = true
		}
	}
	// Keep a reset and the following updates from send --bar-index together.
	if restarted && (order.by == config.SortNewestFirst || order.by == config.SortOldestFirst) {
		order.sort(order.by)
	}
	if m.cfg.ResizePane != nil && len(order.bars) != len(m.bars) {
		rows := max(1, len(order.bars)*(1+len(m.detail)+len(m.detailFormats)))
		if err := m.cfg.ResizePane(rows); err != nil {
			return nil, err
		}
	}
	m.barOrder = order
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
			m.enableNames()
			e.Kind = input.KindReset
			target.state.Apply(e, at)
			if m.cfg.CompleteOn == "" {
				m.completionFired = false
			}
		case input.KindRemoveBar, input.KindSortBars, input.KindMoveBar, input.KindPinTop, input.KindPinBottom, input.KindUnpin:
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
