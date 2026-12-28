package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"progress-bar-3000/internal/config"
	"progress-bar-3000/internal/input"
)

func controlSocket(t *testing.T, emit func(input.Request) error) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "pb3-controls-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	path := filepath.Join(dir, "s.sock")
	source, err := input.NewUnixSocketSource(path)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- source.(input.RequestSource).RunRequests(t.Context(), emit) }()
	t.Cleanup(func() {
		_ = source.Close()
		if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
			t.Error(err)
		}
	})
	return path
}

func runControl(t *testing.T, path string, args ...string) (string, error) {
	t.Helper()
	cmd := NewRootCommand(func(config.Config) error { return errors.New("unexpected renderer startup") })
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetArgs(append(args, "--socket-path", path))
	err := cmd.Execute()
	return out.String(), err
}

func TestStatusCommand(t *testing.T) {
	const snapshot = `{"bars":[{"name":"run","value":1.5,"total":3,"status":"running","generation":2}],"complete_on":"run","bar_sort":"name"}`
	path := controlSocket(t, func(r input.Request) error {
		if !r.Status || r.ReplyStatus == nil || len(r.Lines) != 0 {
			return errors.New("unexpected mutation")
		}
		switch r.StatusBar {
		case "missing":
			return r.ReplyStatus(nil, errors.New("unknown bar"))
		case "", "run":
			return r.ReplyStatus([]byte(snapshot), nil)
		default:
			return errors.New("unexpected selector")
		}
	})
	got, err := runControl(t, path, "status", "--json", "--bar", "run")
	if err != nil || got != snapshot+"\n" {
		t.Fatalf("status --json = %q, %v", got, err)
	}
	got, err = runControl(t, path, "status")
	if err != nil || got != "run 1.5/3 running generation=2\n" {
		t.Fatalf("status = %q, %v", got, err)
	}
	got, err = runControl(t, path, "status", "--bar", "missing")
	if err == nil || !strings.Contains(err.Error(), "unknown bar") || got != "" {
		t.Fatalf("missing bar = %q, %v", got, err)
	}
}

func TestCloseCommand(t *testing.T) {
	path := controlSocket(t, func(r input.Request) error {
		if len(r.Lines) != 1 || r.Lines[0] != "@close" || r.Reply == nil {
			return errors.New("expected acknowledged @close")
		}
		return r.Reply(nil)
	})
	if got, err := runControl(t, path, "close"); err != nil || got != "" {
		t.Fatalf("close = %q, %v", got, err)
	}
}

func TestSendRequestID(t *testing.T) {
	applied := make(chan string, 3)
	path := controlSocket(t, func(r input.Request) error {
		applied <- r.Lines[0]
		return r.Reply(nil)
	})
	for range 2 {
		if got, err := runControl(t, path, "send", "--request-id", "work.1", "--bar", "api", "@tick"); err != nil || got != "" {
			t.Fatalf("send = %q, %v", got, err)
		}
	}
	if _, err := runControl(t, path, "send", "--request-id", "work.1", "--bar", "db", "@tick"); err == nil {
		t.Fatal("expected conflicting request rejection")
	}
	if len(applied) != 1 || <-applied != "@bar api @tick" {
		t.Fatal("retry did not apply exactly once to api")
	}
	for _, id := range []string{"", " ", "line\nbreak", strings.Repeat("x", 129)} {
		if _, err := runControl(t, path, "send", "--request-id", id, "@tick"); err == nil || !strings.Contains(err.Error(), "request") {
			t.Fatalf("request id %q: %v", id, err)
		}
	}
}

func TestMissingControlSocketReportsGone(t *testing.T) {
	for _, name := range []string{"status", "close"} {
		_, err := runControl(t, "/tmp/pb3-no-such-renderer.sock", name)
		if err == nil || !strings.Contains(err.Error(), "renderer socket does not exist") {
			t.Fatalf("%s on missing socket: %v", name, err)
		}
	}
}
