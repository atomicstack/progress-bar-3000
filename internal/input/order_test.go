package input

import (
	"testing"

	"progress-bar-3000/internal/config"
)

func TestRejectMalformedBarOrderEvents(t *testing.T) {
	for _, line := range []string{
		"@sort-bars", "@sort-bars other", "@sort-bars last-started", "@move-bar a", "@move-bar a -1", "@move-bar a 1 extra",
		"@sort-bars age-ascending", "@sort-bars age-descending",
		"@bar a @sort-bars name", "@bar-index 0 @move-bar web 0",
		`{"type":"move_bar","bar":"api"}`, `{"type":"move_bar","index":1}`,
		`{"type":"sort_bars","by":"name","bar":"web"}`, `{"type":"sort_bars","by":"name","bar_index":1}`,
		`{"type":"sort_bars"}`, `{"type":"tick","by":"name"}`,
		`{"type":"sort_bars","by":"name","phase":"test"}`,
		`{"type":"sort_bars","by":"index","subphases":["compile"]}`,
	} {
		if _, err := ParseLine(config.InputModeAuto, line); err == nil {
			t.Errorf("accepted %q", line)
		}
	}
}

func TestBarPinsInvalid(t *testing.T) {
	for _, line := range []string{
		"@pin-top", "@pin-bottom a b", "@unpin x,y", "@bar main @pin-top job", "@bar-index 1 @unpin job",
		`{"type":"pin_top"}`, `{"type":"pin_bottom","bar_index":1}`, `{"type":"unpin","bar":"job","index":1}`,
	} {
		if _, err := ParseLine(config.InputModeAuto, line); err == nil {
			t.Errorf("accepted %q", line)
		}
	}
}
