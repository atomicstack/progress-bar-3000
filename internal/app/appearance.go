package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"unicode/utf8"

	"progress-bar-3000/internal/config"
	"progress-bar-3000/internal/render"
)

// An appearance replaces one layer. Missing properties follow the shared
// appearance; an empty object restores inheritance.
type appearance struct {
	Indeterminate  *bool                  `json:"indeterminate,omitempty"`
	Style          config.Style           `json:"style,omitempty"`
	Background     config.BackgroundStyle `json:"bg_style,omitempty"`
	BackgroundChar string                 `json:"bg_char,omitempty"`
	GradientStart  string                 `json:"gradient_start,omitempty"`
	GradientEnd    string                 `json:"gradient_end,omitempty"`
	ASCII          *bool                  `json:"ascii,omitempty"`
	ReducedMotion  *bool                  `json:"reduced_motion,omitempty"`
	Tint           *config.TintAnimation  `json:"tint_animation,omitempty"`
	Lerp           *float64               `json:"lerp,omitempty"`
	Width          json.RawMessage        `json:"width,omitempty"`
	columns        int
	full           bool
}

func parseAppearance(raw []byte) (*appearance, error) {
	var a appearance
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&a); err != nil {
		return nil, fmt.Errorf("appearance: %w", err)
	}
	if a.Width != nil {
		var width string
		if json.Unmarshal(a.Width, &width) != nil {
			width = string(a.Width)
		}
		var err error
		a.columns, a.full, err = config.ParseWidth(width)
		if err != nil {
			return nil, err
		}
	}
	for _, c := range []string{a.GradientStart, a.GradientEnd} {
		if c != "" {
			if _, err := render.ParseHexColor(c); err != nil {
				return nil, err
			}
		}
	}
	if a.BackgroundChar != "" && utf8.RuneCountInString(a.BackgroundChar) != 1 {
		return nil, fmt.Errorf("bg_char requires one rune")
	}
	// Reuse flag validation for enums, tint combinations and interpolation.
	c := config.Config{
		Style: config.StylePlain, BackgroundStyle: config.BackgroundStyleSpace,
		InputMode: config.InputModeAuto, BarSort: config.SortIndex,
		ColorMode: config.ColorModeAuto, FPS: 30, Lerp: 1,
	}
	a.apply(&c)
	if err := c.Validate(); err != nil {
		return nil, fmt.Errorf("appearance: %w", err)
	}
	return &a, nil
}

func (a *appearance) apply(c *config.Config) {
	if a == nil {
		return
	}
	if a.Indeterminate != nil {
		c.Indeterminate = *a.Indeterminate
	}
	if a.Style != "" {
		c.Style = a.Style
	}
	if a.Background != "" {
		c.BackgroundStyle = a.Background
	}
	if a.BackgroundChar != "" {
		c.BackgroundRune, _ = utf8.DecodeRuneInString(a.BackgroundChar)
	}
	if a.GradientStart != "" {
		c.GradientStart = a.GradientStart
	}
	if a.GradientEnd != "" {
		c.GradientEnd = a.GradientEnd
	}
	if a.ASCII != nil {
		c.ASCII = *a.ASCII
	}
	if a.ReducedMotion != nil {
		c.ReducedMotion = *a.ReducedMotion
	}
	if a.Tint != nil {
		c.TintAnimation = *a.Tint
	}
	if a.Lerp != nil {
		c.Lerp = *a.Lerp
	}
	if a.Width != nil {
		c.Width, c.WidthFull = a.columns, a.full
	}
}
func (m Model) barConfig(slot barSlot) config.Config {
	c := m.cfg
	m.global.look.apply(&c)
	slot.overrides.look.apply(&c)
	if c.ReducedMotion {
		c.TintAnimation = ""
		c.Lerp = 1
	}
	return c
}
