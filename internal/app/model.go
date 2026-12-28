package app

import (
	"fmt"
	"io"
	"math"
	"time"

	tea "charm.land/bubbletea/v2"

	"progress-bar-3000/internal/config"
	fmtx "progress-bar-3000/internal/format"
	"progress-bar-3000/internal/input"
	"progress-bar-3000/internal/progress"
)

type eventMsg struct {
	Event input.Event
	Now   time.Time
}

type frameMsg struct {
	schedule uint64
	Now      time.Time
}

type doneMsg struct{}

type errMsg struct {
	Err error
}

type bar struct {
	name         string
	state        progress.State
	animations   animationEvents
	phasesOffset float64
	phasesTarget int
}

type Model struct {
	schedule uint64
	slow     bool
	sleeping bool
	deadline closeDeadline
	waiting  bool
	display
	defaults        *input.Event
	closing         bool
	hooks           *completionHooks
	completionFired bool
	cfg             config.Config
	detail          []config.DetailKey
	frame           int
	elapsed         float64
	// now is the wall-clock time of the latest frame; %{timer} is
	// rendered as now minus state.StartedAt.
	now time.Time
	// termWidth is the column count from the latest tea.WindowSizeMsg; zero
	// until one arrives, in which case automatic widths assume 80 columns.
	termWidth, termHeight int
	err                   error
}

const (
	defaultTerminalWidth = 80
	phasesToken          = "phases"
	// phasesFadeDuration is how long the crossfade between the previous
	// and current phase lasts after a transition.
	phasesFadeDuration = 300 * time.Millisecond
	// phasesPulsePeriod and phasesPulseAmplitude shape the saturation
	// oscillation of the highlight colour.
	phasesPulsePeriod    = 2.0
	phasesPulseAmplitude = 0.15
	// phasesSnapDistance is how close (in columns) the lerped offset must
	// get to its target before it snaps onto it.
	phasesSnapDistance = 0.5
)

// detailRow renders one detail line below the bar from the current state.
// Centralised so that the formatting for each row lives in exactly one place.
var detailRenderers = map[config.DetailKey]func(progress.State) string{
	config.DetailPhase: func(s progress.State) string { return fmt.Sprintf("phase: %s", s.PhaseLabel()) },
	config.DetailValue: func(s progress.State) string { return fmt.Sprintf("value: %.0f/%d", s.Value, s.EffectiveTotal()) },
	config.DetailLabel: func(s progress.State) string { return fmt.Sprintf("label: %s", s.Label) },
}

func NewModel(cfg config.Config, initial progress.State) Model {
	tpl, _ := fmtx.Parse(cfg.Format)
	// Validate already ran, so any error here means programmer misuse.
	detail, _ := config.ParseDetail(cfg.Detail)
	detailFormats := make([]fmtx.Template, 0, len(cfg.DetailFormats))
	for _, raw := range cfg.DetailFormats {
		if raw == "" {
			continue
		}
		t, _ := fmtx.Parse(raw)
		detailFormats = append(detailFormats, t)
	}
	m := Model{
		hooks:   &completionHooks{output: io.Discard},
		cfg:     cfg,
		detail:  detail,
		display: display{startup: rowLayout{first: &tpl, details: detailFormats}},
	}
	if len(cfg.Bars) == 0 {
		m.add(&bar{name: "main", state: initial})
	} else {
		m.bars = make([]barSlot, 0, len(cfg.Bars))
		for _, spec := range cfg.Bars {
			state := progress.State{
				Total: initial.Total, StartedAt: initial.StartedAt,
				Value: initial.Value, DisplayValue: initial.DisplayValue,
				Phases: spec.Phases,
			}
			m.add(&bar{name: spec.Name, state: state})
		}
		m.enableNames(cfg, len(detail))
	}
	m.sort(cfg.BarSort)
	config.ApplyPins(m.bars, cfg.BarPins, func(b barSlot) string { return b.name })
	m.top, m.bottom = len(cfg.BarPins.Top), len(cfg.BarPins.Bottom)
	for i := range m.bars {
		state := &m.bars[i].state
		if len(state.Phases) > 0 && state.Value > 0 && state.PhaseIndex == 0 && cfg.Phase == "" {
			state.PhaseIndex = min(len(state.Phases)-1, max(0, int(state.Value)-1))
		}
	}
	m.refreshLayout(len(detail))
	return m
}

func (m *Model) wake() tea.Cmd {
	if !m.sleeping && !m.slow {
		return nil
	}
	// Invalidate an outstanding one-second clock tick when motion resumes.
	m.schedule++
	m.sleeping, m.slow = false, false
	return nextFrameCmd(m.cfg.FPS, m.schedule)
}

func (m Model) Init() tea.Cmd {
	return nextFrameCmd(m.cfg.FPS, m.schedule)
}

func (m Model) updated(at time.Time) (tea.Model, tea.Cmd) {
	m.now = at
	cmd := m.afterUpdate()
	if cmd == nil || m.waiting {
		cmd = tea.Batch(cmd, m.wake())
	}
	return m, cmd
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		// Bubble Tea opens /dev/tty and puts it in raw mode when stdin is a
		// pipe, which means ctrl-c arrives as a key event instead of SIGINT.
		// Forward it to Quit explicitly so the bar is interruptible.
		if msg.String() == "ctrl+c" {
			return m, tea.Quit
		}
		return m, nil
	case tea.WindowSizeMsg:
		m.termWidth, m.termHeight = msg.Width, msg.Height
		cmd := m.wake()
		return m, cmd
	case statusMsg:
		_ = msg.reply(m.snapshot(msg.bar, now()))
		close(msg.done)
		return m, nil
	case closeDeadline:
		if m.waiting && m.deadline == msg && m.complete() {
			return m, tea.Quit
		}
		return m, nil
	case eventMsg:
		commands, err := m.applyEvents([]input.Event{msg.Event}, msg.Now)
		if err != nil {
			m.err = err
			return m, tea.Quit
		}
		for _, command := range commands {
			m.hooks.start(command)
		}
		return m.updated(msg.Now)
	case batchMsg:
		commands, err := m.applyEvents(msg.Events, msg.Now)
		// Reply before any hook can terminate the renderer.
		if msg.Reply != nil {
			_ = msg.Reply(err)
		}
		for _, command := range commands {
			m.hooks.start(command)
		}
		if msg.Done != nil {
			close(msg.Done)
		}
		if err != nil {
			return m, nil
		}
		return m.updated(msg.Now)
	case frameMsg:
		if msg.schedule != m.schedule {
			return m, nil
		}
		m.frame++
		// Seconds-since-epoch as the animation phase reference. This keeps
		// animations time-based (so they don't change speed with --fps) and
		// deterministic for tests that inject specific Now values.
		m.elapsed = float64(msg.Now.UnixNano()) / 1e9
		m.now = msg.Now
		for i := range m.bars {
			b := m.bars[i].bar
			gap := b.state.Value - b.state.DisplayValue
			if m.barConfig(m.bars[i]).ReducedMotion || math.Abs(gap) < 0.001 {
				b.state.DisplayValue = b.state.Value
			} else {
				b.state.DisplayValue += gap * m.barConfig(m.bars[i]).Lerp
			}
			m.advancePhasesOffset(&m.bars[i])
		}
		m.runCompletionHook()
		fps := m.refreshFPS()
		m.sleeping, m.slow = fps == 0, fps == 1
		if m.sleeping {
			return m, nil
		}
		return m, nextFrameCmd(fps, m.schedule)
	case errMsg:
		m.err = msg.Err
		return m, tea.Quit
	case doneMsg:
		for i := range m.bars {
			m.bars[i].state.DisplayValue = m.bars[i].state.Value
		}
		m.runCompletionHook()
		return m, tea.Quit
	default:
		return m, nil
	}
}
