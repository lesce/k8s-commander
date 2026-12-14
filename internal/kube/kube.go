// Package kube wraps the kubectl CLI. All cluster access goes through
// kubectl so the tool stays in sync with the user's credentials,
// plugins and custom resource definitions without linking the
// heavyweight client-go library.
package kube

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// KubectlPath returns the kubectl binary to invoke. It can be
// overridden with the K8S_COMMANDER_KUBECTL environment variable, which
// is also how end-to-end tests drive the UI with a mock.
func KubectlPath() string {
	if p := strings.TrimSpace(os.Getenv("K8S_COMMANDER_KUBECTL")); p != "" {
		return p
	}
	return "kubectl"
}

// Context describes one kubeconfig context.
type Context struct {
	Name      string
	Cluster   string
	AuthInfo  string
	Namespace string
	Current   bool
}

// Cluster is one kubeconfig file with its contexts. Each file is read
// separately, which is what makes per-cluster switching work even when
// two files define contexts with the same name (kubectl's merged view
// silently keeps only the first file's definition in that case).
type Cluster struct {
	Name     string // display name: file base name ("" for kubectl's default)
	Path     string // "" means kubectl's own default resolution
	Contexts []Context
	Current  string
	Err      error // set when the file could not be read
}

// DisplayName renders a kubeconfig path for the UI (base name without
// extension; empty path = kubectl's default).
func DisplayName(path string) string {
	if path == "" {
		return "(default)"
	}
	name := filepath.Base(path)
	for _, ext := range []string{".yaml", ".yml", ".json", ".conf"} {
		name = strings.TrimSuffix(name, ext)
	}
	return name
}

// Clusters enumerates the kubeconfig files in kubeconfig (colon-
// separated like kubectl; empty means kubectl's default resolution).
// Unreadable files are returned with Err set so the UI can show why a
// cluster is missing instead of hiding it.
func Clusters(kubeconfig string) []Cluster {
	if kubeconfig == "" {
		cl := Cluster{Name: "", Path: ""}
		cl.Contexts, cl.Current, cl.Err = contextsFor("")
		return []Cluster{cl}
	}
	var clusters []Cluster
	for _, p := range filepath.SplitList(kubeconfig) {
		if p == "" {
			continue
		}
		cl := Cluster{Name: DisplayName(p), Path: p}
		// kubectl itself treats a missing kubeconfig file as an empty
		// config (no error), which would look like "no contexts" —
		// report it explicitly instead
		if _, statErr := os.Stat(p); statErr != nil {
			cl.Err = fmt.Errorf("file not found")
		} else {
			cl.Contexts, cl.Current, cl.Err = contextsFor(p)
		}
		clusters = append(clusters, cl)
	}
	return clusters
}

// contextsFor loads the contexts of one kubeconfig path. An empty path
// lets kubectl resolve the config itself (inherited $KUBECONFIG or
// ~/.kube/config).
func contextsFor(path string) ([]Context, string, error) {
	cmd := exec.Command(KubectlPath(), "config", "view", "-o", "json")
	if path != "" {
		cmd.Env = append(os.Environ(), "KUBECONFIG="+path)
	}
	out, err := cmd.Output()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return nil, "", fmt.Errorf("kubectl config view: %s", msg)
	}
	var cfg kubeconfig
	if err := json.Unmarshal(out, &cfg); err != nil {
		return nil, "", fmt.Errorf("parse kubeconfig: %w", err)
	}
	ctxs := make([]Context, 0, len(cfg.Contexts))
	for _, c := range cfg.Contexts {
		ctxs = append(ctxs, Context{
			Name:      c.Name,
			Cluster:   c.Context.Cluster,
			AuthInfo:  c.Context.User,
			Namespace: c.Context.Namespace,
			Current:   c.Name == cfg.CurrentContext,
		})
	}
	return ctxs, cfg.CurrentContext, nil
}

// Client runs kubectl commands, pinned to a kubeconfig file, a context
// and a namespace.
//
// Kubeconfig is passed to kubectl as the KUBECONFIG environment
// variable (empty means "let kubectl decide" — inherited $KUBECONFIG
// or ~/.kube/config). Pinning a single file per cluster, like the
// shell aliases ka/kb do, is what lets the UI switch clusters even
// when context names collide across files.
type Client struct {
	Kubeconfig string
	Context    string
	Namespace  string // "" = context default; "all" = --all-namespaces
}

// env returns the child process environment; a non-empty Kubeconfig
// overrides any inherited KUBECONFIG (os/exec keeps the last
// occurrence of a duplicated key).
func (c *Client) env() []string {
	if c.Kubeconfig == "" {
		return nil
	}
	return append(os.Environ(), "KUBECONFIG="+c.Kubeconfig)
}

// args splices the persistent context/namespace flags into a kubectl
// argument list. Global flags may appear anywhere in kubectl argv, so
// prepending is always safe.
func (c *Client) args(kindSpecific bool, args ...string) []string {
	var out []string
	if c.Context != "" {
		out = append(out, "--context="+c.Context)
	}
	ns := c.Namespace
	if !kindSpecific { // cluster-scoped resources ignore namespaces
		ns = ""
	}
	switch {
	case kindSpecific && ns == "all":
		out = append(out, "--all-namespaces")
	case kindSpecific && ns != "" && ns != "all":
		out = append(out, "--namespace="+ns)
	}
	return append(out, args...)
}

func (c *Client) run(kindSpecific bool, args ...string) (string, error) {
	full := append([]string{KubectlPath()}, c.args(kindSpecific, args...)...)
	cmd := exec.Command(full[0], full[1:]...)
	cmd.Env = c.env()
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return stdout.String(), fmt.Errorf("%s", msg)
	}
	return stdout.String(), nil
}

// kubeconfig shape (subset) returned by `kubectl config view -o json`.
type kubeconfig struct {
	Contexts []struct {
		Name    string `json:"name"`
		Context struct {
			Cluster   string `json:"cluster"`
			User      string `json:"user"`
			Namespace string `json:"namespace"`
		} `json:"context"`
	} `json:"contexts"`
	CurrentContext string `json:"current-context"`
}

// Namespaces lists namespace names on the selected context.
func (c *Client) Namespaces() ([]string, error) {
	out, err := c.run(false, "get", "namespaces", "-o", "jsonpath={range .items[*]}{.metadata.name}{\"\\n\"}{end}")
	if err != nil {
		return nil, fmt.Errorf("list namespaces: %s", err)
	}
	var names []string
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		if l != "" {
			names = append(names, l)
		}
	}
	return names, nil
}

// Describe returns `kubectl describe` output for one object.
func (c *Client) Describe(kindSpecific bool, resource, name string) (string, error) {
	out, err := c.run(kindSpecific, "describe", resource, name)
	if err != nil {
		return "", fmt.Errorf("describe: %s", err)
	}
	return out, nil
}

// PodContainers returns the container names of a pod.
func (c *Client) PodContainers(pod string) ([]string, error) {
	out, err := c.run(true, "get", "pod", pod, "-o", "jsonpath={.spec.containers[*].name}")
	if err != nil {
		return nil, fmt.Errorf("get pod containers: %s", err)
	}
	var names []string
	for _, n := range strings.Fields(strings.TrimSpace(out)) {
		if n != "" {
			names = append(names, n)
		}
	}
	return names, nil
}

// shellScript prefers bash and falls back to sh, so any image with a
// POSIX shell gets a session. Run via sh -c so the fallback happens
// inside the container.
const shellScript = "command -v bash >/dev/null 2>&1 && exec bash || exec sh"

// ExecShellCmd builds the interactive `kubectl exec -it` command for a
// pod. The caller runs it attached to the terminal (tea.ExecProcess):
// the TUI suspends, kubectl owns the TTY, and the UI resumes when the
// shell exits. An empty container lets kubectl pick the default one.
func (c *Client) ExecShellCmd(pod, container string) *exec.Cmd {
	args := []string{"exec", "-it"}
	if container != "" {
		args = append(args, "--container="+container)
	}
	args = append(args, pod, "--", "sh", "-c", shellScript)
	full := append([]string{KubectlPath()}, c.args(true, args...)...)
	cmd := exec.Command(full[0], full[1:]...)
	cmd.Env = c.env()
	return cmd
}

// RawGet returns the raw JSON of a single object (used by tests and helpers).
func (c *Client) RawGet(kindSpecific bool, resource, name string) (string, error) {
	return c.run(kindSpecific, "get", resource, name, "-o", "json")
}
