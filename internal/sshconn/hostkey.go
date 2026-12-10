package sshconn

import (
	"crypto/ed25519"
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"

	"github.com/hoshimoe/hoshi-logs/internal/storage"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

var probePublicKey ssh.PublicKey

func init() {
	// Deterministic dummy key used solely to query known_hosts for which
	// host key algorithms are recorded for a given host (matching OpenSSH).
	seed := make([]byte, ed25519.SeedSize)
	priv := ed25519.NewKeyFromSeed(seed)
	if pub, err := ssh.NewPublicKey(priv.Public()); err == nil {
		probePublicKey = pub
	}
}

type aliasNetAddr string

func (aliasNetAddr) Network() string  { return "tcp" }
func (a aliasNetAddr) String() string { return string(a) }

func collectKnownHostsPaths(userKnownHosts []string, globalKnownHostsPath string) []string {
	var khCandidates []string
	seen := map[string]bool{}
	addPath := func(p string) {
		p = ExpandPath(p)
		if p == "" || seen[p] {
			return
		}
		seen[p] = true
		khCandidates = append(khCandidates, p)
	}
	for _, p := range userKnownHosts {
		addPath(p)
	}
	if strings.TrimSpace(globalKnownHostsPath) != "" {
		addPath(globalKnownHostsPath)
	} else {
		addPath(DefaultKnownHostsPath())
	}
	return khCandidates
}

// preferredHostKeyAlgos returns the host key algorithms registered in known_hosts
// for the target host (supporting plain, IPv6, wildcard, and hashed entries).
// Passing these to ssh.ClientConfig.HostKeyAlgorithms mirrors OpenSSH's behavior
// so the server presents the key type already trusted in known_hosts.
func preferredHostKeyAlgos(pinnedFP string, userKnownHosts []string, globalKnownHostsPath, hostName, hostKeyAlias string, port int) []string {
	if strings.TrimSpace(pinnedFP) != "" || probePublicKey == nil {
		return nil
	}
	lookup := strings.TrimSpace(hostKeyAlias)
	if lookup == "" {
		lookup = strings.TrimSpace(hostName)
	}
	if lookup == "" {
		return nil
	}
	if port <= 0 {
		port = 22
	}
	hp := net.JoinHostPort(lookup, strconv.Itoa(port))
	addr := aliasNetAddr(hp)

	var algos []string
	seen := map[string]bool{}
	addAlgo := func(a string) {
		if a == "" || seen[a] {
			return
		}
		seen[a] = true
		algos = append(algos, a)
	}

	for _, p := range collectKnownHostsPaths(userKnownHosts, globalKnownHostsPath) {
		if _, err := os.Stat(p); err != nil {
			continue
		}
		cb, err := knownhosts.New(p)
		if err != nil {
			continue
		}
		err = cb(hp, addr, probePublicKey)
		var keyErr *knownhosts.KeyError
		if errors.As(err, &keyErr) && len(keyErr.Want) > 0 {
			for _, w := range keyErr.Want {
				if w.Key == nil {
					continue
				}
				kt := w.Key.Type()
				if kt == ssh.KeyAlgoRSA {
					addAlgo(ssh.KeyAlgoRSASHA512)
					addAlgo(ssh.KeyAlgoRSASHA256)
					addAlgo(ssh.KeyAlgoRSA)
				} else {
					addAlgo(kt)
				}
			}
			// First known_hosts file containing matching entries wins (matching buildHostKeyCallback).
			if len(algos) > 0 {
				return algos
			}
		}
	}
	return algos
}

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

func buildHostKeyCallback(policy, pinnedFP string, userKnownHosts []string, globalKnownHostsPath, hostKeyAlias string, port int) ssh.HostKeyCallback {
	if policy == storage.HostKeyInsecure {
		return ssh.InsecureIgnoreHostKey()
	}

	khCandidates := collectKnownHostsPaths(userKnownHosts, globalKnownHostsPath)

	var khCallbacks []ssh.HostKeyCallback
	for _, p := range khCandidates {
		if _, err := os.Stat(p); err != nil {
			continue
		}
		if cb, err := knownhosts.New(p); err == nil {
			khCallbacks = append(khCallbacks, cb)
		}
	}

	alias := strings.TrimSpace(hostKeyAlias)
	effectivePort := port
	if effectivePort <= 0 {
		effectivePort = 22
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

		// 2. Check configured UserKnownHostsFile(s) and ~/.ssh/known_hosts.
		lookupHost := hostname
		lookupRemote := remote
		if alias != "" {
			aliasHP := net.JoinHostPort(alias, strconv.Itoa(effectivePort))
			lookupHost = aliasHP
			lookupRemote = aliasNetAddr(aliasHP)
		}

		for _, khCallback := range khCallbacks {
			err := khCallback(lookupHost, lookupRemote, key)
			if err == nil {
				return nil
			}
			var keyErr *knownhosts.KeyError
			if errors.As(err, &keyErr) && len(keyErr.Want) > 0 {
				return &HostKeyMismatchError{
					Host:     lookupHost,
					Expected: ssh.FingerprintSHA256(keyErr.Want[0].Key),
					Actual:   actualFP,
				}
			}
		}

		// 3. Unknown host key: fail safely with fingerprint details so UI can prompt TOFU approval.
		return &HostKeyUnknownError{
			Host:        lookupHost,
			KeyType:     key.Type(),
			Fingerprint: actualFP,
		}
	}
}
