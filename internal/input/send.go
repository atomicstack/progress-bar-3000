package input

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"progress-bar-3000/internal/config"
)

const SendProtocol = "progress-bar-3000/send-v1"
const StatusProtocol = "progress-bar-3000/status-v1"
const MaxRequestBytes = 1024 * 1024
const MaxBatchEvents = 256
const maxRequestIDBytes = 128
const maxStatusBytes = 16 * 1024 * 1024

type sendRequest struct {
	Protocol  string   `json:"protocol"`
	Events    []string `json:"events,omitempty"`
	RequestID *string  `json:"request_id,omitempty"`
	Bar       string   `json:"bar,omitempty"`
}

type acknowledgement struct {
	Protocol string          `json:"protocol"`
	OK       bool            `json:"ok"`
	Count    int             `json:"count"`
	Error    string          `json:"error,omitempty"`
	Status   json.RawMessage `json:"status,omitempty"`
}

// Request is either a batch or a read-only status query. Reply after applying
// the complete batch, before completion hooks. For status, call ReplyStatus
// with the JSON snapshot instead. The caller waits for the reply before returning.
type Request struct {
	Lines []string
	Reply func(error) error

	Status      bool
	StatusBar   string
	ReplyStatus func([]byte, error) error
}

type RequestSource interface {
	RunRequests(context.Context, func(Request) error) error
}

func ValidateSocketPath(path string) error {
	capacity := len(syscall.RawSockaddrUnix{}.Path)
	if len(path) >= capacity {
		return fmt.Errorf("socket path is %d bytes; the platform limit is %d bytes (%d-byte sun_path including the terminator); use a shorter directory such as /tmp", len(path), capacity-1, capacity)
	}
	if path == "" || strings.ContainsRune(path, 0) {
		return fmt.Errorf("socket path must be nonempty and contain no nul bytes")
	}
	return nil
}

// Send succeeds only after the renderer acknowledges applying every event.
// A missing acknowledgement is ambiguous: never automatically retry increments.
func Send(ctx context.Context, path string, lines []string) error {
	_, err := exchange(ctx, path, sendRequest{Protocol: SendProtocol, Events: lines})
	return err
}

// SendWithID allows a retry of the same event lines while the renderer
// still remembers this id. IDs are shared across bars on the same socket.
func SendWithID(ctx context.Context, path string, lines []string, id string) error {
	_, err := exchange(ctx, path, sendRequest{Protocol: SendProtocol, Events: lines, RequestID: &id})
	return err
}

// Status reads a JSON snapshot of one bar, or all bars when bar is empty.
func Status(ctx context.Context, path, bar string) ([]byte, error) {
	return exchange(ctx, path, sendRequest{Protocol: StatusProtocol, Bar: bar})
}

func (r sendRequest) validate() error {
	switch r.Protocol {
	case StatusProtocol:
		if r.Events != nil || r.RequestID != nil {
			return fmt.Errorf("status does not accept events or a request id")
		}
		if r.Bar != "" {
			return config.ValidateBarName(r.Bar)
		}
		return nil
	case SendProtocol:
		if r.Bar != "" {
			return fmt.Errorf("send expects bar selectors on event lines")
		}
		if r.RequestID != nil {
			id := *r.RequestID
			if id == "" || len(id) > maxRequestIDBytes || !utf8.ValidString(id) || strings.IndexFunc(id, func(r rune) bool {
				return unicode.IsSpace(r) || unicode.IsControl(r)
			}) >= 0 {
				return fmt.Errorf("request id must be 1 to %d bytes without whitespace or control characters", maxRequestIDBytes)
			}
		}
		return validateBatch(r.Events)
	default:
		return fmt.Errorf("unsupported send protocol %q", r.Protocol)
	}
}

func exchange(ctx context.Context, path string, request sendRequest) ([]byte, error) {
	if err := ValidateSocketPath(path); err != nil {
		return nil, err
	}
	if err := request.validate(); err != nil {
		return nil, err
	}
	data, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	if len(data)+1 > MaxRequestBytes {
		return nil, fmt.Errorf("socket request exceeds the %d-byte limit", MaxRequestBytes)
	}
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
	}
	conn, err := (&net.Dialer{}).DialContext(ctx, "unix", path)
	if err != nil {
		return nil, fmt.Errorf("connect to renderer: %w", err)
	}
	defer func() { _ = conn.Close() }()
	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	if _, err := conn.Write(append(data, '\n')); err != nil {
		return nil, fmt.Errorf("send request (delivery may be incomplete): %w", err)
	}
	limit := int64(64 * 1024)
	if request.Protocol == StatusProtocol {
		limit = maxStatusBytes
	}
	reader := bufio.NewReader(io.LimitReader(conn, limit))
	line, err := reader.ReadBytes('\n')
	if err != nil {
		if request.Protocol == StatusProtocol {
			return nil, fmt.Errorf("read renderer status: %w", err)
		}
		return nil, fmt.Errorf("renderer did not acknowledge; events may already have applied, do not blindly retry: %w", err)
	}
	var ack acknowledgement
	if err := decodeStrict(line, &ack); err != nil {
		return nil, fmt.Errorf("invalid renderer acknowledgement: %w", err)
	}
	if ack.Protocol != request.Protocol {
		return nil, fmt.Errorf("invalid renderer acknowledgement protocol %q", ack.Protocol)
	}
	if !ack.OK {
		if request.Protocol == StatusProtocol {
			return nil, fmt.Errorf("renderer rejected status query: %s", ack.Error)
		}
		return nil, fmt.Errorf("renderer rejected batch: %s", ack.Error)
	}
	if ack.Count != len(request.Events) || ack.Error != "" {
		return nil, fmt.Errorf("invalid renderer acknowledgement: expected %d applied events, got %d", len(request.Events), ack.Count)
	}
	if request.Protocol == StatusProtocol {
		if len(ack.Status) == 0 || ack.Status[0] != '{' {
			return nil, fmt.Errorf("invalid renderer status")
		}
	} else if ack.Status != nil {
		return nil, fmt.Errorf("unexpected status in renderer acknowledgement")
	}
	return ack.Status, nil
}

func validateBatch(lines []string) error {
	if len(lines) == 0 || len(lines) > MaxBatchEvents {
		return fmt.Errorf("send requires between 1 and %d event lines", MaxBatchEvents)
	}
	for i, line := range lines {
		if strings.TrimSpace(line) == "" || strings.ContainsAny(line, "\r\n") {
			return fmt.Errorf("event %d must be one nonempty line", i+1)
		}
		if strings.HasPrefix(strings.TrimSpace(line), "{") && !json.Valid([]byte(line)) {
			return fmt.Errorf("event %d must contain exactly one json object", i+1)
		}
		if _, err := ParseLine(config.InputModeAuto, line); err != nil {
			return fmt.Errorf("event %d: %w", i+1, err)
		}
	}
	return nil
}

func decodeStrict(data []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return fmt.Errorf("expected exactly one json object")
	}
	return nil
}

// inspect keys incrementally so a truncated envelope cannot become a raw event.
func hasProtocolField(line string) bool {
	decoder := json.NewDecoder(strings.NewReader(line))
	token, err := decoder.Token()
	if err != nil || token != json.Delim('{') {
		return false
	}
	for decoder.More() {
		key, err := decoder.Token()
		if err != nil {
			return false
		}
		if key == "protocol" {
			return true
		}
		var ignored json.RawMessage
		if err := decoder.Decode(&ignored); err != nil {
			return false
		}
	}
	return false
}

func writeAcknowledgement(conn net.Conn, count int, err error) error {
	return writeReply(conn, acknowledgement{Protocol: SendProtocol, Count: count}, err)
}

func writeReply(conn net.Conn, ack acknowledgement, err error) error {
	ack.OK = err == nil
	if err != nil {
		ack.Error = err.Error()
		ack.Count = 0
		ack.Status = nil
	}
	_ = conn.SetWriteDeadline(time.Now().Add(time.Second))
	return json.NewEncoder(conn).Encode(ack)
}
