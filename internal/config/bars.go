package config

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"unicode"
)

const NamedFormat = "%{bar} %p %{percent}"

type BarSort string

const (
	SortIndex       BarSort = "index"
	SortName        BarSort = "name"
	SortNewestFirst BarSort = "newest-first"
	SortOldestFirst BarSort = "oldest-first"
)

func (s BarSort) Validate() error {
	switch s {
	case SortIndex, SortName, SortNewestFirst, SortOldestFirst:
		return nil
	default:
		return fmt.Errorf("bar sort must be index, name, newest-first or oldest-first, got %q", s)
	}
}

type Bar struct {
	Name   string
	Phases []string
}

type BarPins struct {
	Top, Bottom []string
}

func (p BarPins) Validate(bars []Bar) error {
	if len(p.Top)+len(p.Bottom) == 0 {
		return nil
	}
	available := make(map[string]bool, len(bars))
	if len(bars) == 0 {
		available["main"] = true
	}
	for _, b := range bars {
		available[b.Name] = true
	}
	for _, names := range [][]string{p.Top, p.Bottom} {
		for _, name := range names {
			free, declared := available[name]
			if !declared {
				return fmt.Errorf("cannot pin undeclared bar %q", name)
			}
			if !free {
				return fmt.Errorf("bar %q is pinned more than once", name)
			}
			available[name] = false
		}
	}
	return nil
}

// ApplyPins keeps the renderer and tmux's initial frame check in sync.
// Negative and positive ranks surround the already sorted, unpinned bars.
func ApplyPins[T any](bars []T, pins BarPins, name func(T) string) {
	if len(pins.Top)+len(pins.Bottom) == 0 {
		return
	}
	rank := make(map[string]int, len(pins.Top)+len(pins.Bottom))
	for i, n := range pins.Top {
		rank[n] = i - len(pins.Top)
	}
	for i, n := range pins.Bottom {
		rank[n] = i + 1
	}
	slices.SortStableFunc(bars, func(a, b T) int {
		return cmp.Compare(rank[name(a)], rank[name(b)])
	})
}

func ValidateCompletionBar(bars []Bar, name string) error {
	if name == "" || (len(bars) == 0 && name == "main") {
		return nil
	}
	for _, b := range bars {
		if b.Name == name {
			return nil
		}
	}
	return fmt.Errorf("--complete-on requires a declared bar, got %q", name)
}

func ValidateBarName(name string) error {
	if name == "" || strings.ContainsAny(name, ",=") || strings.IndexFunc(name, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 {
		return fmt.Errorf("invalid bar name %q: use a nonempty name without whitespace, control characters, commas or equals signs", name)
	}
	return nil
}

func ParseBar(spec string) (Bar, error) {
	name, plan, hasPlan := strings.Cut(spec, "=")
	if err := ValidateBarName(name); err != nil {
		return Bar{}, err
	}
	if !hasPlan {
		return Bar{Name: name}, nil
	}
	phases, err := ParsePhaseNames(plan)
	if err != nil {
		return Bar{}, fmt.Errorf("bar %q: %w", name, err)
	}
	return Bar{Name: name, Phases: phases}, nil
}

func ParsePhaseNames(plan string) ([]string, error) {
	if strings.ContainsAny(plan, "\r\n\x00") {
		return nil, fmt.Errorf("phase names must be single-line")
	}
	phases := strings.Split(plan, ",")
	for i, phase := range phases {
		phases[i] = strings.TrimSpace(phase)
		if phases[i] == "" {
			return nil, fmt.Errorf("phase names must not be empty")
		}
	}
	return phases, nil
}

func ParseBars(specs []string) ([]Bar, error) {
	var bars []Bar
	seen := make(map[string]bool)
	for _, spec := range specs {
		b, err := ParseBar(spec)
		if err != nil {
			return nil, fmt.Errorf("--bar: %w", err)
		}
		if seen[b.Name] {
			return nil, fmt.Errorf("duplicate bar name %q", b.Name)
		}
		seen[b.Name] = true
		bars = append(bars, b)
	}
	return bars, nil
}
