package sshconn

import (
	"errors"
	"fmt"
	"net"
	"os"
	"strings"

	"github.com/hoshimoe/hoshi-logs/internal/storage"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// HostKeyUnknownError signals that a server's SSH host key is not yet trusted.
// The UI surfaces Fingerprint so the user can explicitly inspect and approve it (TOFU).
type HostKeyUnknownError struct {
	Host        string `json:"host"`
	KeyType     string `json:"key_type"`
	Fingerprint string `json:"fingerprint"`
}

func (e *HostKeyUnknownError) Error() string {
	return fmt.Sprintf("untrusted SSH host key for %s (%s %s); inspect and trust fingerprint to proceed", e.Host, e.KeyType, e.Fingerprint)
}

// HostKeyMismatchError signals a possible MITM or re-imaged host whose key changed.
type HostKeyMismatchError struct {
	Host     string `json:"host"`
	Expected string `json:"expected"`
	Actual   string `json:"actual"`
}

func (e *HostKeyMismatchError) Error() string {
	return fmt.Sprintf("SSH host key mismatch for %s (got %s, expected %s)", e.Host, e.Actual, e.Expected)
}

func buildHostKeyCallback(policy, pinnedFP, knownHostsPath string) ssh.HostKeyCallback {
	if policy == storage.HostKeyInsecure {
		return ssh.InsecureIgnoreHostKey()
	}

	khPath := ExpandPath(knownHostsPath)
	if khPath == "" {
		khPath = DefaultKnownHostsPath()
	}

	var khCallback ssh.HostKeyCallback
	if khPath != "" {
		if _, err := os.Stat(khPath); err == nil {
			if cb, err := knownhosts.New(khPath); err == nil {
				khCallback = cb
			}
		}
	}

	return func(hostname string, remote net.Addr, key ssh.PublicKey) error {
		actualFP := ssh.FingerprintSHA256(key)

		// 1. Pinned fingerprint on the server takes precedence.
		if strings.TrimSpace(pinnedFP) != "" {
			if strings.EqualFold(strings.TrimSpace(pinnedFP), actualFP) {
				return nil
			}
			return &HostKeyMismatchError{
				Host:     hostname,
				Expected: pinnedFP,
				Actual:   actualFP,
			}
		}

		// 2. Check ~/.ssh/known_hosts when available.
		if khCallback != nil {
			err := khCallback(hostname, remote, key)
			if err == nil {
				return nil
			}
			var keyErr *knownhosts.KeyError
			if errors.As(err, &keyErr) && len(keyErr.Want) > 0 {
				return &HostKeyMismatchError{
					Host:     hostname,
					Expected: ssh.FingerprintSHA256(keyErr.Want[0].Key),
					Actual:   actualFP,
				}
			}
		}

		// 3. Unknown host key: fail safely with fingerprint details so UI can prompt TOFU approval.
		return &HostKeyUnknownError{
			Host:        hostname,
			KeyType:     key.Type(),
			Fingerprint: actualFP,
		}
	}
}
