package input

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"progress-bar-3000/internal/config"
)

func socketTestPath(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "pb3-ack-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return filepath.Join(dir, "s.sock")
}

func TestSendRequiresValidAcknowledgement(t *testing.T) {
	for _, tc := range []struct {
		name, reply string
		ok          bool
	}{
		{"valid", `{"protocol":"progress-bar-3000/send-v1","ok":true,"count":1}`, true},
		{"negative", `{"protocol":"progress-bar-3000/send-v1","ok":false,"error":"bad event"}`, false},
		{"missing", "", false},
		{"wrong count", `{"protocol":"progress-bar-3000/send-v1","ok":true,"count":2}`, false},
		{"wrong protocol", `{"protocol":"other","ok":true,"count":1}`, false},
		{"garbage", "ok", false},
		{"contradictory", `{"protocol":"progress-bar-3000/send-v1","ok":true,"count":1,"error":"bad"}`, false},
		{"trailing json", `{"protocol":"progress-bar-3000/send-v1","ok":true,"count":1}{}`, false},
		{"stalled", "stall", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := socketTestPath(t)
			listener, err := net.Listen("unix", path)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = listener.Close() }()
			done := make(chan struct{})
			go func() {
				defer close(done)
				conn, err := listener.Accept()
				if err != nil {
					return
				}
				defer func() { _ = conn.Close() }()
				_, _ = bufio.NewReader(conn).ReadString('\n')
				if tc.reply == "stall" {
					_, _ = io.Copy(io.Discard, conn)
				} else if tc.reply != "" {
					_, _ = io.WriteString(conn, tc.reply+"\n")
				}
			}()
			ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
			defer cancel()
			err = Send(ctx, path, []string{"@tick"})
			if (err == nil) != tc.ok {
				t.Fatalf("send error=%v, want success=%v", err, tc.ok)
			}
			select {
			case <-done:
			case <-time.After(time.Second):
				t.Fatal("fake server did not finish")
			}
		})
	}
}

func TestSendRejectsTrailingJSONEvents(t *testing.T) {
	err := Send(t.Context(), "/tmp/pb3-not-running.sock", []string{`{"type":"value","value":1}{"type":"value","value":2}`})
	if err == nil || !strings.Contains(err.Error(), "one json") {
		t.Fatalf("expected local rejection of multiple json objects, got %v", err)
	}
}

func TestOversizedSocketClientDoesNotStopRenderer(t *testing.T) {
	path := socketTestPath(t)
	source, err := NewUnixSocketSource(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = source.Close() }()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- source.Run(ctx, func(string) error { return nil }) }()
	conn, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.SetDeadline(time.Now().Add(time.Second))
	_, _ = io.WriteString(conn, strings.Repeat("x", MaxRequestBytes+2)+"\n")
	_, _ = bufio.NewReader(conn).ReadString('\n')
	_ = conn.Close()
	if err := Send(t.Context(), path, []string{"@value 1"}); err != nil {
		t.Fatalf("oversized client stopped renderer: %v", err)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil && !errors.Is(err, context.Canceled) {
			t.Error(err)
		}
	case <-time.After(time.Second):
		t.Fatal("source did not stop")
	}
}

func TestMalformedFramedClientDoesNotStopRenderer(t *testing.T) {
	path := socketTestPath(t)
	source, err := NewUnixSocketSource(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = source.Close() }()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- source.Run(ctx, func(line string) error { _, err := ParseLine(config.InputModeAuto, line); return err })
	}()
	conn, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.SetDeadline(time.Now().Add(time.Second))
	_, _ = io.WriteString(conn, `{"protocol":"progress-bar-3000/send-v1","events":["@tick"]`+"\n")
	line, err := bufio.NewReader(conn).ReadBytes('\n')
	_ = conn.Close()
	if err != nil || !strings.Contains(string(line), `"ok":false`) {
		t.Fatalf("malformed batch did not receive rejection: %s %v", line, err)
	}
	if err := Send(t.Context(), path, []string{"@value 1"}); err != nil {
		t.Fatalf("malformed client stopped renderer: %v", err)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil && !errors.Is(err, context.Canceled) {
			t.Error(err)
		}
	case <-time.After(time.Second):
		t.Fatal("source did not stop")
	}
}

func TestSocketPathLengthExplainsPlatformLimit(t *testing.T) {
	limit := len(syscall.RawSockaddrUnix{}.Path) - 1
	for _, path := range []string{"/tmp/" + strings.Repeat("x", limit), "/tmp/" + strings.Repeat("é", limit/2+1)} {
		_, err := NewUnixSocketSource(path)
		if err == nil || !strings.Contains(err.Error(), "bytes") || !strings.Contains(err.Error(), "platform limit") || !strings.Contains(err.Error(), "shorter") {
			t.Fatalf("missing actionable path-length error for %d bytes: %v", len(path), err)
		}
	}
}

func TestSocketAcknowledgesVersionedBatchAfterEmission(t *testing.T) {
	path := socketTestPath(t)
	source, err := NewUnixSocketSource(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = source.Close() }()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	emitted := make(chan string, 2)
	done := make(chan error, 1)
	go func() { done <- source.Run(ctx, func(line string) error { emitted <- line; return nil }) }()
	conn, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(time.Second))
	_, err = conn.Write([]byte(`{"protocol":"progress-bar-3000/send-v1","events":["@value 1","@phase-name test"]}` + "\n"))
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.(*net.UnixConn).CloseWrite()
	line, err := bufio.NewReader(conn).ReadBytes('\n')
	if err != nil {
		t.Fatalf("renderer did not acknowledge batch: %v", err)
	}
	var ack struct {
		OK       bool   `json:"ok"`
		Count    int    `json:"count"`
		Protocol string `json:"protocol"`
	}
	if err := json.Unmarshal(line, &ack); err != nil {
		t.Fatal(err)
	}
	if !ack.OK || ack.Count != 2 || ack.Protocol != "progress-bar-3000/send-v1" {
		t.Fatalf("invalid ack: %s", line)
	}
	for _, want := range []string{"@value 1", "@phase-name test"} {
		select {
		case got := <-emitted:
			if got != want {
				t.Fatalf("got %q want %q", got, want)
			}
		default:
			t.Fatal("ack preceded event emission")
		}
	}
	cancel()
	select {
	case err := <-done:
		if err != nil && !errors.Is(err, context.Canceled) {
			t.Error(err)
		}
	case <-time.After(time.Second):
		t.Fatal("source did not stop")
	}
}

func socketRoundTrip(t *testing.T, path, frame string) string {
	t.Helper()
	conn, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(time.Second))
	if _, err := io.WriteString(conn, frame+"\n"); err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	return line
}

func TestRequestIDsReplayWithoutApplyingAgain(t *testing.T) {
	path := socketTestPath(t)
	source, err := NewUnixSocketSource(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = source.Close() }()
	applied := make(chan string, 8)
	serveTestSocket(t, func() error { return source.Run(t.Context(), func(line string) error { applied <- line; return nil }) })

	frame := `{"protocol":"progress-bar-3000/send-v1","request_id":"job.1","events":["@bar api @tick"]}`
	ack := socketRoundTrip(t, path, frame)
	if !strings.Contains(ack, `"ok":true,"count":1`) {
		t.Fatalf("batch rejected: %s", ack)
	}
	if got := socketRoundTrip(t, path, frame); got != ack {
		t.Fatalf("retry got %s, want %s", got, ack)
	}
	if got := socketRoundTrip(t, path, strings.Replace(frame, "api", "web", 1)); !strings.Contains(got, `"ok":false`) || !strings.Contains(got, "request") {
		t.Fatalf("expected conflicting request rejection, got %s", got)
	}
	if got := socketRoundTrip(t, path, strings.Replace(frame, "job.1", "job.2", 1)); got != ack {
		t.Fatalf("expected new request id to work, got %s", got)
	}
	if got := len(applied); got != 2 {
		t.Fatalf("applied %d times, want 2", got)
	}
}

func TestStatusRoutesToApplicationWithoutEvents(t *testing.T) {
	path := socketTestPath(t)
	source, err := NewUnixSocketSource(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = source.Close() }()
	serveTestSocket(t, func() error {
		return source.(RequestSource).RunRequests(t.Context(), func(request Request) error {
			if len(request.Lines) != 0 || request.Reply != nil {
				t.Error("status sent to event handler")
			}
			return os.ErrNotExist
		})
	})
	frame := `{"protocol":"progress-bar-3000/status-v1","bar":"api"}`
	if got := socketRoundTrip(t, path, frame); !strings.Contains(got, os.ErrNotExist.Error()) {
		t.Fatalf("expected application status error, got %s", got)
	}
	if got := socketRoundTrip(t, path, strings.Replace(frame, `"bar":`, `"events":["@tick"],"bar":`, 1)); !strings.Contains(got, `"ok":false`) || strings.Contains(got, os.ErrNotExist.Error()) {
		t.Fatalf("accepted events in read-only query: %s", got)
	}
}

func TestReplayAfterDisconnectAndConcurrentRetries(t *testing.T) {
	path := socketTestPath(t)
	source, err := NewUnixSocketSource(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = source.Close() }()
	applied := make(chan struct{}, 10)
	serveTestSocket(t, func() error {
		return source.Run(t.Context(), func(string) error {
			applied <- struct{}{}
			return nil
		})
	})
	conn, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = io.WriteString(conn, `{"protocol":"progress-bar-3000/send-v1","request_id":"job.1","events":["@tick"]}`+"\n")
	_ = conn.Close() // deliberately lose the first acknowledgement
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-applied:
	case <-time.After(time.Second):
		t.Fatal("original request was not applied")
	}
	results := make(chan error, 8)
	for range cap(results) {
		go func() { results <- SendWithID(t.Context(), path, []string{"@tick"}, "job.1") }()
	}
	for range cap(results) {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	if len(applied) != 0 {
		t.Fatal("retry after disconnect applied twice")
	}
}

func TestIdentifiedBatchReplaysSameRejection(t *testing.T) {
	path := socketTestPath(t)
	source, err := NewUnixSocketSource(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = source.Close() }()
	rejections := make(chan struct{}, 2)
	serveTestSocket(t, func() error {
		return source.(RequestSource).RunRequests(t.Context(), func(r Request) error {
			rejections <- struct{}{}
			return r.Reply(errors.New("rejected " + strings.Repeat("x", 5000)))
		})
	})
	send := func() error { return SendWithID(t.Context(), path, []string{"@tick"}, "job.1") }
	first, second := send(), send()
	if first == nil || second == nil || first.Error() != second.Error() || len(rejections) != 1 {
		t.Fatal("retry did not return the same rejection")
	}
}

// Wait for every test reader before the test releases its private socket.
func serveTestSocket(t *testing.T, run func() error) {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- run() }()
	t.Cleanup(func() {
		select {
		case err := <-done:
			if err != nil && !errors.Is(err, context.Canceled) {
				t.Error(err)
			}
		case <-time.After(2 * time.Second):
			t.Error("socket reader failed to stop")
		}
	})
}
