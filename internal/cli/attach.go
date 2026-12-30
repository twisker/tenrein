package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	"github.com/coder/websocket"
	"golang.org/x/term"

	"github.com/twisker/tenrein/internal/client"
	"github.com/twisker/tenrein/internal/host"
)

// DetachKey is Ctrl-] (FR-ACT-06).
const DetachKey = 0x1d

// runAttach connects the local terminal to an instance's PTY stream (local or remote).
func runAttach(id string, readOnly bool) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c, in, err := client.NewPool().Resolve(ctx, id)
	if err != nil {
		return err
	}
	conn, err := c.Attach(ctx, in.ID, readOnly)
	if err != nil {
		return err
	}
	defer conn.CloseNow()

	_, data, err := conn.Read(ctx)
	if err != nil {
		return err
	}
	var hello host.AttachHello
	_ = json.Unmarshal(data, &hello)

	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return fmt.Errorf("attach needs an interactive terminal")
	}
	if w, h, err := term.GetSize(int(os.Stdout.Fd())); err == nil && (w < hello.Cols || h < hello.Rows) {
		fmt.Fprintf(os.Stderr, "note: session is %dx%d, your terminal is %dx%d; output may wrap\r\n", hello.Cols, hello.Rows, w, h)
	}
	old, err := term.MakeRaw(fd)
	if err != nil {
		return err
	}
	restore := func() { _ = term.Restore(fd, old) }
	defer restore()
	// Alternate screen so detaching restores the user's terminal content.
	os.Stdout.WriteString("\x1b[?1049h")
	defer os.Stdout.WriteString("\x1b[?1049l\x1b[0m\r\n[detached]\r\n")

	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := os.Stdin.Read(buf)
			if err != nil {
				cancel()
				return
			}
			chunk := buf[:n]
			for i, b := range chunk {
				if b == DetachKey {
					if i > 0 && !readOnly {
						_ = conn.Write(ctx, websocket.MessageBinary, chunk[:i])
					}
					cancel()
					return
				}
			}
			if !readOnly {
				if err := conn.Write(ctx, websocket.MessageBinary, chunk); err != nil {
					cancel()
					return
				}
			}
		}
	}()

	for {
		typ, data, err := conn.Read(ctx)
		if err != nil {
			return nil
		}
		if typ == websocket.MessageBinary {
			os.Stdout.Write(data)
		}
	}
}
