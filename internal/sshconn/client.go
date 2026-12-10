package sshconn

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/hoshimoe/hoshi-logs/internal/storage"
	"golang.org/x/crypto/ssh"
)

// Credentials holds ephemeral in-memory authentication secrets (never persisted to SQLite).
type Credentials struct {
	Password   string `json:"password,omitempty"`
	Passphrase string `json:"passphrase,omitempty"`
}

// DialOptions controls SSH connection establishment.
type DialOptions struct {
	SSHConfigPath  string
	KnownHostsPath string
	Timeout        time.Duration
	Creds          Credentials
}

// Connection wraps an active SSH client plus any intermediate ProxyJump clients and agent sockets.
type Connection struct {
	Client   *ssh.Client
	closers  []func() error
	Resolved ResolvedConfig
}

// Close tears down the SSH client, any bastion jump hops, and agent connections.
func (c *Connection) Close() error {
	var firstErr error
	if c.Client != nil {
		if err := c.Client.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	for i := len(c.closers) - 1; i >= 0; i-- {
		if err := c.closers[i](); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// OpenLogFS opens the preferred LogFS (SFTP, Exec, or Auto) on an active SSH Connection.
func (c *Connection) OpenLogFS(readMode string, useSudo bool) (LogFS, error) {
	if readMode == "" {
		readMode = storage.ReadModeAuto
	}
	if readMode == storage.ReadModeExec || (readMode == storage.ReadModeAuto && useSudo) {
		return NewExecFS(c.Client, useSudo), nil
	}
	sftpFS, err := NewSFTPFS(c.Client)
	if err != nil {
		if readMode == storage.ReadModeAuto {
			return NewExecFS(c.Client, useSudo), nil
		}
		return nil, err
	}
	return sftpFS, nil
}

// Dial connects to a configured storage.Server over SSH, resolving ~/.ssh/config
// aliases, ProxyJump hops, SSH Agent, key files, and host key verification.
func Dial(ctx context.Context, srv storage.Server, opts DialOptions) (*Connection, error) {
	if opts.Timeout <= 0 {
		opts.Timeout = 15 * time.Second
	}

	resolved := effectiveTarget(srv, opts.SSHConfigPath)
	if resolved.HostName == "" {
		return nil, fmt.Errorf("server %q has no host or ssh_alias configured", srv.Name)
	}
	if resolved.User == "" {
		if u, err := user.Current(); err == nil {
			resolved.User = cleanUsername(u.Username)
		}
	}
	if resolved.User == "" {
		resolved.User = "root"
	}

	conn := &Connection{Resolved: resolved}
	authMethods, agentCloser := buildAuthMethods(resolved, opts.Creds)
	if agentCloser != nil {
		conn.closers = append(conn.closers, agentCloser)
	}
	if len(authMethods) == 0 {
		_ = conn.Close()
		return nil, fmt.Errorf("no SSH authentication methods available (start ssh-agent, set identity_file, or provide password)")
	}

	sshCfg := &ssh.ClientConfig{
		User:              resolved.User,
		Auth:              authMethods,
		HostKeyCallback:   buildHostKeyCallback(srv.HostKeyPolicy, srv.PinnedFingerprint, resolved.UserKnownHostsFiles, opts.KnownHostsPath, resolved.HostKeyAlias, resolved.Port),
		HostKeyAlgorithms: preferredHostKeyAlgos(srv.PinnedFingerprint, resolved.UserKnownHostsFiles, opts.KnownHostsPath, resolved.HostName, resolved.HostKeyAlias, resolved.Port),
		Timeout:           opts.Timeout,
	}

	targetAddr := net.JoinHostPort(resolved.HostName, strconv.Itoa(resolved.Port))

	// Handle ProxyJump hops if specified
	if strings.TrimSpace(resolved.ProxyJump) != "" {
		hops := parseProxyJumps(resolved.ProxyJump)
		var prevClient *ssh.Client
		for _, hopSpec := range hops {
			hopTarget := resolveJumpHop(hopSpec, opts.SSHConfigPath, resolved.User)
			hopAuth, hopAgentCloser := buildAuthMethods(hopTarget, opts.Creds)
			if hopAgentCloser != nil {
				conn.closers = append(conn.closers, hopAgentCloser)
			}
			hopCfg := &ssh.ClientConfig{
				User:              hopTarget.User,
				Auth:              hopAuth,
				HostKeyCallback:   buildHostKeyCallback(srv.HostKeyPolicy, "", hopTarget.UserKnownHostsFiles, opts.KnownHostsPath, hopTarget.HostKeyAlias, hopTarget.Port),
				HostKeyAlgorithms: preferredHostKeyAlgos("", hopTarget.UserKnownHostsFiles, opts.KnownHostsPath, hopTarget.HostName, hopTarget.HostKeyAlias, hopTarget.Port),
				Timeout:           opts.Timeout,
			}
			hopAddr := net.JoinHostPort(hopTarget.HostName, strconv.Itoa(hopTarget.Port))
			hopClient, err := dialWithRetry(ctx, func() (*ssh.Client, error) {
				if prevClient == nil {
					return dialContextSSH(ctx, "tcp", hopAddr, hopCfg, opts.Timeout)
				}
				return dialViaJump(ctx, prevClient, hopAddr, hopCfg, opts.Timeout)
			})
			if err != nil {
				_ = conn.Close()
				return nil, fmt.Errorf("proxy jump %s: %w", hopAddr, err)
			}
			conn.closers = append(conn.closers, hopClient.Close)
			prevClient = hopClient
		}

		client, err := dialWithRetry(ctx, func() (*ssh.Client, error) {
			return dialViaJump(ctx, prevClient, targetAddr, sshCfg, opts.Timeout)
		})
		if err != nil {
			_ = conn.Close()
			return nil, err
		}
		conn.Client = client
		return conn, nil
	}

	client, err := dialWithRetry(ctx, func() (*ssh.Client, error) {
		return dialContextSSH(ctx, "tcp", targetAddr, sshCfg, opts.Timeout)
	})
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	conn.Client = client
	return conn, nil
}

// dialWithRetry retries once after a short backoff on transient SSH handshake/EOF drops
// (such as bastion MaxStartups bursts), while never retrying auth or host-key errors.
func dialWithRetry(ctx context.Context, fn func() (*ssh.Client, error)) (*ssh.Client, error) {
	client, err := fn()
	if err == nil || !isRetryableDialError(err) || ctx.Err() != nil {
		return client, err
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(1200 * time.Millisecond):
	}
	return fn()
}

func isRetryableDialError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var unk *HostKeyUnknownError
	var mis *HostKeyMismatchError
	if errors.As(err, &unk) || errors.As(err, &mis) {
		return false
	}
	msg := strings.ToLower(err.Error())
	for _, fatal := range []string{
		"unable to authenticate",
		"no supported methods remain",
		"permission denied",
		"host key",
		"no such host",
		"connection refused",
	} {
		if strings.Contains(msg, fatal) {
			return false
		}
	}
	return strings.Contains(msg, "handshake failed") ||
		strings.Contains(msg, "eof") ||
		strings.Contains(msg, "connection reset") ||
		strings.Contains(msg, "forcibly closed") ||
		strings.Contains(msg, "broken pipe")
}

func dialContextSSH(ctx context.Context, network, addr string, cfg *ssh.ClientConfig, timeout time.Duration) (*ssh.Client, error) {
	dialer := &net.Dialer{Timeout: timeout}
	rawConn, err := dialer.DialContext(ctx, network, addr)
	if err != nil {
		return nil, err
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = rawConn.SetDeadline(deadline)
	} else {
		_ = rawConn.SetDeadline(time.Now().Add(timeout))
	}
	c, chans, reqs, err := ssh.NewClientConn(rawConn, addr, cfg)
	if err != nil {
		_ = rawConn.Close()
		return nil, err
	}
	_ = rawConn.SetDeadline(time.Time{})
	return ssh.NewClient(c, chans, reqs), nil
}

func dialViaJump(ctx context.Context, jump *ssh.Client, addr string, cfg *ssh.ClientConfig, timeout time.Duration) (*ssh.Client, error) {
	rawConn, err := jump.Dial("tcp", addr)
	if err != nil {
		return nil, err
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = rawConn.SetDeadline(deadline)
	} else if timeout > 0 {
		_ = rawConn.SetDeadline(time.Now().Add(timeout))
	}
	c, chans, reqs, err := ssh.NewClientConn(rawConn, addr, cfg)
	if err != nil {
		_ = rawConn.Close()
		return nil, err
	}
	_ = rawConn.SetDeadline(time.Time{})
	return ssh.NewClient(c, chans, reqs), nil
}

func effectiveTarget(srv storage.Server, sshConfigPath string) ResolvedConfig {
	alias := strings.TrimSpace(srv.SSHAlias)
	var base ResolvedConfig
	if alias != "" {
		base = ResolveSSHConfig(sshConfigPath, alias)
		if base.HostName == "" {
			base.HostName = alias
		}
	} else if srv.Host != "" {
		base = ResolveSSHConfig(sshConfigPath, srv.Host)
		if base.HostName == "" {
			base.HostName = srv.Host
		}
	}

	// Explicit Server fields override ~/.ssh/config values when provided.
	if strings.TrimSpace(srv.Host) != "" {
		base.HostName = strings.TrimSpace(srv.Host)
	}
	if srv.Port > 0 {
		base.Port = srv.Port
	}
	if base.Port <= 0 {
		base.Port = 22
	}
	if strings.TrimSpace(srv.Username) != "" {
		base.User = strings.TrimSpace(srv.Username)
	}
	if strings.TrimSpace(srv.ProxyJump) != "" {
		base.ProxyJump = strings.TrimSpace(srv.ProxyJump)
	}
	if idf := ExpandPath(srv.IdentityFile); idf != "" {
		base.IdentityFiles = append([]string{idf}, base.IdentityFiles...)
	}
	return base
}

func buildAuthMethods(target ResolvedConfig, creds Credentials) ([]ssh.AuthMethod, func() error) {
	var methods []ssh.AuthMethod
	var closer func() error

	// golang.org/x/crypto/ssh invokes only a single "publickey" AuthMethod per
	// handshake. Combine explicit identity files, SSH agent signers, and default
	// ~/.ssh keys (deduplicated by public key) into one unified PublicKeysCallback,
	// prioritizing explicit IdentityFile entries first.
	var fileSigners []ssh.Signer
	keyPaths := append([]string(nil), target.IdentityFiles...)
	if !target.IdentitiesOnly {
		if home, err := os.UserHomeDir(); err == nil {
			for _, name := range []string{"id_ed25519", "id_ecdsa", "id_rsa"} {
				keyPaths = append(keyPaths, filepath.Join(home, ".ssh", name))
			}
		}
	}

	seenPaths := map[string]bool{}
	for _, p := range keyPaths {
		p = ExpandPath(p)
		if p == "" || seenPaths[p] {
			continue
		}
		seenPaths[p] = true
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		signer, err := ssh.ParsePrivateKey(raw)
		if err != nil {
			var passErr *ssh.PassphraseMissingError
			if errors.As(err, &passErr) && creds.Passphrase != "" {
				signer, err = ssh.ParsePrivateKeyWithPassphrase(raw, []byte(creds.Passphrase))
			}
		}
		if err == nil && signer != nil {
			fileSigners = append(fileSigners, signer)
		}
	}

	var agentSignersFn func() ([]ssh.Signer, error)
	if !target.IdentitiesOnly {
		if ag, agConn := dialSSHAgent(); ag != nil {
			agentSignersFn = ag.Signers
			closer = agConn.Close
		}
	}

	if len(fileSigners) > 0 || agentSignersFn != nil {
		methods = append(methods, ssh.PublicKeysCallback(func() ([]ssh.Signer, error) {
			seenPub := map[string]bool{}
			combined := make([]ssh.Signer, 0, len(fileSigners)+4)
			for _, s := range fileSigners {
				k := string(s.PublicKey().Marshal())
				if !seenPub[k] {
					seenPub[k] = true
					combined = append(combined, s)
				}
			}
			if agentSignersFn != nil {
				if agSigners, err := agentSignersFn(); err == nil {
					for _, s := range agSigners {
						k := string(s.PublicKey().Marshal())
						if !seenPub[k] {
							seenPub[k] = true
							combined = append(combined, s)
						}
					}
				}
			}
			return combined, nil
		}))
	}

	// Ephemeral runtime password / keyboard-interactive
	if creds.Password != "" {
		methods = append(methods,
			ssh.Password(creds.Password),
			ssh.KeyboardInteractive(func(user, instruction string, questions []string, echos []bool) ([]string, error) {
				answers := make([]string, len(questions))
				for i := range questions {
					answers[i] = creds.Password
				}
				return answers, nil
			}),
		)
	}

	return methods, closer
}

func parseProxyJumps(spec string) []string {
	parts := strings.Split(spec, ",")
	var out []string
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func resolveJumpHop(spec, sshConfigPath, fallbackUser string) ResolvedConfig {
	// Parse optional [user@]host[:port]
	userPart := ""
	hostPort := spec
	if idx := strings.LastIndex(spec, "@"); idx >= 0 {
		userPart = spec[:idx]
		hostPort = spec[idx+1:]
	}
	hostPart := hostPort
	portPart := 0
	if h, p, err := net.SplitHostPort(hostPort); err == nil {
		hostPart = h
		portPart, _ = strconv.Atoi(p)
	}

	res := ResolveSSHConfig(sshConfigPath, hostPart)
	if res.HostName == "" {
		res.HostName = hostPart
	}
	if userPart != "" {
		res.User = userPart
	} else if res.User == "" {
		res.User = fallbackUser
	}
	if portPart > 0 {
		res.Port = portPart
	}
	if res.Port <= 0 {
		res.Port = 22
	}
	return res
}

func cleanUsername(u string) string {
	// Windows user.Current() often returns DOMAIN\user
	if idx := strings.LastIndex(u, `\`); idx >= 0 {
		return u[idx+1:]
	}
	return u
}

// TestResult reports connection test diagnostics and auto-discovered common web log paths.
type TestResult struct {
	OK                 bool                  `json:"ok"`
	LatencyMs          int64                 `json:"latency_ms"`
	Mode               string                `json:"mode"`
	ResolvedHost       string                `json:"resolved_host"`
	ResolvedUser       string                `json:"resolved_user"`
	ResolvedPort       int                   `json:"resolved_port"`
	DiscoveredLogPaths []string              `json:"discovered_log_paths,omitempty"`
	Error              string                `json:"error,omitempty"`
	UnknownHostKey     *HostKeyUnknownError  `json:"unknown_host_key,omitempty"`
	HostKeyMismatch    *HostKeyMismatchError `json:"host_key_mismatch,omitempty"`
}

// TestServer dials srv, checks log readability, and probes common Nginx/Apache/Caddy log paths.
func TestServer(ctx context.Context, srv storage.Server, opts DialOptions) TestResult {
	start := time.Now()
	if srv.Transport == storage.TransportLocal {
		return TestResult{
			OK:        true,
			LatencyMs: time.Since(start).Milliseconds(),
			Mode:      "local",
		}
	}

	conn, err := Dial(ctx, srv, opts)
	if err != nil {
		res := TestResult{
			OK:        false,
			LatencyMs: time.Since(start).Milliseconds(),
			Error:     err.Error(),
		}
		var unk *HostKeyUnknownError
		if errors.As(err, &unk) {
			res.UnknownHostKey = unk
		}
		var mis *HostKeyMismatchError
		if errors.As(err, &mis) {
			res.HostKeyMismatch = mis
		}
		return res
	}
	defer conn.Close()

	fs, err := conn.OpenLogFS(srv.ReadMode, srv.UseSudo)
	if err != nil {
		return TestResult{
			OK:           false,
			LatencyMs:    time.Since(start).Milliseconds(),
			ResolvedHost: conn.Resolved.HostName,
			ResolvedUser: conn.Resolved.User,
			ResolvedPort: conn.Resolved.Port,
			Error:        err.Error(),
		}
	}
	defer fs.Close()

	commonPaths := []string{
		"/var/log/nginx/access.log",
		"/var/log/nginx",
		"/var/log/apache2/access.log",
		"/var/log/apache2/other_vhosts_access.log",
		"/var/log/httpd/access_log",
		"/var/log/caddy/access.log",
		"/var/log/caddy",
	}
	var found []string
	for _, p := range commonPaths {
		if _, err := fs.Stat(p); err == nil {
			found = append(found, p)
		}
	}

	return TestResult{
		OK:                 true,
		LatencyMs:          time.Since(start).Milliseconds(),
		Mode:               fs.Mode(),
		ResolvedHost:       conn.Resolved.HostName,
		ResolvedUser:       conn.Resolved.User,
		ResolvedPort:       conn.Resolved.Port,
		DiscoveredLogPaths: found,
	}
}
