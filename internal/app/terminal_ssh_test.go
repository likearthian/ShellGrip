package app

import (
	"slices"
	"strings"
	"testing"

	"shellgrip/internal/session"
)

func TestParseTerminalSSH(t *testing.T) {
	for _, tt := range []struct {
		args string
		dest string
		want []string
	}{
		{"alice@server", "alice@server", []string{"-l", "alice", "alice@server"}},
		{"-tt -p2222 -l alice -J jump deploy", "alice@deploy", []string{"-l", "alice", "-p", "2222", "-J", "jump", "alice@deploy"}},
		{"-p 22 deploy", "deploy", []string{"-o", "Port=22", "deploy"}},
		{"-N deploy", "", nil},
		{"-W host:22 deploy", "", nil},
		{"-O check deploy", "", nil},
		{"-F other-config deploy", "", nil},
		{"deploy uptime", "", nil},
		{"-p deploy", "", nil},
		{"-- -deploy", "", nil},
	} {
		t.Run(tt.args, func(t *testing.T) {
			conn, ok := parseTerminalSSH(strings.Fields(tt.args))
			if ok != (tt.dest != "") {
				t.Fatalf("recognized = %t, want %t", ok, tt.dest != "")
			}
			if ok && (conn.dest() != tt.dest || !slices.Equal(conn.arguments(), tt.want)) {
				t.Fatalf("destination = %q, arguments = %q", conn.dest(), conn.arguments())
			}
		})
	}
}

func TestTerminalSSHConnectionWSL(t *testing.T) {
	p := &Pane{
		profile: terminalProfile{WSL: true},
		info: session.Info{
			Program: "ssh",
			Args:    []string{"ssh", "-i", "keys/work", "deploy"},
			Dir:     "/home/alice",
		},
	}
	conn, ok := terminalSSHConnection(p)
	if !ok || conn.dest() != "deploy" || conn.Key != "/home/alice/keys/work" {
		t.Fatalf("recognized = %t, destination = %q, key = %q", ok, conn.dest(), conn.Key)
	}
	p.info.Idle = true
	if _, ok := terminalSSHConnection(p); ok {
		t.Fatal("recognized an idle pane as an SSH session")
	}
}
