package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

// TestPickerSelectionRendering guards the fix for the user-reported
// highlight bug: selecting the active cluster's row highlighted only
// the ● bullet, because the mark's embedded reset sequence killed the
// selection background for the rest of the line.
func TestPickerSelectionRendering(t *testing.T) {
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(termenv.Ascii) })

	p := newPicker("clusters · contexts")
	p.setItems([]pickerItem{
		{label: "ctx-a", sub: "cluster-a · ca · u1", mark: true},
		{label: "ctx-b", sub: "cluster-b · cb · u2"},
	})

	// cursor on the marked row: whole line inverted, no embedded color
	view := p.view()
	sel := findLine(view, "ctx-a")
	if sel == "" {
		t.Fatal("selected row not rendered")
	}
	if strings.Contains(sel, "\x1b[38;5;78m") { // green ● mark
		t.Errorf("selected row must strip the mark color: %q", sel)
	}
	if !strings.Contains(sel, "48;5;31") { // selection background part of the combined SGR
		t.Errorf("selected row must carry the selection background: %q", sel)
	}
	if !strings.Contains(sel, "● ctx-a") {
		t.Errorf("the bullet must survive the strip (marks current): %q", sel)
	}

	// a marked row that is NOT selected keeps its green bullet
	p.cursor = 1
	view = p.view()
	other := findLine(view, "ctx-a")
	if !strings.Contains(other, "\x1b[38;5;78m") {
		t.Errorf("unselected marked row must keep the green bullet: %q", other)
	}

	// no broken escape sequences anywhere
	if strings.Contains(ansi.Strip(view), "\x1b") {
		t.Error("picker view contains a broken ANSI sequence")
	}
}
