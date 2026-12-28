package app

import (
	"progress-bar-3000/internal/config"
	fmtx "progress-bar-3000/internal/format"
	"progress-bar-3000/internal/input"
)

// Templates are immutable. Nil means inherit that part of the layout,
// while a non-nil empty detail list explicitly hides the template rows.
type rowLayout struct {
	look    *appearance
	first   *fmtx.Template
	details []fmtx.Template
}

func (l rowLayout) inherit(base rowLayout) rowLayout {
	if l.first == nil {
		l.first = base.first
	}
	if l.details == nil {
		l.details = base.details
	}
	return l
}

func (l *rowLayout) apply(e input.Event) {
	switch e.Kind {
	case input.KindFormat:
		l.first = &e.Templates[0]
	case input.KindDetailFormat:
		l.details = e.Templates
	case input.KindResetFormat:
		switch e.ResetPart {
		case "first":
			l.first = nil
		case "details":
			l.details = nil
		default:
			l.first, l.details = nil, nil
		}
	}
}

// The first phase strip in each bar determines its scroll budget.
func (l rowLayout) phaseWidth() (int, bool) {
	if width, ok := l.first.TokenWidth(phasesToken); ok {
		return width, true
	}
	for _, t := range l.details {
		if width, ok := t.TokenWidth(phasesToken); ok {
			return width, true
		}
	}
	return 0, false
}

// A display can be planned on a copy of the slots without mutating bar state.
type display struct {
	barOrder
	named           bool
	startup, global rowLayout
	height          int
}

func (d *display) enableNames(cfg config.Config, keyedRows int) {
	if d.named {
		return
	}
	d.named = true
	if !cfg.ExplicitFormat && len(cfg.Bars) == 0 && (cfg.Format == "%p %{percent}" || cfg.Format == "%p %{percent} %{phase}") {
		t, _ := fmtx.Parse(config.NamedFormat)
		d.startup.first = &t
	}
	if len(cfg.DetailFormats) == 0 && keyedRows == 0 {
		if _, ok := d.startup.first.TokenWidth("progress"); ok {
			phases, _ := fmtx.Parse("%{phases}")
			d.startup.details = []fmtx.Template{phases}
		}
	}
}

func (d *display) refreshLayout(keyedRows int) {
	base := d.global.inherit(d.startup)
	height := 0
	for i := range d.bars {
		slot := &d.bars[i]
		rows := slot.overrides.inherit(base)
		slot.phasesWidth, slot.hasPhases = rows.phaseWidth()
		height += 1 + keyedRows + len(rows.details)
	}
	d.height = max(1, height)
}
