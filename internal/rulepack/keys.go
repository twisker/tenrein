package rulepack

import (
	"fmt"
	"strings"
)

// keyNames maps symbolic key names (case-insensitive) to terminal byte
// sequences as an xterm-compatible terminal would send them.
var keyNames = map[string]string{
	"enter":     "\r",
	"return":    "\r",
	"tab":       "\t",
	"shift-tab": "\x1b[Z",
	"escape":    "\x1b",
	"esc":       "\x1b",
	"space":     " ",
	"backspace": "\x7f",
	"delete":    "\x1b[3~",
	"up":        "\x1b[A",
	"down":      "\x1b[B",
	"right":     "\x1b[C",
	"left":      "\x1b[D",
	"home":      "\x1b[H",
	"end":       "\x1b[F",
	"pageup":    "\x1b[5~",
	"pagedown":  "\x1b[6~",
}

// KeyBytes converts one key token into bytes. Accepted forms:
//
//	"Enter", "Escape", "Up", ...   named keys
//	"Ctrl-C", "C-c"                control chords (A–Z, [, \, ], ^, _)
//	"y", "1"                       any other literal string
func KeyBytes(tok string) ([]byte, error) {
	if tok == "" {
		return nil, fmt.Errorf("empty key")
	}
	low := strings.ToLower(tok)
	if s, ok := keyNames[low]; ok {
		return []byte(s), nil
	}
	for _, pfx := range []string{"ctrl-", "ctrl+", "c-"} {
		if strings.HasPrefix(low, pfx) && len(low) == len(pfx)+1 {
			c := low[len(pfx)]
			switch {
			case c >= 'a' && c <= 'z':
				return []byte{c - 'a' + 1}, nil
			case c == '[':
				return []byte{0x1b}, nil
			case c == '\\':
				return []byte{0x1c}, nil
			case c == ']':
				return []byte{0x1d}, nil
			case c == '^':
				return []byte{0x1e}, nil
			case c == '_':
				return []byte{0x1f}, nil
			}
			return nil, fmt.Errorf("unsupported control chord %q", tok)
		}
	}
	return []byte(tok), nil
}

// Bytes renders the action into the byte sequence written to the PTY.
// Text is sent first, then keys, then Enter when Submit is set.
func (a Action) Bytes() ([]byte, error) {
	var out []byte
	out = append(out, a.Text...)
	for _, k := range a.Keys {
		b, err := KeyBytes(k)
		if err != nil {
			return nil, err
		}
		out = append(out, b...)
	}
	if a.Submit {
		out = append(out, '\r')
	}
	return out, nil
}
