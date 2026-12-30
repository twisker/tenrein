package pki

import (
	"strings"

	"rsc.io/qr"
)

// RenderQR renders text as a compact half-block Unicode QR code suitable for
// dark and light terminals (with a 2-module quiet zone).
func RenderQR(text string) (string, error) {
	c, err := qr.Encode(text, qr.L)
	if err != nil {
		return "", err
	}
	const quiet = 2
	n := c.Size
	black := func(x, y int) bool {
		if x < 0 || y < 0 || x >= n || y >= n {
			return false
		}
		return c.Black(x, y)
	}
	var b strings.Builder
	for y := -quiet; y < n+quiet; y += 2 {
		for x := -quiet; x < n+quiet; x++ {
			top := black(x, y)
			bot := black(x, y+1)
			switch {
			case top && bot:
				b.WriteRune(' ')
			case top && !bot:
				b.WriteRune('▄')
			case !top && bot:
				b.WriteRune('▀')
			default:
				b.WriteRune('█')
			}
		}
		b.WriteByte('\n')
	}
	return b.String(), nil
}
