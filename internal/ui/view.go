package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/lesce/k8s-commander/internal/kube"
)

const helpText = `  k8s-commander — keys

  ↑/↓ or j/k     move selection
  enter          describe selected object
  1..6           pods · deployments · services · nodes · events · namespaces
  :              jump to any resource type (e.g. :ingresses, :crds, :cm)
  /              filter by name
  c              switch cluster context
  n              switch namespace (or all namespaces)
  l              stream logs of selected pod
  s              open a shell in the selected pod (bash, falls back to sh)
  r              refresh now
  a              pause/resume auto-refresh (5s)
  g / G          top / bottom
  q              quit (esc goes back one level)

  k8s-commander's UI is read-only: it never mutates your cluster.
  The shell (s) runs inside the pod — what happens there is on you.`

// lineCount is the rendered height of the picker, used to shrink the
// table behind it.
func (p *picker) lineCount() int {
	return p.visibleRows() + 5 // title + filter + hint + box borders
}

func keyHint(keys, label string) string {
	return keyStyle.Render(keys) + dimStyle.Render(" "+label)
}

func (m Model) View() string {
	if m.width == 0 {
		return "starting…"
	}
	var b strings.Builder
	b.WriteString(m.headerView())
	b.WriteString("\n")
	if m.overlay != overlayNone {
		if m.overlay == overlayHelp {
			b.WriteString(pickerBoxStyle.Render(helpText))
		} else {
			b.WriteString(m.picker.view())
		}
		b.WriteString("\n")
	}
	b.WriteString(m.bodyView())
	b.WriteString("\n")
	b.WriteString(m.statusView())
	b.WriteString("\n")
	b.WriteString(m.footerView())
	return b.String()
}

func (m Model) headerView() string {
	left := titleStyle.Render("k8s-commander")
	ctx := dimStyle.Render(" ctx ") + headerStyle.Render(displayCtx(m.contextName))
	ns := dimStyle.Render(" ns ") + headerStyle.Render(displayNS(m.kube.Namespace))

	var right []string
	right = append(right, left, ctx, ns)
	// show which cluster (kubeconfig file) is active when several exist
	if len(m.clusters) > 1 && m.clusterPath != "" {
		right = append(right, dimStyle.Render(" cl ")+headerStyle.Render(kube.DisplayName(m.clusterPath)))
	}
	if m.resource.Name != "" {
		label := m.resource.Kind
		if label == "" {
			label = m.resource.Name
		}
		n := ""
		if m.listing != nil {
			n = fmt.Sprintf(" (%d)", len(m.filteredRows()))
		}
		right = append(right, dimStyle.Render(" ")+headerStyle.Render(strings.ToLower(label)+n))
	}
	if m.filter != "" {
		right = append(right, warnStyle.Render(" /"+m.filter))
	}
	info := lipgloss.JoinHorizontal(lipgloss.Top, right...)
	sep := lipgloss.NewStyle().Foreground(lipgloss.Color("238")).
		Render(strings.Repeat("─", max(0, m.width)))
	return info + "\n" + sep
}

func (m Model) bodyView() string {
	switch m.mode {
	case viewDescribe:
		return m.describeTitle + "\n" + m.describe.View()
	case viewLogs:
		follow := ""
		if !m.logs.follow {
			follow = dimStyle.Render("  (paused — G to resume follow)")
		}
		return m.logsTitle + follow + "\n" + m.logs.view()
	}

	// list mode
	if !m.contextsLoaded {
		return lipgloss.Place(m.width, m.bodyHeight(), lipgloss.Center, lipgloss.Center,
			dimStyle.Render("loading…"))
	}
	if m.totalContexts() == 0 {
		return lipgloss.Place(m.width, m.bodyHeight(), lipgloss.Center, lipgloss.Center,
			dimStyle.Render(emptyStateText()))
	}
	if m.listing == nil {
		if m.errMsg != "" {
			return lipgloss.Place(m.width, m.bodyHeight(), lipgloss.Center, lipgloss.Center,
				errStyle.Render(" ✗ "+m.errMsg))
		}
		return lipgloss.Place(m.width, m.bodyHeight(), lipgloss.Center, lipgloss.Center,
			dimStyle.Render("loading…"))
	}
	return m.tview.view()
}

func emptyStateText() string {
	return `No Kubernetes contexts found.

k8s-commander drives kubectl, so it needs a kubeconfig
with at least one context. Create one with e.g.:

    kind create cluster
    minikube start
    kubectl config set-context my-ctx

then press r to refresh.`
}

func (m Model) statusView() string {
	switch m.input {
	case inputCommand:
		return m.cmdInput.View()
	case inputFilter:
		return m.filterInput.View()
	}
	if m.errMsg != "" {
		return errStyle.Render(" ✗ " + truncateLine(m.errMsg, m.width-4))
	}
	if m.loading {
		return dimStyle.Render(" … loading " + m.resource.Name)
	}
	if m.status != "" {
		return dimStyle.Render(" " + truncateLine(m.status, m.width-2))
	}
	return ""
}

func truncateLine(s string, n int) string {
	// status/error can be multi-line; flatten for the status bar
	s = strings.ReplaceAll(s, "\n", " ⏎ ")
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

func (m Model) footerView() string {
	if m.overlay != overlayNone {
		return dimStyle.Render(" enter select · esc close")
	}
	switch m.mode {
	case viewDescribe:
		return strings.Join([]string{
			keyHint("↑/↓ j/k", "scroll"),
			keyHint("g/G", "top/end"),
			keyHint("esc", "back"),
		}, dimStyle.Render(" · "))
	case viewLogs:
		return strings.Join([]string{
			keyHint("↑/↓ j/k", "scroll"),
			keyHint("G", "follow end"),
			keyHint("esc", "back"),
		}, dimStyle.Render(" · "))
	}
	auto := keyHint("a", "auto-on")
	if !m.autoRefresh {
		auto = keyHint("a", "auto-paused")
	}
	return strings.Join([]string{
		keyHint("enter", "describe"),
		keyHint("l", "logs"),
		keyHint("s", "shell"),
		keyHint("1-6", "resource"),
		keyHint(":", "type"),
		keyHint("/", "filter"),
		keyHint("c", "context"),
		keyHint("n", "namespace"),
		keyHint("r", "refresh"),
		auto,
		keyHint("?", "help"),
		keyHint("q", "quit"),
	}, dimStyle.Render(" · "))
}

// colorizeCell adds color to well-known status values.
func colorizeCell(title, value string) string {
	switch title {
	case "STATUS":
		switch value {
		case "Running", "Completed", "Active", "Ready", "Succeeded", "Bound":
			return okStyle.Render(value)
		case "Pending", "Terminating", "ContainerCreating", "Unknown", "Phase":
			return warnStyle.Render(value)
		default:
			if strings.Contains(value, "BackOff") ||
				strings.Contains(value, "Error") ||
				strings.Contains(value, "Failed") ||
				strings.Contains(value, "NotReady") ||
				strings.Contains(value, "Evicted") {
				return errStyle.Render(value)
			}
			return warnStyle.Render(value)
		}
	case "TYPE":
		if value == "Normal" {
			return okStyle.Render(value)
		}
		return errStyle.Render(value)
	case "READY":
		parts := strings.SplitN(value, "/", 2)
		if len(parts) == 2 && parts[0] == parts[1] {
			return okStyle.Render(value)
		}
		if len(parts) == 2 && parts[0] == "0" {
			return errStyle.Render(value)
		}
		return warnStyle.Render(value)
	}
	return value
}
