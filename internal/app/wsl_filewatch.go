package app

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"shellgrip/internal/relay"
)

var wslRelays = struct {
	sync.Mutex
	paths map[string]string
}{paths: map[string]string{}}

func wslRelayPath(ctx context.Context, distro string) (string, error) {
	wslRelays.Lock()
	defer wslRelays.Unlock()
	if name := wslRelays.paths[distro]; name != "" {
		return name, nil
	}
	setup := exec.CommandContext(ctx, "wsl.exe", "-d", distro, "--exec", "sh", "-s")
	configureEditorCommand(setup)
	setup.Stdin = strings.NewReader("set -eu\numask 077\nuname -m\nd=\"${XDG_CACHE_HOME:-$HOME/.cache}/shellgrip/wslwatch\"\nmkdir -p -- \"$d\"\nprintf '%s\\n' \"$d\"\n")
	out, err := setup.Output()
	if err != nil {
		return "", fmt.Errorf("WSL relay setup: %w", err)
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) != 2 || !strings.HasPrefix(lines[1], "/") {
		return "", fmt.Errorf("invalid WSL relay setup response")
	}
	data, err := relayBinary(strings.TrimSpace(lines[0]))
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(data)
	linux := lines[1] + fmt.Sprintf("/wslwatch-%x", digest)
	p := &Pane{profile: terminalProfile{WSL: true, ID: "wsl:" + distro}}
	unc := fileTreeDirectory(p, linux)
	old, readErr := os.ReadFile(unc)
	if readErr != nil || sha256.Sum256(old) != digest {
		f, err := os.CreateTemp(filepath.Dir(unc), ".relay-")
		if err != nil {
			return "", err
		}
		tmp := f.Name()
		defer os.Remove(tmp)
		_, writeErr := f.Write(data)
		closeErr := f.Close()
		if writeErr != nil {
			return "", writeErr
		}
		if closeErr != nil {
			return "", closeErr
		}
		if err := os.Rename(tmp, unc); err != nil {
			return "", err
		}
	}
	chmod := exec.CommandContext(ctx, "wsl.exe", "-d", distro, "--exec", "chmod", "700", linux)
	configureEditorCommand(chmod)
	if err := chmod.Run(); err != nil {
		return "", err
	}
	wslRelays.paths[distro] = linux
	return linux, nil
}

func wslWatchTarget(name string) (distro, directory string, err error) {
	parts := strings.SplitN(strings.ReplaceAll(name, `\`, "/"), "/", 5)
	if len(parts) != 5 || parts[0] != "" || parts[1] != "" || !strings.EqualFold(parts[2], "wsl.localhost") || parts[3] == "" || strings.ContainsAny(parts[3], "\x00\r\n") {
		return "", "", fmt.Errorf("invalid WSL watch path %q", name)
	}
	return parts[3], "/" + parts[4], nil
}

// One long-lived process per watch; closing stdin ends the Linux helper too.
// Arguments are passed directly, never interpolated into a shell command.
func runWSLFileWatch(ctx context.Context, spec *localFileWatch, ready func(int), change func()) error {
	distro, directory, err := wslWatchTarget(spec.path)
	if err != nil {
		return err
	}
	mode := "tree"
	if spec.file {
		mode = "file"
	}
	installCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	helper, err := wslRelayPath(installCtx, distro)
	cancel()
	if err != nil {
		return err
	}
	watchCtx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	cmd := exec.CommandContext(watchCtx, "wsl.exe", "-d", distro, "--exec", helper, directory, mode)
	configureEditorCommand(cmd)
	stderr, err := relay.Read(watchCtx, stop, cmd, relay.StartupTimeout, ready, change)
	if stderr != "" {
		return fmt.Errorf("WSL inotify: %w: %s", err, stderr)
	}
	return fmt.Errorf("WSL inotify: %w", err)
}
