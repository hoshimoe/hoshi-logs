package sshconn

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

// FileMeta describes a remote or local file/directory entry.
type FileMeta struct {
	Name      string `json:"name"`
	Path      string `json:"path"`
	Size      int64  `json:"size"`
	MTimeUnix int64  `json:"mtime_unix"`
	Inode     uint64 `json:"inode"`
	IsDir     bool   `json:"is_dir"`
}

// LogFS abstracts read-only log access over SFTP, SSH exec (including sudo), or local filesystem.
type LogFS interface {
	Mode() string
	Stat(remotePath string) (FileMeta, error)
	ListDir(dirPath string) ([]FileMeta, error)
	ReadHead(remotePath string, n int) ([]byte, error)
	OpenRange(remotePath string, offset int64) (io.ReadCloser, error)
	Close() error
}

// FastRecursiveWalker is optionally implemented by LogFS backends (ExecFS / LocalFS)
// that can walk an entire directory tree in a single remote/local pass.
type FastRecursiveWalker interface {
	WalkFiles(dirPath string, maxDepth int) ([]FileMeta, error)
}

// --- SFTP Implementation ---

type SFTPFS struct {
	client *sftp.Client
}

func NewSFTPFS(sshClient *ssh.Client) (*SFTPFS, error) {
	sc, err := sftp.NewClient(
		sshClient,
		sftp.UseConcurrentReads(true),
		sftp.MaxConcurrentRequestsPerFile(16),
	)
	if err != nil {
		return nil, fmt.Errorf("sftp subsystem: %w", err)
	}
	return &SFTPFS{client: sc}, nil
}

func (f *SFTPFS) Mode() string { return "sftp" }

func (f *SFTPFS) Close() error {
	if f.client != nil {
		return f.client.Close()
	}
	return nil
}

func (f *SFTPFS) Stat(remotePath string) (FileMeta, error) {
	info, err := f.client.Stat(remotePath)
	if err != nil {
		return FileMeta{}, err
	}
	return FileMeta{
		Name:      info.Name(),
		Path:      path.Clean(remotePath),
		Size:      info.Size(),
		MTimeUnix: info.ModTime().UTC().Unix(),
		IsDir:     info.IsDir(),
	}, nil
}

func (f *SFTPFS) ListDir(dirPath string) ([]FileMeta, error) {
	entries, err := f.client.ReadDir(dirPath)
	if err != nil {
		return nil, err
	}
	cleanDir := path.Clean(dirPath)
	out := make([]FileMeta, 0, len(entries))
	for _, info := range entries {
		name := info.Name()
		out = append(out, FileMeta{
			Name:      name,
			Path:      path.Join(cleanDir, name),
			Size:      info.Size(),
			MTimeUnix: info.ModTime().UTC().Unix(),
			IsDir:     info.IsDir(),
		})
	}
	return out, nil
}

func (f *SFTPFS) ReadHead(remotePath string, n int) ([]byte, error) {
	rf, err := f.client.Open(remotePath)
	if err != nil {
		return nil, err
	}
	defer rf.Close()
	buf := make([]byte, n)
	readN, err := io.ReadFull(rf, buf)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, err
	}
	return buf[:readN], nil
}

type bufferedReadCloser struct {
	*bufio.Reader
	closer io.Closer
}

func (b *bufferedReadCloser) Close() error {
	return b.closer.Close()
}

func (f *SFTPFS) OpenRange(remotePath string, offset int64) (io.ReadCloser, error) {
	rf, err := f.client.Open(remotePath)
	if err != nil {
		return nil, err
	}
	if offset > 0 {
		if _, err := rf.Seek(offset, io.SeekStart); err != nil {
			_ = rf.Close()
			return nil, err
		}
	}
	return &bufferedReadCloser{
		Reader: bufio.NewReaderSize(rf, 256*1024),
		closer: rf,
	}, nil
}

// --- SSH Exec Implementation (zero-install POSIX + optional sudo -n) ---

type ExecFS struct {
	client  *ssh.Client
	useSudo bool
}

func NewExecFS(sshClient *ssh.Client, useSudo bool) *ExecFS {
	return &ExecFS{client: sshClient, useSudo: useSudo}
}

func (f *ExecFS) Mode() string {
	if f.useSudo {
		return "exec+sudo"
	}
	return "exec"
}

func (f *ExecFS) Close() error { return nil }

func (f *ExecFS) sudoPrefix() string {
	if f.useSudo {
		return "sudo -n "
	}
	return ""
}

// shellQuote wraps s in POSIX single quotes so arbitrary paths cannot inject shell syntax.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func (f *ExecFS) runCommand(cmd string) ([]byte, error) {
	sess, err := f.client.NewSession()
	if err != nil {
		return nil, err
	}
	defer sess.Close()
	var stdout, stderr bytes.Buffer
	sess.Stdout = &stdout
	sess.Stderr = &stderr
	if err := sess.Run(cmd); err != nil {
		errMsg := strings.TrimSpace(stderr.String())
		if errMsg != "" {
			return nil, fmt.Errorf("%w: %s", err, errMsg)
		}
		return nil, err
	}
	return stdout.Bytes(), nil
}

func (f *ExecFS) Stat(remotePath string) (FileMeta, error) {
	q := shellQuote(remotePath)
	p := f.sudoPrefix()
	// Works on both GNU coreutils (Linux) and BSD/macOS stat.
	cmd := fmt.Sprintf("(%sstat -c '%%i|%%s|%%Y|%%F' -- %s 2>/dev/null || %sstat -f '%%i|%%z|%%m|%%HT' -- %s 2>/dev/null)", p, q, p, q)
	out, err := f.runCommand(cmd)
	if err != nil {
		return FileMeta{}, fmt.Errorf("remote stat %s: %w", remotePath, err)
	}
	line := strings.TrimSpace(string(out))
	parts := strings.SplitN(line, "|", 4)
	if len(parts) < 4 {
		return FileMeta{}, fmt.Errorf("unexpected stat output for %s: %q", remotePath, line)
	}
	inode, _ := strconv.ParseUint(strings.TrimSpace(parts[0]), 10, 64)
	size, _ := strconv.ParseInt(strings.TrimSpace(parts[1]), 10, 64)
	mtime, _ := strconv.ParseInt(strings.TrimSpace(parts[2]), 10, 64)
	kind := strings.ToLower(strings.TrimSpace(parts[3]))
	clean := path.Clean(remotePath)
	return FileMeta{
		Name:      path.Base(clean),
		Path:      clean,
		Size:      size,
		MTimeUnix: mtime,
		Inode:     inode,
		IsDir:     strings.Contains(kind, "directory"),
	}, nil
}

func (f *ExecFS) ListDir(dirPath string) ([]FileMeta, error) {
	q := shellQuote(dirPath)
	p := f.sudoPrefix()
	// Emit one line per direct child: type|size|mtime|inode|name
	cmd := fmt.Sprintf(`%ssh -c 'for e in "$1"/*; do [ -e "$e" ] || continue; stat -c "%%F|%%s|%%Y|%%i|%%n" -- "$e" 2>/dev/null || stat -f "%%HT|%%z|%%m|%%i|%%N" -- "$e" 2>/dev/null; done' _ %s`, p, q)
	out, err := f.runCommand(cmd)
	if err != nil {
		return nil, fmt.Errorf("remote list %s: %w", dirPath, err)
	}
	var entries []FileMeta
	scanner := bufio.NewScanner(bytes.NewReader(out))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "|", 5)
		if len(parts) < 5 {
			continue
		}
		kind := strings.ToLower(parts[0])
		size, _ := strconv.ParseInt(parts[1], 10, 64)
		mtime, _ := strconv.ParseInt(parts[2], 10, 64)
		inode, _ := strconv.ParseUint(parts[3], 10, 64)
		fullPath := path.Clean(parts[4])
		entries = append(entries, FileMeta{
			Name:      path.Base(fullPath),
			Path:      fullPath,
			Size:      size,
			MTimeUnix: mtime,
			Inode:     inode,
			IsDir:     strings.Contains(kind, "directory"),
		})
	}
	return entries, nil
}

// WalkFiles scans a remote directory tree recursively in one SSH exec call (zero server install).
func (f *ExecFS) WalkFiles(dirPath string, maxDepth int) ([]FileMeta, error) {
	if maxDepth <= 0 {
		maxDepth = 8
	}
	q := shellQuote(dirPath)
	p := f.sudoPrefix()
	cmd := fmt.Sprintf(`%sfind %s -maxdepth %d -type f -exec sh -c 'for e in "$@"; do stat -c "%%F|%%s|%%Y|%%i|%%n" -- "$e" 2>/dev/null || stat -f "%%HT|%%z|%%m|%%i|%%N" -- "$e" 2>/dev/null; done' _ {} +`, p, q, maxDepth)
	out, err := f.runCommand(cmd)
	if err != nil {
		return nil, fmt.Errorf("remote walk %s: %w", dirPath, err)
	}
	var entries []FileMeta
	scanner := bufio.NewScanner(bytes.NewReader(out))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "|", 5)
		if len(parts) < 5 {
			continue
		}
		size, _ := strconv.ParseInt(parts[1], 10, 64)
		mtime, _ := strconv.ParseInt(parts[2], 10, 64)
		inode, _ := strconv.ParseUint(parts[3], 10, 64)
		fullPath := path.Clean(parts[4])
		entries = append(entries, FileMeta{
			Name:      path.Base(fullPath),
			Path:      fullPath,
			Size:      size,
			MTimeUnix: mtime,
			Inode:     inode,
			IsDir:     false,
		})
	}
	return entries, nil
}

func (f *ExecFS) ReadHead(remotePath string, n int) ([]byte, error) {
	q := shellQuote(remotePath)
	cmd := fmt.Sprintf("%shead -c %d -- %s", f.sudoPrefix(), n, q)
	return f.runCommand(cmd)
}

type execStreamReader struct {
	sess   *ssh.Session
	stdout io.Reader
	stderr *bytes.Buffer
}

func (r *execStreamReader) Read(p []byte) (int, error) {
	return r.stdout.Read(p)
}

func (r *execStreamReader) Close() error {
	waitErr := r.sess.Wait()
	closeErr := r.sess.Close()
	if waitErr != nil {
		if msg := strings.TrimSpace(r.stderr.String()); msg != "" {
			return fmt.Errorf("%w: %s", waitErr, msg)
		}
		return waitErr
	}
	return closeErr
}

func (f *ExecFS) OpenRange(remotePath string, offset int64) (io.ReadCloser, error) {
	sess, err := f.client.NewSession()
	if err != nil {
		return nil, err
	}
	stdout, err := sess.StdoutPipe()
	if err != nil {
		_ = sess.Close()
		return nil, err
	}
	var stderr bytes.Buffer
	sess.Stderr = &stderr

	q := shellQuote(remotePath)
	var cmd string
	if offset <= 0 {
		cmd = fmt.Sprintf("%scat -- %s", f.sudoPrefix(), q)
	} else {
		// POSIX tail -c +N is 1-based: byte offset 100 starts at +101.
		cmd = fmt.Sprintf("%stail -c +%d -- %s", f.sudoPrefix(), offset+1, q)
	}
	if err := sess.Start(cmd); err != nil {
		_ = sess.Close()
		return nil, err
	}
	return &execStreamReader{sess: sess, stdout: stdout, stderr: &stderr}, nil
}

// TailStream follows a single remote file live using `tail -F -c +<offset+1>` until ctx is cancelled.
func TailStream(ctx context.Context, client *ssh.Client, useSudo bool, remotePath string, offset int64, onLine func(line string, byteOffset int64) error) error {
	return TailMultiStream(ctx, client, useSudo, []string{remotePath}, func(_ string, line string) error {
		err := onLine(line, offset)
		offset += int64(len(line)) + 1
		return err
	})
}

// TailMultiStream opens a single persistent SSH `tail -F -n 0` session following one or more
// active remote log files in real time (zero polling), with SSH keepalives and GNU multi-file
// header tracking (`==> /path/to/file <==`).
func TailMultiStream(ctx context.Context, client *ssh.Client, useSudo bool, remotePaths []string, onLine func(remotePath, line string) error) error {
	if len(remotePaths) == 0 {
		return fmt.Errorf("no active log files to tail")
	}

	sess, err := client.NewSession()
	if err != nil {
		return err
	}
	stdout, err := sess.StdoutPipe()
	if err != nil {
		_ = sess.Close()
		return err
	}
	var stderr bytes.Buffer
	sess.Stderr = &stderr

	prefix := ""
	if useSudo {
		prefix = "sudo -n "
	}

	quoted := make([]string, len(remotePaths))
	validPaths := make(map[string]bool, len(remotePaths))
	for i, p := range remotePaths {
		quoted[i] = shellQuote(p)
		validPaths[p] = true
	}
	pathList := strings.Join(quoted, " ")

	var cmd string
	if len(remotePaths) == 1 {
		cmd = fmt.Sprintf("(%stail -F -n 0 -- %s 2>/dev/null || %stail -f -n 0 -- %s)", prefix, pathList, prefix, pathList)
	} else {
		// GNU tail prints `==> <path> <==` whenever output switches between followed files.
		cmd = fmt.Sprintf("(%stail -F -n 0 -v -- %s 2>/dev/null || %stail -f -n 0 -- %s)", prefix, pathList, prefix, pathList)
	}
	if err := sess.Start(cmd); err != nil {
		_ = sess.Close()
		return err
	}

	done := make(chan struct{})
	go func() {
		keepalive := time.NewTicker(25 * time.Second)
		defer keepalive.Stop()
		for {
			select {
			case <-ctx.Done():
				_ = sess.Signal(ssh.SIGTERM)
				time.Sleep(100 * time.Millisecond)
				_ = sess.Close()
				return
			case <-keepalive.C:
				_, _, _ = client.SendRequest("keepalive@openssh.com", true, nil)
			case <-done:
				return
			}
		}
	}()

	reader := bufio.NewReaderSize(stdout, 256*1024)
	currentPath := remotePaths[0]
	var readErr error
	for {
		line, err := reader.ReadString('\n')
		if len(line) > 0 {
			trimmed := strings.TrimRight(line, "\r\n")
			if trimmed != "" {
				if len(remotePaths) > 1 && strings.HasPrefix(trimmed, "==> ") && strings.HasSuffix(trimmed, " <==") {
					hdr := strings.TrimSuffix(strings.TrimPrefix(trimmed, "==> "), " <==")
					if validPaths[hdr] {
						currentPath = hdr
						continue
					}
				}
				if cbErr := onLine(currentPath, trimmed); cbErr != nil {
					readErr = cbErr
					break
				}
			}
		}
		if err != nil {
			if !errors.Is(err, io.EOF) && ctx.Err() == nil {
				readErr = err
			}
			break
		}
	}
	close(done)
	_ = sess.Close()
	if ctx.Err() != nil {
		return nil
	}
	if readErr != nil {
		return readErr
	}
	if msg := strings.TrimSpace(stderr.String()); msg != "" {
		return errors.New(msg)
	}
	return nil
}

// IsPermissionError checks whether an SFTP/SSH error looks like a file permission failure.
func IsPermissionError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "permission denied") || strings.Contains(msg, "access denied")
}
