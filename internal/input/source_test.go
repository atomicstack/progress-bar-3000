package input

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestNullSourceReturnsOnContextCancel(t *testing.T) {
	t.Parallel()

	source := NewNullSource()
	ctx, cancel := context.WithCancel(context.Background())

	done := make(chan error, 1)
	go func() {
		done <- source.Run(ctx, func(string) error {
			t.Error("null source must not emit events")
			return nil
		})
	}()

	cancel()

	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Run() error = %v, want context.Canceled", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Run() did not return after ctx cancel")
	}

	if err := source.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
}

func TestUnixSocketSourceRestrictsHookControlToOwner(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "pb3-perms-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	path := filepath.Join(dir, "control.sock")
	source, err := NewUnixSocketSource(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = source.Close() })
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("socket permissions = %o, want 600", info.Mode().Perm())
	}
}

func TestReaderSourceEmitsLines(t *testing.T) {
	t.Parallel()

	source := NewReaderSource(strings.NewReader("alpha\nbeta\n"))

	var mu sync.Mutex
	var got []string
	err := source.Run(context.Background(), func(line string) error {
		mu.Lock()
		got = append(got, line)
		mu.Unlock()
		return nil
	})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}

	want := []string{"alpha", "beta"}
	if len(got) != len(want) {
		t.Fatalf("Run() emitted %d lines, want %d: %#v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("Run()[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestUnixSocketSourceRejectsExistingPath(t *testing.T) {
	t.Parallel()

	path := socketTestPath(t)
	if err := os.WriteFile(path, []byte("occupied"), 0o600); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	_, err := NewUnixSocketSource(path)
	if err == nil {
		t.Fatal("NewUnixSocketSource() error = nil, want error")
	}
	if !errors.Is(err, os.ErrExist) {
		t.Fatalf("NewUnixSocketSource() error = %v, want os.ErrExist", err)
	}
}

func TestUnixSocketSourceCloseConcurrentWithRun(t *testing.T) {
	// Keep the absolute socket path below the platform's Unix socket limit.
	dir, err := os.MkdirTemp("/tmp", "pb3-close-")
	if err != nil {
		t.Fatalf("create socket directory: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	path := filepath.Join(dir, "input.sock")
	source, err := NewUnixSocketSource(path)
	if err != nil {
		t.Fatalf("create socket source: %v", err)
	}
	t.Cleanup(func() { _ = source.Close() })

	start := make(chan struct{})
	runDone := make(chan error, 1)
	closeDone := make(chan error, 1)
	go func() {
		<-start
		runDone <- source.Run(t.Context(), func(string) error { return nil })
	}()
	go func() {
		<-start
		closeDone <- source.Close()
	}()
	close(start)

	select {
	case err := <-closeDone:
		if err != nil {
			t.Fatalf("close socket source: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("close did not finish")
	}
	select {
	case err := <-runDone:
		if err != nil {
			t.Fatalf("run after concurrent close: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("run did not exit after close")
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatalf("socket path remains after close: %v", err)
	}
}

func TestUnixSocketSourceWaitsForReconnect(t *testing.T) {
	dir := t.TempDir()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd() error = %v", err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("Chdir() error = %v", err)
	}
	defer func() {
		if err := os.Chdir(wd); err != nil {
			t.Fatalf("restore Chdir() error = %v", err)
		}
	}()

	path := "input.sock"

	source, err := NewUnixSocketSource(path)
	if err != nil {
		t.Fatalf("NewUnixSocketSource() error = %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	ready := make(chan error, 1)
	got := make(chan string, 2)

	go func() {
		ready <- source.Run(ctx, func(line string) error {
			got <- line
			return nil
		})
	}()

	deadline := time.Now().Add(2 * time.Second)
	for {
		if _, err := os.Stat(path); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("socket path %q was not created in time", path)
		}
		time.Sleep(10 * time.Millisecond)
	}

	writeLine := func(line string) {
		conn, err := net.Dial("unix", path)
		if err != nil {
			t.Fatalf("Dial() error = %v", err)
		}
		if _, err := conn.Write([]byte(line + "\n")); err != nil {
			_ = conn.Close()
			t.Fatalf("Write() error = %v", err)
		}
		if err := conn.Close(); err != nil {
			t.Fatalf("Close() error = %v", err)
		}
	}

	// Independent connections may be read concurrently. Wait until the first
	// raw event has been observed before testing that a reconnect works.
	for _, line := range []string{"alpha", "beta"} {
		writeLine(line)
		select {
		case emitted := <-got:
			if emitted != line {
				t.Fatalf("got %q, want %q", emitted, line)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("timed out waiting for %q", line)
		}
	}

	cancel()
	if err := source.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	select {
	case err := <-ready:
		if err != nil && !errors.Is(err, context.Canceled) {
			t.Fatalf("Run() error = %v, want context.Canceled or nil", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run() did not exit after Close()")
	}

	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("socket path %q still exists after Close()", path)
	}
}

func TestUnixSocketSourceCancelsIdleClient(t *testing.T) {
	dir := t.TempDir()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd() error = %v", err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("Chdir() error = %v", err)
	}
	defer func() {
		if err := os.Chdir(wd); err != nil {
			t.Fatalf("restore Chdir() error = %v", err)
		}
	}()

	path := "input.sock"

	source, err := NewUnixSocketSource(path)
	if err != nil {
		t.Fatalf("NewUnixSocketSource() error = %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- source.Run(ctx, func(string) error { return nil })
	}()

	deadline := time.Now().Add(2 * time.Second)
	for {
		if _, err := os.Stat(path); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("socket path %q was not created in time", path)
		}
		time.Sleep(10 * time.Millisecond)
	}

	conn, err := net.Dial("unix", path)
	if err != nil {
		t.Fatalf("Dial() error = %v", err)
	}
	defer func() {
		_ = conn.Close()
	}()

	cancel()

	select {
	case err := <-done:
		if err != nil && !errors.Is(err, context.Canceled) {
			t.Fatalf("Run() error = %v, want context.Canceled or nil", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run() did not exit after context cancellation")
	}

	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("socket path %q still exists after cancellation", path)
	}
}

func TestOpenStreamAllowsAcknowledgedSendAndCancelsAllClients(t *testing.T) {
	path := socketTestPath(t)
	source, err := NewUnixSocketSource(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = source.Close() }()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	lines := make(chan string, 8)
	done := make(chan error, 1)
	go func() {
		done <- source.Run(ctx, func(line string) error { lines <- line; return nil })
	}()
	expect := func(want string) {
		t.Helper()
		select {
		case got := <-lines:
			if got != want {
				t.Fatalf("got %q, want %q", got, want)
			}
		case <-time.After(time.Second):
			t.Fatalf("timed out waiting for %q", want)
		}
	}
	openStream := func(line string) net.Conn {
		t.Helper()
		conn, err := net.Dial("unix", path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		if _, err := conn.Write([]byte(line + "\n")); err != nil {
			t.Fatal(err)
		}
		expect(line)
		return conn
	}

	first := openStream("@bar a @value 1")
	sendCtx, stopSend := context.WithTimeout(ctx, time.Second)
	defer stopSend()
	if err := Send(sendCtx, path, []string{"@bar b @tick", "@bar b @label work"}); err != nil {
		t.Fatalf("send while a stream was open: %v", err)
	}
	expect("@bar b @tick")
	expect("@bar b @label work")
	second := openStream("@bar c @value 3")
	if _, err := first.Write([]byte("@bar a @tick\n@bar a @tick 2\n")); err != nil {
		t.Fatal(err)
	}
	expect("@bar a @tick")
	expect("@bar a @tick 2")

	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected cancellation, got %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("cancellation did not stop blocked readers")
	}
	for _, conn := range []net.Conn{first, second} {
		_ = conn.SetReadDeadline(time.Now().Add(time.Second))
		if _, err := conn.Read(make([]byte, 1)); err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
			t.Fatalf("stream was not closed on cancellation: %v", err)
		}
	}
}

func TestRawSocketRejectionDoesNotStopRenderer(t *testing.T) {
	path := socketTestPath(t)
	source, err := NewUnixSocketSource(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = source.Close() }()
	rejected := make(chan struct{})
	serveTestSocket(t, func() error {
		return source.(RequestSource).RunRequests(t.Context(), func(r Request) error {
			if r.Lines[0] == "bad event" {
				close(rejected)
				return errors.New("bad event")
			}
			return r.Reply(nil)
		})
	})
	conn, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if _, err := conn.Write([]byte("bad event\n")); err != nil {
		t.Fatal(err)
	}
	select {
	case <-rejected:
	case <-time.After(time.Second):
		t.Fatal("raw event did not reach renderer")
	}
	if err := Send(t.Context(), path, []string{"@tick"}); err != nil {
		t.Fatalf("raw sender stopped the renderer: %v", err)
	}
}

func TestCloseStopsBufferedSocketEvents(t *testing.T) {
	path := socketTestPath(t)
	source, err := NewUnixSocketSource(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = source.Close() }()
	conn, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if _, err := conn.Write([]byte("@tick\n@value 5\n")); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	var emitted []string
	err = source.Run(ctx, func(line string) error {
		emitted = append(emitted, line)
		return source.Close()
	})
	if err != nil || len(emitted) != 1 || emitted[0] != "@tick" {
		t.Fatalf("close emitted %v: %v", emitted, err)
	}
}
