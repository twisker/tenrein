package host

import (
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/charmbracelet/x/vt"
)

// Screen wraps a virtual terminal emulator (FR-SHIM-08) with a mutex and a
// dirty flag. It mirrors exactly what the local terminal shows.
type Screen struct {
	mu    sync.Mutex
	emu   *vt.Emulator
	dirty bool
	gen   uint64
}

// NewScreen creates an emulator with the given size and scrollback.
func NewScreen(cols, rows, scrollback int) *Screen {
	emu := vt.NewEmulator(cols, rows)
	emu.SetScrollbackSize(scrollback)
	s := &Screen{emu: emu}
	// The emulator answers terminal queries (DA, DSR...) through a
	// synchronous pipe. The real terminal already answers the child, so
	// drain and discard these replies or Write would block forever.
	go func() { _, _ = io.Copy(io.Discard, emu) }()
	return s
}

// Write feeds child output into the emulator.
func (s *Screen) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dirty = true
	s.gen++
	return s.emu.Write(p)
}

// Resize changes the emulator size.
func (s *Screen) Resize(cols, rows int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.emu.Resize(cols, rows)
	s.dirty = true
	s.gen++
}

// Size returns cols, rows.
func (s *Screen) Size() (int, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.emu.Width(), s.emu.Height()
}

// TakeDirty reports and clears the dirty flag.
func (s *Screen) TakeDirty() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.dirty
	s.dirty = false
	return d
}

// Generation increments on every write; used to detect output activity.
func (s *Screen) Generation() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.gen
}

// Text returns the visible screen as plain text, one line per row, with
// trailing spaces trimmed.
func (s *Screen) Text() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.textLocked()
}

func (s *Screen) textLocked() string {
	w, h := s.emu.Width(), s.emu.Height()
	var b strings.Builder
	for y := 0; y < h; y++ {
		var line strings.Builder
		for x := 0; x < w; x++ {
			c := s.emu.CellAt(x, y)
			if c == nil {
				line.WriteByte(' ')
				continue
			}
			if c.Width == 0 && c.Content == "" {
				continue // continuation of a wide character
			}
			if c.Content == "" {
				line.WriteByte(' ')
			} else {
				line.WriteString(c.Content)
			}
		}
		b.WriteString(strings.TrimRight(line.String(), " "))
		if y < h-1 {
			b.WriteByte('\n')
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

// Scrollback returns up to n of the most recent scrollback lines.
func (s *Screen) Scrollback(n int) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	sb := s.emu.Scrollback()
	if sb == nil || n <= 0 {
		return nil
	}
	total := sb.Len()
	start := total - n
	if start < 0 {
		start = 0
	}
	out := make([]string, 0, total-start)
	for i := start; i < total; i++ {
		line := sb.Line(i)
		var b strings.Builder
		for _, c := range line {
			if c.Width == 0 && c.Content == "" {
				continue
			}
			if c.Content == "" {
				b.WriteByte(' ')
			} else {
				b.WriteString(c.Content)
			}
		}
		out = append(out, strings.TrimRight(b.String(), " "))
	}
	return out
}

// Repaint returns an ANSI sequence that redraws the current screen from
// scratch on a terminal of the same size (used when a client attaches).
func (s *Screen) Repaint() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	pos := s.emu.CursorPosition()
	var b strings.Builder
	b.WriteString("\x1b[0m\x1b[H\x1b[2J")
	b.WriteString(strings.ReplaceAll(s.emu.Render(), "\n", "\r\n"))
	b.WriteString("\x1b[0m")
	fmt.Fprintf(&b, "\x1b[%d;%dH", pos.Y+1, pos.X+1)
	if s.emu.CursorHidden() {
		b.WriteString("\x1b[?25l")
	} else {
		b.WriteString("\x1b[?25h")
	}
	return []byte(b.String())
}

// Styled returns the ANSI-rendered screen.
func (s *Screen) Styled() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.emu.Render()
}

// Cursor returns the cursor position.
func (s *Screen) Cursor() (int, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.emu.CursorPosition()
	return p.X, p.Y
}
