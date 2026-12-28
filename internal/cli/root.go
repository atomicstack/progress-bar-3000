package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"progress-bar-3000/internal/app"
	"progress-bar-3000/internal/config"
	"progress-bar-3000/internal/render"

	"github.com/spf13/cobra"
)

func Execute() error {
	cfg := func(cfg config.Config) error {
		return app.Run(cfg, os.Stdin, os.Stdout, os.Stderr)
	}

	return NewRootCommand(cfg).Execute()
}

func addBarOrderFlags(cmd *cobra.Command, by *config.BarSort, pins *config.BarPins) {
	cmd.Flags().StringArrayVar(&pins.Top, "pin-top", nil, "keep a named bar above sorted bars (repeatable)")
	cmd.Flags().StringArrayVar(&pins.Bottom, "pin-bottom", nil, "keep a named bar below sorted bars (repeatable)")
	cmd.Flags().StringVar((*string)(by), "bar-sort", string(config.SortIndex), "bar display order (index, name, newest-first, oldest-first)")
}

func NewRootCommand(run func(config.Config) error) *cobra.Command {
	cmd := rendererCommand(run)
	preview, check := rendererCommand(run), rendererCommand(run)
	preview.Use, preview.Short = "preview", "preview the final display without starting hooks"
	check.Use, check.Short = "check", "validate configuration and event lines without side effects"
	cmd.AddCommand(preview, check, newSendCommand(), newTmuxStartCommand(), newStatusCommand(), newCloseCommand())
	return cmd
}

func rendererCommand(run func(config.Config) error) *cobra.Command {
	cfg := config.Config{
		InputMode:       config.InputModeAuto,
		Format:          "%p %{percent} %{phase}",
		Style:           config.StyleGradientGranular,
		BackgroundStyle: config.BackgroundStyleSpace,
		ColorMode:       config.ColorModeAuto,
		GradientStart:   "#ffffff",
		GradientEnd:     "#0087ff",
		FPS:             60,
		Lerp:            0.18,
	}

	backgroundRune := ""
	var bars []string
	var file string
	var tmuxResize bool
	width := "0"

	cmd := &cobra.Command{
		Use:           "progress-bar-3000",
		Short:         "render progress bars from flags, configuration or streamed input",
		Version:       currentVersion(),
		Args:          cobra.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			switch cmd.Name() {
			case "check", "preview":
				if cmd.Flags().Changed("output") {
					return fmt.Errorf("--output cannot be combined with %s", cmd.Name())
				}
				cfg.Output = cmd.Name()
				if cfg.Output == "check" {
					cfg.Strict = true
				}
				if cfg.PreviewWidth <= 0 {
					return fmt.Errorf("--columns must be positive")
				}
			default:
				if cfg.Output != "tty" && cfg.Output != "plain" && cfg.Output != "json" {
					return fmt.Errorf("--output must be tty, plain or json")
				}
			}
			doc, err := loadDocument(cmd, file, &bars)
			if err != nil {
				return err
			}
			cfg.Initial, cfg.Defaults = doc.initial, doc.defaults
			cfg.ExplicitFormat = cmd.Flags().Changed("format")

			cfg.Bars, err = config.ParseBars(bars)
			if err != nil {
				return err
			}
			if len(cfg.Bars) > 0 && !cmd.Flags().Changed("width") {
				width = "full"
			}
			if len(cfg.Bars) > 0 && !cmd.Flags().Changed("format") {
				cfg.Format = config.NamedFormat
			}
			cfg.TintAnimation, err = config.ParseTintAnimations(string(cfg.TintAnimation))
			if err != nil {
				return err
			}
			cfg.Width, cfg.WidthFull, err = config.ParseWidth(width)
			if err != nil {
				return err
			}

			if cmd.Flags().Changed("bg-char") && utf8.RuneCountInString(backgroundRune) != 1 {
				return fmt.Errorf("--bg-char must be exactly one rune")
			}

			if backgroundRune != "" {
				cfg.BackgroundRune = []rune(backgroundRune)[0]
			}

			if cfg.Output == "check" {
				cfg.Strict = true
			}
			if cfg.SocketPath != "" && (cfg.Output != "tty" || cfg.InputMode == config.InputModeLiteral) {
				return fmt.Errorf("socket input requires terminal output and a protocol-aware input mode")
			}
			for _, colour := range []string{cfg.GradientStart, cfg.GradientEnd} {
				if _, err := render.ParseHexColor(colour); err != nil {
					return fmt.Errorf("invalid gradient colour %q: %w", colour, err)
				}
			}
			if err := cfg.Validate(); err != nil {
				return err
			}

			if tmuxResize {
				cfg.ResizePane = resizeOwnedPane
				// Only remove an empty directory belonging to this tmux-start socket.
				if dir := filepath.Dir(cfg.SocketPath); filepath.Dir(dir) == "/tmp" && strings.HasPrefix(filepath.Base(dir), "pb-") && filepath.Base(cfg.SocketPath) == "p.sock" {
					defer func() { _ = os.Remove(dir) }()
				}
			}
			if len(cfg.Initial) > 0 || cfg.Defaults != "" {
				if _, err := app.Prepare(cfg); err != nil {
					return err
				}
			}
			return run(cfg)
		},
	}

	cmd.Flags().StringVar(&cfg.Output, "output", "tty", "terminal display or final summary (tty, plain, json)")
	cmd.Flags().IntVar(&cfg.PreviewWidth, "columns", 80, "preview width in terminal columns")
	cmd.Flags().BoolVar(&cfg.ToStderr, "stderr", false, "write the display or report to stderr")
	cmd.Flags().StringVar(&file, "config", "", "JSON startup configuration")
	cmd.Flags().DurationVar(&cfg.Linger, "linger", 0, "wait before automatic pane closure")
	cmd.Flags().BoolVar(&cfg.AutoClose, "tmux-auto-close", false, "exit the owned renderer on completion")
	_ = cmd.Flags().MarkHidden("tmux-auto-close")
	cmd.Flags().IntVar(&cfg.Total, "total", cfg.Total, "total steps")
	cmd.Flags().BoolVar(&tmuxResize, "tmux-resize", false, "resize the renderer's own tmux pane when bars change")
	_ = cmd.Flags().MarkHidden("tmux-resize")
	cmd.Flags().StringArrayVar(&bars, "bar", nil, "named bar with optional phases, e.g. api=build,test (repeatable)")
	addBarOrderFlags(cmd, &cfg.BarSort, &cfg.BarPins)
	cmd.Flags().IntVar(&cfg.MaxRows, "max-rows", 0, "maximum display height (0 for unlimited)")
	cmd.Flags().DurationVar(&cfg.StaleAfter, "stale-after", 0, "mark estimates stale after this much inactivity")
	cmd.Flags().BoolVar(&cfg.Indeterminate, "indeterminate", false, "show activity while the total is unknown")
	cmd.Flags().BoolVar(&cfg.ReducedMotion, "reduced-motion", false, "disable animations and smoothing")
	cmd.Flags().BoolVar(&cfg.HideEmpty, "hide-empty", false, "hide blank detail rows")
	cmd.Flags().BoolVar(&cfg.Strict, "strict", false, "reject misplaced event fields and unknown template names")
	cmd.Flags().Float64Var(&cfg.Current, "current", cfg.Current, "current progress value")
	cmd.Flags().StringVar((*string)(&cfg.InputMode), "input-mode", string(cfg.InputMode), "input mode")
	cmd.Flags().StringVar(&cfg.Format, "format", cfg.Format, "row template, e.g. '%p %{percent:2:7}' for two decimal places in at least seven columns")
	cmd.Flags().StringVar((*string)(&cfg.Style), "style", string(cfg.Style), "render style")
	cmd.Flags().StringVar((*string)(&cfg.BackgroundStyle), "bg-style", string(cfg.BackgroundStyle), "background style")
	cmd.Flags().StringVar(&backgroundRune, "bg-char", backgroundRune, "background character")
	cmd.Flags().StringVar((*string)(&cfg.ColorMode), "color-mode", string(cfg.ColorMode), "color mode")
	cmd.Flags().StringVar(&cfg.GradientStart, "gradient-start", cfg.GradientStart, "gradient start color")
	cmd.Flags().StringVar(&cfg.GradientEnd, "gradient-end", cfg.GradientEnd, "gradient end color")
	cmd.Flags().StringVar(&cfg.PhaseFile, "phase-file", cfg.PhaseFile, "phase plan file (text names or json with optional subphases)")
	cmd.Flags().StringVar(&cfg.Phase, "phase", cfg.Phase, "phase label")
	cmd.Flags().StringVar(&cfg.SocketPath, "socket-path", cfg.SocketPath, "unix socket path")
	cmd.Flags().StringVar(&cfg.OnStart, "on-start", cfg.OnStart, "shell command to run once when the renderer starts")
	cmd.Flags().StringVar(&cfg.OnComplete, "on-complete", cfg.OnComplete, "shell command to run once at 100% (reset re-arms it)")
	cmd.Flags().StringVar(&cfg.CompleteOn, "complete-on", "", "bar that triggers completion (default all bars)")
	cmd.Flags().StringVar(&width, "width", width, "bar width: full fits the viewport including other text; 0 = 90% of terminal width; positive integer = fixed columns")
	cmd.Flags().StringVar(&cfg.Detail, "detail", cfg.Detail, "show extra line(s) below the bar: comma-separated list of label, phase, value, or all (bare --detail = all)")
	cmd.Flags().Lookup("detail").NoOptDefVal = config.DetailAll
	cmd.Flags().StringArrayVar(&cfg.DetailFormats, "detail-format", cfg.DetailFormats, "additional detail row rendered from a format-string template (repeatable; same tokens as --format)")
	cmd.Flags().BoolVar(&cfg.ClearOnExit, "clear-on-exit", cfg.ClearOnExit, "erase the bar after completion instead of leaving it on screen")
	cmd.Flags().IntVar(&cfg.FPS, "fps", cfg.FPS, "frames per second")
	cmd.Flags().Float64Var(&cfg.Lerp, "lerp", cfg.Lerp, "lerp factor")
	cmd.Flags().StringVar((*string)(&cfg.TintAnimation), "tint-animation", string(cfg.TintAnimation), "comma-separated animations: pulse, shimmer, cycle, interference, edge-glow, milestone-ripple (omit for none)")
	cmd.Flags().BoolVar(&cfg.ASCII, "ascii", cfg.ASCII, "use ascii characters")
	cmd.SetVersionTemplate("{{.Name}} {{.Version}}\n")

	return cmd
}
