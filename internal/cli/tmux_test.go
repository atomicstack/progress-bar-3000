package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"progress-bar-3000/internal/config"
)

func TestTmuxStartMissingEnvironment(t *testing.T) {
	t.Setenv("TMUX", "")
	t.Setenv("TMUX_PANE", "")
	cmd := NewRootCommand(func(config.Config) error { t.Fatal("renderer invoked"); return nil })
	cmd.SetArgs([]string{"tmux-start", "--phases", "build,verify"})
	err := cmd.Execute()
	if err == nil || !strings.Contains(err.Error(), "tmux-start requires TMUX and TMUX_PANE") {
		t.Fatalf("got %v, want missing tmux environment error", err)
	}
}

func TestTmuxStartRejectsStaleServerEvenWhenPaneExists(t *testing.T) {
	f := newFakeTmux(t)
	deps := f.dependencies()
	getenv := deps.getenv
	deps.getenv = func(key string) string {
		if key == "TMUX" {
			return "/tmp/test-server,123,5"
		}
		return getenv(key)
	}
	run := deps.run
	deps.run = func(ctx context.Context, args ...string) (string, error) {
		if slices.Contains(args, "#{pid}") {
			return "456\n", nil
		}
		return run(ctx, args...)
	}
	cmd := newTmuxStartCommandWith(deps)
	cmd.SetOut(io.Discard)
	cmd.SetArgs([]string{"--phases", "inspect,verify"})
	err := cmd.Execute()
	if err == nil || !strings.Contains(err.Error(), "stale TMUX") {
		t.Fatalf("got %v, want stale server rejection even with a valid pane", err)
	}
	if f.command("split-window") != nil {
		t.Fatal("created a pane on a replacement server")
	}
}

func TestTmuxStartPinsEveryCommandToEnvironmentSocket(t *testing.T) {
	f := newFakeTmux(t)
	deps := f.dependencies()
	getenv := deps.getenv
	const socket = "/tmp/nondefault,server's socket"
	deps.getenv = func(key string) string {
		if key == "TMUX" {
			return socket + ",123,5"
		}
		return getenv(key)
	}
	run := deps.run
	deps.run = func(ctx context.Context, args ...string) (string, error) {
		if len(args) < 3 || args[0] != "-S" || args[1] != socket {
			t.Fatalf("tmux command is not pinned to the environment socket: %#v", args)
		}
		if slices.Contains(args, "#{pid}") {
			return "123\n", nil
		}
		return run(ctx, args[2:]...)
	}
	cmd := newTmuxStartCommandWith(deps)
	cmd.SetOut(io.Discard)
	cmd.SetArgs([]string{"--phases", "inspect,verify"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if len(f.events) == 0 || strings.Contains(strings.Join(f.events, " "), "kill-pane") {
		t.Fatal("cleanup should exit the renderer directly")
	}
}

func TestTmuxStartRejectsMalformedServerContext(t *testing.T) {
	for _, value := range []string{"garbage", "/tmp/test", ",123,5", "relative,123,5", "/tmp/test,no,5", "/tmp/test,0,5", "/tmp/test,123,no"} {
		t.Run(value, func(t *testing.T) {
			f := newFakeTmux(t)
			deps := f.dependencies()
			getenv := deps.getenv
			deps.getenv = func(key string) string {
				if key == "TMUX" {
					return value
				}
				return getenv(key)
			}
			cmd := newTmuxStartCommandWith(deps)
			cmd.SetOut(io.Discard)
			cmd.SetArgs([]string{"--phases", "inspect,verify"})
			if err := cmd.Execute(); err == nil {
				t.Fatal("accepted malformed TMUX")
			}
			if len(f.commands) != 0 {
				t.Fatalf("called tmux with invalid server context: %#v", f.commands)
			}
		})
	}
}

func TestTmuxStartStalePaneEnvironment(t *testing.T) {
	for _, reply := range []string{"", "\n", " \t\n"} {
		t.Run(fmt.Sprintf("reply_%q", reply), func(t *testing.T) {
			f := newFakeTmux(t)
			deps := f.dependencies()
			deps.run = func(ctx context.Context, args ...string) (string, error) {
				if slices.Contains(args, "#{pid}") {
					return "123", nil
				}
				f.commands = append(f.commands, args[2:])
				return reply, nil // tmux succeeds with empty output for a missing pane.
			}
			cmd := newTmuxStartCommandWith(deps)
			cmd.SetArgs([]string{"--phases", "inspect,verify"})
			err := cmd.Execute()
			if err == nil {
				t.Fatal("expected stale pane error")
			}
			for _, hint := range []string{"TMUX_PANE=%11", "not found", "stale", "TMUX", "intended live tmux pane"} {
				if !strings.Contains(err.Error(), hint) {
					t.Errorf("error %q lacks recovery hint %q", err, hint)
				}
			}
			want := [][]string{{"display-message", "-p", "-t", "%11", "#{window_id}"}}
			if !reflect.DeepEqual(f.commands, want) {
				t.Fatalf("stale context must stop before any pane mutation: %#v", f.commands)
			}
		})
	}
}

func TestTmuxStartBootstrap(t *testing.T) {
	f := newFakeTmux(t)
	var output bytes.Buffer
	cmd := newTmuxStartCommandWith(f.dependencies())
	cmd.SetOut(&output)
	cmd.SetArgs([]string{"--phases", "build,verify", "--total", "9"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	var got tmuxHandles
	if err := json.Unmarshal(output.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Pane != "%42" || got.Window != "@7" || got.PID != 1234 {
		t.Fatalf("unexpected handles: %+v", got)
	}
	if filepath.Dir(filepath.Dir(got.Socket)) != "/tmp" {
		t.Fatalf("socket not in short private /tmp dir: %s", got.Socket)
	}
	info, err := os.Stat(filepath.Dir(got.Socket))
	if err != nil || info.Mode().Perm() != 0700 {
		t.Fatalf("private directory: %v %v", info, err)
	}
	want := []string{"@set-phases build,verify", "@set-total 9", "@value 0", "@phase-name build"}
	if len(f.events) != 4 || !reflect.DeepEqual(f.events[:4], want) {
		t.Fatalf("events = %#v", f.events)
	}
	split := f.command("split-window")
	if !reflect.DeepEqual(split[:9], []string{"split-window", "-d", "-v", "-l", "2", "-t", "%11", "-P", "-F"}) {
		t.Fatalf("split args = %#v", split)
	}
	renderer := split[len(split)-1]
	for _, token := range []string{"--tmux-auto-close", "exec '/opt/test bin/pb'", "'--width' 'full'", "'--detail-format' '%{phases}'", "'--format' '%p %{percent}'"} {
		if !strings.Contains(renderer, token) {
			t.Errorf("renderer missing %q: %s", token, renderer)
		}
	}
	if slices.Contains(f.command("set-option"), "pane-border-format") {
		t.Fatalf("border format changed without --clear-border-format: %#v", f.command("set-option"))
	}
	if f.command("kill-pane") != nil {
		t.Fatal("successful start killed pane")
	}
}

func TestTmuxStartCustomFormat(t *testing.T) {
	for _, format := range []string{"%p %{percent:2:7}", "%p item's rate %{rate:1}"} {
		t.Run(format, func(t *testing.T) {
			f := newFakeTmux(t)
			deps := f.dependencies()
			run := deps.run
			deps.run = func(ctx context.Context, args ...string) (string, error) {
				if slices.Contains(args, "capture-pane") && strings.Contains(format, "rate") {
					return "item's rate 0.0/s\nbuild • verify\n", nil
				}
				return run(ctx, args...)
			}
			cmd := newTmuxStartCommandWith(deps)
			cmd.SetOut(io.Discard)
			cmd.SetArgs([]string{"--phases", "build,verify", "--format", format, "--timeout", "500ms"})
			if err := cmd.Execute(); err != nil {
				t.Fatal(err)
			}
			split := f.command("split-window")
			if !strings.Contains(split[len(split)-1], "'--format' "+shellQuote(format)) {
				t.Fatalf("missing quoted format in %q", split)
			}
		})
	}
}

func TestNamedBarsTmux(t *testing.T) {
	for _, tc := range []struct {
		detail string
		height string
		frame  string
	}{
		{"%{phases}", "4", "api 0%\nbuild\nweb 0%\ndeploy\n"},
		{"", "2", "api 0%\nweb 0%\n"},
	} {
		f := newFakeTmux(t)
		deps := f.dependencies()
		run := deps.run
		deps.run = func(ctx context.Context, args ...string) (string, error) {
			if slices.Contains(args, "#{pane_height}") {
				return tc.height, nil
			}
			if slices.Contains(args, "capture-pane") {
				return tc.frame, nil
			}
			return run(ctx, args...)
		}
		cmd := newTmuxStartCommandWith(deps)
		cmd.SetOut(io.Discard)
		cmd.SetArgs([]string{"--bar", "api=build,test", "--bar", "web=deploy", "--complete-on", "api", "--format", "%{bar} %p %{percent}", "--detail-format", tc.detail, "--timeout", "500ms"})
		if err := cmd.Execute(); err != nil {
			t.Fatal(err)
		}
		split := f.command("split-window")
		if split[4] != tc.height || !strings.Contains(split[len(split)-1], "'--bar' 'web=deploy'") || !strings.Contains(split[len(split)-1], "'--complete-on' 'api'") {
			t.Fatalf("split: %q", split)
		}
	}
}

func TestTmuxStartClearBorderFormat(t *testing.T) {
	f := newFakeTmux(t)
	cmd := newTmuxStartCommandWith(f.dependencies())
	cmd.SetOut(io.Discard)
	cmd.SetArgs([]string{"--phases", "build,verify", "--clear-border-format"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(f.command("set-option"), []string{"set-option", "-p", "-t", "%42", "pane-border-format", ""}) {
		t.Fatalf("wrong border args: %#v", f.command("set-option"))
	}
}

func TestTmuxStartFailureRollsBackOwnedResources(t *testing.T) {
	for _, stage := range []string{"wrong window", "missing socket", "send", "wrong height", "missing detail", "output"} {
		t.Run(stage, func(t *testing.T) {
			f := newFakeTmux(t)
			f.failure = stage
			cmd := newTmuxStartCommandWith(f.dependencies())
			cmd.SetOut(io.Discard)
			if stage == "output" {
				cmd.SetOut(failingWriter{})
			}
			cmd.SetArgs([]string{"--phases", "build,verify", "--timeout", "100ms"})
			if err := cmd.Execute(); err == nil {
				t.Fatal("expected startup failure")
			}
			if !reflect.DeepEqual(f.command("kill-pane"), []string{"kill-pane", "-t", "%42"}) {
				t.Fatalf("rollback did not target owned pane: %#v", f.commands)
			}
			if _, err := os.Stat(filepath.Dir(f.socket)); !os.IsNotExist(err) {
				t.Fatalf("private directory leaked: %v", err)
			}
		})
	}
}

func TestTmuxStartValidationBeforeSplitting(t *testing.T) {
	for _, args := range [][]string{
		{}, {"--phases", ""}, {"--phases", "build,,verify"}, {"--phases", "build\n@value 1"},
		{"--phases", "build", "--total", "0"}, {"--phases", "build", "--total", "-1"},
		{"--phases", "build", "--width", "wide"}, {"--phases", "build", "--output", "yaml"},
		{"--phases", "build", "--timeout", "0s"},
		{"--phases", "build", "--format", "  "},
		{"--phases", "build", "--format", "%p\n%{percent:2}"},
		{"--phases", "build", "--format", "%p %{percent:x}"},
		{"--phases", "build,\ntest"},
		{"--bar", "run=build,\ntest"},
		{"--bar", "api=test", "--bar", "api=deploy"},
		{"--bar", "api=test", "--complete-on", "worker"},
		{"--bar", "api=test", "--phases", "other"},
		{"--bar", "api=test", "--detail-format", "%{label}\nfoo"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			f := newFakeTmux(t)
			cmd := newTmuxStartCommandWith(f.dependencies())
			cmd.SetArgs(args)
			if err := cmd.Execute(); err == nil {
				t.Fatal("expected validation error")
			}
			if len(f.commands) != 0 {
				t.Fatalf("tmux invoked before validation: %#v", f.commands)
			}
		})
	}
}

func TestTmuxStartShellOutputAndNoAutoClose(t *testing.T) {
	f := newFakeTmux(t)
	var output bytes.Buffer
	cmd := newTmuxStartCommandWith(f.dependencies())
	cmd.SetOut(&output)
	cmd.SetArgs([]string{"--phases", "build,verify", "--output", "shell", "--auto-close=false"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if len(f.events) != 4 {
		t.Fatalf("unexpected hook: %#v", f.events)
	}
	for _, line := range []string{"PB_PANE='%42'", "PB_PID='1234'", "PB_WINDOW='@7'", "PB_SOCK=" + shellQuote(f.socket)} {
		if !strings.Contains(output.String(), line+"\n") {
			t.Errorf("output missing %q: %s", line, output.String())
		}
	}
	if f.events[1] != "@set-total 0" {
		t.Fatalf("default total = %s", f.events[1])
	}
}

func TestShellQuoteRoundTrip(t *testing.T) {
	for _, value := range []string{"", "simple", "a'b", "$(touch never); `echo unsafe`\n spaced ", "a\"b"} {
		out, err := exec.Command("/bin/sh", "-c", "printf '%s' "+shellQuote(value)).Output()
		if err != nil || string(out) != value {
			t.Fatalf("quote %q: got %q, %v", value, out, err)
		}
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("output failed") }

type fakeTmux struct {
	t        *testing.T
	commands [][]string
	events   []string
	socket   string
	failure  string
}

func newFakeTmux(t *testing.T) *fakeTmux {
	t.Helper()
	return &fakeTmux{t: t}
}

func (f *fakeTmux) command(name string) []string {
	for _, cmd := range f.commands {
		if cmd[0] == name {
			return cmd
		}
	}
	return nil
}

func (f *fakeTmux) dependencies() tmuxDependencies {
	return tmuxDependencies{
		getenv: func(key string) string {
			if key == "TMUX_PANE" {
				return "%11"
			}
			return "/tmp/tmux/session,123,5"
		},
		executable: func() (string, error) { return "/opt/test bin/pb", nil },
		send: func(ctx context.Context, path string, lines []string) error {
			f.events = append(f.events, lines...)
			if f.failure == "send" {
				return errors.New("ack failed")
			}
			return nil
		},
		run: func(ctx context.Context, args ...string) (string, error) {
			if args[0] == "-S" {
				args = args[2:]
			}
			if slices.Contains(args, "#{pid}") {
				return "123", nil
			}
			f.commands = append(f.commands, append([]string(nil), args...))
			switch args[0] {
			case "display-message":
				if slices.Contains(args, "#{pane_height}") {
					if f.failure == "wrong height" {
						return "3", nil
					}
					return "2", nil
				}
				return "@7", nil
			case "split-window":
				matches := regexp.MustCompile(`'--socket-path' '([^']+)'`).FindStringSubmatch(args[len(args)-1])
				if len(matches) != 2 {
					f.t.Fatalf("missing socket argument: %#v", args)
				}
				f.socket = matches[1]
				f.t.Cleanup(func() { _ = os.RemoveAll(filepath.Dir(f.socket)) })
				if f.failure != "missing socket" {
					listener, err := net.Listen("unix", f.socket)
					if err != nil {
						f.t.Fatal(err)
					}
					f.t.Cleanup(func() { _ = listener.Close() })
				}
				if f.failure == "wrong window" {
					return "%42\t1234\t@8\n", nil
				}
				return "%42\t1234\t@7\n", nil
			case "capture-pane":
				if f.failure == "missing detail" {
					return "0%\n\n", nil
				}
				return "bar 0%\nbuild • verify\n", nil
			}
			return "", nil
		},
	}
}

func TestTmuxStartRecoversPaneWhenSplitReplyIsLost(t *testing.T) {
	for _, reply := range []string{"", "%", "%4", "%42\t1234\t@7\n"} {
		t.Run("reply_"+reply, func(t *testing.T) {
			f := newFakeTmux(t)
			deps := f.dependencies()
			run := deps.run
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			renderer := ""
			deps.run = func(ctx context.Context, args ...string) (string, error) {
				if args[0] == "-S" {
					args = args[2:]
				}
				if args[0] == "list-panes" {
					f.commands = append(f.commands, args)
					if ctx.Err() != nil {
						t.Fatal("recovery inherited canceled context")
					}
					return "%11\t11\t" + renderer + "\n" +
						"%20\t20\tunrelated user command\n" +
						"bad-id\t22\t" + renderer + "\n" +
						"%23\t0\t" + renderer + "\n" +
						"%24\tinvalid\t" + renderer + "\n" +
						"%42\t1234\t" + renderer + "\n", nil
				}
				output, err := run(ctx, args...)
				if args[0] == "split-window" {
					renderer = args[len(args)-1]
					cancel()
					return reply, context.Canceled
				}
				return output, err
			}
			cmd := newTmuxStartCommandWith(deps)
			cmd.SetContext(ctx)
			cmd.SetArgs([]string{"--phases", "build,verify"})
			if err := cmd.Execute(); !errors.Is(err, context.Canceled) {
				t.Fatalf("got %v, want split cancellation", err)
			}
			if !reflect.DeepEqual(f.command("list-panes"), []string{"list-panes", "-t", "@7", "-F", "#{pane_id}\t#{pane_pid}\t#{pane_start_command}"}) {
				t.Fatalf("recovery did not inspect the original window: %#v", f.command("list-panes"))
			}
			kills := 0
			for _, command := range f.commands {
				if command[0] != "kill-pane" {
					continue
				}
				kills++
				if !reflect.DeepEqual(command, []string{"kill-pane", "-t", "%42"}) {
					t.Fatalf("killed unrelated pane: %#v", command)
				}
			}
			if kills != 1 {
				t.Fatalf("killed %d panes; want exactly one owned pane", kills)
			}
			if _, err := os.Stat(filepath.Dir(f.socket)); !os.IsNotExist(err) {
				t.Fatalf("private socket directory leaked: %v", err)
			}
		})
	}
}

func TestTmuxPreservesImplicitTotal(t *testing.T) {
	f := newFakeTmux(t)
	cmd := newTmuxStartCommandWith(f.dependencies())
	cmd.SetOut(io.Discard)
	cmd.SetArgs([]string{"--phases", "build,verify"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(f.events, "@set-total 2") {
		t.Fatal("a derived total was frozen at startup")
	}
}

func TestTmuxOwnedPaneExitsWithRenderer(t *testing.T) {
	f := newFakeTmux(t)
	cmd := newTmuxStartCommandWith(f.dependencies())
	cmd.SetOut(io.Discard)
	cmd.SetArgs([]string{"--phases", "build,verify"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.command("set-option"), []string{"set-option", "-p", "-t", "%42", "remain-on-exit", "off"}) {
		t.Fatal("owned pane may persist after renderer exits")
	}
}
