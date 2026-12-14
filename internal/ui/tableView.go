package ui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// tableView is a lightweight table renderer. Unlike bubbles/table it
// truncates cells ANSI-aware: color escape sequences cost no width, so
// colorized cells are never cut mid-escape-sequence (which leaks or
// kills colors in neighboring rows). The selected row is rendered with
// its colors stripped so the inverted selection style cannot be
// broken by reset sequences embedded in cells.
type tableView struct {
	columns []tableColumn
	rows    []tableRow
	cursor  int
	offset  int // first visible row
	height  int // visible body rows
}

type tableColumn struct {
	Title string
	Width int
}

type tableRow []string

func (t *tableView) setColumns(cols []tableColumn) { t.columns = cols }

func (t *tableView) setRows(rows []tableRow) {
	t.rows = rows
	t.clamp()
}

func (t *tableView) setHeight(h int) {
	t.height = max(0, h)
	t.clamp()
}

func (t *tableView) clamp() {
	if len(t.rows) > 0 {
		t.cursor = clampInt(t.cursor, 0, len(t.rows)-1)
	} else {
		t.cursor = 0
	}
	if len(t.rows) <= t.height {
		t.offset = 0
		return
	}
	if t.cursor < t.offset {
		t.offset = t.cursor
	}
	if t.cursor >= t.offset+t.height {
		t.offset = t.cursor - t.height + 1
	}
	t.offset = clampInt(t.offset, 0, len(t.rows)-t.height)
}

func (t *tableView) up(n int)   { t.cursor -= n; t.clamp() }
func (t *tableView) down(n int) { t.cursor += n; t.clamp() }
func (t *tableView) top()       { t.cursor = 0; t.clamp() }
func (t *tableView) bottom() {
	if len(t.rows) > 0 {
		t.cursor = len(t.rows) - 1
	}
	t.clamp()
}

func (t *tableView) pageUp()   { t.up(t.height) }
func (t *tableView) pageDown() { t.down(t.height) }

func (t *tableView) halfUp()   { t.up(max(1, t.height/2)) }
func (t *tableView) halfDown() { t.down(max(1, t.height/2)) }

// view renders the header, a separator and the visible rows, padded
// to the configured height. The returned string has NO trailing
// newline: the frame height must match the window exactly or the
// renderer drops lines from the top of the screen.
func (t *tableView) view() string {
	var lines []string

	headers := make([]string, len(t.columns))
	width := 0
	for i, c := range t.columns {
		width += c.Width
		headers[i] = padCell(tableHeaderStyle.Render(truncateCell(c.Title, c.Width)), c.Width)
	}
	lines = append(lines,
		lipgloss.JoinHorizontal(lipgloss.Top, headers...),
		tableSepStyle.Render(strings.Repeat("─", max(0, width))),
	)

	visible := t.rows
	if t.offset < len(visible) {
		visible = visible[t.offset:]
	}
	if len(visible) > t.height {
		visible = visible[:t.height]
	}

	for i, row := range visible {
		idx := t.offset + i
		cells := make([]string, len(t.columns))
		for j := range t.columns {
			if j >= len(row) {
				cells[j] = strings.Repeat(" ", t.columns[j].Width)
				continue
			}
			var cell string
			if idx == t.cursor {
				// strip colors so the inverted selection style is uniform
				cell = padCell(truncateCell(ansi.Strip(row[j]), t.columns[j].Width), t.columns[j].Width)
			} else {
				cell = padCell(truncateCell(row[j], t.columns[j].Width), t.columns[j].Width)
			}
			cells[j] = cell
		}
		line := lipgloss.JoinHorizontal(lipgloss.Top, cells...)
		if idx == t.cursor {
			line = selRowStyle.Render(line)
		}
		lines = append(lines, line)
	}
	for i := len(visible); i < t.height; i++ {
		lines = append(lines, "")
	}
	return strings.Join(lines, "\n")
}

// truncateCell cuts to width, ANSI-aware; colored text stays colored.
func truncateCell(s string, width int) string {
	if width <= 0 {
		return ""
	}
	if ansi.StringWidth(s) <= width {
		return s
	}
	return ansi.Truncate(s, width, "…")
}

// padCell pads (ANSI-aware) to width so columns line up.
func padCell(s string, width int) string {
	gap := width - ansi.StringWidth(s)
	if gap <= 0 {
		return s
	}
	return s + strings.Repeat(" ", gap)
}

func clampInt(v, low, high int) int {
	return min(max(v, low), high)
}
