package client

import "strings"

const ellipsis = "…"

// fitText shortens s with an ellipsis so that it measures at most width pixels.
func fitText(s string, width int, measure func(string) int) string {
	if measure(s) <= width {
		return s
	}
	r := []rune(s)
	for n := len(r) - 1; n > 0; n-- {
		cut := strings.TrimRight(string(r[:n]), " ") + ellipsis
		if measure(cut) <= width {
			return cut
		}
	}
	return ""
}

// wrapText breaks s into lines no wider than width pixels, keeping explicit
// line breaks. Overlong words are shortened.
func wrapText(s string, width int, measure func(string) int) []string {
	var out []string
	for _, paragraph := range strings.Split(s, "\n") {
		line := ""
		for _, w := range strings.Fields(paragraph) {
			w = fitText(w, width, measure)
			if line != "" && measure(line+" "+w) > width {
				out = append(out, line)
				line = ""
			}
			if line != "" {
				line += " "
			}
			line += w
		}
		if line != "" {
			out = append(out, line)
		}
	}
	return out
}
