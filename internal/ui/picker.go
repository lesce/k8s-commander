package ui

import (
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// pickerItem is one selectable row. Sub is right-aligned detail text.
type pickerItem struct {
	label string
	sub   string
	mark  bool // marked (e.g. current context/namespace)
}

type pickerAction int

const (
	pickerNone pickerAction = iota
	pickerSelect
	pickerCancel
)

// picker is a generic filtered list overlay used for contexts,
// namespaces and containers.
type picker struct {
	title   string
	items   []pickerItem
	filter  textinput.Model
	matches []int // indices into items
	cursor  int
	width   int
	maxRows int
}

func newPicker(title string) picker {
	f := textinput.New()
	f.Placeholder = "type to filter…"
	f.Prompt = ""
	ti := f
	return picker{title: title, filter: ti, width: 64, maxRows: 14}
}

func (p *picker) setItems(items []pickerItem) {
	p.items = items
	p.cursor = 0
	p.refilter()
}

func (p *picker) refilter() {
	q := strings.ToLower(p.filter.Value())
	p.matches = p.matches[:0]
	for i, it := range p.items {
		if q == "" || strings.Contains(strings.ToLower(it.label+" "+it.sub), q) {
			p.matches = append(p.matches, i)
		}
	}
	if p.cursor >= len(p.matches) {
		p.cursor = max(0, len(p.matches)-1)
	}
}

func (p *picker) selected() int {
	if p.cursor < 0 || p.cursor >= len(p.matches) {
		return -1
	}
	return p.matches[p.cursor]
}

func (p *picker) update(msg tea.Msg) (pickerAction, int) {
	if msg, ok := msg.(tea.KeyMsg); ok {
		switch msg.String() {
		case "esc", "ctrl+c":
			return pickerCancel, -1
		case "enter":
			return pickerSelect, p.selected()
		case "up", "k":
			p.cursor = max(0, p.cursor-1)
		case "down", "j":
			p.cursor = min(len(p.matches)-1, p.cursor+1)
		case "g", "home":
			p.cursor = 0
		case "G", "end":
			p.cursor = max(0, len(p.matches)-1)
		case "pgup":
			p.cursor = max(0, p.cursor-p.visibleRows())
		case "pgdown":
			p.cursor = min(len(p.matches)-1, p.cursor+p.visibleRows())
		case "backspace":
			p.filter, _ = p.filter.Update(msg)
			p.refilter()
		default:
			// any printable key lands in the filter box
			p.filter, _ = p.filter.Update(msg)
			p.refilter()
		}
	}
	return pickerNone, -1
}

func (p *picker) visibleRows() int {
	n := len(p.matches)
	return min(n, p.maxRows)
}

func (p *picker) view() string {
	var b strings.Builder
	rows := p.visibleRows()
	// window the matches around the cursor
	top := 0
	if p.cursor >= rows {
		top = p.cursor - rows + 1
	}
	title := pickerTitleStyle.Render(p.title)
	b.WriteString(title + "\n")
	filter := p.filter.View()
	b.WriteString(pickerBorderStyle.Render(filter) + "\n")
	for i := 0; i < rows; i++ {
		idx := p.matches[top+i]
		it := p.items[idx]
		label := it.label
		if it.mark {
			label = pickerMarkStyle.Render("● ") + label
		} else {
			label = "  " + label
		}
		line := lipgloss.NewStyle().Width(p.width - lipgloss.Width(it.sub)).Render(label)
		line += it.sub
		if top+i == p.cursor {
			// strip embedded colors (the green ● mark) so the selection
			// background covers the whole line — the mark's reset code
			// would otherwise kill the highlight after the bullet
			b.WriteString(pickerSelStyle.Render(ansi.Strip(line)) + "\n")
		} else {
			b.WriteString(line + "\n")
		}
	}
	if len(p.matches) == 0 {
		b.WriteString(dimStyle.Render("  no matches") + "\n")
	}
	b.WriteString(dimStyle.Render("  ↑/↓ select · enter confirm · esc cancel · type to filter"))
	return pickerBoxStyle.Render(b.String())
}
