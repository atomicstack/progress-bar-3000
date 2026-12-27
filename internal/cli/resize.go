package cli

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Called only by the renderer launched with exec in the split. Verify both
// the inherited server identity and this renderer's pane PID before resizing.
func resizeOwnedPane(rows int) error {
	socket, server, err := parseTmuxEnvironment(os.Getenv("TMUX"))
	if err != nil {
		return err
	}
	pane := os.Getenv("TMUX_PANE")
	if !validTmuxID(pane, '%') {
		return fmt.Errorf("invalid TMUX_PANE for resize")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	height := func() (int, error) {
		result, err := runTmux(ctx, "-S", socket, "display-message", "-p", "-t", pane, "#{pid} #{pane_id} #{pane_pid} #{pane_height}")
		if err != nil {
			return 0, err
		}
		fields := strings.Fields(result)
		if len(fields) != 4 || fields[0] != server || fields[1] != pane || fields[2] != strconv.Itoa(os.Getpid()) {
			return 0, fmt.Errorf("cannot verify renderer ownership of tmux pane %s", pane)
		}
		return strconv.Atoi(fields[3])
	}
	previous, err := height()
	if err != nil || previous == rows {
		return err
	}
	resize := func(n int) error {
		_, err := runTmux(ctx, "-S", socket, "resize-pane", "-t", pane, "-y", strconv.Itoa(n))
		return err
	}
	if err := resize(rows); err != nil {
		return fmt.Errorf("resize progress pane: %w", err)
	}
	actual, err := height()
	if err != nil {
		return err
	}
	if actual != rows {
		if err := resize(previous); err != nil {
			return fmt.Errorf("cannot fit %d rows and restore failed: %w", rows, err)
		}
		return fmt.Errorf("tmux pane cannot fit %d rows", rows)
	}
	return nil
}
