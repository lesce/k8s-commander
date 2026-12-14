// k8s-commander is a read-only kubectl TUI: browse Kubernetes resources,
// stream logs, describe objects, and switch contexts and namespaces.
package main

import (
	"flag"
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/lesce/k8s-commander/internal/ui"
)

// parseFlags resolves the kubeconfig selection. The value may be one
// file or a colon-separated list; each file becomes a switchable
// cluster in the TUI. Precedence: --kubeconfig flag >
// K8S_COMMANDER_KUBECONFIG env > kubectl's own default ($KUBECONFIG,
// ~/.kube/config).
func parseFlags(args []string) (string, error) {
	fs := flag.NewFlagSet("k8s-commander", flag.ContinueOnError)
	kubeconfig := fs.String(
		"kubeconfig",
		os.Getenv("K8S_COMMANDER_KUBECONFIG"),
		"kubeconfig file(s) to use, colon-separated; each file is a switchable cluster (defaults to $K8S_COMMANDER_KUBECONFIG)",
	)
	if err := fs.Parse(args); err != nil {
		return "", err
	}
	return *kubeconfig, nil
}

func main() {
	kubeconfig, err := parseFlags(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, "k8s-commander:", err)
		os.Exit(1)
	}
	p := tea.NewProgram(ui.New(kubeconfig), tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "k8s-commander:", err)
		os.Exit(1)
	}
}
