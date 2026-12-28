package input

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"progress-bar-3000/internal/config"
)

func ParseLine(mode config.InputMode, line string) (Event, error) {
	return parseLine(mode, line, false)
}

// ParseLineStrict rejects misplaced fields and unknown template tokens even
// inside a targeted event. Legacy streams can opt into this independently.
func ParseLineStrict(mode config.InputMode, line string) (Event, error) {
	return parseLine(mode, line, true)
}

func parseLine(mode config.InputMode, line string, strict bool) (Event, error) {
	if mode == config.InputModeLiteral {
		return Event{Kind: KindTick, Amount: 1, Label: line, HasLabel: true}, nil
	}
	trimmed := strings.TrimSpace(line)
	command, rest, _ := strings.Cut(trimmed, " ")
	if command == "@bar" || command == "@bar-index" {
		name, body, ok := strings.Cut(strings.TrimSpace(rest), " ")
		if !ok || strings.TrimSpace(body) == "" {
			return Event{}, fmt.Errorf("expected @bar NAME EVENT")
		}
		if err := config.ValidateBarName(name); err != nil {
			return Event{}, err
		}
		event, err := parseEvent(mode, strings.TrimSpace(body), strict)
		if err != nil {
			return Event{}, err
		}
		if event.Bar != "" || event.BarIndex != nil || event.Kind.global() {
			return Event{}, fmt.Errorf("@bar requires an untargeted progress event")
		}
		if command == "@bar-index" {
			index, err := strconv.Atoi(name)
			if err != nil || index < 0 {
				return Event{}, fmt.Errorf("invalid bar index %q", name)
			}
			event.BarIndex = &index
		} else {
			event.Bar = name
		}
		return event, nil
	}
	return parseEvent(mode, trimmed, strict)
}

func parseEvent(mode config.InputMode, trimmed string, strict bool) (Event, error) {
	if trimmed == "" {
		return Event{}, nil
	}

	if strings.HasPrefix(trimmed, "{") {
		return parseJSONEvent(trimmed, strict)
	}

	if strings.HasPrefix(trimmed, "@") {
		return parseControlLine(trimmed, strict)
	}

	if mode == config.InputModeValue {
		value, err := parseNumber(trimmed)
		if err != nil {
			return Event{}, fmt.Errorf("parse value line: %w", err)
		}
		return Event{Kind: KindValue, Value: value}, nil
	}

	return Event{Kind: KindTick, Amount: 1, Label: trimmed}, nil
}

func parseControlLine(line string, strict bool) (Event, error) {
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return Event{}, nil
	}

	command := strings.TrimPrefix(fields[0], "@")
	rest := strings.TrimSpace(strings.TrimPrefix(line, fields[0]))

	switch command {
	case "format":
		return formatEvent(KindFormat, []string{rest}, strict)
	case "detail-format":
		return formatEvent(KindDetailFormat, []string{rest}, strict)
	case "reset-format":
		return resetFormatEvent(rest)
	case "appearance":
		return appearanceEvent(json.RawMessage(rest))
	case "complete-on":
		return completeOnEvent(rest)
	case "pause", "resume", "finish", "fail", "cancel", "close":
		if rest != "" {
			return Event{}, fmt.Errorf("@%s takes no arguments", command)
		}
		return Event{Kind: Kind(command)}, nil
	case "sort-bars":
		return sortBarsEvent(config.BarSort(rest))
	case "move-bar":
		if len(fields) != 3 {
			return Event{}, fmt.Errorf("expected @move-bar NAME INDEX")
		}
		index, err := strconv.Atoi(fields[2])
		if err != nil || index < 0 {
			return Event{}, fmt.Errorf("@move-bar requires a nonnegative destination index")
		}
		if err := config.ValidateBarName(fields[1]); err != nil {
			return Event{}, err
		}
		return Event{Kind: KindMoveBar, Bar: fields[1], MoveTo: index}, nil
	case "add-bar":
		b, err := config.ParseBar(rest)
		if err != nil {
			return Event{}, err
		}
		return Event{Kind: KindAddBar, Bar: b.Name, Phases: b.Phases}, nil
	case "remove-bar", "pin-top", "pin-bottom", "unpin":
		if err := config.ValidateBarName(rest); err != nil {
			return Event{}, err
		}
		return Event{Kind: Kind(strings.ReplaceAll(command, "-", "_")), Bar: rest}, nil
	case "tick":
		if rest == "" {
			return Event{Kind: KindTick, Amount: 1}, nil
		}
		amount, err := parseNumber(rest)
		if err != nil {
			return Event{}, fmt.Errorf("parse @tick amount: %w", err)
		}
		return Event{Kind: KindTick, Amount: amount}, nil
	case "inc":
		amount, err := parseNumber(rest)
		if err != nil {
			return Event{}, fmt.Errorf("parse @inc amount: %w", err)
		}
		return Event{Kind: KindIncrement, Amount: amount}, nil
	case "value":
		value, err := parseNumber(rest)
		if err != nil {
			return Event{}, fmt.Errorf("parse @value amount: %w", err)
		}
		return Event{Kind: KindValue, Value: value}, nil
	case "set-total":
		total, err := strconv.Atoi(strings.TrimSpace(rest))
		if err != nil {
			return Event{}, fmt.Errorf("parse @set-total amount: %w", err)
		}
		if total < 0 {
			return Event{}, fmt.Errorf("total cannot be negative")
		}
		return Event{Kind: KindSetTotal, Total: total}, nil
	case "phase":
		index, err := strconv.Atoi(strings.TrimSpace(rest))
		if err != nil {
			return Event{}, fmt.Errorf("parse @phase index: %w", err)
		}
		return Event{Kind: KindPhase, PhaseIndex: index}, nil
	case "phase-name":
		if rest == "" {
			return Event{}, fmt.Errorf("parse @phase-name: name is required")
		}
		return Event{Kind: KindPhase, PhaseName: rest}, nil
	case "set-subphases":
		names := []string{}
		if rest != "" {
			for _, part := range strings.Split(rest, ",") {
				names = append(names, strings.TrimSpace(part))
			}
		}
		if err := validateSubphases(names); err != nil {
			return Event{}, err
		}
		return Event{Kind: KindSetSubphases, Subphases: names}, nil
	case "subphase":
		index, err := strconv.Atoi(rest)
		if err != nil {
			return Event{}, fmt.Errorf("parse @subphase index: %w", err)
		}
		return Event{Kind: KindSubphase, SubphaseIndex: index}, nil
	case "subphase-name":
		if rest == "" {
			return Event{}, fmt.Errorf("parse @subphase-name: name is required")
		}
		return Event{Kind: KindSubphase, SubphaseName: rest}, nil
	case "on-complete":
		return Event{Kind: KindOnComplete, Command: rest}, nil
	case "label":
		return Event{Kind: KindLabel, Label: strings.TrimSpace(rest)}, nil
	case "meta":
		key, value, ok := strings.Cut(strings.TrimSpace(rest), "=")
		if !ok {
			return Event{}, fmt.Errorf("parse @meta: expected key=value")
		}
		return Event{Kind: KindMeta, Meta: map[string]string{strings.TrimSpace(key): strings.TrimSpace(value)}}, nil
	case "set-phases":
		if strings.TrimSpace(rest) == "" {
			return Event{Kind: KindReset, Phases: nil}, nil
		}
		if strict {
			phases, err := config.ParsePhaseNames(rest)
			if err != nil {
				return Event{}, err
			}
			return Event{Kind: KindReset, Phases: phases}, nil
		}
		parts := strings.Split(rest, ",")
		phases := make([]string, 0, len(parts))
		for _, part := range parts {
			phase := strings.TrimSpace(part)
			if phase != "" {
				phases = append(phases, phase)
			}
		}
		return Event{Kind: KindReset, Phases: phases}, nil
	case "reset":
		if strict && rest != "" {
			return Event{}, fmt.Errorf("@reset takes no arguments")
		}
		return Event{Kind: KindReset}, nil
	default:
		return Event{}, fmt.Errorf("unknown control command %q", command)
	}
}

func sortBarsEvent(by config.BarSort) (Event, error) {
	if err := by.Validate(); err != nil {
		return Event{}, err
	}
	return Event{Kind: KindSortBars, SortBy: by}, nil
}

func parseNumber(text string) (float64, error) {
	n, err := strconv.ParseFloat(text, 64)
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return 0, fmt.Errorf("expected a finite number")
	}
	return n, err
}

func (k Kind) global() bool {
	switch k {
	case KindOnComplete, KindCompleteOn, KindClose, KindSortBars:
		return true
	}
	return false
}

func completeOnEvent(name string) (Event, error) {
	if name != "" {
		if err := config.ValidateBarName(name); err != nil {
			return Event{}, err
		}
	}
	return Event{Kind: KindCompleteOn, Name: name}, nil
}

func appearanceEvent(raw json.RawMessage) (Event, error) {
	if len(raw) == 0 || raw[0] != '{' || !json.Valid(raw) {
		return Event{}, fmt.Errorf("appearance requires a JSON object")
	}
	return Event{Kind: KindAppearance, Appearance: raw}, nil
}

func resetFormatEvent(part string) (Event, error) {
	switch part {
	case "", "first", "details":
		return Event{Kind: KindResetFormat, ResetPart: part}, nil
	}
	return Event{}, fmt.Errorf("reset-format accepts first, details or no argument")
}
