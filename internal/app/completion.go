package app

import (
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
)

// completionHooks owns shell processes independently of Bubble Tea commands so
// a final input event followed immediately by EOF cannot discard the hook.
// start is called only by the model's event loop; wait is called after it stops.
type completionHooks struct {
	output  io.Writer
	pending sync.WaitGroup
	tail    <-chan struct{}
	err     error
}

func (h *completionHooks) start(command string) {
	h.startNamed("completion", command)
}

// startNamed queues command behind every earlier hook, so a startup hook
// always finishes before the first completion hook begins.
func (h *completionHooks) startNamed(name, command string) {
	previous := h.tail
	done := make(chan struct{})
	h.tail = done
	h.pending.Add(1)
	go func() {
		defer h.pending.Done()
		defer close(done)
		if previous != nil {
			<-previous
		}
		// security: the explicitly configured hook is shell code. Never expand
		// labels, metadata, or format tokens into it. Stdin stays disconnected.
		cmd := exec.Command("/bin/sh", "-c", command)
		cmd.Stdout = h.output
		cmd.Stderr = h.output
		if err := cmd.Run(); err != nil {
			h.err = errors.Join(h.err, fmt.Errorf("%s hook failed: %w", name, err))
		}
	}()
}

func (h *completionHooks) wait() error {
	h.pending.Wait()
	return h.err
}

// runStartHook queues --on-start once, before any input event is applied.
func (m *Model) runStartHook() {
	if strings.TrimSpace(m.cfg.OnStart) != "" {
		m.hooks.startNamed("start", m.cfg.OnStart)
	}
}

func (m *Model) runCompletionHook() {
	if command := m.takeCompletionCommand(); command != "" {
		m.hooks.start(command)
	}
}

func (m *Model) takeCompletionCommand() string {
	if m.completionFired || strings.TrimSpace(m.cfg.OnComplete) == "" || len(m.bars) == 0 {
		return ""
	}
	for i := range m.bars {
		b := &m.bars[i]
		if m.cfg.CompleteOn != "" && b.name != m.cfg.CompleteOn {
			continue
		}
		total := b.state.EffectiveTotal()
		if total <= 0 || !(b.state.Value >= float64(total)) {
			return ""
		}
	}
	m.completionFired = true
	return m.cfg.OnComplete
}
