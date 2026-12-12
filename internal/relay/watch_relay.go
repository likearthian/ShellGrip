// Package relay handles the line protocol of ShellGrip's Linux filesystem watcher.
package relay

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

const (
	// StartupTimeout bounds the wait for a relay to report readiness.
	StartupTimeout    = 20 * time.Second
	watchRelayStop    = 2 * time.Second
	watchRelayLogSize = 16 * 1024
)

var errWatchRelayStartup = errors.New("timed out waiting for the watcher to start")

// Diagnostics retains the most recent stderr, including the final error.
type Diagnostics struct {
	tail []byte
}

// String returns the retained tail of the relay's diagnostics.
func (d *Diagnostics) String() string { return string(d.tail) }

func (d *Diagnostics) Write(p []byte) (int, error) {
	n := len(p)
	if n >= watchRelayLogSize {
		d.tail = append(d.tail[:0], p[n-watchRelayLogSize:]...)
		return n, nil
	}
	if excess := len(d.tail) + n - watchRelayLogSize; excess > 0 {
		d.tail = d.tail[:copy(d.tail, d.tail[excess:])]
	}
	d.tail = append(d.tail, p...)
	return n, nil
}

// Read owns the pipes and reaps the relay on every exit from its
// protocol. Closing stdout on cancellation also releases a blocked scanner.
func Read(ctx context.Context, cancel context.CancelCauseFunc, cmd *exec.Cmd, startup time.Duration, ready func(int), change func()) (string, error) {
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return "", err
	}
	defer stdin.Close()
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	defer stdout.Close()
	var stderr Diagnostics
	cmd.Stderr = &stderr
	cmd.Cancel = func() error {
		stdout.Close()
		return stdin.Close()
	}
	cmd.WaitDelay = watchRelayStop
	if err := cmd.Start(); err != nil {
		return "", err
	}
	timer := time.AfterFunc(startup, func() { cancel(errWatchRelayStartup) })
	defer timer.Stop()
	scanner := bufio.NewScanner(stdout)
	started := false
	for scanner.Scan() {
		line := scanner.Text()
		value, isReady := strings.CutPrefix(line, "READY ")
		switch {
		case !started && isReady:
			pid, err := strconv.Atoi(value)
			if err != nil || pid <= 0 {
				cancel(fmt.Errorf("invalid watcher PID %q", value))
				break
			}
			if !timer.Stop() {
				cancel(errWatchRelayStartup)
				break
			}
			if ctx.Err() != nil {
				break
			}
			started = true
			if ready != nil {
				ready(pid)
			}
			continue
		case started && line == "CHANGE":
			change()
			continue
		default:
			cancel(fmt.Errorf("unexpected watcher response %q", line))
		}
		break
	}
	err = scanner.Err()
	if err == nil {
		err = errors.New("watcher disconnected")
	}
	cancel(err)
	cmd.Wait()
	return strings.TrimSpace(stderr.String()), context.Cause(ctx)
}
