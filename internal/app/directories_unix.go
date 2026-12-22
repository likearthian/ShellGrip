//go:build !windows

package app

func wslDirectory(*Pane) string { return "" }

func wslForegroundSSH(terminalProfile, string) (string, []string) { return "", nil }
