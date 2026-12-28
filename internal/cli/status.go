package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/spf13/cobra"

	"progress-bar-3000/internal/config"
	"progress-bar-3000/internal/input"
)

func newControlCommand(name, short string, run func(context.Context, *cobra.Command, string) error) *cobra.Command {
	var path string
	var timeout time.Duration
	cmd := &cobra.Command{
		Use: name, Short: short, Args: cobra.NoArgs,
		SilenceUsage: true, SilenceErrors: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if path == "" {
				return fmt.Errorf("--socket-path is required")
			}
			if timeout <= 0 {
				return fmt.Errorf("--timeout must be positive")
			}
			ctx, cancel := context.WithTimeout(cmd.Context(), timeout)
			defer cancel()
			err := run(ctx, cmd, path)
			// The mod can forget a vanished socket. Other failures may be
			// transient, in which case opening a replacement risks two panes.
			if errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("renderer socket does not exist: %w", err)
			}
			return err
		},
	}
	cmd.Flags().StringVar(&path, "socket-path", "", "renderer unix socket path")
	cmd.Flags().DurationVar(&timeout, "timeout", 3*time.Second, "maximum time to connect and receive the reply")
	return cmd
}

func newCloseCommand() *cobra.Command {
	return newControlCommand("close", "close a running renderer", func(ctx context.Context, _ *cobra.Command, path string) error {
		return input.Send(ctx, path, []string{"@close"})
	})
}

func newStatusCommand() *cobra.Command {
	var bar string
	var asJSON bool
	cmd := newControlCommand("status", "inspect a running renderer", func(ctx context.Context, cmd *cobra.Command, path string) error {
		if cmd.Flags().Changed("bar") {
			if err := config.ValidateBarName(bar); err != nil {
				return err
			}
		}
		data, err := input.Status(ctx, path, bar)
		if err != nil {
			return err
		}
		out := cmd.OutOrStdout()
		if asJSON {
			_, err := fmt.Fprintf(out, "%s\n", data)
			return err
		}
		var snapshot struct {
			Bars []struct {
				Name       string  `json:"name"`
				Value      float64 `json:"value"`
				Total      float64 `json:"total"`
				Status     string  `json:"status"`
				Generation uint64  `json:"generation"`
			} `json:"bars"`
		}
		if err := json.Unmarshal(data, &snapshot); err != nil {
			return fmt.Errorf("decode renderer status: %w", err)
		}
		for _, b := range snapshot.Bars {
			if _, err := fmt.Fprintf(out, "%s %g/%g %s generation=%d\n", b.Name, b.Value, b.Total, b.Status, b.Generation); err != nil {
				return err
			}
		}
		return nil
	})
	cmd.Flags().StringVar(&bar, "bar", "", "inspect one named bar")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the complete JSON snapshot")
	return cmd
}
