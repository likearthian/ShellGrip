package app

import (
	"slices"
	"strings"
	"testing"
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
