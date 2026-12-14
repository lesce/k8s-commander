package kube

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

var mockKubectl string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "k8s-commander-test")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(dir)
	bin := filepath.Join(dir, "mock-kubectl")
	out, err := exec.Command("go", "build", "-o", bin, "github.com/lesce/k8s-commander/cmd/mock-kubectl").CombinedOutput()
	if err != nil {
		panic("build mock-kubectl: " + string(out))
	}
	mockKubectl = bin
	os.Exit(m.Run())
}

func withMock(t *testing.T) {
	t.Helper()
	t.Setenv("K8S_COMMANDER_KUBECTL", mockKubectl)
}

// echoKubectl installs a tiny script that echoes its environment's
// KUBECONFIG and its argv, one per line.
func echoKubectl(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	script := filepath.Join(dir, "echo-kubectl")
	body := "#!/bin/sh\n" +
		"[ -n \"$KUBECONFIG\" ] && printf 'KUBECONFIG=%s\\n' \"$KUBECONFIG\"\n" +
		"for a in \"$@\"; do printf '%s\\n' \"$a\"; done\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("K8S_COMMANDER_KUBECTL", script)
}

func TestArgsInjection(t *testing.T) {
	echoKubectl(t)
	c := &Client{Context: "dev-ctx", Namespace: "staging"}

	run := func(kindSpecific bool, args ...string) []string {
		out, err := c.run(kindSpecific, args...)
		if err != nil {
			t.Fatalf("run: %v", err)
		}
		return strings.Fields(out)
	}

	got := run(true, "get", "pods")
	want := []string{"--context=dev-ctx", "--namespace=staging", "get", "pods"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("namespaced args = %v, want %v", got, want)
	}

	got = run(false, "get", "nodes")
	want = []string{"--context=dev-ctx", "get", "nodes"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("cluster-scoped args = %v, want %v", got, want)
	}

	c.Namespace = "all"
	got = run(true, "get", "pods")
	want = []string{"--context=dev-ctx", "--all-namespaces", "get", "pods"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("all-ns args = %v, want %v", got, want)
	}

	c.Context = ""
	got = run(true, "get", "pods")
	want = []string{"--all-namespaces", "get", "pods"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("no-context args = %v, want %v", got, want)
	}
}

func TestKubeconfigInjection(t *testing.T) {
	echoKubectl(t)
	c := &Client{
		Kubeconfig: "$HOME/.kube/cluster-a:$HOME/.kube/cluster-b",
		Context:    "ctx-a",
		Namespace:  "default",
	}
	out, err := c.run(true, "get", "pods")
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	got := strings.Join(strings.Fields(out), " ")
	want := "KUBECONFIG=$HOME/.kube/cluster-a:$HOME/.kube/cluster-b --context=ctx-a --namespace=default get pods"
	if got != want {
		t.Errorf("kubeconfig env+args = %v, want %v", got, want)
	}

	// A pinned single file (ka/kb style) suppresses any inherited
	// KUBECONFIG: the pinned file wins.
	t.Setenv("KUBECONFIG", "/inherited/other.yaml")
	c2 := &Client{Kubeconfig: "/pinned/cluster-a.yaml"}
	out2, err := c2.run(false, "get", "nodes")
	if err != nil {
		t.Fatalf("run pinned: %v", err)
	}
	if !strings.Contains(out2, "KUBECONFIG=/pinned/cluster-a.yaml") ||
		strings.Contains(out2, "KUBECONFIG=/inherited/other.yaml") {
		t.Errorf("pinned kubeconfig = %v", strings.Fields(out2))
	}
}

// TestClusters enumerates kubeconfig files with the real kubectl
// binary (offline: config view needs no cluster).
func TestClusters(t *testing.T) {
	t.Setenv("K8S_COMMANDER_KUBECTL", "")
	a := "../../testdata/kubeconfigs/cluster-a.yaml"
	b := "../../testdata/kubeconfigs/cluster-b.yaml"

	// a single file becomes one cluster
	clusters := Clusters(a)
	if len(clusters) != 1 {
		t.Fatalf("single file clusters = %d, want 1", len(clusters))
	}
	if clusters[0].Name != "cluster-a" || clusters[0].Path != a {
		t.Errorf("cluster = %+v", clusters[0])
	}
	if clusters[0].Err != nil || len(clusters[0].Contexts) != 1 ||
		clusters[0].Contexts[0].Name != "ctx-a" || clusters[0].Current != "ctx-a" {
		t.Errorf("cluster-a = %+v", clusters[0])
	}

	// both files: two clusters, each keeping its own context — even if
	// the context NAMES were identical across files
	clusters = Clusters(a + ":" + b)
	if len(clusters) != 2 {
		t.Fatalf("two files clusters = %d, want 2", len(clusters))
	}
	if clusters[1].Name != "cluster-b" || clusters[1].Contexts[0].Name != "ctx-b" {
		t.Errorf("cluster-b = %+v", clusters[1])
	}

	// a missing file is surfaced as a broken cluster, not hidden
	clusters = Clusters(a + ":testdata/kubeconfigs/does-not-exist.yaml")
	if len(clusters) != 2 || clusters[1].Err == nil {
		t.Errorf("missing file: %+v", clusters)
	}

	// empty kubeconfig = kubectl's own default resolution
	if clusters = Clusters(""); len(clusters) != 1 || clusters[0].Path != "" {
		t.Errorf("default cluster = %+v", clusters)
	}
}

// TestClustersWithMock checks the mock-backed enumeration the UI
// e2e tests rely on.
func TestClustersWithMock(t *testing.T) {
	withMock(t)
	a := "../../testdata/kubeconfigs/cluster-a.yaml"
	b := "../../testdata/kubeconfigs/cluster-b.yaml"
	clusters := Clusters(a + ":" + b)
	if len(clusters) != 2 || clusters[0].Err != nil || clusters[1].Err != nil {
		t.Fatalf("clusters = %+v", clusters)
	}
	if len(clusters[0].Contexts) != 1 || clusters[0].Contexts[0].Name != "ctx-a" {
		t.Errorf("cluster-a contexts = %+v", clusters[0].Contexts)
	}
	if len(clusters[1].Contexts) != 1 || clusters[1].Contexts[0].Name != "ctx-b" {
		t.Errorf("cluster-b contexts = %+v", clusters[1].Contexts)
	}

	// default resolution still returns the legacy 3 contexts
	clusters = Clusters("")
	if len(clusters) != 1 || len(clusters[0].Contexts) != 3 {
		t.Errorf("default contexts = %+v", clusters)
	}
}

func TestAPIResourcesAndFind(t *testing.T) {
	withMock(t)
	c := &Client{Context: "mock-dev"}
	res, err := c.APIResources()
	if err != nil {
		t.Fatalf("APIResources: %v", err)
	}
	if len(res) != 12 {
		t.Fatalf("catalog size = %d, want 12", len(res))
	}
	// jobs has no shortnames: exercises the optional-column row parsing
	var jobs APIResource
	for _, r := range res {
		if r.Name == "jobs" {
			jobs = r
		}
	}
	if jobs.Kind != "Job" || !jobs.Namespaced || len(jobs.ShortNames) != 0 {
		t.Errorf("jobs entry = %+v", jobs)
	}
	cases := map[string]string{
		"pods":        "pods",
		"po":          "pods",
		"pod":         "pods",
		"Pod":         "pods",
		"deploy":      "deployments",
		"svc":         "services",
		"nodes":       "nodes",
		"ns":          "namespaces",
		"crontabs":    "crontabs",
		"ct":          "crontabs",
		"CronTab":     "crontabs",
		"nonexistent": "",
	}
	for in, want := range cases {
		got, ok := FindResource(res, in)
		if want == "" {
			if ok {
				t.Errorf("FindResource(%q) = %q, want not found", in, got.Name)
			}
			continue
		}
		if !ok || got.Name != want {
			t.Errorf("FindResource(%q) = %q (ok=%v), want %q", in, got.Name, ok, want)
		}
	}
	// namespaced flag comes from the catalog
	_, ok := FindResource(res, "nodes")
	if ok {
		node, _ := FindResource(res, "nodes")
		if node.Namespaced {
			t.Error("nodes should not be namespaced")
		}
	}
}

func rowByName(t *testing.T, l *Listing, name string) Row {
	t.Helper()
	for _, r := range l.Rows {
		if r.Name == name {
			return r
		}
	}
	t.Fatalf("row %q not found", name)
	return Row{}
}

var ageRe = regexp.MustCompile(`^\d+[smhdy]$|^\d+d\d+h$`)

func TestListPods(t *testing.T) {
	withMock(t)
	c := &Client{Context: "mock-dev", Namespace: "default"}
	l, err := c.List(APIResource{Name: "pods", Namespaced: true, Kind: "Pod"})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	wantCols := []string{"NAME", "READY", "STATUS", "RESTARTS", "AGE", "NODE", "IP"}
	for i, c := range l.Columns {
		if c.Title != wantCols[i] {
			t.Errorf("column %d = %q, want %q", i, c.Title, wantCols[i])
		}
	}
	if len(l.Rows) != 6 {
		t.Fatalf("rows = %d, want 6", len(l.Rows))
	}

	web := rowByName(t, l, "web-7d9c5f6b8-x2k4p")
	if web.Cells[1] != "1/1" || web.Cells[2] != "Running" || web.Cells[3] != "3" {
		t.Errorf("web row = %v", web.Cells)
	}
	if web.Cells[5] != "mock-worker" || web.Cells[6] != "10.244.0.5" {
		t.Errorf("web node/ip = %v", web.Cells[5:])
	}
	if !ageRe.MatchString(web.Cells[4]) {
		t.Errorf("web age %q not an age", web.Cells[4])
	}

	crashy := rowByName(t, l, "crashy-6b8d4e2f9-p1o2l")
	if crashy.Cells[1] != "0/1" || crashy.Cells[2] != "CrashLoopBackOff" || crashy.Cells[3] != "42" {
		t.Errorf("crashy row = %v", crashy.Cells)
	}

	completed := rowByName(t, l, "completed-28f5d")
	if completed.Cells[2] != "Completed" {
		t.Errorf("completed status = %q, want Completed", completed.Cells[2])
	}

	pending := rowByName(t, l, "pending-x9c2v")
	if pending.Cells[2] != "Pending" {
		t.Errorf("pending status = %q, want Pending (ContainerCreating filtered)", pending.Cells[2])
	}

	multi := rowByName(t, l, "multi-5f4d9b7c8-y3z1q")
	if multi.Cells[1] != "2/2" {
		t.Errorf("multi ready = %q, want 2/2", multi.Cells[1])
	}

	init := rowByName(t, l, "initpod-77f8d")
	if init.Cells[3] != "3" { // 2 init + 1 main
		t.Errorf("initpod restarts = %q, want 3 (init+main)", init.Cells[3])
	}
}

func TestListDeployments(t *testing.T) {
	withMock(t)
	c := &Client{Context: "mock-dev", Namespace: "default"}
	l, err := c.List(APIResource{Name: "deployments", Namespaced: true, Kind: "Deployment"})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(l.Rows) != 3 {
		t.Fatalf("rows = %d, want 3", len(l.Rows))
	}
	if got := rowByName(t, l, "web").Cells[1]; got != "3/3" {
		t.Errorf("web ready = %q, want 3/3", got)
	}
	if got := rowByName(t, l, "api").Cells[1]; got != "2/3" {
		t.Errorf("api ready = %q, want 2/3", got)
	}
	if got := rowByName(t, l, "worker").Cells[3]; got != "0" {
		t.Errorf("worker available = %q, want 0", got)
	}
}

func TestListServices(t *testing.T) {
	withMock(t)
	c := &Client{Context: "mock-dev", Namespace: "default"}
	l, err := c.List(APIResource{Name: "services", Namespaced: true, Kind: "Service"})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	web := rowByName(t, l, "web")
	if web.Cells[1] != "NodePort" || web.Cells[3] != "80/TCP:30180" {
		t.Errorf("web row = %v", web.Cells)
	}
	api := rowByName(t, l, "api")
	if api.Cells[3] != "8080/TCP,9090/TCP" {
		t.Errorf("api ports = %q, want 8080/TCP,9090/TCP", api.Cells[3])
	}
}

func TestListNodes(t *testing.T) {
	withMock(t)
	c := &Client{Context: "mock-dev"}
	l, err := c.List(APIResource{Name: "nodes", Namespaced: false, Kind: "Node"})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	cp := rowByName(t, l, "mock-control-plane")
	if cp.Cells[1] != "Ready" || cp.Cells[2] != "control-plane" || cp.Cells[4] != "v1.36.1" {
		t.Errorf("control-plane row = %v", cp.Cells)
	}
	worker := rowByName(t, l, "mock-worker")
	if worker.Cells[2] != "<none>" {
		t.Errorf("worker roles = %q, want <none>", worker.Cells[2])
	}
}

func TestListEvents(t *testing.T) {
	withMock(t)
	c := &Client{Context: "mock-dev", Namespace: "default"}
	l, err := c.List(APIResource{Name: "events", Namespaced: true, Kind: "Event"})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(l.Rows) != 3 {
		t.Fatalf("rows = %d, want 3", len(l.Rows))
	}
	warn := rowByName(t, l, "crashy-6b8d4e2f9-p1o2l.17c4a0c2f3ef4")
	if warn.Cells[1] != "Warning" || warn.Cells[3] != "Pod/crashy-6b8d4e2f9-p1o2l" {
		t.Errorf("warning event row = %v", warn.Cells)
	}
}

func TestListGenericCRD(t *testing.T) {
	withMock(t)
	c := &Client{Context: "mock-dev", Namespace: "default"}
	l, err := c.List(APIResource{Name: "crontabs", Namespaced: true, Kind: "CronTab"})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(l.Columns) != 2 || l.Columns[0].Title != "NAME" || l.Columns[1].Title != "AGE" {
		t.Errorf("generic columns = %v", l.Columns)
	}
	if len(l.Rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(l.Rows))
	}
}

func TestListEmptyAndBrokenContexts(t *testing.T) {
	withMock(t)
	prod := &Client{Context: "mock-prod", Namespace: "default"}
	l, err := prod.List(APIResource{Name: "pods", Namespaced: true})
	if err != nil || len(l.Rows) != 0 {
		t.Errorf("prod list = (%d rows, err %v), want 0 rows", len(l.Rows), err)
	}

	broken := &Client{Context: "mock-broken", Namespace: "default"}
	if _, err := broken.List(APIResource{Name: "pods", Namespaced: true}); err == nil {
		t.Fatal("broken context should error")
	} else if !strings.Contains(err.Error(), "refused") {
		t.Errorf("broken error = %q, want connection refused text", err.Error())
	}
}

// TestParseAPIResourcesTable covers the header-driven parser against
// kubectl output variants: current APIVERSION columns, the older
// APIGROUP header, multi-entry shortnames and rows without shortnames.
func TestParseAPIResourcesTable(t *testing.T) {
	// current format (kubectl ≥1.20)
	out := `NAME                              SHORTNAMES   APIVERSION                    NAMESPACED   KIND
pods                              po           v1                            true         Pod
customresourcedefinitions         crd,crds     apiextensions.k8s.io/v1      false        CustomResourceDefinition
jobs                                           batch/v1                      true         Job
services                          svc          v1                            true         Service
`
	res, err := parseAPIResourcesTable(out)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(res) != 4 {
		t.Fatalf("rows = %d, want 4", len(res))
	}
	if res[0].Kind != "Pod" || !res[0].Namespaced {
		t.Errorf("pods = %+v", res[0])
	}
	if res[1].Name != "customresourcedefinitions" || res[1].Namespaced {
		t.Errorf("crds = %+v", res[1])
	}
	if len(res[1].ShortNames) != 2 || res[1].ShortNames[1] != "crds" {
		t.Errorf("crd shortnames = %v", res[1].ShortNames)
	}
	if len(res[2].ShortNames) != 0 {
		t.Errorf("jobs shortnames = %v, want none", res[2].ShortNames)
	}

	// older APIGROUP header still parses
	out = `NAME                       SHORTNAMES   APIGROUP                    NAMESPACED   KIND
pods                       po           core                        true         Pod
`
	res, err = parseAPIResourcesTable(out)
	if err != nil {
		t.Fatalf("parse apigroup: %v", err)
	}
	if len(res) != 1 || res[0].Kind != "Pod" {
		t.Errorf("apigroup parse = %+v", res)
	}

	// unparseable output must error, not return an empty catalog
	if _, err := parseAPIResourcesTable("something odd"); err == nil {
		t.Error("garbage output must produce an error")
	}
}

func TestNamespaces(t *testing.T) {
	withMock(t)
	c := &Client{Context: "mock-dev"}
	ns, err := c.Namespaces()
	if err != nil {
		t.Fatalf("Namespaces: %v", err)
	}
	want := []string{"default", "kube-system", "prod"}
	if strings.Join(ns, ",") != strings.Join(want, ",") {
		t.Errorf("namespaces = %v, want %v", ns, want)
	}
}

func TestExecShellArgs(t *testing.T) {
	echoKubectl(t)
	c := &Client{Kubeconfig: "/kc", Context: "ctx-a", Namespace: "ns1"}

	run := func(pod, container string) string {
		t.Helper()
		out, err := c.ExecShellCmd(pod, container).Output()
		if err != nil {
			t.Fatalf("run: %v", err)
		}
		return strings.Join(strings.Fields(string(out)), " ")
	}

	got := run("web-1", "app")
	want := "KUBECONFIG=/kc --context=ctx-a --namespace=ns1 exec -it --container=app web-1 -- sh -c " + shellScript
	if got != want {
		t.Errorf("exec args =\n  %v\nwant\n  %v", got, want)
	}

	got = run("web-1", "")
	want = "KUBECONFIG=/kc --context=ctx-a --namespace=ns1 exec -it web-1 -- sh -c " + shellScript
	if got != want {
		t.Errorf("exec args (no container) =\n  %v\nwant\n  %v", got, want)
	}
}

func TestDescribe(t *testing.T) {
	withMock(t)
	c := &Client{Context: "mock-dev", Namespace: "default"}
	text, err := c.Describe(true, "pod", "web-7d9c5f6b8-x2k4p")
	if err != nil {
		t.Fatalf("Describe: %v", err)
	}
	if !strings.Contains(text, "Name:") || !strings.Contains(text, "web-7d9c5f6b8-x2k4p") {
		t.Errorf("describe output unexpected: %.80s", text)
	}
}

func TestPodContainers(t *testing.T) {
	withMock(t)
	c := &Client{Context: "mock-dev", Namespace: "default"}
	multi, err := c.PodContainers("multi-5f4d9b7c8-y3z1q")
	if err != nil {
		t.Fatalf("PodContainers: %v", err)
	}
	if strings.Join(multi, ",") != "app,sidecar" {
		t.Errorf("multi containers = %v, want [app sidecar]", multi)
	}
	single, err := c.PodContainers("web-7d9c5f6b8-x2k4p")
	if err != nil {
		t.Fatalf("PodContainers: %v", err)
	}
	if strings.Join(single, ",") != "app" {
		t.Errorf("single containers = %v, want [app]", single)
	}
}

func TestFormatAge(t *testing.T) {
	cases := []struct {
		d    string
		want string
	}{
		{"30s", "30s"},
		{"90s", "1m"},
		{"3h", "3h"},
		{"25h", "1d1h"},
		{"48h", "2d"},
		{"9600h", "1y"}, // 400 days
	}
	for _, c := range cases {
		var d = mustDuration(t, c.d)
		if got := FormatAge(d); got != c.want {
			t.Errorf("FormatAge(%s) = %q, want %q", c.d, got, c.want)
		}
	}
}

func mustDuration(t *testing.T, s string) (d time.Duration) {
	t.Helper()
	d, err := time.ParseDuration(s)
	if err != nil {
		t.Fatalf("bad duration %q: %v", s, err)
	}
	return d
}
