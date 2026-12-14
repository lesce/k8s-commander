package ui

import "strings"

// linesViewer is an efficient scrollable list of log lines. It only
// renders the visible window, so streaming thousands of lines stays
// cheap.
type linesViewer struct {
	lines  []string
	offset int
	height int
	width  int
	follow bool
	max    int
}

func newLinesViewer(height, width int) linesViewer {
	return linesViewer{height: height, width: width, follow: true, max: 5000}
}

func (v *linesViewer) append(line string) {
	v.lines = append(v.lines, line)
	if len(v.lines) > v.max {
		// drop the oldest quarter to avoid copying on every line
		drop := v.max / 4
		v.lines = append([]string(nil), v.lines[drop:]...)
		if v.offset > drop {
			v.offset -= drop
		}
	}
	if v.follow {
		v.gotoBottom()
	}
}

func (v *linesViewer) gotoBottom() {
	v.follow = true
	v.offset = max(0, len(v.lines)-v.height)
}

func (v *linesViewer) up(n int) {
	v.follow = false
	v.offset = max(0, v.offset-n)
}

func (v *linesViewer) down(n int) {
	v.offset = min(max(0, len(v.lines)-v.height), v.offset+n)
	if v.offset >= len(v.lines)-v.height {
		v.follow = true
	}
}

func (v *linesViewer) top() {
	v.follow = false
	v.offset = 0
}

func (v *linesViewer) resize(height, width int) {
	v.height = height
	v.width = width
	if v.follow {
		v.gotoBottom()
	}
}

func (v *linesViewer) view() string {
	visible := v.lines[min(v.offset, len(v.lines)):]
	if len(visible) > v.height {
		visible = visible[:v.height]
	}
	// Truncate by runes: log lines can be arbitrary UTF-8.
	trunc := func(s string) string {
		if len(s) <= v.width {
			return s
		}
		r := []rune(s)
		if len(r) <= v.width {
			return s
		}
		return string(r[:v.width])
	}
	// No trailing newline: the frame height must match the window.
	lines := make([]string, v.height)
	for i := 0; i < len(visible) && i < v.height; i++ {
		lines[i] = trunc(visible[i])
	}
	for i := len(visible); i < v.height; i++ {
		lines[i] = ""
	}
	return strings.Join(lines, "\n")
}
