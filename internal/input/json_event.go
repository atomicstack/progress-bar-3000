package input

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"progress-bar-3000/internal/config"
)

// JSON types are checked even on legacy streams. Presence is tracked
// separately so a supplied zero is never confused with an omitted field.
type jsonEvent struct {
	Type         Kind               `json:"type"`
	Bar          string             `json:"bar"`
	BarIndex     *int               `json:"bar_index"`
	IfGeneration *uint64            `json:"if_generation"`
	Template     string             `json:"template"`
	Templates    []*string          `json:"templates"`
	Format       *string            `json:"format"`
	DetailFormat []*string          `json:"detail_format"`
	Appearance   json.RawMessage    `json:"appearance"`
	Part         string             `json:"part"`
	By           config.BarSort     `json:"by"`
	Command      string             `json:"command"`
	Amount       float64            `json:"amount"`
	Value        float64            `json:"value"`
	Total        int                `json:"total"`
	Index        int                `json:"index"`
	Name         string             `json:"name"`
	Label        string             `json:"label"`
	Meta         map[string]*string `json:"meta"`
	Phases       PhasePlan          `json:"phases"`
	Phase        string             `json:"phase"`
	PhaseMode    string             `json:"phase_mode"`
	Subphase     string             `json:"subphase"`
	Subphases    []string           `json:"subphases"`
	Unit         string             `json:"unit"`
}

var workerFields = []string{"value", "total", "label", "meta", "unit", "phase_mode", "phase", "subphase", "phases", "format", "detail_format", "appearance"}

// Selectors are common to targeted events and checked separately.
var eventFields = map[Kind][]string{
	KindAddBar:       workerFields,
	KindUpdate:       workerFields,
	KindFormat:       {"template"},
	KindDetailFormat: {"template", "templates"},
	KindResetFormat:  {"part"},
	KindAppearance:   {"appearance"},
	KindMoveBar:      {"index"},
	KindSortBars:     {"by"},
	KindOnComplete:   {"command"},
	KindCompleteOn:   {"name"},
	KindTick:         {"amount", "label", "phase", "subphase"},
	KindIncrement:    {"amount", "label"},
	KindValue:        {"value", "phase", "subphase"},
	KindSetTotal:     {"total"},
	KindPhase:        {"index", "name", "subphase"},
	KindSubphase:     {"index", "name", "phase"},
	KindSetSubphases: {"phase", "subphases"},
	KindLabel:        {"label"},
	KindMeta:         {"meta"},
	KindReset:        {"total", "phases"},
	KindRemoveBar:    {}, KindPinTop: {}, KindPinBottom: {}, KindUnpin: {},
	KindPause: {}, KindResume: {}, KindFinish: {}, KindFail: {}, KindCancel: {}, KindClose: {},
}

type jsonFields map[string]json.RawMessage

func (fields jsonFields) validate(kind Kind, strict bool) error {
	allowed, ok := eventFields[kind]
	if !ok {
		return fmt.Errorf("unknown json event type %q", kind)
	}
	if kind == KindPhase && fields["phases"] != nil {
		return fmt.Errorf(`json phase event does not accept "phases"; use a reset event`)
	}
	for name, raw := range fields {
		if string(raw) == "null" {
			if !strict && kind == KindReset && name == "phases" {
				continue
			}
			return fmt.Errorf("json %s event: %s cannot be null", kind, name)
		}
		switch name {
		case "type", "bar", "bar_index", "if_generation":
			continue
		}
		if slices.Contains(allowed, name) {
			continue
		}
		if !strict {
			// Old producers sometimes attach extra counters or labels. Do
			// not apply them or weaken validation for newer event types.
			switch name {
			case "amount", "value", "total", "meta", "label", "command", "phases", "name":
				continue
			case "index":
				switch kind {
				case KindFormat, KindDetailFormat, KindResetFormat, KindPinTop, KindPinBottom, KindUnpin:
				default:
					continue
				}
			}
		}
		return fmt.Errorf("json %s event does not accept %q", kind, name)
	}
	return nil
}

func parseJSONEvent(line string, strict bool) (Event, error) {
	data := []byte(line)
	var p jsonEvent
	if err := decodeStrict(data, &p); err != nil {
		return Event{}, fmt.Errorf("parse json event: %w", err)
	}
	var fields jsonFields
	if err := json.Unmarshal(data, &fields); err != nil {
		return Event{}, fmt.Errorf("parse json event: %w", err)
	}
	switch p.Type {
	case KindUpdate, KindAppearance, KindClose, KindCompleteOn, KindPause, KindResume, KindFinish, KindFail, KindCancel:
		strict = true
	}
	if err := fields.validate(p.Type, strict); err != nil {
		return Event{}, err
	}
	if p.Total < 0 {
		return Event{}, fmt.Errorf("total cannot be negative")
	}
	if p.Type.global() && (fields["bar"] != nil || p.BarIndex != nil || p.IfGeneration != nil) {
		return Event{}, fmt.Errorf("%s applies to all bars", p.Type)
	}
	if fields["bar"] != nil {
		if err := config.ValidateBarName(p.Bar); err != nil {
			return Event{}, err
		}
	}
	if p.BarIndex != nil && (*p.BarIndex < 0 || p.Bar != "") {
		return Event{}, fmt.Errorf("bar_index requires a nonnegative index and no bar name")
	}
	switch p.Type {
	case KindAddBar, KindRemoveBar, KindPinTop, KindPinBottom, KindUnpin, KindMoveBar:
		if p.Bar == "" {
			return Event{}, fmt.Errorf("%s requires a bar name", p.Type)
		}
		if p.Type == KindAddBar && p.IfGeneration != nil {
			return Event{}, fmt.Errorf("add_bar does not accept if_generation")
		}
	}
	e, err := p.event(fields, strict)
	if err != nil {
		return Event{}, err
	}
	e.Bar, e.BarIndex, e.IfGeneration = p.Bar, p.BarIndex, p.IfGeneration
	return e, nil
}

func (p jsonEvent) event(fields jsonFields, strict bool) (Event, error) {
	e := Event{Kind: p.Type}
	switch p.Type {
	case KindFormat, KindDetailFormat:
		if (fields["template"] == nil) == (p.Templates == nil) {
			return Event{}, fmt.Errorf("%s requires a template or a detail row list", p.Type)
		}
		if p.Templates == nil {
			return formatEvent(p.Type, []string{p.Template}, strict)
		}
		rows, err := detailRows(p.Templates)
		if err != nil {
			return Event{}, err
		}
		return formatEvent(p.Type, rows, strict)
	case KindResetFormat:
		return resetFormatEvent(p.Part)
	case KindAppearance:
		return appearanceEvent(p.Appearance)
	case KindCompleteOn:
		return completeOnEvent(p.Name)
	case KindSortBars:
		if fields["by"] == nil {
			return Event{}, fmt.Errorf("sort_bars requires by")
		}
		return sortBarsEvent(p.By)
	case KindMoveBar:
		if fields["index"] == nil || p.Index < 0 {
			return Event{}, fmt.Errorf("move_bar requires a nonnegative destination index")
		}
		e.MoveTo = p.Index
	case KindSetSubphases:
		if p.Subphases == nil {
			return Event{}, fmt.Errorf("set_subphases requires a subphases array (use [] to clear)")
		}
		if err := validateSubphases(p.Subphases); err != nil {
			return Event{}, err
		}
		e.ParentPhase, e.Subphases = p.Phase, p.Subphases
	case KindPhase, KindSubphase:
		if p.Name == "" && fields["index"] == nil {
			return Event{}, fmt.Errorf("%s requires name or index", p.Type)
		}
		if p.Type == KindPhase {
			e.PhaseIndex, e.PhaseName, e.SubphaseName = p.Index, p.Name, p.Subphase
		} else {
			e.ParentPhase, e.SubphaseName, e.SubphaseIndex = p.Phase, p.Name, p.Index
		}
	case KindOnComplete:
		if strict && fields["command"] == nil {
			return Event{}, fmt.Errorf(`json on_complete event requires the "command" field`)
		}
		e.Command = p.Command
	case KindTick:
		e.Amount, e.Label, e.ParentPhase, e.SubphaseName = p.Amount, p.Label, p.Phase, p.Subphase
		if e.Amount == 0 {
			e.Amount = 1
		}
	case KindIncrement:
		if fields["amount"] == nil {
			return Event{}, fmt.Errorf(`json increment event requires the "amount" field`)
		}
		e.Amount, e.Label = p.Amount, p.Label
	case KindValue:
		if fields["value"] == nil {
			return Event{}, fmt.Errorf(`json value event requires the "value" field`)
		}
		e.Value, e.ParentPhase, e.SubphaseName = p.Value, p.Phase, p.Subphase
	case KindSetTotal:
		if fields["total"] == nil {
			return Event{}, fmt.Errorf(`json set_total event requires the "total" field`)
		}
		e.Total = p.Total
	case KindLabel:
		if strict && fields["label"] == nil {
			return Event{}, fmt.Errorf(`json label event requires the "label" field`)
		}
		e.Label = p.Label
	case KindMeta:
		if strict && p.Meta == nil {
			return Event{}, fmt.Errorf(`json meta event requires the "meta" field`)
		}
		e.setMeta(p.Meta)
	case KindReset:
		e.Total, e.HasTotal = p.Total, fields["total"] != nil
		e.Phases, e.PhaseSubphases = p.Phases.Names, p.Phases.Subphases
	case KindAddBar, KindUpdate:
		return p.worker(fields, strict)
	}
	return e, nil
}

func (p jsonEvent) worker(fields jsonFields, strict bool) (Event, error) {
	if p.Type == KindUpdate && !slices.ContainsFunc(workerFields, func(field string) bool { return fields[field] != nil }) {
		return Event{}, fmt.Errorf("update requires at least one worker field")
	}
	if fields["phase_mode"] != nil && p.PhaseMode != "step" && p.PhaseMode != "manual" {
		return Event{}, fmt.Errorf("phase_mode must be step or manual")
	}
	if fields["phase"] != nil && strings.TrimSpace(p.Phase) == "" || fields["subphase"] != nil && strings.TrimSpace(p.Subphase) == "" {
		return Event{}, fmt.Errorf("phase and subphase names must not be empty")
	}
	e := Event{
		Kind: p.Type, Value: p.Value, Total: p.Total, Label: p.Label, Unit: p.Unit,
		HasValue: fields["value"] != nil, HasTotal: fields["total"] != nil,
		HasLabel: fields["label"] != nil, HasUnit: fields["unit"] != nil,
		ParentPhase: p.Phase, SubphaseName: p.Subphase, PhaseMode: p.PhaseMode,
		Phases: p.Phases.Names, PhaseSubphases: p.Phases.Subphases,
		Format: p.Format, Appearance: p.Appearance,
	}
	e.setMeta(p.Meta)
	if p.Appearance != nil {
		if _, err := appearanceEvent(p.Appearance); err != nil {
			return Event{}, err
		}
	}
	if p.Format != nil {
		if _, err := formatEvent(KindFormat, []string{*p.Format}, strict); err != nil {
			return Event{}, err
		}
	}
	if p.DetailFormat != nil {
		rows, err := detailRows(p.DetailFormat)
		if err != nil {
			return Event{}, err
		}
		if _, err := formatEvent(KindDetailFormat, rows, strict); err != nil {
			return Event{}, err
		}
		e.DetailFormat = &rows
	}
	return e, nil
}

func (e *Event) setMeta(meta map[string]*string) {
	if meta == nil {
		return
	}
	e.Meta = make(map[string]string, len(meta))
	for key, value := range meta {
		if value == nil {
			e.DeleteMeta = append(e.DeleteMeta, key)
		} else {
			e.Meta[key] = *value
		}
	}
}

func detailRows(lines []*string) ([]string, error) {
	rows := make([]string, len(lines))
	for i, line := range lines {
		if line == nil {
			return nil, fmt.Errorf("detail row %d must be a string", i+1)
		}
		rows[i] = *line
	}
	return rows, nil
}
