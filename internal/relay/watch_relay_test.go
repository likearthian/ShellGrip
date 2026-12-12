package relay

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestRelayDiagnosticsKeepsTail(t *testing.T) {
	var diagnostics Diagnostics
	for _, chunk := range [][]byte{bytes.Repeat([]byte{'a'}, 2*watchRelayLogSize), []byte("final error")} {
		if n, err := diagnostics.Write(chunk); n != len(chunk) || err != nil {
			t.Fatalf("Write returned %d, %v", n, err)
		}
	}
	if len(diagnostics.tail) != watchRelayLogSize || !bytes.HasSuffix(diagnostics.tail, []byte("final error")) {
		t.Fatalf("retained %d bytes without the expected diagnostic tail", len(diagnostics.tail))
	}
}

func TestWatchRelayCleanup(t *testing.T) {
	for _, test := range []struct {
		mode, message string
		startup       time.Duration
		wantReady     int
	}{
		{"silent", errWatchRelayStartup.Error(), 100 * time.Millisecond, 0},
		{"malformed", "unexpected watcher response", 5 * time.Second, 0},
		{"ready", context.Canceled.Error(), 5 * time.Second, 1},
	} {
		t.Run(test.mode, func(t *testing.T) {
			parent, cleanup := context.WithTimeout(context.Background(), 10*time.Second)
			defer cleanup()
			ctx, cancel := context.WithCancelCause(parent)
			defer cancel(nil)
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestWatchRelayProcess$")
			cmd.Env = append(os.Environ(), "SHELLGRIP_TEST_WATCH_RELAY="+test.mode)
			ready, changes := 0, 0
			_, err := Read(ctx, cancel, cmd, test.startup, func(pid int) {
				if pid != 42 {
					t.Errorf("unexpected relay PID %d", pid)
				}
				ready++
			}, func() {
				changes++
				cancel(context.Canceled)
			})
			if err == nil || !strings.Contains(err.Error(), test.message) || errors.Is(parent.Err(), context.DeadlineExceeded) {
				t.Fatalf("relay returned %v, want %q before the test deadline", err, test.message)
			}
			if ready != test.wantReady || changes != test.wantReady {
				t.Fatalf("received %d READY, %d CHANGE; want %d each", ready, changes, test.wantReady)
			}
			if cmd.ProcessState == nil {
				t.Fatal("relay process was not reaped")
			}
		})
	}
}

func TestWatchRelayProcess(t *testing.T) {
	switch os.Getenv("SHELLGRIP_TEST_WATCH_RELAY") {
	case "silent":
	case "malformed":
		fmt.Println("INVALID")
	case "ready":
		fmt.Println("READY 42")
		fmt.Println("CHANGE")
	default:
		return
	}
	// Simulate a relay that ignores stdin closure.
	time.Sleep(30 * time.Second)
	os.Exit(0)
}
