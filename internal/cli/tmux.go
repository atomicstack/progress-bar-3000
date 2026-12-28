package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"progress-bar-3000/internal/app"
	"progress-bar-3000/internal/config"
	fmtx "progress-bar-3000/internal/format"
	"progress-bar-3000/internal/input"
	"progress-bar-3000/internal/render"

	"github.com/spf13/cobra"
)

type tmuxHandles struct {
	Pane   string `json:"pane"`
	Socket string `json:"socket"`
	PID    int    `json:"pid"`
	Window string `json:"window"`
}

type tmuxDependencies struct {
	getenv     func(string) string
	executable func() (string, error)
	run        func(context.Context, ...string) (string, error)
	send       func(context.Context, string, []string) error
}

type tmuxStartOptions struct {
	phaseFile, phase  string
	initialText       bool
	doc               document
	rendererFlags     []string
	plannedHeight     int
	current           float64
	phases            string
	barSpecs          []string
	bars              []config.Bar
	barSort           config.BarSort
	barPins           config.BarPins
	completeOn        string
	details           []string
	rowsPerBar        int
	total             int
	width             string
	format            string
	expectPercent     bool
	autoClose         bool
	clearBorderFormat bool
	output            string
	timeout           time.Duration
}

func newTmuxStartCommand() *cobra.Command {
	return newTmuxStartCommandWith(tmuxDependencies{
		getenv:     os.Getenv,
		executable: os.Executable,
		run:        runTmux,
		send:       input.Send,
	})
}

func newTmuxStartCommandWith(deps tmuxDependencies) *cobra.Command {
	options := tmuxStartOptions{}
	var file string
	cmd := &cobra.Command{
		Use: "tmux-start", Short: "start an initialized tmux progress pane",
		Args: cobra.NoArgs, SilenceUsage: true, SilenceErrors: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if deps.getenv("TMUX") == "" || deps.getenv("TMUX_PANE") == "" {
				return fmt.Errorf("tmux-start requires TMUX and TMUX_PANE; run inside tmux")
			}
			doc, err := loadDocument(cmd, file, &options.barSpecs)
			if err != nil {
				return err
			}
			options.doc = doc
			options.rendererFlags = forwardSharedFlags(cmd)
			if options.phaseFile != "" {
				if len(options.barSpecs) > 0 {
					return fmt.Errorf("--phase-file cannot be combined with named bars")
				}
				absolute, err := filepath.Abs(options.phaseFile)
				if err != nil {
					return err
				}
				options.rendererFlags = append(options.rendererFlags, "--phase-file", absolute, "--phase", options.phase)
			} else if options.phase != "" {
				return fmt.Errorf("--phase requires --phase-file")
			}
			options.current, _ = cmd.Flags().GetFloat64("current")
			if len(options.barSpecs) > 0 && !cmd.Flags().Changed("format") {
				options.format = config.NamedFormat
			}
			phases, err := options.validate(cmd.Flags().Changed("total"))
			if err != nil {
				return err
			}
			preview := rendererCommand(func(c config.Config) error {
				if len(phases) > 0 && c.HideEmpty {
					// Single-bar bootstrap installs its plan by socket after splitting.
					raw, _ := json.Marshal(map[string]any{"type": "update", "phases": phases, "value": c.Current})
					c.Initial = append(c.Initial, string(raw))
				}
				m, err := app.Prepare(c)
				if err != nil {
					return err
				}
				if c.Indeterminate || c.PhaseFile != "" || len(c.Initial) > 0 || c.Defaults != "" || c.MaxRows > 0 || c.HideEmpty {
					options.plannedHeight = m.Rows()
					options.initialText = strings.TrimSpace(render.StripANSI(m.View().Content)) != ""
				}
				return nil
			})
			preview.SetArgs(options.rendererArgs(file))
			if err = preview.Execute(); err != nil {
				return err
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			ctx, cancel := context.WithTimeout(ctx, options.timeout)
			defer cancel()
			return startTmux(ctx, deps, options, phases, cmd.OutOrStdout())
		},
	}
	addSharedFlags(cmd)
	cmd.Flags().StringVar(&file, "config", "", "JSON startup configuration")
	cmd.Flags().StringVar(&options.phases, "phases", "", "comma-separated phase names for a single bar")
	cmd.Flags().StringArrayVar(&options.barSpecs, "bar", nil, "named bar with optional phases, e.g. api=build,test (repeatable)")
	addBarOrderFlags(cmd, &options.barSort, &options.barPins)
	cmd.Flags().StringVar(&options.completeOn, "complete-on", "", "bar that triggers auto-close (default all bars)")
	cmd.Flags().StringArrayVar(&options.details, "detail-format", []string{"%{phases}"}, "detail row per bar (repeatable, empty for compact layout)")
	cmd.Flags().StringVar(&options.phaseFile, "phase-file", "", "initial single-bar plan file")
	cmd.Flags().StringVar(&options.phase, "phase", "", "starting phase from --phase-file")
	cmd.MarkFlagsMutuallyExclusive("bar", "phases", "phase-file")
	cmd.Flags().IntVar(&options.total, "total", 0, "total steps (defaults to the number of phases)")
	cmd.Flags().StringVar(&options.width, "width", "full", "bar width: full, 0 (90% automatic), or positive columns")
	cmd.Flags().StringVar(&options.format, "format", "%p %{percent}", "single-line first row template, e.g. '%p %{percent:2:7}'")
	cmd.Flags().BoolVar(&options.autoClose, "auto-close", true, "remove the socket directory and close the owned pane on completion")
	cmd.Flags().BoolVar(&options.clearBorderFormat, "clear-border-format", false, "set the new pane's pane-border-format to an empty string")
	cmd.Flags().StringVar(&options.output, "output", "json", "handle output: json or shell")
	cmd.Flags().DurationVar(&options.timeout, "timeout", 10*time.Second, "maximum startup duration")
	return cmd
}

func (options *tmuxStartOptions) validate(totalSet bool) ([]string, error) {
	if err := options.barSort.Validate(); err != nil {
		return nil, fmt.Errorf("--bar-sort: %w", err)
	}
	var phases []string
	if len(options.barSpecs) > 0 {
		bars, err := config.ParseBars(options.barSpecs)
		if err != nil {
			return nil, err
		}
		options.bars = bars
		// Check phase rows in display order. Forward the original declarations
		// unchanged so the renderer can restore index order at runtime.
		switch options.barSort {
		case config.SortName:
			slices.SortFunc(options.bars, func(a, b config.Bar) int { return strings.Compare(a.Name, b.Name) })
		case config.SortNewestFirst:
			slices.Reverse(options.bars)
		}
	} else if options.phaseFile == "" {
		if strings.TrimSpace(options.phases) == "" {
			return nil, fmt.Errorf("--phases or --bar is required")
		}
		var err error
		phases, err = config.ParsePhaseNames(options.phases)
		if err != nil {
			return nil, fmt.Errorf("--phases: %w", err)
		}
	}
	if err := options.barPins.Validate(options.bars); err != nil {
		return nil, err
	}
	config.ApplyPins(options.bars, options.barPins, func(b config.Bar) string { return b.Name })
	if err := config.ValidateCompletionBar(options.bars, options.completeOn); err != nil {
		return nil, err
	}
	if totalSet && options.total <= 0 {
		return nil, fmt.Errorf("--total must be positive")
	}
	options.rowsPerBar = 1
	for _, detail := range options.details {
		if detail == "" {
			continue
		}
		if strings.ContainsAny(detail, "\r\n\x00") {
			return nil, fmt.Errorf("--detail-format must be a single line")
		}
		if _, err := fmtx.Parse(detail); err != nil {
			return nil, fmt.Errorf("--detail-format: %w", err)
		}
		options.rowsPerBar++
	}
	if _, _, err := config.ParseWidth(options.width); err != nil {
		return nil, err
	}
	if strings.TrimSpace(options.format) == "" || strings.ContainsAny(options.format, "\r\n\x00") {
		return nil, fmt.Errorf("--format must be a nonempty single line")
	}
	template, err := fmtx.Parse(options.format)
	if err != nil {
		return nil, fmt.Errorf("--format %q: %w", options.format, err)
	}
	_, options.expectPercent = template.TokenWidth("percent")
	if options.output != "json" && options.output != "shell" {
		return nil, fmt.Errorf("--output must be json or shell")
	}
	if options.timeout <= 0 {
		return nil, fmt.Errorf("--timeout must be positive")
	}
	return phases, nil
}

func startTmux(
	ctx context.Context,
	deps tmuxDependencies,
	options tmuxStartOptions,
	phases []string,
	output io.Writer,
) (err error) {
	ownPane := deps.getenv("TMUX_PANE")
	if !validTmuxID(ownPane, '%') {
		return fmt.Errorf("TMUX_PANE must be an exact pane id such as %%42")
	}
	socket, serverPID, err := parseTmuxEnvironment(deps.getenv("TMUX"))
	if err != nil {
		return err
	}
	// Pin every lookup, mutation, and rollback to the inherited server socket.
	run := deps.run
	deps.run = func(ctx context.Context, args ...string) (string, error) {
		return run(ctx, append([]string{"-S", socket}, args...)...)
	}
	actualPID, err := deps.run(ctx, "display-message", "-p", "#{pid}")
	if err != nil {
		return fmt.Errorf("verify tmux server at %q: %w", socket, err)
	}
	if strings.TrimSpace(actualPID) != serverPID {
		return fmt.Errorf("stale TMUX: socket %q belongs to server %q, expected %s; "+
			"obtain TMUX and TMUX_PANE together from the intended live terminal; do not substitute a server",
			socket, strings.TrimSpace(actualPID), serverPID)
	}
	window, err := deps.run(ctx, "display-message", "-p", "-t", ownPane, "#{window_id}")
	if err != nil {
		return fmt.Errorf("resolve tmux parent window: %w", err)
	}
	window = strings.TrimSpace(window)
	// display-message can succeed with an empty format when the target is gone.
	if window == "" {
		return fmt.Errorf("tmux parent pane from TMUX_PANE=%s was not found on the selected server; "+
			"the tmux environment may be stale; refresh TMUX and TMUX_PANE from the intended live tmux pane "+
			"before retrying", ownPane)
	}
	if !validTmuxID(window, '@') {
		return fmt.Errorf("tmux returned an invalid parent window id %q", window)
	}
	executable, err := deps.executable()
	if err != nil {
		return fmt.Errorf("resolve renderer executable: %w", err)
	}
	executable, err = filepath.Abs(executable)
	if err != nil {
		return fmt.Errorf("resolve absolute renderer executable: %w", err)
	}
	directory, err := os.MkdirTemp("/tmp", "pb-")
	if err != nil {
		return fmt.Errorf("create private socket directory: %w", err)
	}
	handles := tmuxHandles{Socket: filepath.Join(directory, "p.sock")}
	// The renderer reads the same bytes we validated even if the user's
	// file changes or the new pane starts in a different working directory.
	var file string
	if options.doc.source != nil {
		file = filepath.Join(directory, "startup.json")
		if err := os.WriteFile(file, options.doc.source, 0600); err != nil {
			_ = os.Remove(directory)
			return fmt.Errorf("stage pane configuration: %w", err)
		}
		defer func() { _ = os.Remove(file) }()
	}
	args := []string{executable, "--tmux-resize", "--socket-path", handles.Socket}
	args = append(args, options.rendererArgs(file)...)
	renderer := "exec " + shellCommand(args)
	defer func() {
		if err == nil {
			return
		}
		// Rollback must still run after a startup timeout or interrupt.
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		if handles.Pane == "" {
			recovered, recoveryErr := recoverTmuxPane(cleanupCtx, deps, window, ownPane, renderer)
			if recoveryErr != nil {
				err = errors.Join(err, fmt.Errorf("recover owned tmux pane: %w", recoveryErr))
			}
			handles.Pane = recovered.Pane
			handles.PID = recovered.PID
		}
		if handles.Pane != "" {
			if _, cleanupErr := deps.run(cleanupCtx, "kill-pane", "-t", handles.Pane); cleanupErr != nil {
				err = errors.Join(err, fmt.Errorf("clean up owned tmux pane %s: %w", handles.Pane, cleanupErr))
			}
		}
		if cleanupErr := os.RemoveAll(directory); cleanupErr != nil {
			err = errors.Join(err, fmt.Errorf("clean up private socket directory: %w", cleanupErr))
		}
	}()
	// Keep the pane target even when the user changes the active window meanwhile.
	split, splitErr := deps.run(ctx,
		"split-window", "-d", "-v", "-l", strconv.Itoa(options.height()), "-t", ownPane,
		"-P", "-F", "#{pane_id}\t#{pane_pid}\t#{window_id}", renderer,
	)
	if splitErr != nil {
		return fmt.Errorf("create tmux progress pane: %w", splitErr)
	}
	fields := strings.Fields(split)
	if len(fields) != 3 || !validTmuxID(fields[0], '%') || fields[0] == ownPane {
		return fmt.Errorf("tmux returned invalid progress pane handles %q", split)
	}
	handles.PID, err = strconv.Atoi(fields[1])
	if err != nil || handles.PID <= 0 {
		return fmt.Errorf("tmux returned invalid pane pid %q", fields[1])
	}
	handles.Pane = fields[0]
	handles.Window = fields[2]
	if handles.Window != window {
		return fmt.Errorf("progress pane window %q differs from parent window %q", handles.Window, window)
	}
	if options.clearBorderFormat {
		if _, err := deps.run(ctx, "set-option", "-p", "-t", handles.Pane, "pane-border-format", ""); err != nil {
			return fmt.Errorf("set progress pane border: %w", err)
		}
	}
	// An inherited remain-on-exit option would leave a dead pane behind
	// after close or automatic completion. Change only the owned child.
	if _, err := deps.run(ctx, "set-option", "-p", "-t", handles.Pane, "remain-on-exit", "off"); err != nil {
		return fmt.Errorf("set progress pane exit behaviour: %w", err)
	}
	if err := waitForSocket(ctx, handles.Socket); err != nil {
		return err
	}
	// Confirm the renderer is accepting requests without changing any
	// per-bar selections or commandeering the user's completion hook.
	events := []string{"@sort-bars " + string(options.barSort)}
	if len(phases) > 0 {
		events = []string{"@set-phases " + strings.Join(phases, ","), "@set-total " + strconv.Itoa(options.total), "@value " + strconv.FormatFloat(options.current, 'g', -1, 64)}
		if options.current == 0 {
			events = append(events, "@phase-name "+phases[0])
		}
	}
	if err := deps.send(ctx, handles.Socket, events); err != nil {
		return fmt.Errorf("initialize progress pane: %w", err)
	}
	if err := waitForTmuxFrame(ctx, deps, handles.Pane, options); err != nil {
		return err
	}
	if options.output == "shell" {
		_, err = fmt.Fprintf(output, "PB_PANE=%s\nPB_SOCK=%s\nPB_PID=%s\nPB_WINDOW=%s\n",
			shellQuote(handles.Pane), shellQuote(handles.Socket), shellQuote(strconv.Itoa(handles.PID)), shellQuote(handles.Window),
		)
		return err
	}
	return json.NewEncoder(output).Encode(handles)
}

// A split may reach the server even if cancellation discards its reply. The exact
// command embeds a unique private socket path, so it identifies our pane without
// trusting a truncated pane id or inspecting unrelated process names.
func recoverTmuxPane(
	ctx context.Context,
	deps tmuxDependencies,
	window, parent, renderer string,
) (tmuxHandles, error) {
	panes, err := deps.run(ctx, "list-panes", "-t", window, "-F",
		"#{pane_id}\t#{pane_pid}\t#{pane_start_command}",
	)
	if err != nil {
		return tmuxHandles{}, err
	}
	for line := range strings.SplitSeq(panes, "\n") {
		fields := strings.SplitN(line, "\t", 3)
		if len(fields) != 3 || fields[2] != renderer {
			continue
		}
		if !validTmuxID(fields[0], '%') || fields[0] == parent {
			continue
		}
		pid, err := strconv.Atoi(fields[1])
		if err != nil || pid <= 0 {
			continue
		}
		return tmuxHandles{Pane: fields[0], PID: pid, Window: window}, nil
	}
	return tmuxHandles{}, nil
}

func waitForSocket(ctx context.Context, path string) error {
	for {
		info, err := os.Stat(path)
		if err == nil && info.Mode()&os.ModeSocket != 0 {
			return nil
		}
		if err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("inspect renderer socket: %w", err)
		}
		if err := waitTmuxPoll(ctx); err != nil {
			return fmt.Errorf("wait for renderer socket: %w", err)
		}
	}
}

func waitForTmuxFrame(ctx context.Context, deps tmuxDependencies, pane string, options tmuxStartOptions) error {
	height, err := deps.run(ctx, "display-message", "-p", "-t", pane, "#{pane_height}")
	if err != nil {
		return fmt.Errorf("inspect progress pane height: %w", err)
	}
	if strings.TrimSpace(height) != strconv.Itoa(options.height()) {
		return fmt.Errorf("progress pane must be exactly %d rows; got %q", options.height(), strings.TrimSpace(height))
	}
	for {
		frame, err := deps.run(ctx, "capture-pane", "-p", "-t", pane)
		if err != nil {
			return fmt.Errorf("capture initial progress frame: %w", err)
		}
		rows := strings.Split(strings.TrimSuffix(frame, "\n"), "\n")
		if options.frameReady(rows) {
			return nil
		}
		if err := waitTmuxPoll(ctx); err != nil {
			return fmt.Errorf("wait for initial bar and phase detail: %w", err)
		}
	}
}

func waitTmuxPoll(ctx context.Context) error {
	timer := time.NewTimer(20 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func runTmux(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "tmux", args...)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	output, err := cmd.Output()
	if err != nil {
		if detail := strings.TrimSpace(stderr.String()); detail != "" {
			err = fmt.Errorf("%w: %s", err, detail)
		}
	}
	return string(output), err
}

func parseTmuxEnvironment(value string) (socket, pid string, err error) {
	// Split from the right: a unix socket path may itself contain commas.
	last := strings.LastIndexByte(value, ',')
	if last < 0 {
		return "", "", fmt.Errorf("invalid TMUX: expected absolute socket path,server pid,session id; refusing default server")
	}
	before, session := value[:last], value[last+1:]
	last = strings.LastIndexByte(before, ',')
	if last >= 0 {
		socket, pid = before[:last], before[last+1:]
	}
	pidNumber, pidErr := strconv.Atoi(pid)
	if !filepath.IsAbs(socket) || strings.ContainsAny(socket, "\x00\r\n") ||
		!validTmuxID("%"+pid, '%') || pidErr != nil || pidNumber <= 0 || !validTmuxID("$"+session, '$') {
		return "", "", fmt.Errorf("invalid TMUX: expected absolute socket path,server pid,session id; refusing default server")
	}
	return socket, pid, nil
}

func validTmuxID(value string, prefix byte) bool {
	if len(value) < 2 || value[0] != prefix {
		return false
	}
	for _, char := range value[1:] {
		if char < '0' || char > '9' {
			return false
		}
	}
	return true
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}

func shellCommand(args []string) string {
	quoted := make([]string, len(args))
	for i, arg := range args {
		quoted[i] = shellQuote(arg)
	}
	return strings.Join(quoted, " ")
}

func (o tmuxStartOptions) height() int {
	if o.plannedHeight > 0 {
		return o.plannedHeight
	}
	return max(1, len(o.bars)) * o.rowsPerBar
}

func (o tmuxStartOptions) frameReady(rows []string) bool {
	if len(rows) != o.height() {
		return false
	}
	if o.plannedHeight > 0 {
		return !o.initialText || strings.TrimSpace(strings.Join(rows, "")) != ""
	}
	for i := range max(1, len(o.bars)) {
		row := i * o.rowsPerBar
		if o.expectPercent && !strings.Contains(rows[row], "%") {
			return false
		}
		// A label, empty plan, or unfilled bar can legitimately start blank.
		hasPlan := len(o.bars) == 0 || len(o.bars[i].Phases) > 0
		for _, detail := range o.details {
			if detail == "" {
				continue
			}
			row++
			if hasPlan && detail == "%{phases}" && strings.TrimSpace(rows[row]) == "" {
				return false
			}
		}
	}
	return true
}
