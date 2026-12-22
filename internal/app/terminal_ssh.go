package app

import (
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"shellgrip/internal/session"
)

// terminalSSHConnection recognizes foreground OpenSSH commands that start
// a shell. Only reproduce options that can be carried over to an SFTP login.
func terminalSSHConnection(p *Pane) (sshConnection, bool) {
	if p == nil || p.closed || !localSSHProcess(p, p.info) || len(p.info.Args) < 2 {
		return sshConnection{}, false
	}
	conn, ok := parseTerminalSSH(p.info.Args[1:])
	isAbs, join := filepath.IsAbs, filepath.Join
	if p.profile.WSL {
		isAbs, join = path.IsAbs, path.Join
	}
	if ok && conn.Key != "" && !strings.HasPrefix(conn.Key, "~") && !isAbs(conn.Key) {
		if !isAbs(p.info.Dir) {
			return sshConnection{}, false
		}
		conn.Key = join(p.info.Dir, conn.Key)
	}
	return conn, ok
}

func localSSHProcess(p *Pane, info session.Info) bool {
	return p.profile.SSH == nil && !info.Idle && !info.Exited && strings.EqualFold(info.Program, "ssh")
}

func parseTerminalSSH(args []string) (sshConnection, bool) {
	var conn sshConnection
	for len(args) > 0 && strings.HasPrefix(args[0], "-") {
		arg := args[0]
		args = args[1:]
		switch arg {
		case "--":
			goto destination
		case "-t", "-tt", "-q", "-v", "-vv", "-vvv":
			continue
		}
		if len(arg) < 2 || !strings.ContainsRune("pilJ", rune(arg[1])) {
			return sshConnection{}, false
		}
		value := arg[2:]
		if value == "" {
			if len(args) == 0 {
				return sshConnection{}, false
			}
			value, args = args[0], args[1:]
		}
		if value == "" || strings.HasPrefix(value, "-") {
			return sshConnection{}, false
		}
		switch arg[1] {
		case 'p':
			port, err := strconv.Atoi(value)
			if err != nil || port < 1 || port > 65535 || conn.Port != 0 {
				return sshConnection{}, false
			}
			conn.Port = port
			if port == 22 {
				conn.Options = append(conn.Options, "Port=22")
			}
		case 'i':
			if conn.Key != "" {
				return sshConnection{}, false
			}
			conn.Key = value
		case 'l':
			if conn.User != "" {
				return sshConnection{}, false
			}
			conn.User = value
		case 'J':
			if conn.Jump != "" {
				return sshConnection{}, false
			}
			conn.Jump = value
		}
	}
destination:
	if len(args) != 1 || strings.Contains(args[0], "://") {
		return sshConnection{}, false
	}
	if user, host, ok := strings.Cut(args[0], "@"); ok {
		if user == "" || conn.User != "" || strings.Contains(host, "@") {
			return sshConnection{}, false
		}
		conn.User, conn.Host = user, host
	} else {
		conn.Host = args[0]
	}
	if conn.Host == "" || conn.valid() != nil {
		return sshConnection{}, false
	}
	return conn, true
}
