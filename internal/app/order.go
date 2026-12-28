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
	overrides      rowLayout
	phasesWidth    int
	hasPhases      bool
}

type barOrder struct {
	bars     []barSlot
	by       config.BarSort
	sequence uint64
	// Pinned rows form a prefix and suffix, both in pin order.
	top, bottom int
}

func (o *barOrder) unpinned() []barSlot {
	return o.bars[o.top : len(o.bars)-o.bottom]
}

func (o *barOrder) add(b *bar) {
	o.sequence++
	slot := barSlot{bar: b, added: o.sequence, started: o.sequence}
	pos := len(o.bars) - o.bottom
	switch o.by {
	case config.SortName:
		pos, _ = slices.BinarySearchFunc(o.unpinned(), b.name, func(s barSlot, name string) int { return strings.Compare(s.name, name) })
		pos += o.top
	case config.SortNewestFirst:
		pos = o.top
	}
	o.bars = slices.Insert(o.bars, pos, slot)
}

func (o *barOrder) compare(a, b barSlot) int {
	switch o.by {
	case config.SortIndex:
		return cmp.Compare(a.added, b.added)
	case config.SortName:
		return strings.Compare(a.name, b.name)
	case config.SortNewestFirst:
		return cmp.Compare(b.started, a.started)
	case config.SortOldestFirst:
		return cmp.Compare(a.started, b.started)
	default:
		return 0
	}
}

func (o *barOrder) sort(by config.BarSort) {
	o.by = by
	if by != "" {
		slices.SortFunc(o.unpinned(), o.compare)
	}
}

func (o *barOrder) pinAt(i int) input.Kind {
	switch {
	case i < o.top:
		return input.KindPinTop
	case i >= len(o.bars)-o.bottom:
		return input.KindPinBottom
	default:
		return input.KindUnpin
	}
}

func (o *barOrder) remove(i int) {
	switch o.pinAt(i) {
	case input.KindPinTop:
		o.top--
	case input.KindPinBottom:
		o.bottom--
	}
	o.bars = slices.Delete(o.bars, i, i+1)
}

func (o *barOrder) pin(i int, kind input.Kind) {
	old := o.pinAt(i)
	if old == kind {
		return
	}
	slot := o.bars[i]
	o.remove(i)
	switch kind {
	case input.KindPinTop:
		o.bars = slices.Insert(o.bars, o.top, slot)
		o.top++
	case input.KindPinBottom:
		o.bars = append(o.bars, slot)
		o.bottom++
	case input.KindUnpin:
		pos := o.top
		if o.by != "" {
			// A reset can leave the middle temporarily unsorted until
			// the batch ends. Insert only this slot, preserving its peers.
			for _, other := range o.unpinned() {
				if o.compare(slot, other) < 0 {
					break
				}
				pos++
			}
		} else if old == input.KindPinBottom {
			// In manual order, rejoin at the edge just vacated.
			pos = len(o.bars) - o.bottom
		}
		o.bars = slices.Insert(o.bars, pos, slot)
	}
}

func (o *barOrder) move(from, to int) error {
	if to < 0 || to >= len(o.bars) {
		return fmt.Errorf("unknown destination bar index %d", to)
	}
	if o.pinAt(from) != input.KindUnpin || o.pinAt(to) != input.KindUnpin {
		return fmt.Errorf("@move-bar requires an unpinned bar and an unpinned destination")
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
