package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/lesce/k8s-commander/internal/kube"
)

// TestRenderedColors verifies the two properties that fix the
// user-reported color bleed: (1) colorized cells survive rendering
// with intact escape sequences (bubbles/table cut them mid-sequence
// with runewidth.Truncate), and (2) the selected row renders with its
// colors stripped so embedded resets cannot break the selection style
// — which previously left the rows around the selection white.
func TestRenderedColors(t *testing.T) {
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(termenv.Ascii) })

	m := New("")
	m.width, m.height = 120, 24
	m.contextsLoaded = true
	m.clusters = []kube.Cluster{{
		Name:     "a",
		Path:     "/tmp/a",
		Contexts: []kube.Context{{Name: "a", Cluster: "ca"}},
	}}
	m.contextName = "a"
	m.kube.Context = "a"
	m.kube.Namespace = "default"
	m.resource = kube.APIResource{Name: "pods", Namespaced: true, Kind: "Pod"}
	m.listing = &kube.Listing{
		Resource: m.resource,
		Columns:  []kube.Column{{Title: "NAME", Width: 30}, {Title: "STATUS", Width: 18}, {Title: "AGE", Width: 8}},
		Rows: []kube.Row{
			{Name: "ok-pod", Cells: []string{"ok-pod", "Running", "1y"}},
			{Name: "bad-pod", Cells: []string{"bad-pod", "CrashLoopBackOff", "2y"}},
		},
	}
	m.rebuildTable()
	m.tview.cursor = 0 // selected: ok-pod

	view := m.View()

	// the selected row must carry the selection background but no
	// embedded cell color codes
	selRow := findLine(view, "ok-pod")
	if selRow == "" {
		t.Fatalf("selected row not rendered, view:\n%s", ansi.Strip(view))
	}
	if !strings.Contains(selRow, "57") { // selection background color
		t.Errorf("selection background missing: %q", selRow)
	}
	if strings.Contains(selRow, "\x1b[38;5;78m") || strings.Contains(selRow, "\x1b[38;5;203m") {
		t.Errorf("selected row must strip cell colors: %q", selRow)
	}

	// the row BELOW the selection must keep its color (the reported
	// symptom: it rendered white)
	belowRow := findLine(view, "bad-pod")
	if belowRow == "" {
		t.Fatal("second row not rendered")
	}
	if !strings.Contains(belowRow, "\x1b[38;5;203m") { // red CrashLoopBackOff
		t.Errorf("red status lost on the row below the selection: %q", belowRow)
	}

	// no broken escape sequences anywhere in the frame
	if strings.Contains(ansi.Strip(view), "\x1b") {
		t.Error("frame contains a broken ANSI sequence")
	}

	// and the header must still be the first line of the frame
	if !strings.HasPrefix(ansi.Strip(view), "k8s-commander") {
		t.Errorf("frame must start with the header, got: %.60q", view)
	}
}

func findLine(view, marker string) string {
	for _, line := range strings.Split(view, "\n") {
		if strings.Contains(line, marker) {
			return line
		}
	}
	return ""
}
