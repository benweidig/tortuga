package ui

import (
	"strings"

	"github.com/mattn/go-runewidth"
)

// cutLine shortens line to width terminal columns and marks the cut with "…".
// ANSI color codes have no width and are all kept, so no style leaks into the
// next line. A width of 0 means the terminal width is unknown.
func cutLine(line string, width int) string {
	line = strings.TrimRight(line, " ")
	plain := ansiColorCodesRegexp.ReplaceAllString(line, "")
	if width <= 0 || runewidth.StringWidth(plain) <= width {
		return line
	}

	var builder strings.Builder
	used, cut := 0, false

	writeText := func(text string) {
		for _, char := range text {
			if cut {
				return
			}
			charWidth := runewidth.RuneWidth(char)
			if used+charWidth > width-1 {
				builder.WriteString("…")
				cut = true
				return
			}
			builder.WriteRune(char)
			used += charWidth
		}
	}

	pos := 0
	for _, code := range ansiColorCodesRegexp.FindAllStringIndex(line, -1) {
		writeText(line[pos:code[0]])
		builder.WriteString(line[code[0]:code[1]])
		pos = code[1]
	}
	writeText(line[pos:])

	return builder.String()
}
