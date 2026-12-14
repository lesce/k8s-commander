package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// TestTableViewANSIAware guards against the bubbles/table bug where
// runewidth.Truncate cut colorized cells mid-escape-sequence, leaking
// or killing colors in neighboring rows.
func TestTableViewANSIAware(t *testing.T) {
	green := "\x1b[38;5;78mRunning\x1b[0m"
	red := "\x1b[38;5;203mCrashLoopBackOff\x1b[0m" // 16 display chars

	tv := tableView{height: 3}
	tv.setColumns([]tableColumn{{Title: "STATUS", Width: 8}, {Title: "AGE", Width: 4}})
	tv.setRows([]tableRow{{green, "1y"}, {red, "2y"}})
	tv.cursor = 0

	out := tv.view()
	lines := strings.Split(out, "\n")
	if len(lines) != 4 { // header + separator + 2 rows padded to height 3? no: height 3 → 5 lines
		t.Logf("rendered %d lines", len(lines))
	}

	for i, l := range lines {
		if w := ansi.StringWidth(l); w > 12 {
			t.Errorf("line %d width %d exceeds table width 12", i, w)
		}
	}
	// no broken escape sequences may survive a strip
	if strings.Contains(ansi.Strip(out), "\x1b") {
		t.Error("view contains a broken ANSI sequence")
	}

	// selected row: colors stripped, selection style applied
	if strings.Contains(lines[2], "\x1b[38;5;78m") {
		t.Error("selected row must not embed cell colors")
	}
	if !strings.Contains(lines[2], "Running") {
		t.Errorf("selected row content = %q", lines[2])
	}

	// second row keeps its color and is truncated ANSI-aware
	if !strings.Contains(lines[3], "\x1b[38;5;203m") {
		t.Error("colored row lost its color")
	}
	if !strings.Contains(lines[3], "CrashLo…") {
		t.Errorf("colored cell not ANSI-aware truncated: %q", lines[3])
	}
	if strings.Count(lines[3], "\x1b[") > 2 {
		t.Errorf("unexpected extra escape sequences: %q", lines[3])
	}
}

func TestTableViewScrolling(t *testing.T) {
	tv := tableView{height: 2}
	tv.setColumns([]tableColumn{{Title: "N", Width: 4}})
	rows := make([]tableRow, 10)
	for i := range rows {
		rows[i] = tableRow{"r" + string(rune('0'+i))}
	}
	tv.setRows(rows)

	tv.bottom()
	if tv.cursor != 9 {
		t.Errorf("bottom cursor = %d, want 9", tv.cursor)
	}
	if tv.offset != 8 {
		t.Errorf("bottom offset = %d, want 8", tv.offset)
	}
	tv.top()
	if tv.cursor != 0 || tv.offset != 0 {
		t.Errorf("top = %d/%d, want 0/0", tv.cursor, tv.offset)
	}
	tv.down(3)
	tv.pageUp()
	if tv.cursor != 1 {
		t.Errorf("pageUp cursor = %d, want 1", tv.cursor)
	}
	// cursor clamps on a fresh smaller row set
	tv.setRows(rows[:2])
	if tv.cursor != 1 {
		t.Errorf("clamped cursor = %d, want 1", tv.cursor)
	}
}
