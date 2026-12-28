package input

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"sync"
)

type Source interface {
	Run(ctx context.Context, emit func(string) error) error
	Close() error
}

type readerSource struct {
	r io.Reader
}

func NewReaderSource(r io.Reader) Source {
	return &readerSource{r: r}
}

// NewNullSource returns a source that produces no events and exits only when
// its context is cancelled. Use when stdin is owned by the renderer (e.g. the
// TTY is being read by Bubble Tea for key input) so we don't steal bytes.
func NewNullSource() Source {
	return nullSource{}
}

type nullSource struct{}

func (nullSource) Run(ctx context.Context, _ func(string) error) error {
	<-ctx.Done()
	return ctx.Err()
}

func (nullSource) Close() error { return nil }

func (s *readerSource) Run(ctx context.Context, emit func(string) error) error {
	scanner := bufio.NewScanner(s.r)
	for scanner.Scan() {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := emit(scanner.Text()); err != nil {
			return err
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	return ctx.Err()
}

func (s *readerSource) Close() error {
	return nil
}

const maxSocketReaders = 32

type unixSocketSource struct {
	path        string
	listener    *net.UnixListener // immutable after construction; Close may race with AcceptUnix
	mu          sync.Mutex
	active      map[*net.UnixConn]struct{} // nil once closed
	stopReaders context.CancelFunc
	closeOnce   sync.Once
	closeErr    error
}

func NewUnixSocketSource(path string) (Source, error) {
	if err := ValidateSocketPath(path); err != nil {
		return nil, err
	}
	if _, err := os.Lstat(path); err == nil {
		return nil, fmt.Errorf("unix socket path %q already exists: %w", path, os.ErrExist)
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("check unix socket path %q: %w", path, err)
	}

	addr := &net.UnixAddr{Name: path, Net: "unix"}
	listener, err := net.ListenUnix("unix", addr)
	if err != nil {
		return nil, fmt.Errorf("listen on unix socket %q: %w", path, err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		_ = listener.Close()
		return nil, fmt.Errorf("restrict unix socket permissions: %w", err)
	}

	return &unixSocketSource{
		path:     path,
		listener: listener,
		active:   make(map[*net.UnixConn]struct{}),
	}, nil
}

func (s *unixSocketSource) Run(ctx context.Context, emit func(string) error) error {
	return s.RunRequests(ctx, func(request Request) error {
		if request.Status {
			return fmt.Errorf("status is unavailable for this source")
		}
		for _, line := range request.Lines {
			if err := emit(line); err != nil {
				return err
			}
		}
		if request.Reply != nil {
			_ = request.Reply(nil)
		}
		return nil
	})
}

func (s *unixSocketSource) RunRequests(ctx context.Context, emit func(Request) error) error {
	stop := context.AfterFunc(ctx, func() { _ = s.Close() })
	defer stop()

	readCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	s.mu.Lock()
	s.stopReaders = cancel
	s.mu.Unlock()

	var readers sync.WaitGroup
	defer readers.Wait()
	defer func() { _ = s.Close() }()
	handler := socketHandler{emit: emit}

	for {
		conn, err := s.listener.AcceptUnix()
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if isClosedNetworkError(err) {
				return nil
			}
			return err
		}

		s.mu.Lock()
		if s.active == nil || len(s.active) >= maxSocketReaders {
			s.mu.Unlock()
			_ = writeAcknowledgement(conn, 0, fmt.Errorf("renderer is busy, too many active readers"))
			_ = conn.Close()
			continue
		}
		s.active[conn] = struct{}{}
		s.mu.Unlock()

		readers.Go(func() {
			defer func() {
				s.mu.Lock()
				delete(s.active, conn)
				s.mu.Unlock()
				_ = conn.Close()
			}()
			handler.read(readCtx, conn)
		})
	}
}

func (s *unixSocketSource) Close() error {
	s.closeOnce.Do(func() {
		s.mu.Lock()
		if s.stopReaders != nil {
			// Closing a connection alone does not discard buffered lines.
			s.stopReaders()
		}
		active := s.active
		s.active = nil
		s.mu.Unlock()
		for conn := range active {
			_ = conn.Close()
		}
		s.closeErr = s.listener.Close()
		if removeErr := os.Remove(s.path); removeErr != nil && !os.IsNotExist(removeErr) && s.closeErr == nil {
			s.closeErr = removeErr
		}
	})
	return s.closeErr
}

func isClosedNetworkError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, net.ErrClosed) {
		return true
	}
	return strings.Contains(err.Error(), "use of closed network connection")
}
