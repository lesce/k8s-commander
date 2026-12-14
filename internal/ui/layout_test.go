package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/bubbles/viewport"

	"github.com/lesce/k8s-commander/internal/kube"
)

// TestFrameHeightInvariant guards the exact frame layout: a frame
// taller than the window makes bubbletea's renderer drop lines from
// the TOP — which once silently beheaded the header row.
func TestFrameHeightInvariant(t *testing.T) {
	m := New("")
	m.width, m.height = 100, 30
	m.contextsLoaded = true
	m.clusters = []kube.Cluster{{
		Name:     "a",
		Path:     "/tmp/a",
		Contexts: []kube.Context{{Name: "a", Cluster: "ca"}, {Name: "b", Cluster: "cb"}},
	}}
	m.contextName = "a"
	m.kube.Context = "a"
	m.kube.Namespace = "default"
	m.resource = kube.APIResource{Name: "pods", Namespaced: true, Kind: "Pod"}
	m.listing = &kube.Listing{
		Resource: m.resource,
		Columns:  []kube.Column{{Title: "NAME", Width: 20}, {Title: "STATUS", Width: 12}},
		Rows:     []kube.Row{{Name: "x", Cells: []string{"x", "Running"}}},
	}
	m.rebuildTable()

	states := map[string]func(){
		"list":          func() {},
		"with-error":    func() { m.errMsg = "connection refused" },
		"with-filter":   func() { m.filter = "x" },
		"help-overlay":  func() { m.overlay = overlayHelp; m.overlayH = len(strings.Split(helpText, "\n")) + 2; m.rebuildTable() },
		"contexts-pick": func() { mm, _ := m.openContexts(); m = mm.(Model) },
		"namespaces-pick": func() {
			m.namespaces = []string{"default", "kube-system"}
			mm, _ := m.openNamespaces()
			m = mm.(Model)
		},
		"describe": func() {
			m.mode = viewDescribe
			m.describeTitle = "describe pod/x"
			m.describe = viewport.New(m.width-4, m.bodyHeight()-1)
			m.describe.SetContent("Name: x")
		},
		"logs": func() {
			m.mode = viewLogs
			m.logsTitle = "logs x"
			m.logs = newLinesViewer(m.bodyHeight()-1, m.width-2)
			m.logs.append("line 1")
			m.logs.append("line 2")
		},
	}
	// deterministic order
	for _, name := range []string{"list", "with-error", "with-filter", "help-overlay", "contexts-pick", "namespaces-pick", "describe", "logs"} {
		run := states[name]
		run()
		view := m.View()
		lines := strings.Count(view, "\n") + 1
		if lines != m.height {
			t.Errorf("%s: frame has %d lines, want %d", name, lines, m.height)
		}
	}
}
