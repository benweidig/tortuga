package ui

import "testing"

func TestCutLine(t *testing.T) {
	tests := []struct {
		name, line string
		width      int
		want       string
	}{
		{"fits", "abc", 3, "abc"},
		{"too long", "abcdef", 4, "abc…"},
		{"trailing spaces do not count", "abc   ", 3, "abc"},
		{"escape codes have no width", "\x1b[1mabc\x1b[0m", 3, "\x1b[1mabc\x1b[0m"},
		{"style ends at the cut", "\x1b[1mabcdef\x1b[0m", 4, "\x1b[1mabc…\x1b[0m"},
		{"wide characters are not split", "日本語", 4, "日…"},
		{"unknown width", "abcdef", 0, "abcdef"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := cutLine(tt.line, tt.width); got != tt.want {
				t.Errorf("expected %q, got %q", tt.want, got)
			}
		})
	}
}
