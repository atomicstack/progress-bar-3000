package app

import (
	"fmt"
	"io"
	"math"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"progress-bar-3000/internal/config"
	fmtx "progress-bar-3000/internal/format"
	"progress-bar-3000/internal/input"
	"progress-bar-3000/internal/progress"
	"progress-bar-3000/internal/render"
)

type eventMsg struct {
	Event input.Event
	Now   time.Time
}

type frameMsg struct {
	Now time.Time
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
	barOrder
	named           bool
	hooks           *completionHooks
	completionFired bool
	cfg             config.Config
	template        fmtx.Template
	detail          []config.DetailKey
	detailFormats   []fmtx.Template
	frame           int
	elapsed         float64
	// now is the wall-clock time of the latest frame; %{timer} is
	// rendered as now minus state.StartedAt.
	now time.Time
	// termWidth is the column count from the latest tea.WindowSizeMsg; zero
	// until one arrives, in which case automatic widths assume 80 columns.
	termWidth int
	// hasPhases reports whether any template uses %{phases}; phasesWidth is
	// that token's width prefix (0 = use the terminal width). phasesOffset
	// lerps toward phasesTarget each frame so the strip slides rather than
	// jumps when the current phase moves out of view.
	hasPhases   bool
	phasesWidth int
	err         error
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
		hooks:    &completionHooks{output: io.Discard},
		cfg:      cfg,
		template: tpl,

		detail:        detail,
		detailFormats: detailFormats,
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
		m.enableNames()
	}
	m.sort(cfg.BarSort)
	config.ApplyPins(m.bars, cfg.BarPins, func(b barSlot) string { return b.name })
	m.top, m.bottom = len(cfg.BarPins.Top), len(cfg.BarPins.Bottom)
	for i := range m.bars {
		state := &m.bars[i].state
		if len(state.Phases) > 0 && state.Value > 0 && state.PhaseIndex == 0 {
			state.PhaseIndex = min(len(state.Phases)-1, max(0, int(state.Value)-1))
		}
	}
	// The first %{phases} token decides the scroll budget; any later
	// occurrences share the same offset.
	for _, t := range append([]fmtx.Template{m.template}, m.detailFormats...) {
		if width, ok := t.TokenWidth(phasesToken); ok {
			m.hasPhases = true
			m.phasesWidth = width
			break
		}
	}
	return m
}

func (m Model) Init() tea.Cmd {
	return nextFrameCmd(m.cfg.FPS)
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
		m.termWidth = msg.Width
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
		return m, nil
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
		return m, nil
	case frameMsg:
		m.frame++
		// Seconds-since-epoch as the animation phase reference. This keeps
		// animations time-based (so they don't change speed with --fps) and
		// deterministic for tests that inject specific Now values.
		m.elapsed = float64(msg.Now.UnixNano()) / 1e9
		m.now = msg.Now
		for i := range m.bars {
			b := m.bars[i].bar
			gap := b.state.Value - b.state.DisplayValue
			if math.Abs(gap) < 0.001 {
				b.state.DisplayValue = b.state.Value
			} else {
				b.state.DisplayValue += gap * m.cfg.Lerp
			}
			m.advancePhasesOffset(b)
		}
		m.runCompletionHook()
		return m, nextFrameCmd(m.cfg.FPS)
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

// advancePhasesOffset recomputes the strip's target offset for the current
// state and lerps the displayed offset toward it, snapping once close.
func (m *Model) advancePhasesOffset(b *bar) {
	if !m.hasPhases {
		return
	}
	width := phasesBudget(m.phasesWidth, m.termWidth)
	_, target := render.RenderPhases(phasesOptions(m.cfg, b.state, m.elapsed, m.now, int(math.Round(b.phasesOffset)), width))
	b.phasesTarget = target
	gap := float64(target) - b.phasesOffset
	if math.Abs(gap) < phasesSnapDistance {
		b.phasesOffset = float64(target)
	} else {
		b.phasesOffset += gap * m.cfg.Lerp
	}
}

func (m Model) View() tea.View {
	rows := make([]string, 0, len(m.bars)*(1+len(m.detail)+len(m.detailFormats)))
	for i := range m.bars {
		b := m.bars[i].bar
		resolver := resolver{
			barName:      b.name,
			barIndex:     i,
			animations:   b.animations,
			cfg:          m.cfg,
			state:        b.state,
			elapsed:      m.elapsed,
			now:          m.now,
			termWidth:    m.termWidth,
			phasesOffset: int(math.Round(b.phasesOffset)),
		}
		rows = append(rows, renderTemplate(m.template, resolver))
		for _, k := range m.detail {
			rows = append(rows, detailRenderers[k](b.state))
		}
		for _, t := range m.detailFormats {
			rows = append(rows, renderTemplate(t, resolver))
		}
	}
	// No trailing newline: a live frame must occupy exactly the rows it
	// prints. Bubble Tea drops lines from the TOP when a frame is taller than
	// the terminal, so a padding row would push the bar off a 2-row pane.
	// Run() restores (or erases) the block after the renderer's shutdown
	// erase has wiped the last row; see finalizeRenderedBlock.
	return tea.NewView(strings.Join(rows, "\n"))
}

type resolver struct {
	barName      string
	barIndex     int
	animations   animationEvents
	cfg          config.Config
	state        progress.State
	elapsed      float64
	now          time.Time
	termWidth    int
	phasesOffset int
}

func (r resolver) Resolve(name string, width, precision int) string {
	switch name {
	case "bar":
		return r.barName
	case "bar-index":
		return fmt.Sprint(r.barIndex)
	case "progress", "bar-only":
		barWidth := width
		if barWidth == 0 {
			if r.cfg.Width > 0 {
				barWidth = r.cfg.Width
			} else {
				terminalWidth := r.termWidth
				if terminalWidth <= 0 {
					terminalWidth = defaultTerminalWidth
				}
				barWidth = max(1, terminalWidth*9/10)
			}
		}
		start, end := animatedGradient(r.cfg)
		pulse, shimmer, shift := animationState(r.cfg, r.elapsed)
		opts := render.Options{
			Interference:    r.cfg.TintAnimation.Has(config.TintAnimationInterference),
			EdgeGlow:        r.cfg.TintAnimation.Has(config.TintAnimationEdgeGlow),
			AnimationTime:   r.elapsed,
			Width:           barWidth,
			Percent:         clampPercent(r.state.DisplayValue, r.state.EffectiveTotal()),
			Style:           render.Style(r.cfg.Style),
			BackgroundStyle: render.BackgroundStyle(r.cfg.BackgroundStyle),
			BackgroundRune:  r.cfg.BackgroundRune,
			Profile:         render.DetectProfile(string(r.cfg.ColorMode), render.ProfileTrueColor),
			GradientStart:   start,
			GradientEnd:     end,
			Pulse:           pulse,
			ShimmerPhase:    shimmer,
			GradientShift:   shift,
			ASCII:           r.cfg.ASCII,
		}
		r.animations.apply(&opts, r.cfg, r.now)
		return render.RenderBar(opts)
	case "percent":
		return fmt.Sprintf("%.*f%%", precision, r.state.Percent())
	case "phase":
		return r.state.PhaseLabel()
	case "subphase":
		return r.state.CurrentSubphase()
	case "phase-index":
		return fmt.Sprintf("%d", r.state.PhaseIndex+1)
	case "phase-count":
		return fmt.Sprintf("%d", len(r.state.Phases))
	case phasesToken:
		text, _ := render.RenderPhases(phasesOptions(r.cfg, r.state, r.elapsed, r.now, r.phasesOffset, phasesBudget(width, r.termWidth)))
		return text
	case "label":
		return r.state.Label
	case "value":
		return fmt.Sprintf("%.*f", precision, r.state.Value)
	case "total":
		return fmt.Sprintf("%d", r.state.EffectiveTotal())
	case "rate":
		return fmt.Sprintf("%.*f/s", precision, r.state.RatePerSecond())
	case "eta":
		return r.state.ETA().String()
	case "timer":
		return elapsedSince(r.state.StartedAt, r.now).String()
	default:
		if strings.HasPrefix(name, "meta:") {
			return r.state.Meta[strings.TrimPrefix(name, "meta:")]
		}
		return ""
	}
}

// phasesBudget resolves the strip's column budget: an explicit width prefix
// wins, then the terminal width, then a conservative default.
func phasesBudget(prefixWidth, termWidth int) int {
	if prefixWidth > 0 {
		return prefixWidth
	}
	if termWidth > 0 {
		return termWidth
	}
	return defaultTerminalWidth
}

func phasesOptions(cfg config.Config, state progress.State, elapsed float64, now time.Time, offset, width int) render.PhasesOptions {
	return render.PhasesOptions{
		Phases:        state.Phases,
		Subphase:      state.CurrentSubphase(),
		CurrentIndex:  state.PhaseIndex,
		PreviousIndex: state.PreviousPhaseIndex,
		Fade:          phasesFade(state, now),
		Width:         width,
		Offset:        offset,
		Profile:       render.DetectProfile(string(cfg.ColorMode), render.ProfileTrueColor),
		Highlight:     pulsedHighlight(cfg, elapsed),
		ASCII:         cfg.ASCII,
	}
}

// phasesFade is the crossfade progress since the last phase transition:
// 0 at the moment of change, 1 once phasesFadeDuration has elapsed. With no
// transition on record (or no frame yet) the strip is treated as settled.
func phasesFade(state progress.State, now time.Time) float64 {
	if state.PhaseChangedAt.IsZero() || now.IsZero() {
		return 1
	}
	f := now.Sub(state.PhaseChangedAt).Seconds() / phasesFadeDuration.Seconds()
	if f < 0 {
		return 0
	}
	if f > 1 {
		return 1
	}
	return f
}

// pulsedHighlight derives the current-phase colour from --gradient-end with
// its saturation oscillating on a slow wall-clock cycle.
func pulsedHighlight(cfg config.Config, elapsed float64) render.RGB {
	_, end := animatedGradient(cfg)
	h, s, l := render.RGBToHSL(end)
	s += phasesPulseAmplitude * math.Sin(2*math.Pi*elapsed/phasesPulsePeriod)
	return render.HSLToRGB(h, s, l)
}

func animatedGradient(cfg config.Config) (render.RGB, render.RGB) {
	start, _ := render.ParseHexColor(cfg.GradientStart)
	end, _ := render.ParseHexColor(cfg.GradientEnd)
	return start, end
}

// animationState returns per-frame animation inputs derived from wall-clock
// elapsed seconds, so the visual pacing is independent of the configured FPS.
func animationState(cfg config.Config, elapsed float64) (pulse float64, shimmerPhase float64, gradientShift float64) {
	shimmerPhase = -1
	if cfg.TintAnimation.Has(config.TintAnimationPulse) {
		// 2.5s breath from 0 (natural colour) to 0.18 (brighter). Using
		// (1 - cos) rather than sin keeps the minimum at exactly the
		// original tint rather than leaving it permanently washed out.
		pulse = 0.09 * (1 - math.Cos(2*math.Pi*elapsed/2.5))
	}
	if cfg.TintAnimation.Has(config.TintAnimationCycle) {
		gradientShift = wrapUnit(elapsed / 4.0)
	}
	if cfg.TintAnimation.Has(config.TintAnimationShimmer) {
		shimmerPhase = wrapUnit(elapsed / 2.8)
	}
	return pulse, shimmerPhase, gradientShift
}

func wrapUnit(x float64) float64 {
	v := math.Mod(x, 1.0)
	if v < 0 {
		v += 1
	}
	return v
}

// elapsedSince is the whole-second duration between start and now for the
// %{timer} token. An unknown start (or a now that predates it, e.g. before
// the first frame has arrived) renders as 0s rather than a negative value.
func elapsedSince(start, now time.Time) time.Duration {
	if start.IsZero() {
		return 0
	}
	d := now.Sub(start).Truncate(time.Second)
	if d < 0 {
		return 0
	}
	return d
}

func clampPercent(value float64, total int) float64 {
	if total <= 0 {
		return 0
	}
	pct := value / float64(total)
	if pct < 0 {
		return 0
	}
	if pct > 1 {
		return 1
	}
	return pct
}

func stripANSI(in string) string {
	return render.StripANSI(in)
}

func nextFrameCmd(fps int) tea.Cmd {
	if fps <= 0 {
		fps = 60
	}
	return tea.Tick(time.Second/time.Duration(fps), func(now time.Time) tea.Msg {
		return frameMsg{Now: now}
	})
}

func affectsProgressValue(kind input.Kind) bool {
	switch kind {
	case input.KindTick, input.KindIncrement, input.KindValue:
		return true
	default:
		return false
	}
}
