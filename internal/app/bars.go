package app

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"progress-bar-3000/internal/config"
	fmtx "progress-bar-3000/internal/format"
	"progress-bar-3000/internal/input"
	"progress-bar-3000/internal/progress"
)

// Each batch owns its slot list. Copy worker state on the first write so a
// rejected event, generation check, or resize leaves the whole display intact.
type transaction struct {
	*Model
	copied                   map[*bar]bool
	layoutChanged, restarted bool
}

func (tx *transaction) writable(slot *barSlot) *bar {
	if !tx.copied[slot.bar] {
		b := *slot.bar
		b.state = b.state.Clone()
		slot.bar = &b
		tx.copied[slot.bar] = true
	}
	return slot.bar
}

func (m *Model) applyEvents(events []input.Event, at time.Time) ([]string, error) {
	next := *m
	next.bars = slices.Clone(m.bars)
	tx := transaction{Model: &next, copied: make(map[*bar]bool)}
	// Preserve legacy single-bar user hook ordering. Automatic closure always
	// uses the final committed state, independently of any user hooks.
	aggregate := m.named || slices.ContainsFunc(events, func(e input.Event) bool { return e.Kind == input.KindAddBar || e.Kind == input.KindRemoveBar })
	var commands []string
	for i, e := range events {
		if e.Kind == input.KindClose && i != len(events)-1 {
			return nil, fmt.Errorf("close must end the batch")
		}
		if err := tx.apply(e, at); err != nil {
			return nil, fmt.Errorf("event %d: %w", i+1, err)
		}
		if !aggregate || i == len(events)-1 {
			if command := next.takeCompletionCommand(); command != "" {
				commands = append(commands, command)
			}
		}
	}
	if tx.restarted && (next.by == config.SortNewestFirst || next.by == config.SortOldestFirst) {
		next.sort(next.by)
	}
	if tx.layoutChanged {
		next.refreshLayout(len(next.detail))
	}
	if next.cfg.ResizePane != nil && (tx.layoutChanged || next.cfg.HideEmpty) {
		if rows := next.Rows(); rows != m.Rows() {
			if err := next.cfg.ResizePane(rows); err != nil {
				return nil, err
			}
		}
	}
	*m = next
	return commands, nil
}

// Rows is the desired height before any external window-size constraint.
func (m Model) Rows() int {
	height := m.height
	if m.cfg.HideEmpty {
		m.termHeight = 0
		height = strings.Count(m.View().Content, "\n") + 1
	}
	if m.cfg.MaxRows > 0 {
		return min(height, m.cfg.MaxRows)
	}
	return height
}

func (tx *transaction) apply(e input.Event, at time.Time) error {
	switch e.Kind {
	case input.KindClose:
		tx.closing = true
		return nil
	case input.KindOnComplete:
		tx.cfg.OnComplete = e.Command
		return nil
	case input.KindCompleteOn:
		if e.Name != "" && tx.index(e.Name) < 0 {
			return fmt.Errorf("unknown completion bar %q", e.Name)
		}
		if tx.cfg.CompleteOn != e.Name {
			tx.cfg.CompleteOn = e.Name
			tx.completionFired = false
			tx.waiting = false
		}
		return nil
	case input.KindSortBars:
		tx.sort(e.SortBy)
		return nil
	case input.KindFormat, input.KindDetailFormat, input.KindResetFormat, input.KindAppearance:
		if e.Bar == "" && e.BarIndex == nil && e.IfGeneration == nil {
			return tx.layout(&tx.global, e)
		}
	case input.KindAddBar:
		if tx.index(e.Bar) >= 0 {
			return fmt.Errorf("duplicate bar name %q", e.Bar)
		}
		b := &bar{name: e.Bar, state: progress.State{StartedAt: at, Total: tx.cfg.Total}}
		tx.add(b)
		tx.copied[b] = true
		tx.enableNames(tx.cfg, len(tx.detail))
		tx.layoutChanged = true
		if tx.cfg.CompleteOn == "" {
			tx.completionFired = false
			tx.waiting = false
		}
		if tx.defaults != nil {
			d := *tx.defaults
			d.Bar = e.Bar
			if err := tx.apply(d, at); err != nil {
				return err
			}
		}
		e.Kind = input.KindUpdate
	}
	index, err := tx.target(e)
	if err != nil {
		return err
	}
	slot := &tx.bars[index]
	if e.IfGeneration != nil && *e.IfGeneration != slot.started {
		return fmt.Errorf("stale generation for bar %q: expected %d, current %d", slot.name, *e.IfGeneration, slot.started)
	}
	switch e.Kind {
	case input.KindFormat, input.KindDetailFormat, input.KindResetFormat, input.KindAppearance:
		return tx.layout(&slot.overrides, e)
	case input.KindPinTop, input.KindPinBottom, input.KindUnpin:
		tx.pin(index, e.Kind)
		return nil
	case input.KindMoveBar:
		return tx.move(index, e.MoveTo)
	case input.KindRemoveBar:
		if slot.name == tx.cfg.CompleteOn {
			return fmt.Errorf("cannot remove completion bar %q", slot.name)
		}
		tx.remove(index)
		tx.layoutChanged = true
		return nil
	case input.KindReset:
		tx.sequence++
		slot.started = tx.sequence
		tx.restarted = true
		if tx.cfg.CompleteOn == "" || tx.cfg.CompleteOn == slot.name {
			tx.completionFired = false
			tx.waiting = false
		}
	case input.KindUpdate:
		if err := tx.layout(&slot.overrides, e); err != nil {
			return err
		}
	}
	b := tx.writable(slot)
	if e.Kind == input.KindReset {
		b.phasesOffset, b.phasesTarget = 0, 0
	}
	previousValue, previousDisplay := b.state.Value, b.state.DisplayValue
	b.state.Apply(e, at)
	if math.IsInf(b.state.Value, 0) || math.IsNaN(b.state.Value) {
		return fmt.Errorf("non-finite progress for %q", slot.name)
	}
	if e.Kind == input.KindUpdate {
		if e.ParentPhase != "" && e.ParentPhase != b.state.CurrentPhase() {
			return fmt.Errorf("unknown phase %q for %q", e.ParentPhase, b.name)
		}
		if e.SubphaseName != "" && e.SubphaseName != b.state.CurrentSubphase() {
			return fmt.Errorf("unknown subphase %q for %q", e.SubphaseName, b.name)
		}
	}
	tx.recordAnimationEvent(b, e, at, previousValue)
	if (affectsProgressValue(e.Kind) || e.Kind == input.KindUpdate && e.HasValue) && !tx.barConfig(*slot).ReducedMotion {
		b.state.DisplayValue = previousDisplay
	}
	return nil
}

func (tx *transaction) layout(l *rowLayout, e input.Event) error {
	if e.Appearance != nil {
		a, err := parseAppearance(e.Appearance)
		if err != nil {
			return err
		}
		l.look = a
	}
	if e.Format != nil {
		t, err := fmtx.Parse(*e.Format)
		if err != nil {
			return err
		}
		l.first = &t
		tx.layoutChanged = true
	}
	if e.DetailFormat != nil {
		l.details = make([]fmtx.Template, 0, len(*e.DetailFormat))
		for _, row := range *e.DetailFormat {
			if row == "" {
				continue
			}
			t, err := fmtx.Parse(row)
			if err != nil {
				return err
			}
			l.details = append(l.details, t)
		}
		tx.layoutChanged = true
	}
	if e.Kind == input.KindFormat || e.Kind == input.KindDetailFormat || e.Kind == input.KindResetFormat {
		l.apply(e)
		tx.layoutChanged = true
	}
	return nil
}
