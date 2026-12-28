package input

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"progress-bar-3000/internal/config"
)

func TestParseLineHybridProtocol(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		mode config.InputMode
		line string
		want Event
	}{
		{
			name: "plain line in auto mode",
			mode: config.InputModeAuto,
			line: "  build  ",
			want: Event{Kind: KindTick, Amount: 1, Label: "build"},
		},
		{
			name: "numeric line in value mode",
			mode: config.InputModeValue,
			line: " 7 ",
			want: Event{Kind: KindValue, Value: 7},
		},
		{
			name: "control line set total",
			mode: config.InputModeLines,
			line: "@set-total 12",
			want: Event{Kind: KindSetTotal, Total: 12},
		},
		{
			name: "json reset line",
			mode: config.InputModeLines,
			line: `{"type":"reset","total":3}`,
			want: Event{Kind: KindReset, Total: 3},
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := ParseLine(tc.mode, tc.line)
			if err != nil {
				t.Fatalf("ParseLine() error = %v", err)
			}
			if got.Kind != tc.want.Kind || got.Amount != tc.want.Amount || got.Value != tc.want.Value || got.Total != tc.want.Total || got.PhaseIndex != tc.want.PhaseIndex || got.PhaseName != tc.want.PhaseName || got.Label != tc.want.Label {
				t.Fatalf("ParseLine() = %#v, want %#v", got, tc.want)
			}
			if len(got.Meta) != len(tc.want.Meta) {
				t.Fatalf("ParseLine() meta = %#v, want %#v", got.Meta, tc.want.Meta)
			}
			for k, v := range tc.want.Meta {
				if got.Meta[k] != v {
					t.Fatalf("ParseLine() meta[%q] = %q, want %q", k, got.Meta[k], v)
				}
			}
			if len(got.Phases) != len(tc.want.Phases) {
				t.Fatalf("ParseLine() phases = %#v, want %#v", got.Phases, tc.want.Phases)
			}
			for i := range tc.want.Phases {
				if got.Phases[i] != tc.want.Phases[i] {
					t.Fatalf("ParseLine()[%d] = %q, want %q", i, got.Phases[i], tc.want.Phases[i])
				}
			}
		})
	}
}

func TestLoadPhaseFileSupportsTextAndJSON(t *testing.T) {
	t.Parallel()

	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd() error = %v", err)
	}

	tests := []struct {
		name string
		path string
		want []string
	}{
		{
			name: "text",
			path: filepath.Join(wd, "..", "..", "testdata", "phase-files", "phases.txt"),
			want: []string{"build", "test", "package"},
		},
		{
			name: "json",
			path: filepath.Join(wd, "..", "..", "testdata", "phase-files", "phases.json"),
			want: []string{"build", "test", "package"},
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			plan, err := LoadPhaseFile(tc.path)
			if err != nil {
				t.Fatalf("LoadPhaseFile() error = %v", err)
			}
			got := plan.Names
			if len(got) != len(tc.want) {
				t.Fatalf("LoadPhaseFile() len = %d, want %d: %#v", len(got), len(tc.want), got)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Fatalf("LoadPhaseFile()[%d] = %q, want %q", i, got[i], tc.want[i])
				}
			}
		})
	}
}

func TestParseLineFailures(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		mode config.InputMode
		line string
		want string
	}{
		{
			name: "malformed json",
			mode: config.InputModeLines,
			line: `{"type":"tick",`,
			want: "parse json event",
		},
		{
			name: "unknown json field",
			mode: config.InputModeLines,
			line: `{"type":"tick","bogus":1}`,
			want: "unknown field",
		},
		{
			name: "invalid numeric line in value mode",
			mode: config.InputModeValue,
			line: "not-a-number",
			want: "parse value line",
		},
		{
			name: "unknown control command",
			mode: config.InputModeLines,
			line: "@nope 1",
			want: "unknown control command",
		},
		{
			name: "json phase event with phases array",
			mode: config.InputModeLines,
			line: `{"type":"phase","name":"test","phases":["build","test"]}`,
			want: `json phase event does not accept "phases"; use a reset event`,
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := ParseLine(tc.mode, tc.line)
			if err == nil {
				t.Fatal("ParseLine() error = nil, want error")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("ParseLine() error = %v, want substring %q", err, tc.want)
			}
		})
	}
}

func TestLiteralInputCountsControlAndJSONLines(t *testing.T) {
	t.Parallel()
	for _, line := range []string{"@tick", "@bar work @finish", `{"type":"close"}`, "{broken", "  log text  ", ""} {
		t.Run(line, func(t *testing.T) {
			event, err := ParseLine(config.InputMode("literal"), line)
			if err != nil || event.Kind != KindTick || event.Label != line || event.Amount != 1 || event.Bar != "" {
				t.Fatalf("literal line = %+v, %v", event, err)
			}
		})
	}
}

func TestRejectInvalidProgress(t *testing.T) {
	t.Parallel()
	for _, line := range []string{
		`{"type":"value"}`, `{"type":"value","value":null}`, `{"type":"set_total"}`,
		`{"type":"reset","total":-3}`, `{"type":"set_total","total":-1}`,
		`{"type":"update","total":-1}`, `{"type":"update","value":1e309}`,
		"@set-total -1", "@value NaN", "@inc +Inf", "@tick -Inf", "NaN", "Inf",
		"@phase-name", `{"type":"reset","phases":["a"," "]}`,
	} {
		t.Run(line, func(t *testing.T) {
			if _, err := ParseLine(config.InputModeValue, line); err == nil {
				t.Fatalf("accepted %q", line)
			}
		})
	}
}

func TestWorkerControls(t *testing.T) {
	t.Parallel()
	for _, command := range []string{"pause", "resume", "finish", "fail", "cancel", "close"} {
		t.Run(command, func(t *testing.T) {
			for _, line := range []string{"@" + command, `{"type":"` + command + `"}`} {
				event, err := ParseLine(config.InputModeAuto, line)
				if err != nil || string(event.Kind) != command {
					t.Fatalf("%s = %+v, %v", line, event, err)
				}
			}
		})
	}
}

func TestStructuredWorkerTemplatesAndPlans(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"add_bar", "update"} {
		t.Run(kind, func(t *testing.T) {
			event, err := ParseLine(config.InputModeAuto, `{"type":"`+kind+`","bar":"job","phase_mode":"manual","total":85,"value":10.25,"phase":"play","subphase":"move","phases":["load",{"name":"play","subphases":["move"]}],"format":"%p","detail_format":[],"meta":{"game":"56","stale":null},"label":"move","unit":"games","appearance":{}}`)
			if err != nil {
				t.Fatal(err)
			}
			if string(event.Kind) != kind || event.Bar != "job" || event.Total != 85 || event.Value != 10.25 || event.Label != "move" || event.Meta["game"] != "56" || event.ParentPhase != "play" || event.SubphaseName != "move" || len(event.Phases) != 2 || len(event.PhaseSubphases[1]) != 1 {
				t.Fatalf("structured event = %+v", event)
			}
		})
	}
}

func TestStrictSchema(t *testing.T) {
	t.Parallel()
	for _, line := range []string{
		`{"type":"value","value":2,"total":3}`, `@bar x {"type":"tick","value":0}`,
		`@bar-index 0 {"type":"reset","label":""}`, `{"type":"label"}`,
		`{"type":"meta"}`, `{"type":"phase"}`, `{"type":"on_complete"}`,
		`{"type":"tick","bar":null}`, `{"type":"tick","amount":null}`,
		`{"type":"tick","if_generation":null}`, `{"type":"label","label":null}`,
		`{"type":"value","value":1,"label":"unused"}`, `{"type":"pause","total":0}`,
		"@bar x @format %{unknown}", `{"type":"add_bar","bar":"x","format":"%{oops}"}`,
		`{"type":"update","detail_format":["%{oops}"]}`, "@reset extra",
	} {
		t.Run(line, func(t *testing.T) {
			if _, err := ParseLineStrict(config.InputModeAuto, line); err == nil {
				t.Fatalf("accepted %q in strict mode", line)
			}
		})
	}
	// Legacy events may contain ignored fields. Explicit zeroes still apply.
	line := `{"type":"value","value":0,"total":2,"label":"unused"}`
	if e, err := ParseLine(config.InputModeAuto, line); err != nil || e.Value != 0 || e.Label != "" || e.Total != 0 {
		t.Fatalf("legacy value = %+v, %v", e, err)
	}
	for _, line := range []string{
		`{"type":"value","value":0}`, `{"type":"set_total","total":0}`,
		`{"type":"tick","amount":0}`, "@inc 0", `{"type":"label","label":""}`,
		`{"type":"phase","index":0}`, `{"type":"add_bar","bar":"worker"}`,
		`{"type":"update","value":0,"label":"","total":0}`,
	} {
		if _, err := ParseLineStrict(config.InputModeAuto, line); err != nil {
			t.Errorf("%s: %v", line, err)
		}
	}
}

func TestRejectInvalidWorkerControls(t *testing.T) {
	t.Parallel()
	for _, line := range []string{
		"@bar x @close", "@bar x @complete-on a", "@complete-on a b", "@cancel now", "@appearance []",
		`{"type":"close","bar_index":1}`, `{"type":"complete_on","bar":"x"}`,
		`{"type":"add_bar","bar":"x","if_generation":1}`,
		`{"type":"update","phase_mode":"automatic"}`, `{"type":"update","value":null}`,
		`{"type":"update","phase":""}`, `{"type":"update","total":null}`,
		`{"type":"update","appearance":[]}`, `{"type":"appearance"}`,
		`{"type":"reset_format","part":"no"}`, `{"type":"update","format":"%"}`,
		`{"type":"add_bar","bar":"x","detail_format":["bad\nline"]}`,
		`{"type":"update","detail_format":["a",null]}`, `{"type":"update","phases":["a\nb"]}`,
		`{"type":"update"}`,
	} {
		t.Run(line, func(t *testing.T) {
			if _, err := ParseLine(config.InputModeAuto, line); err == nil {
				t.Fatalf("accepted %q", line)
			}
		})
	}
}

func TestWorkerEventOptions(t *testing.T) {
	t.Parallel()
	for _, line := range []string{
		"@complete-on job", `{"type":"complete_on","name":"job"}`,
		"@complete-on", `{"type":"complete_on"}`,
		"@reset-format first", `{"type":"reset_format","part":"details"}`,
		`@appearance {}`, `{"type":"appearance","appearance":{}}`,
		`@bar x {"type":"reset","if_generation":8}`,
		`{"type":"update","bar":"x","if_generation":8,"value":0,"total":0,"label":"","unit":"","format":"%p","detail_format":[]}`,
	} {
		t.Run(line, func(t *testing.T) {
			e, err := ParseLineStrict(config.InputModeAuto, line)
			if err != nil {
				t.Fatal(err)
			}
			switch e.Kind {
			case KindCompleteOn:
				if (e.Name == "job") != strings.Contains(line, "job") {
					t.Fatalf("completion owner = %q", e.Name)
				}
			case KindResetFormat:
				if e.ResetPart == "" || !strings.Contains(line, e.ResetPart) {
					t.Fatalf("reset part = %q", e.ResetPart)
				}
			case KindAppearance:
				if string(e.Appearance) != "{}" {
					t.Fatalf("appearance = %s", e.Appearance)
				}
			case KindUpdate, KindReset:
				if e.IfGeneration == nil || *e.IfGeneration != 8 || e.Bar != "x" {
					t.Fatalf("generation or bar missing: %+v", e)
				}
				if e.Kind == KindUpdate && (!e.HasValue || !e.HasLabel || !e.HasTotal || !e.HasUnit || e.Format == nil || *e.Format != "%p" || e.DetailFormat == nil || len(*e.DetailFormat) != 0) {
					t.Fatalf("lost zero values: %+v", e)
				}
			default:
				t.Fatalf("unexpected kind %s", e.Kind)
			}
		})
	}
}

func TestLegacyResetNullPlanRetainsExistingPlan(t *testing.T) {
	t.Parallel()
	e, err := ParseLine(config.InputModeAuto, `{"type":"reset","phases":null}`)
	if err != nil || e.Phases != nil {
		t.Fatalf("legacy reset with null plan = %+v, %v", e, err)
	}
}

func TestStrictPhaseListsRejectEmptyEntries(t *testing.T) {
	t.Parallel()
	for _, line := range []string{
		"@set-phases one,,two",
		`{"type":"update","phases":[{"name":"load","subphases":null}]}`,
		`{"type":"add_bar","bar":"job","phase":" ","phases":["load","save"]}`,
	} {
		t.Run(line, func(t *testing.T) {
			if _, err := ParseLineStrict(config.InputModeAuto, line); err == nil {
				t.Fatalf("accepted malformed phase list: %s", line)
			}
		})
	}
}
