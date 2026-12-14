package ui

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

var mockKubectl string

// lockedBuffer is a mutex-guarded buffer: the test goroutine polls
// String() while bubbletea's renderer goroutine writes frames.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "k8s-commander-ui-test")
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

// waitFor polls cond until it holds or the timeout hits.
func waitFor(timeout time.Duration, cond func() bool) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return false
}

// TestAppSmoke runs the full TUI against the mock kubectl: lists pods,
// describes one, switches context via the overlay, and exercises the
// namespace picker.
func TestAppSmoke(t *testing.T) {
	t.Setenv("K8S_COMMANDER_KUBECTL", mockKubectl)

	var out lockedBuffer
	inR, inW := io.Pipe()
	p := tea.NewProgram(New(""), tea.WithInput(inR), tea.WithOutput(&out), tea.WithoutSignalHandler())

	done := make(chan error, 1)
	go func() {
		_, err := p.Run()
		done <- err
	}()

	// let the program start, then size the window
	time.Sleep(150 * time.Millisecond)
	p.Send(tea.WindowSizeMsg{Width: 140, Height: 40})

	send := func(keys string) {
		t.Helper()
		if _, err := inW.Write([]byte(keys)); err != nil {
			t.Fatalf("write keys %q: %v", keys, err)
		}
	}
	wait := func(what string) {
		t.Helper()
		if !waitFor(4*time.Second, func() bool { return strings.Contains(out.String(), what) }) {
			s := out.String()
			if len(s) > 3000 {
				s = s[len(s)-3000:]
			}
			t.Fatalf("timed out waiting for %q, screen tail:\n%s", what, s)
		}
	}

	// 1. initial listing loads: header, context, pods with edge cases
	wait("web-7d9c5f6b8-x2k4p")
	for _, want := range []string{
		"k8s-commander",
		"ctx mock-dev", // header line — once silently dropped (frame > height)
		"CrashLoopBackOff",
		"multi-5f4d9b7c8-y3z1q",
		"1-6", // footer quick-resource hint
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("initial view missing %q", want)
		}
	}

	// 2. describe the first pod (completed-28f5d is first alphabetically)
	send("\r")
	wait("Start Time:")
	if !strings.Contains(out.String(), "describe pod/completed-28f5d") {
		t.Errorf("describe title missing, got: %.200s", out.String()[len(out.String())-400:])
	}
	send("q") // back to list

	// 3. command bar: jump to services by shortname
	send(":")
	time.Sleep(50 * time.Millisecond)
	send("svc")
	time.Sleep(50 * time.Millisecond)
	send("\r")
	wait("kubernetes") // fixture service row

	// 4. filter by name
	send("/")
	time.Sleep(50 * time.Millisecond)
	send("web")
	time.Sleep(50 * time.Millisecond)
	send("\r")
	wait("/web")

	// 5. back to pods via quick key (filter stays active)
	send("1")

	// 6. switch context via the overlay
	send("c")
	wait("mock-prod-cluster")
	send("j") // move to mock-prod
	time.Sleep(30 * time.Millisecond)
	send("\r")
	wait("pod (0)")
	if !strings.Contains(out.String(), "mock-prod") {
		t.Error("context switch did not update the header")
	}

	// 7. namespace picker, choose all namespaces
	send("n")
	wait("kube-system")
	send("\r") // (all namespaces)
	wait("ns all")

	// 7. quit cleanly
	send("q")
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("program exited with error: %v", err)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("program did not quit after q")
	}
}

// TestClusterSwitching drives the ka/kb workflow: two kubeconfig
// files as clusters. Switching must pin BOTH the file and the context
// — the mock serves data keyed on the pinned KUBECONFIG, so an empty
// listing after the switch proves cluster-b was actually selected
// (and would have failed loudly on any merged-config call).
func TestClusterSwitching(t *testing.T) {
	t.Setenv("K8S_COMMANDER_KUBECTL", mockKubectl)
	kubeconfig := "../../testdata/kubeconfigs/cluster-a.yaml:../../testdata/kubeconfigs/cluster-b.yaml"

	var out lockedBuffer
	inR, inW := io.Pipe()
	p := tea.NewProgram(New(kubeconfig), tea.WithInput(inR), tea.WithOutput(&out), tea.WithoutSignalHandler())
	done := make(chan error, 1)
	go func() {
		_, err := p.Run()
		done <- err
	}()
	time.Sleep(150 * time.Millisecond)
	p.Send(tea.WindowSizeMsg{Width: 140, Height: 40})

	send := func(keys string) {
		t.Helper()
		if _, err := inW.Write([]byte(keys)); err != nil {
			t.Fatalf("write keys %q: %v", keys, err)
		}
	}
	wait := func(what string) {
		t.Helper()
		if !waitFor(4*time.Second, func() bool { return strings.Contains(out.String(), what) }) {
			s := out.String()
			if len(s) > 2000 {
				s = s[len(s)-2000:]
			}
			t.Fatalf("timed out waiting for %q, screen tail:\n%s", what, s)
		}
	}

	// cluster-a is active: header, cluster chip and its pods
	wait("web-7d9c5f6b8-x2k4p")
	for _, want := range []string{
		"ctx ctx-a",
		"cl cluster-a", // cluster chip only shown with multiple clusters
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("initial view missing %q", want)
		}
	}

	// the picker lists both clusters' contexts, each with its file
	send("c")
	wait("cluster-b · cluster-b · admin-b")
	send("j") // move to ctx-b
	send("\r")

	// switching pins cluster-b: header updates and the listing comes
	// back empty (the mock serves cluster-b as an empty cluster)
	wait("ctx ctx-b")
	wait("cl cluster-b")
	wait("pod (0)")

	send("q")
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("program exited with error: %v", err)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("program did not quit after q")
	}
}

// shellHarness runs the app and lets drive navigate and trigger the
// exec (including picker steps), ending at the shell banner. In a real
// terminal stdin is the TTY, so cmd.Run returns when the shell exits;
// in this harness stdin is a pipe that Run() also waits on — so the
// writer is closed once the banner appeared. Quit goes through p.Send
// because the read loop ends at pipe EOF.
func shellHarness(t *testing.T, drive func(send func(string), wait func(string))) {
	t.Helper()
	t.Setenv("K8S_COMMANDER_KUBECTL", mockKubectl)

	var out lockedBuffer
	inR, inW := io.Pipe()
	p := tea.NewProgram(New(""), tea.WithInput(inR), tea.WithOutput(&out), tea.WithoutSignalHandler())
	done := make(chan error, 1)
	go func() {
		_, err := p.Run()
		done <- err
	}()
	time.Sleep(150 * time.Millisecond)
	p.Send(tea.WindowSizeMsg{Width: 140, Height: 40})

	send := func(keys string) {
		t.Helper()
		if _, err := inW.Write([]byte(keys)); err != nil {
			t.Fatalf("write keys %q: %v", keys, err)
		}
	}
	wait := func(what string) {
		t.Helper()
		if !waitFor(4*time.Second, func() bool { return strings.Contains(out.String(), what) }) {
			s := out.String()
			if len(s) > 2000 {
				s = s[len(s)-2000:]
			}
			t.Fatalf("timed out waiting for %q, screen tail:\n%s", what, s)
		}
	}

	wait("web-7d9c5f6b8-x2k4p")
	drive(send, wait)
	// hand the exec's stdin copier an EOF so kubectl's Run() returns
	_ = inW.Close()
	wait("shell session ended")
	if strings.Contains(out.String(), `resource type ""`) {
		t.Error("listing must survive the exec round-trip")
	}
	p.Send(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}})
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("program exited with error: %v", err)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("program did not quit")
	}
}

// TestShellExecSingleContainer: a single-container pod execs straight
// away, pinned to its only container.
func TestShellExecSingleContainer(t *testing.T) {
	shellHarness(t, func(send func(string), wait func(string)) {
		send("s") // cursor 0 = completed-28f5d, one container
		wait("mock shell: connected to completed-28f5d (container app)")
	})
}

// TestShellExecMultiContainer: multi-container pods get a picker that
// must NOT offer "(all containers)" (exec needs exactly one).
func TestShellExecMultiContainer(t *testing.T) {
	shellHarness(t, func(send func(string), wait func(string)) {
		for range 3 {
			send("j")
			time.Sleep(30 * time.Millisecond)
		}
		send("s")
		wait("containers · multi-5f4d9b7c8-y3z1q")
		send("\r") // first container = app
		wait("mock shell: connected to multi-5f4d9b7c8-y3z1q (container app)")
	})
}

// TestShellExecPickerHasNoAllOption asserts the exec picker content.
func TestShellExecPickerHasNoAllOption(t *testing.T) {
	m := New("")
	m.width, m.height = 100, 30
	mm, _ := m.openContainerPicker("p1", []string{"app", "sidecar"}, "exec")
	m2 := mm.(Model)
	if strings.Contains(m2.picker.view(), "(all containers)") {
		t.Error("exec picker must not offer all containers")
	}
	mm, _ = m.openContainerPicker("p1", []string{"app", "sidecar"}, "logs")
	m2 = mm.(Model)
	if !strings.Contains(m2.picker.view(), "(all containers)") {
		t.Error("logs picker must still offer all containers")
	}
}

// TestStartupWhenCatalogFails reproduces a user-reported bug: when
// api-resources fails (or is slow), the refresh tick fired a listing
// with an empty resource name, producing `the server doesn't have a
// resource type ""`. The app must list pods regardless.
func TestStartupWhenCatalogFails(t *testing.T) {
	t.Setenv("K8S_COMMANDER_KUBECTL", mockKubectl)
	t.Setenv("MOCK_FAIL_APIRES", "1")

	var out lockedBuffer
	inR, inW := io.Pipe()
	p := tea.NewProgram(New(""), tea.WithInput(inR), tea.WithOutput(&out), tea.WithoutSignalHandler())
	done := make(chan error, 1)
	go func() {
		_, err := p.Run()
		done <- err
	}()
	time.Sleep(150 * time.Millisecond)
	p.Send(tea.WindowSizeMsg{Width: 140, Height: 40})

	if !waitFor(5*time.Second, func() bool { return strings.Contains(out.String(), "web-7d9c5f6b8-x2k4p") }) {
		t.Fatalf("pods did not load when api-resources fails, tail:\n%.500s", out.String()[max(0, len(out.String())-500):])
	}
	if strings.Contains(out.String(), `resource type ""`) {
		t.Error(`empty-resource listing must never happen: ` + `resource type "" found in output`)
	}
	if !strings.Contains(out.String(), "ctx mock-dev") {
		t.Error("header must render")
	}
	// shortname lookup is degraded but plural still resolves
	send := func(keys string) {
		t.Helper()
		if _, err := inW.Write([]byte(keys)); err != nil {
			t.Fatal(err)
		}
	}
	send(":")
	time.Sleep(50 * time.Millisecond)
	send("nodes")
	time.Sleep(50 * time.Millisecond)
	send("\r")
	if !waitFor(4*time.Second, func() bool { return strings.Contains(out.String(), "mock-control-plane") }) {
		t.Error("plural resource names must still switch without api-resources")
	}

	send("q")
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("program exited with error: %v", err)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("program did not quit after q")
	}
}

// TestLogsFlow streams logs of a single-container pod, then a
// multi-container pod through the container picker, then switches to a
// broken context and checks the error is surfaced.
func TestLogsFlow(t *testing.T) {
	t.Setenv("K8S_COMMANDER_KUBECTL", mockKubectl)

	var out lockedBuffer
	inR, inW := io.Pipe()
	p := tea.NewProgram(New(""), tea.WithInput(inR), tea.WithOutput(&out), tea.WithoutSignalHandler())

	done := make(chan error, 1)
	go func() {
		_, err := p.Run()
		done <- err
	}()
	time.Sleep(150 * time.Millisecond)
	p.Send(tea.WindowSizeMsg{Width: 140, Height: 40})

	send := func(keys string) {
		t.Helper()
		if _, err := inW.Write([]byte(keys)); err != nil {
			t.Fatalf("write keys %q: %v", keys, err)
		}
	}
	wait := func(what string) {
		t.Helper()
		if !waitFor(4*time.Second, func() bool { return strings.Contains(out.String(), what) }) {
			s := out.String()
			if len(s) > 3000 {
				s = s[len(s)-3000:]
			}
			t.Fatalf("timed out waiting for %q, screen tail:\n%s", what, s)
		}
	}

	wait("web-7d9c5f6b8-x2k4p")

	// logs of the first pod (single container)
	send("l")
	wait("hello from completed-28f5d")
	if !strings.Contains(out.String(), "all containers") {
		t.Error("single-container log stream should not ask for a container")
	}
	send("q") // back to list

	// multi-container pod: cursor rows are sorted by name;
	// multi-5f4d9b7c8-y3z1q is index 3. Keys must be sent one at a
	// time: several runes in one pipe read arrive as a single KeyMsg
	// and are treated as an unknown key.
	for range 3 {
		send("j")
		time.Sleep(30 * time.Millisecond)
	}
	send("l")
	wait("sidecar") // container picker is up
	send("\r")      // pick (all containers)
	wait("hello from multi-5f4d9b7c8-y3z1q")
	send("q") // back to list

	// broken context surfaces the connection error
	send("c")
	wait("mock-broken-cluster")
	send("j")
	time.Sleep(30 * time.Millisecond)
	send("j") // move to mock-broken
	send("\r")
	wait("refused")

	send("q")
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("program exited with error: %v", err)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("program did not quit after q")
	}
}
