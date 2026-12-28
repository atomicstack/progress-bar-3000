package input

import (
	"bufio"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
)

// Remember outcomes, including rejections, even when the acknowledgement is
// lost. Scope the cache to one renderer and retain no event or hook text.
const maxRequestIDs = 1024

type batchResult struct {
	digest [sha256.Size]byte
	err    error
}

type socketHandler struct {
	// Only application and replay are serialized. Reading a partial line or
	// waiting for the next update from one producer never stalls another.
	mu      sync.Mutex
	emit    func(Request) error
	results map[string]batchResult
	order   [maxRequestIDs]string
	next    int
}

func (h *socketHandler) remember(id string, result batchResult) error {
	if h.results == nil {
		h.results = make(map[string]batchResult)
	}
	delete(h.results, h.order[h.next])
	h.order[h.next] = id
	h.next = (h.next + 1) % maxRequestIDs
	// Avoid retaining arbitrarily large error chains and their input buffers.
	if result.err != nil {
		message := result.err.Error()
		result.err = errors.New(strings.Clone(message[:min(len(message), 4096)]))
	}
	h.results[id] = result
	return result.err
}

func (h *socketHandler) read(ctx context.Context, conn net.Conn) {
	scanner := bufio.NewScanner(conn)
	scanner.Buffer(make([]byte, 4096), MaxRequestBytes+1)
	for scanner.Scan() {
		line := scanner.Text()
		if !hasProtocolField(line) {
			h.mu.Lock()
			err := ctx.Err()
			if err == nil {
				// Raw clients get no wire reply, but still apply one line as an
				// isolated batch so invalid events cannot end the renderer.
				err = h.emit(Request{Lines: []string{line}, Reply: func(error) error { return nil }})
			}
			h.mu.Unlock()
			if err != nil {
				return
			}
			continue
		}

		var frame sendRequest
		err := decodeStrict([]byte(line), &frame)
		if err == nil {
			err = frame.validate()
		}
		if err != nil {
			protocol := SendProtocol
			if frame.Protocol == StatusProtocol {
				protocol = StatusProtocol
			}
			_ = writeReply(conn, acknowledgement{Protocol: protocol}, err)
			return
		}
		h.apply(ctx, conn, frame)
		return // one framed request per connection
	}
	if err := scanner.Err(); err != nil && !isClosedNetworkError(err) {
		_ = writeAcknowledgement(conn, 0, fmt.Errorf("read socket request (limit %d bytes): %w", MaxRequestBytes, err))
	}
}

func (h *socketHandler) apply(ctx context.Context, conn net.Conn, frame sendRequest) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if ctx.Err() != nil {
		return
	}

	var digest [sha256.Size]byte
	if frame.RequestID != nil {
		// Event lines cannot contain newlines. This encoding distinguishes
		// any change to the lines, including a different bar selector.
		digest = sha256.Sum256([]byte(strings.Join(frame.Events, "\n")))
		if prev, ok := h.results[*frame.RequestID]; ok {
			err := prev.err
			if prev.digest != digest {
				err = fmt.Errorf("request id already used for a different batch")
			}
			_ = writeAcknowledgement(conn, len(frame.Events), err)
			return
		}
	}

	var once sync.Once
	reply := func(data []byte, err error) (writeErr error) {
		once.Do(func() {
			if frame.RequestID != nil {
				err = h.remember(*frame.RequestID, batchResult{digest, err})
			}
			writeErr = writeReply(conn, acknowledgement{Protocol: frame.Protocol, Count: len(frame.Events), Status: data}, err)
		})
		return writeErr
	}
	request := Request{Lines: frame.Events}
	if frame.Protocol == StatusProtocol {
		request.Status, request.StatusBar, request.ReplyStatus = true, frame.Bar, reply
	} else {
		request.Reply = func(err error) error { return reply(nil, err) }
	}
	if err := h.emit(request); err != nil {
		_ = reply(nil, err)
	}
}
