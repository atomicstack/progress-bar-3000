package input

import (
	"testing"

	"progress-bar-3000/internal/config"
)

func TestNamedBarEvents(t *testing.T) {
	for _, line := range []string{
		"@bar api @set-subphases tests,review",
		"@bar api @value 1.25",
		"@add-bar web=build,test",
		"@remove-bar web",
		`{"type":"add_bar","bar":"api","total":10,"phases":[{"name":"build","subphases":["link"]}]}`,
		`{"type":"value","bar":"api","value":2,"phase":"build","subphase":"link"}`,
		`{"type":"remove_bar","bar":"api"}`,
	} {
		if _, err := ParseLine(config.InputModeAuto, line); err != nil {
			t.Errorf("%s: %v", line, err)
		}
	}
}

func TestRejectMalformedBarEvents(t *testing.T) {
	for _, line := range []string{
		"@bar api", "@bar api @bar web @tick", "@bar api @on-complete exit", "@bar api @add-bar x",
		`@bar web {"type":"tick"} {"type":"tick"}`,
		`{"type":"tick","bar":"api","bar_index":1}`, "@bar-index -1 @tick",
		"@add-bar api=", "@add-bar =foo", "@add-bar x=one,,three", "@remove-bar a b",
		`{"type":"remove_bar"}`, `{"type":"tick","bar":" "}`, `{"type":"add_bar","bar":"x","total":-1}`,
		`{"type":"on_complete","bar":"api","command":"exit"}`,
	} {
		if _, err := ParseLine(config.InputModeAuto, line); err == nil {
			t.Errorf("accepted %q", line)
		}
	}
}
