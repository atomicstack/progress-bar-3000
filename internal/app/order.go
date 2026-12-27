package app

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"progress-bar-3000/internal/config"
	"progress-bar-3000/internal/input"
)

// Slots can be reordered without copying the progress, phase or animation
// state. Sequence numbers distinguish starts within a single timestamped batch.
type barSlot struct {
	*bar
	added, started uint64
}

type barOrder struct {
	bars     []barSlot
	by       config.BarSort
	sequence uint64
}

func (o *barOrder) add(b *bar) {
	o.sequence++
	slot := barSlot{bar: b, added: o.sequence, started: o.sequence}
	pos := len(o.bars)
	switch o.by {
	case config.SortName:
		pos, _ = slices.BinarySearchFunc(o.bars, b.name, func(s barSlot, name string) int { return strings.Compare(s.name, name) })
	case config.SortAgeAscending:
		pos = 0
	}
	o.bars = slices.Insert(o.bars, pos, slot)
}

func (o *barOrder) sort(by config.BarSort) {
	o.by = by
	switch by {
	case config.SortIndex:
		slices.SortFunc(o.bars, func(a, b barSlot) int { return cmp.Compare(a.added, b.added) })
	case config.SortName:
		slices.SortFunc(o.bars, func(a, b barSlot) int { return strings.Compare(a.name, b.name) })
	case config.SortAgeAscending:
		slices.SortFunc(o.bars, func(a, b barSlot) int { return cmp.Compare(b.started, a.started) })
	case config.SortAgeDescending:
		slices.SortFunc(o.bars, func(a, b barSlot) int { return cmp.Compare(a.started, b.started) })
	}
}

func (o *barOrder) move(from, to int) error {
	if to < 0 || to >= len(o.bars) {
		return fmt.Errorf("unknown destination bar index %d", to)
	}
	slot := o.bars[from]
	o.bars = slices.Delete(o.bars, from, from+1)
	o.bars = slices.Insert(o.bars, to, slot)
	// Manual moves freeze the current order until the next sort request.
	o.by = ""
	return nil
}

func (o *barOrder) target(e input.Event) (int, error) {
	if e.BarIndex != nil {
		i := *e.BarIndex
		if i < 0 || i >= len(o.bars) {
			return 0, fmt.Errorf("unknown bar index %d", i)
		}
		return i, nil
	}
	if e.Bar == "" {
		if len(o.bars) != 1 {
			return 0, fmt.Errorf("specify a bar name or index when %d bars are active", len(o.bars))
		}
		return 0, nil
	}
	i := o.index(e.Bar)
	if i < 0 {
		return 0, fmt.Errorf("unknown bar %q", e.Bar)
	}
	return i, nil
}

func (o *barOrder) index(name string) int {
	return slices.IndexFunc(o.bars, func(b barSlot) bool { return b.name == name })
}
