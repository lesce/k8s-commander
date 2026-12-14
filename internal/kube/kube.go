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

// Kubeconfig, when set, is passed to kubectl as the KUBECONFIG
// environment variable. A single path or a colon-separated list works,
// with the same merge semantics as kubectl itself: contexts from all
// listed files are available and picking a context selects its
// cluster. (The list is passed via env, not the --kubeconfig flag,
// because only KUBECONFIG merges multiple files.) This is how shell
// shortcuts like `alias ka='kubectl --kubeconfig=…'` translate to the
// TUI: aliases cannot be exec'd, but their kubeconfig can.
var Kubeconfig string

// childEnv returns the environment for kubectl child processes.
// Setting Kubeconfig overrides any inherited KUBECONFIG (os/exec keeps
// the last occurrence of a duplicated key).
func childEnv() []string {
	if Kubeconfig == "" {
		return nil
	}
	return append(os.Environ(), "KUBECONFIG="+Kubeconfig)
}

// Context describes one kubeconfig context.
type Context struct {
	Name      string
	Cluster   string
	AuthInfo  string
	Namespace string
	Current   bool
}

// Client runs kubectl commands, pinned to a context and namespace.
// Empty Namespace means "use the context default"; Namespace "all"
// means --all-namespaces.
type Client struct {
	Context   string
	Namespace string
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
	cmd.Env = childEnv()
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

// Contexts returns all contexts in the kubeconfig and the current one.
func Contexts() ([]Context, string, error) {
	cmd := exec.Command(KubectlPath(), "config", "view", "-o", "json")
	cmd.Env = childEnv()
	out, err := cmd.Output()
	if err != nil {
		return nil, "", fmt.Errorf("kubectl config view: %w", err)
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

// RawGet returns the raw JSON of a single object (used by tests and helpers).
func (c *Client) RawGet(kindSpecific bool, resource, name string) (string, error) {
	return c.run(kindSpecific, "get", resource, name, "-o", "json")
}
