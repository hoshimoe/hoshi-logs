//go:build windows

package sshconn

import (
	"net"
	"os"
	"time"

	"github.com/Microsoft/go-winio"
	"golang.org/x/crypto/ssh/agent"
)

func dialSSHAgent() (agent.ExtendedAgent, net.Conn) {
	// Native Windows OpenSSH Authentication Agent named pipe
	timeout := 2 * time.Second
	if conn, err := winio.DialPipe(`\\.\pipe\openssh-ssh-agent`, &timeout); err == nil {
		return agent.NewClient(conn), conn
	}
	// Fallback to SSH_AUTH_SOCK if set (e.g. Pageant/WSL bridge)
	if sock := os.Getenv("SSH_AUTH_SOCK"); sock != "" {
		if conn, err := net.DialTimeout("unix", sock, 2*time.Second); err == nil {
			return agent.NewClient(conn), conn
		}
	}
	return nil, nil
}
