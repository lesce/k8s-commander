package kube

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
)

// LogStream is a running `kubectl logs -f` process feeding lines to
// the UI. Stop cancels the process; the line channel closes once the
// process is gone.
type LogStream struct {
	cancel context.CancelFunc
	lines  <-chan string
}

// Lines returns the channel of log lines.
func (s *LogStream) Lines() <-chan string { return s.lines }

// Stop terminates the kubectl process.
func (s *LogStream) Stop() { s.cancel() }

// StartLogStream follows the logs of a pod. An empty container follows
// all containers (--all-containers --prefix), otherwise the stream is
// pinned to one container.
func (c *Client) StartLogStream(pod, container string) (*LogStream, error) {
	args := []string{"logs", "--follow", "--timestamps"}
	if container == "" {
		args = append(args, "--all-containers", "--prefix")
	} else {
		args = append(args, "--container="+container)
	}
	args = append(args, pod)

	ctx, cancel := context.WithCancel(context.Background())
	full := append([]string{KubectlPath()}, c.args(true, args...)...)
	cmd := exec.CommandContext(ctx, full[0], full[1:]...)
	cmd.Env = childEnv()

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		cancel()
		return nil, fmt.Errorf("kubectl logs: %w", err)
	}

	lines := make(chan string, 256)
	s := &LogStream{cancel: cancel, lines: lines}

	// Scan stdout and stderr to EOF before calling Wait, as required
	// when using the pipe methods.
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); scanLines(stdout, lines) }()
	go func() { defer wg.Done(); scanLines(stderr, lines) }()
	go func() {
		wg.Wait()
		_ = cmd.Wait()
		close(lines)
	}()
	return s, nil
}

func scanLines(r io.Reader, out chan<- string) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		out <- strings.TrimRight(sc.Text(), "\r")
	}
}
