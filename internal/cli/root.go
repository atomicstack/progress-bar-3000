package cli

import (
	"fmt"
	"os"
	"unicode/utf8"

	"progress-bar-3000/internal/app"
	"progress-bar-3000/internal/config"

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
	var tmuxResize bool
	width := "0"

	cmd := &cobra.Command{
		Use:           "progress-bar-3000",
		Short:         "Render a terminal progress bar from flags or streamed input.",
		Version:       currentVersion(),
		Args:          cobra.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			var err error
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

			if err := cfg.Validate(); err != nil {
				return err
			}

			if tmuxResize {
				cfg.ResizePane = resizeOwnedPane
			}
			return run(cfg)
		},
	}

	cmd.Flags().IntVar(&cfg.Total, "total", cfg.Total, "total steps")
	cmd.Flags().BoolVar(&tmuxResize, "tmux-resize", false, "resize the renderer's own tmux pane when bars change")
	_ = cmd.Flags().MarkHidden("tmux-resize")
	cmd.Flags().StringArrayVar(&bars, "bar", nil, "named bar with optional phases, e.g. api=build,test (repeatable)")
	addBarOrderFlags(cmd, &cfg.BarSort, &cfg.BarPins)
	cmd.Flags().IntVar(&cfg.Current, "current", cfg.Current, "current progress value")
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
	cmd.AddCommand(newSendCommand(), newTmuxStartCommand())

	return cmd
}
