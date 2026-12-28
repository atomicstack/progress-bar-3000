package app

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"

	"progress-bar-3000/internal/config"
	"progress-bar-3000/internal/input"
)

type batchMsg struct {
	Events []input.Event
	Reply  func(error) error
	Done   chan struct{}
	Now    time.Time
}

func applyRequest(ctx context.Context, cfg config.Config, request input.Request, send func(tea.Msg)) error {
	if request.Status {
		done := make(chan struct{})
		send(statusMsg{bar: request.StatusBar, reply: request.ReplyStatus, done: done})
		select {
		case <-done:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	parse := input.ParseLine
	if cfg.Strict {
		parse = input.ParseLineStrict
	}
	events := make([]input.Event, 0, len(request.Lines))
	for _, line := range request.Lines {
		evt, err := parse(cfg.InputMode, line)
		if err != nil {
			return err
		}
		if evt.Kind != "" {
			events = append(events, evt)
		}
	}
	if request.Reply == nil {
		for _, evt := range events {
			send(eventMsg{Event: evt, Now: now()})
		}
		return nil
	}
	done := make(chan struct{})
	send(batchMsg{Events: events, Reply: request.Reply, Done: done, Now: now()})
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
