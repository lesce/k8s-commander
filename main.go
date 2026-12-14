// k8s-commander is a read-only kubectl TUI: browse Kubernetes resources,
// stream logs, describe objects, and switch contexts and namespaces.
package main

import (
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/lesce/k8s-commander/internal/ui"
)

func main() {
	p := tea.NewProgram(ui.New(), tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "k8s-commander:", err)
		os.Exit(1)
	}
}
