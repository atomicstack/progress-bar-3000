package app

import (
	"fmt"

	"progress-bar-3000/internal/config"
	"progress-bar-3000/internal/input"
)

// Prepare resolves startup state without opening a socket, starting hooks,
// or resizing anything. Preview and tmux preflight use this same path.
func Prepare(cfg config.Config) (Model, error) {
	initial, err := bootstrapState(cfg)
	if err != nil {
		return Model{}, err
	}
	m := NewModel(cfg, initial)
	var events []input.Event
	if cfg.Defaults != "" {
		e, err := input.ParseLineStrict(config.InputModeAuto, cfg.Defaults)
		if err != nil {
			return Model{}, fmt.Errorf("defaults: %w", err)
		}
		m.defaults = &e
		for _, slot := range m.bars {
			d := e
			d.Bar = slot.name
			events = append(events, d)
		}
	}
	for _, line := range cfg.Initial {
		e, err := input.ParseLineStrict(config.InputModeAuto, line)
		if err != nil {
			return Model{}, fmt.Errorf("bar definition: %w", err)
		}
		events = append(events, e)
	}
	if len(events) > 0 {
		m.cfg.OnComplete, m.cfg.ResizePane = "", nil
		if _, err = m.applyEvents(events, initial.StartedAt); err != nil {
			return Model{}, err
		}
		m.cfg = cfg
		for _, slot := range m.bars {
			slot.state.DisplayValue = slot.state.Value
		}
	}
	return m, nil
}
