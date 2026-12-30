package host

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/twisker/tenrein/internal/rulepack"
)

const boxChars = "─━│┃┄┅┆┇┈┉┊┋┌┍┎┏┐┑┒┓└┕┖┗┘┙┚┛├┝┞┟┠┡┢┣┤┥┦┧┨┩┪┫┬┭┮┯┰┱┲┳┴┵┶┷┸┹┺┻┼┽┾┿╀╁╂╃╄╅╆╇╈╉╊╋═║╒╓╔╕╖╗╘╙╚╛╜╝╞╟╠╡╢╣╤╥╦╧╨╩╪╫╬╭╮╯╰▏▕"

func trimDecor(line string) string {
	return strings.TrimFunc(line, func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune(boxChars, r)
	})
}

// Summarize picks the most informative recent line on the screen
// (FR-STATE-06): scanning bottom-up, skipping decoration, blank lines and
// lines the rule pack marks as noise.
func Summarize(screen string, p *rulepack.Pack) string {
	lines := strings.Split(screen, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		raw := lines[i]
		if p != nil && p.IgnoreLine(raw) {
			continue
		}
		t := trimDecor(raw)
		if utf8.RuneCountInString(t) < 3 {
			continue
		}
		if p != nil && p.IgnoreLine(t) {
			continue
		}
		if utf8.RuneCountInString(t) > 160 {
			r := []rune(t)
			t = string(r[:157]) + "..."
		}
		return t
	}
	return ""
}
