// Package localipc provides HTTP and WebSocket transport over a local Unix
// domain socket, restricted to the current user (PRD §6.3). Go supports
// AF_UNIX on Windows 10 1803+, so the same code runs on every platform; the
// socket lives under the user's private TenRein directory.
package localipc

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/coder/websocket"
)

// Listen creates a Unix socket listener at path. A stale socket file left by
// a crashed process is removed; a live one yields an error.
func Listen(path string) (net.Listener, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	if _, err := os.Stat(path); err == nil {
		c, err := net.DialTimeout("unix", path, 300*time.Millisecond)
		if err == nil {
			c.Close()
			return nil, fmt.Errorf("%s: already in use", path)
		}
		_ = os.Remove(path)
	}
	l, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	_ = os.Chmod(path, 0o600)
	return l, nil
}

// Alive reports whether something is listening on the socket.
func Alive(path string) bool {
	c, err := net.DialTimeout("unix", path, 300*time.Millisecond)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// Client returns an HTTP client that dials the socket. URLs passed to it
// should use the host "unix", e.g. http://unix/v1/info.
func Client(path string, timeout time.Duration) *http.Client {
	d := net.Dialer{Timeout: 2 * time.Second}
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return d.DialContext(ctx, "unix", path)
			},
			MaxIdleConns:    4,
			IdleConnTimeout: 30 * time.Second,
		},
	}
}

// DialWS opens a WebSocket over the socket.
func DialWS(ctx context.Context, path, urlPath string) (*websocket.Conn, error) {
	c, _, err := websocket.Dial(ctx, "ws://unix"+urlPath, &websocket.DialOptions{
		HTTPClient: Client(path, 0),
	})
	if err != nil {
		return nil, err
	}
	c.SetReadLimit(16 << 20)
	return c, nil
}

// Serve runs an HTTP server on l until ctx is cancelled.
func Serve(ctx context.Context, l net.Listener, h http.Handler) error {
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
	}()
	err := srv.Serve(l)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
