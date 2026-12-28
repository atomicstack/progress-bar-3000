package app

import (
	"fmt"
	"math"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"progress-bar-3000/internal/config"
	fmtx "progress-bar-3000/internal/format"
	"progress-bar-3000/internal/input"
	"progress-bar-3000/internal/progress"
	"progress-bar-3000/internal/render"
)

// advancePhasesOffset recomputes the strip's target offset for the current
// state and lerps the displayed offset toward it, snapping once close.
func (m *Model) advancePhasesOffset(b *barSlot) {
	if !b.hasPhases {
		return
	}
	cfg := m.barConfig(*b)
	width := phasesBudget(b.phasesWidth, m.termWidth)
	_, target := render.RenderPhases(phasesOptions(cfg, b.state, m.elapsed, m.now, int(math.Round(b.phasesOffset)), width))
	b.phasesTarget = target
	gap := float64(target) - b.phasesOffset
	if cfg.ReducedMotion || math.Abs(gap) < phasesSnapDistance {
		b.phasesOffset = float64(target)
	} else {
		b.phasesOffset += gap * cfg.Lerp
	}
}

type viewport struct {
	limit, slots int
	head, hidden int
	summary      bool
}

func (m Model) viewport() viewport {
	limit := math.MaxInt
	if m.cfg.MaxRows > 0 {
		limit = m.cfg.MaxRows
	}
	if m.termHeight > 0 {
		limit = min(limit, m.termHeight)
	}

	// Reserve one row per bar before spending space on details. If some
	// bars must be hidden, keep pins at both ends and use one spare row
	// for a summary. Indices always refer to the unabridged bar order.
	slots := min(limit, len(m.bars))
	summary := slots < len(m.bars) && slots > max(1, m.top+m.bottom)
	visible := slots
	if summary {
		visible--
	}
	bottom := min(m.bottom, max(0, visible-m.top))
	return viewport{limit: limit, slots: slots, head: visible - bottom, hidden: len(m.bars) - visible, summary: summary}
}

// index returns -1 for the summary, otherwise the original worker index.
func (v viewport) index(pos int) int {
	if pos < v.head {
		return pos
	}
	if v.summary {
		if pos == v.head {
			return -1
		}
		pos--
	}
	return pos + v.hidden
}

func (m Model) hiddenSummary(v viewport) string {
	stalled, failed := 0, 0
	for _, b := range m.bars[v.head : v.head+v.hidden] {
		switch b.state.Status() {
		case "failed":
			failed++
		case "running":
			if stale(&b.state, m.now, m.cfg.StaleAfter) {
				stalled++
			}
		}
	}
	sep := " · "
	if m.cfg.ASCII {
		sep = " | "
	}
	text := fmt.Sprintf("+%d hidden workers", v.hidden)
	if failed > 0 {
		text += fmt.Sprintf("%s%d failed", sep, failed)
	}
	if stalled > 0 {
		text += fmt.Sprintf("%s%d stalled", sep, stalled)
	}
	if m.termWidth > 0 {
		text = ansi.Truncate(text, m.termWidth, "")
	}
	return text
}

func (m Model) rowResolver(i int, workers *workerCounts) resolver {
	b := m.bars[i]
	return resolver{
		barName: b.name, barIndex: i, animations: b.animations, workers: workers,
		cfg: m.barConfig(b), state: b.state, elapsed: m.elapsed, now: m.now,
		termWidth: m.termWidth, phasesOffset: int(math.Round(b.phasesOffset)),
	}
}

func emptyDetail(k config.DetailKey, state *progress.State) bool {
	switch k {
	case config.DetailPhase:
		return strings.TrimSpace(state.PhaseLabel()) == ""
	case config.DetailLabel:
		return strings.TrimSpace(state.Label) == ""
	default:
		return false
	}
}

func blankRow(line string) bool { return strings.TrimSpace(ansi.Strip(line)) == "" }

func (m Model) View() tea.View {
	v := m.viewport()
	rows := make([]string, 0, min(m.height, v.limit))
	base := m.global.inherit(m.startup)
	workers := &workerCounts{bars: m.bars}
	for pos := range v.slots {
		i := v.index(pos)
		if i < 0 {
			rows = append(rows, m.hiddenSummary(v))
			continue
		}
		b := m.bars[i]
		layout := b.overrides.inherit(base)
		r := m.rowResolver(i, workers)
		end := v.limit - (v.slots - pos - 1)
		appendLines := func(text string, detail bool) {
			for line := range strings.SplitSeq(text, "\n") {
				if len(rows) == end {
					break
				}
				if detail && r.cfg.HideEmpty && blankRow(line) {
					continue
				}
				// A wrapped row would push the top pin out of the viewport.
				if m.termWidth > 0 && v.limit <= m.height && (detail || !r.cfg.WidthFull) {
					line = ansi.Truncate(line, m.termWidth, "")
				}
				rows = append(rows, line)
			}
		}
		appendLines(renderTemplate(*layout.first, r), false)
		for _, k := range m.detail {
			if len(rows) == end {
				break
			}
			if r.cfg.HideEmpty && emptyDetail(k, &b.state) {
				continue
			}
			appendLines(detailRenderers[k](b.state), true)
		}
		for _, t := range layout.details {
			if len(rows) == end {
				break
			}
			appendLines(renderTemplate(t, r), true)
		}
	}
	// No trailing newline: a live frame must occupy exactly the rows it
	// prints. Bubble Tea drops lines from the TOP when a frame is taller than
	// the terminal, so a padding row would push the bar off a 2-row pane.
	// Run() restores (or erases) the block after the renderer's shutdown
	// erase has wiped the last row; see finalizeRenderedBlock.
	return tea.NewView(strings.Join(rows, "\n"))
}

// Counts include hidden workers. Build the indexes at most once per view,
// and only for templates which need them. References read state directly,
// never the other worker's template.
type workerCounts struct {
	bars     []barSlot
	names    map[string]*progress.State
	statuses map[string]int
	units    map[string]unitTotals
}

type unitTotals struct {
	value float64
	total int
}

func (c *workerCounts) index() {
	if c.names != nil {
		return
	}
	c.names = make(map[string]*progress.State, len(c.bars))
	c.statuses = make(map[string]int)
	c.units = make(map[string]unitTotals)
	for _, b := range c.bars {
		s := &b.state
		c.names[b.name] = s
		c.statuses[s.Status()]++
		sum := c.units[s.Unit]
		sum.value += s.Value
		sum.total += s.EffectiveTotal()
		c.units[s.Unit] = sum
	}
}

func (r resolver) reference(bar, field string) string {
	c := r.workers
	if c == nil {
		return r.unavailable()
	}
	c.index()
	state := c.names[bar]
	if state == nil {
		return r.unavailable()
	}
	if field == "total" {
		return fmt.Sprint(state.EffectiveTotal())
	}
	return fmt.Sprintf("%.0f", state.Value)
}

type resolver struct {
	workers      *workerCounts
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

func (r resolver) unavailable() string {
	if r.cfg.ASCII {
		return "-"
	}
	return "—"
}

// A moving marker shows activity without implying any completed fraction.
func (r resolver) activity(width int) string {
	width = max(0, width)
	n := min(width, 3)
	space := width - n
	left := space / 2
	if !r.cfg.ReducedMotion && r.state.Status() == "running" && space > 0 {
		left = int(math.Round(float64(space) * (1 - math.Cos(r.elapsed*math.Pi)) / 2))
	}
	dot := "•"
	if r.cfg.ASCII {
		dot = "."
	}
	return strings.Repeat(" ", left) + strings.Repeat(dot, n) + strings.Repeat(" ", space-left)
}

func (r resolver) Resolve(name string, width, precision int) string {
	switch name {
	case "bar":
		return r.barName
	case "bar-index":
		return fmt.Sprint(r.barIndex)
	case "progress", "bar-only":
		if r.cfg.ReducedMotion {
			r.cfg.TintAnimation = ""
			r.state.DisplayValue = r.state.Value
		}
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
		if r.cfg.Indeterminate && r.state.EffectiveTotal() == 0 {
			return r.activity(barWidth)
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
		if r.cfg.Indeterminate && r.state.EffectiveTotal() == 0 {
			if status := r.state.Status(); status != "running" {
				return status
			}
			return "waiting"
		}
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
	case "status":
		return r.state.Status()
	case "unit":
		return r.state.Unit
	case "count:done", "count:failed", "count:cancelled", "count:paused", "count:running":
		r.workers.index()
		return fmt.Sprint(r.workers.statuses[strings.TrimPrefix(name, "count:")])
	case "sum:value", "sum:total":
		r.workers.index()
		sum := r.workers.units[r.state.Unit]
		if name == "sum:total" {
			return fmt.Sprint(sum.total)
		}
		return fmt.Sprintf("%.0f", sum.value)
	case "remaining":
		total := r.state.EffectiveTotal()
		if total <= 0 {
			return r.unavailable()
		}
		return fmt.Sprintf("%.*f", precision, max(0, float64(total)-r.state.Value))
	case "rate", "rate:bytes", "rate:items":
		if stale(&r.state, r.now, r.cfg.StaleAfter) {
			return r.unavailable()
		}
		return rateText(name, r.state.RatePerSecond(), precision)
	case "eta", "eta:short", "eta:clock":
		if r.state.Status() == "done" {
			return durationText(name, 0)
		}
		if stale(&r.state, r.now, r.cfg.StaleAfter) || r.state.Status() != "running" {
			return r.unavailable()
		}
		eta := r.state.ETA()
		if eta <= 0 {
			return r.unavailable()
		}
		return durationText(name, eta)
	case "timer", "timer:short", "timer:clock":
		return durationText(name, r.state.Elapsed(r.now).Truncate(time.Second))
	case "idle", "idle:short", "idle:clock":
		return durationText(name, elapsedSince(r.state.LastUpdate(), r.now))
	default:
		if bar, field, ok := fmtx.BarReference(name); ok {
			return r.reference(bar, field)
		}
		if strings.HasPrefix(name, "meta:") {
			return r.state.Meta[strings.TrimPrefix(name, "meta:")]
		}
		return ""
	}
}

// Label-only heartbeats update idle time without reviving an old estimate.
func stale(state *progress.State, now time.Time, after time.Duration) bool {
	last := state.LastProgress()
	return after > 0 && !last.IsZero() && now.Sub(last) >= after
}

func durationText(name string, d time.Duration) string {
	if strings.HasSuffix(name, ":clock") {
		sec := d.Round(time.Second) / time.Second
		return fmt.Sprintf("%02d:%02d:%02d", sec/3600, sec/60%60, sec%60)
	}
	if strings.HasSuffix(name, ":short") {
		d = d.Round(time.Second)
	}
	return d.String()
}

func rateText(name string, rate float64, precision int) string {
	switch name {
	case "rate:bytes":
		units := [...]string{"B", "KiB", "MiB", "GiB", "TiB", "PiB", "EiB"}
		i := 0
		for math.Abs(rate) >= 1024 && i < len(units)-1 {
			rate /= 1024
			i++
		}
		return fmt.Sprintf("%.1f %s/s", rate, units[i])
	case "rate:items":
		value := strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.2f", rate), "0"), ".")
		return value + " items/s"
	default:
		return fmt.Sprintf("%.*f/s", precision, rate)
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
	fade := phasesFade(state, now)
	if cfg.ReducedMotion {
		fade = 1
		elapsed = 0
	}
	return render.PhasesOptions{
		Snap:          cfg.ReducedMotion,
		Phases:        state.Phases,
		Subphase:      state.CurrentSubphase(),
		CurrentIndex:  state.PhaseIndex,
		PreviousIndex: state.PreviousPhaseIndex,
		Fade:          fade,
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

// Before the first update or frame there is no measurable idle time.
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

func nextFrameCmd(fps int, schedule uint64) tea.Cmd {
	if fps <= 0 {
		fps = 60
	}
	return tea.Tick(time.Second/time.Duration(fps), func(now time.Time) tea.Msg {
		return frameMsg{Now: now, schedule: schedule}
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

// refreshFPS returns zero for a static display. Only visible templates can
// request frames. A hidden worker can still affect the stalled count.
func (m Model) refreshFPS() int {
	fps := m.cfg.FPS
	if fps <= 0 {
		fps = 60
	}
	v := m.viewport()
	spare := v.limit - v.slots
	// Resolve conditional rows only if hiding them could uncover a clock.
	var conditional *workerCounts
	if m.cfg.HideEmpty && v.limit < m.height && spare > 0 {
		conditional = &workerCounts{bars: m.bars}
	}
	base := m.global.inherit(m.startup)
	rate := 0
	for pos := range v.slots {
		i := v.index(pos)
		if i < 0 {
			if m.cfg.StaleAfter > 0 {
				for _, b := range m.bars[v.head : v.head+v.hidden] {
					if b.state.Status() == "running" && !stale(&b.state, m.now, m.cfg.StaleAfter) {
						rate = 1
						break
					}
				}
			}
			continue
		}
		b := m.bars[i]
		cfg := m.barConfig(b)
		layout := b.overrides.inherit(base)
		check := func(t fmtx.Template) bool {
			if !cfg.ReducedMotion && moving(t, b, cfg, m.now) {
				return true
			}
			if hasToken(t, "idle", "idle:short", "idle:clock") ||
				hasToken(t, "timer", "timer:short", "timer:clock") && b.state.Status() == "running" ||
				cfg.StaleAfter > 0 && !stale(&b.state, m.now, cfg.StaleAfter) && hasToken(t, "eta", "eta:short", "eta:clock", "rate", "rate:bytes", "rate:items") {
				rate = 1
			}
			return false
		}
		if check(*layout.first) {
			return fps
		}
		if spare <= 0 {
			continue
		}
		for _, k := range m.detail {
			if conditional == nil || !emptyDetail(k, &b.state) {
				spare--
			}
		}
		for _, t := range layout.details {
			if spare <= 0 {
				break
			}
			if check(t) {
				return fps
			}
			if conditional == nil || !blankRow(renderTemplate(t, m.rowResolver(i, conditional))) {
				spare--
			}
		}
	}
	return rate
}

func hasToken(t fmtx.Template, names ...string) bool {
	for _, name := range names {
		if _, ok := t.TokenWidth(name); ok {
			return true
		}
	}
	return false
}

func moving(t fmtx.Template, b barSlot, cfg config.Config, now time.Time) bool {
	color := cfg.ColorMode != config.ColorModeNone
	if len(b.state.Phases) > 0 && hasToken(t, phasesToken) &&
		(color || float64(b.phasesTarget) != b.phasesOffset) {
		return true
	}
	if !hasToken(t, "progress", "bar-only") {
		return false
	}
	if cfg.Indeterminate && b.state.EffectiveTotal() == 0 {
		return b.state.Status() == "running"
	}
	if b.state.Value != b.state.DisplayValue {
		return true
	}
	if !color || cfg.TintAnimation == "" {
		return false
	}
	if cfg.TintAnimation != config.TintAnimationMilestoneRipple {
		return true
	}
	return !b.animations.rippleAt.IsZero() && now.Sub(b.animations.rippleAt).Seconds() < render.MilestoneRippleDuration
}
