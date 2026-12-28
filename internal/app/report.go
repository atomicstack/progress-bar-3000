package app

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/charmbracelet/x/ansi"

	"progress-bar-3000/internal/config"
	"progress-bar-3000/internal/input"
)

// Report consumes a finite input stream without starting the terminal UI.
// Callers validate flags before invoking it, just as they do for Run.
func Report(cfg config.Config, in io.Reader, out, stderr io.Writer) error {
	if cfg.SocketPath != "" {
		return fmt.Errorf("%s does not support --socket-path", cfg.Output)
	}
	switch cfg.Output {
	case "plain", "json", "check", "preview":
	default:
		return fmt.Errorf("unknown report mode %q", cfg.Output)
	}
	cfg.ResizePane = nil
	m, err := Prepare(cfg)
	if err != nil {
		return err
	}
	runHooks := cfg.Output == "plain" || cfg.Output == "json"
	if runHooks {
		if stderr != nil {
			m.hooks.output = stderr
		}
		m.runStartHook()
	}

	if err := m.readEvents(in, runHooks); err != nil {
		return errors.Join(err, m.hooks.wait())
	}
	at := now()
	if runHooks {
		// A run may already be complete at startup, even with no events.
		m.runCompletionHook()
	}
	hookErr := m.hooks.wait()
	switch cfg.Output {
	case "json":
		var data []byte
		data, err = m.snapshot("", at)
		if err == nil {
			_, err = out.Write(append(data, '\n'))
		}
	case "plain":
		_, err = io.WriteString(out, m.plainSummary())
	case "preview":
		_, err = fmt.Fprintln(out, m.preview(at))
	}
	return errors.Join(err, hookErr)
}

func (m *Model) readEvents(in io.Reader, runHooks bool) error {
	if in == nil {
		return nil
	}
	parse := input.ParseLine
	if m.cfg.Strict || m.cfg.Output == "check" {
		parse = input.ParseLineStrict
	}
	scanner := bufio.NewScanner(in)
	scanner.Buffer(nil, input.MaxRequestBytes)
	line := 0
	for scanner.Scan() {
		line++
		e, err := parse(m.cfg.InputMode, scanner.Text())
		if err != nil {
			return fmt.Errorf("line %d: %w", line, err)
		}
		if e.Kind == "" {
			continue
		}
		commands, err := m.applyEvents([]input.Event{e}, now())
		if err != nil {
			return fmt.Errorf("line %d: %w", line, err)
		}
		if runHooks {
			for _, command := range commands {
				m.hooks.start(command)
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("line %d: read events: %w", line+1, err)
	}
	return nil
}

// Plain summaries keep fractional values and include hidden workers. Labels
// occupy one line even when an input producer supplied terminal escapes.
func (m Model) plainSummary() string {
	var result strings.Builder
	for _, b := range m.bars {
		s := &b.state
		total := "?"
		if n := s.EffectiveTotal(); n > 0 {
			total = strconv.Itoa(n)
		}
		value := strconv.FormatFloat(s.Value, 'f', -1, 64)
		fmt.Fprintf(&result, "%s %s/%s %s", b.name, value, total, s.Status())
		label := strings.Map(func(r rune) rune {
			if unicode.IsControl(r) {
				return ' '
			}
			return r
		}, ansi.Strip(s.Label))
		if label != "" {
			result.WriteByte(' ')
			result.WriteString(label)
		}
		result.WriteByte('\n')
	}
	return result.String()
}

// A preview has no subsequent animation frames. Settle the progress and
// active phase before rendering and limit every row by display columns.
func (m Model) preview(at time.Time) string {
	m.now, m.termWidth = at, m.cfg.PreviewWidth
	if m.termWidth <= 0 {
		m.termWidth = defaultTerminalWidth
	}
	if m.cfg.ColorMode == config.ColorModeAuto {
		m.cfg.ColorMode = config.ColorModeNone
	}
	for i := range m.bars {
		b := &m.bars[i]
		b.state.DisplayValue = b.state.Value
		b.state.PhaseChangedAt = time.Time{}
		b.animations = animationEvents{}
		m.advancePhasesOffset(b)
		b.phasesOffset = float64(b.phasesTarget)
	}
	rows := strings.Split(m.View().Content, "\n")
	for i, row := range rows {
		rows[i] = ansi.Truncate(row, m.termWidth, "")
	}
	return strings.Join(rows, "\n")
}
