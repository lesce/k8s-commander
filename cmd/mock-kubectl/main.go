// mock-kubectl is a fake kubectl used to test k8s-commander without a
// cluster. It implements exactly the command surface k8s-commander
// uses, backed by embedded JSON fixtures.
//
//	K8S_COMMANDER_KUBECTL="go run ./cmd/mock-kubectl" ./bin/k8s-commander
package main

import (
	"embed"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"
)

//go:embed fixtures/*.json
var fixtures embed.FS

func main() {
	args := os.Args[1:]
	ctx := ""
	jsonpath := false
	var positional []string
	skipNext := false
	for _, a := range args {
		if skipNext {
			skipNext = false
			if strings.HasPrefix(a, "jsonpath=") {
				jsonpath = true
			}
			continue
		}
		switch {
		case a == "-o":
			skipNext = true
		case strings.HasPrefix(a, "--context="):
			ctx = strings.TrimPrefix(a, "--context=")
		case strings.HasPrefix(a, "-"):
			// other flags
		default:
			positional = append(positional, a)
		}
	}

	if len(positional) == 0 {
		fail("mock: no subcommand")
	}

	switch {
	case positional[0] == "config" && len(positional) > 1 && positional[1] == "view":
		kc := os.Getenv("KUBECONFIG")
		switch {
		case kc == "":
			// kubectl's default resolution: the classic 3-context fixture
			emit(map[string]any{
				"kind":            "Config",
				"current-context": "mock-dev",
				"contexts": []map[string]any{
					{"name": "mock-dev", "context": map[string]any{"cluster": "mock-dev-cluster", "user": "dev"}},
					{"name": "mock-prod", "context": map[string]any{"cluster": "mock-prod-cluster", "user": "prod", "namespace": "prod"}},
					{"name": "mock-broken", "context": map[string]any{"cluster": "mock-broken-cluster", "user": "broken"}},
				},
			})
		case strings.HasSuffix(kc, "cluster-a.yaml"):
			emit(map[string]any{
				"kind":            "Config",
				"current-context": "ctx-a",
				"contexts": []map[string]any{
					{"name": "ctx-a", "context": map[string]any{"cluster": "cluster-a", "user": "admin-a"}},
				},
			})
		case strings.HasSuffix(kc, "cluster-b.yaml"):
			emit(map[string]any{
				"kind":            "Config",
				"current-context": "ctx-b",
				"contexts": []map[string]any{
					{"name": "ctx-b", "context": map[string]any{"cluster": "cluster-b", "user": "admin-b"}},
				},
			})
		default:
			fail("mock: unexpected KUBECONFIG " + kc)
		}

	case positional[0] == "api-resources":
		if os.Getenv("MOCK_FAIL_APIRES") != "" {
			fail("error: you don't have permission to list api-resources")
		}
		// same table shape as real kubectl (v1.36 rejects `-o json`)
		fmt.Print(`NAME                              SHORTNAMES   APIVERSION                    NAMESPACED   KIND
bindings                                       v1                            true         Binding
componentstatuses                 cs           v1                            false        ComponentStatus
configmaps                        cm           v1                            true         ConfigMap
crontabs                          ct           stable.example.com/v1         true         CronTab
deployments                       deploy       apps/v1                       true         Deployment
events                            ev           v1                            true         Event
ingresses                         ing          networking.k8s.io/v1          true         Ingress
jobs                                           batch/v1                      true         Job
namespaces                        ns           v1                            false        Namespace
nodes                             no           v1                            false        Node
pods                              po           v1                            true         Pod
services                          svc          v1                            true         Service
`)

	case positional[0] == "get" && len(positional) >= 2:
		if ctx == "mock-broken" {
			fail("The connection to the server broken.example.com:6443 was refused - check that the kubelet is running")
		}
		// cluster pinning (ka/kb style): when the app passes a single
		// cluster kubeconfig file, key the data on the FILE, which
		// proves the switch actually pinned cluster-b
		switch {
		case strings.HasSuffix(os.Getenv("KUBECONFIG"), "cluster-b.yaml"):
			emit(map[string]any{"kind": "List", "apiVersion": "v1", "items": []any{}})
			return
		case strings.HasSuffix(os.Getenv("KUBECONFIG"), "cluster-a.yaml"):
			// fall through: serve the fixtures below
		case os.Getenv("KUBECONFIG") != "":
			fail("mock: unexpected KUBECONFIG " + os.Getenv("KUBECONFIG"))
		}
		resource := positional[1]
		if len(positional) >= 3 { // get <type> <name>
			name := positional[2]
			if jsonpath && (resource == "pod" || resource == "pods") {
				if strings.HasPrefix(name, "multi") {
					fmt.Println("app sidecar")
				} else {
					fmt.Println("app")
				}
				return
			}
			emitFile(resource)
			return
		}
		if resource == "namespaces" && jsonpath {
			fmt.Println("default")
			fmt.Println("kube-system")
			fmt.Println("prod")
			return
		}
		if ctx == "mock-prod" {
			emit(map[string]any{"kind": "List", "apiVersion": "v1", "items": []any{}})
			return
		}
		emitFile(resource)

	case positional[0] == "describe" && len(positional) >= 3:
		if ctx == "mock-broken" {
			fail("The connection to the server broken.example.com:6443 was refused")
		}
		name := positional[len(positional)-1]
		fmt.Printf("Name:             %s\nNamespace:        default\nPriority:         0\nNode:             mock-control-plane/192.168.64.2\nStart Time:       Mon, 1 Jan 2026 10:00:00 +0000\nStatus:           Running\nIP:               10.244.0.5\nContainers:\n  app:\n    Image:      nginx:1.27\n    Port:       80/TCP\n    State:      Running\nConditions:\n  Type           Status\n  Ready          True\nEvents:\n  Type    Reason     Age   From               Message\n  ----    ------     ----  ----               -------\n  Normal  Scheduled  2m    default-scheduler  Successfully assigned default/%s to mock-control-plane\n  Warning  Message    1m    kubelet           This is an intentionally very long event message used to exercise word wrapping inside the describe view, because kubectl describe output lines can exceed the terminal width and must not be cut off but wrapped at spaces instead, mid-sentence, ideally without breaking anything.\n", name, name)

	case positional[0] == "exec" && len(positional) >= 2:
		// a fake interactive shell: prints a banner and exits. It must
		// NOT read stdin, or non-TTY test harnesses would hang waiting
		// for EOF on a pipe that never closes.
		pod := positional[1]
		container := "default"
		for _, a := range args {
			if strings.HasPrefix(a, "--container=") {
				container = strings.TrimPrefix(a, "--container=")
			}
		}
		fmt.Printf("mock shell: connected to %s (container %s)\n", pod, container)
		fmt.Println("mock shell: exit 0")

	case positional[0] == "logs" && len(positional) >= 2:
		pod := positional[len(positional)-1]
		container := "all"
		for _, a := range args {
			if strings.HasPrefix(a, "--container=") {
				container = strings.TrimPrefix(a, "--container=")
			}
		}
		i := 0
		for {
			fmt.Printf("2026-01-01T00:%02d:%02dZ [%s] hello from %s, tick %d\n", i/60, i%60, container, pod, i)
			i++
			time.Sleep(100 * time.Millisecond)
		}

	default:
		fail(fmt.Sprintf("mock: unsupported subcommand (positional: %v)", positional))
	}
}

func emit(v any) {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		panic(err)
	}
}

func emitFile(name string) {
	b, err := fixtures.ReadFile("fixtures/" + name + ".json")
	if err != nil {
		fail("mock: missing fixture " + name + ".json")
	}
	os.Stdout.Write(b)
}

func fail(msg string) {
	fmt.Fprintln(os.Stderr, msg)
	os.Exit(1)
}
