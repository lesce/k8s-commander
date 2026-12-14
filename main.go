// k8s-commander is a read-only kubectl TUI: browse Kubernetes resources,
// stream logs, describe objects, and switch contexts and namespaces.
package main

import (
	"flag"
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/lesce/k8s-commander/internal/kube"
	"github.com/lesce/k8s-commander/internal/ui"
)

// parseFlags resolves the kubectl kubeconfig selection. The value may
// be one file or a colon-separated list (merged like kubectl's
// KUBECONFIG). Precedence: --kubeconfig flag > K8S_COMMANDER_KUBECONFIG
// env > whatever kubectl itself picks ($KUBECONFIG, ~/.kube/config).
func parseFlags(args []string) (string, error) {
	fs := flag.NewFlagSet("k8s-commander", flag.ContinueOnError)
	kubeconfig := fs.String(
		"kubeconfig",
		os.Getenv("K8S_COMMANDER_KUBECONFIG"),
		"kubeconfig file(s) to use, colon-separated (merged like $KUBECONFIG); defaults to $K8S_COMMANDER_KUBECONFIG",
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
	kube.Kubeconfig = kubeconfig

	p := tea.NewProgram(ui.New(), tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "k8s-commander:", err)
		os.Exit(1)
	}
}
