//go:build !windows

package app

func wslDirectory(*Pane) string { return "" }
