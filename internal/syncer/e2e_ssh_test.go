package syncer_test

import (
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/hoshimoe/hoshi-logs/internal/parser"
	"github.com/hoshimoe/hoshi-logs/internal/sshconn"
	"github.com/hoshimoe/hoshi-logs/internal/storage"
	"github.com/hoshimoe/hoshi-logs/internal/syncer"
	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

type testSSHServer struct {
	addr    string
	port    int
	hostFP  string
	rootDir string
	closeFn func()
}

func startMockSFTPServer(t *testing.T, rootDir string, authorizedPub ssh.PublicKey) *testSSHServer {
	t.Helper()

	_, hostPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	hostSigner, err := ssh.NewSignerFromKey(hostPriv)
	if err != nil {
		t.Fatal(err)
	}

	cfg := &ssh.ServerConfig{
		PublicKeyCallback: func(conn ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if string(key.Marshal()) == string(authorizedPub.Marshal()) {
				return &ssh.Permissions{}, nil
			}
			return nil, errors.New("unauthorized key")
		},
	}
	cfg.AddHostKey(hostSigner)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	go func() {
		for {
			rawConn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				sConn, chans, reqs, err := ssh.NewServerConn(c, cfg)
				if err != nil {
					return
				}
				defer sConn.Close()
				go ssh.DiscardRequests(reqs)
				for newChan := range chans {
					if newChan.ChannelType() != "session" {
						_ = newChan.Reject(ssh.UnknownChannelType, "unknown")
						continue
					}
					ch, requests, err := newChan.Accept()
					if err != nil {
						continue
					}
					go func(in <-chan *ssh.Request) {
						for req := range in {
							if req.Type == "subsystem" && len(req.Payload) >= 4 && string(req.Payload[4:]) == "sftp" {
								_ = req.Reply(true, nil)
								srv, err := sftp.NewServer(ch, sftp.WithServerWorkingDirectory(rootDir))
								if err == nil {
									_ = srv.Serve()
								}
								_ = ch.Close()
								return
							}
							_ = req.Reply(false, nil)
						}
					}(requests)
				}
			}(rawConn)
		}
	}()

	tcpAddr := ln.Addr().(*net.TCPAddr)
	return &testSSHServer{
		addr:    ln.Addr().String(),
		port:    tcpAddr.Port,
		hostFP:  ssh.FingerprintSHA256(hostSigner.PublicKey()),
		rootDir: rootDir,
		closeFn: func() { _ = ln.Close() },
	}
}

func generateClientKeyFile(t *testing.T, dir string) (string, ssh.PublicKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	block, err := ssh.MarshalPrivateKey(priv, "")
	if err != nil {
		t.Fatal(err)
	}
	keyPath := filepath.Join(dir, "id_ed25519")
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(block), 0600); err != nil {
		t.Fatal(err)
	}
	sshPub, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return keyPath, sshPub
}

func writeGzipFile(t *testing.T, path, content string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gw := gzip.NewWriter(f)
	if _, err := io.WriteString(gw, content); err != nil {
		t.Fatal(err)
	}
	if err := gw.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestMultiServerSSH_TOFU_Incremental_Rotation_And_Gzip(t *testing.T) {
	workDir := t.TempDir()
	keyPath, clientPub := generateClientKeyFile(t, workDir)

	// Two independent mock SSH/SFTP servers!
	tokyoDir := filepath.Join(workDir, "tokyo")
	frankfurtDir := filepath.Join(workDir, "frankfurt")
	_ = os.MkdirAll(tokyoDir, 0755)
	_ = os.MkdirAll(frankfurtDir, 0755)

	tokyoLog := filepath.Join(tokyoDir, "access.log")
	if err := os.WriteFile(tokyoLog, []byte(
		`blog.hoshi.moe 203.0.113.10 - - [10/Dec/2026:05:10:00 +0900] "GET / HTTP/2.0" 200 3200 "https://google.com/" "Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) Safari/604.1"`+"\n"+
			`blog.hoshi.moe 198.51.100.7 - - [10/Dec/2026:05:11:00 +0900] "GET /posts/1 HTTP/2.0" 200 1800 "-" "ClaudeBot/1.0"`+"\n",
	), 0644); err != nil {
		t.Fatal(err)
	}
	// Rotated gzip archive on tokyo
	writeGzipFile(t, filepath.Join(tokyoDir, "access.log.1.gz"),
		`blog.hoshi.moe 203.0.113.99 - - [09/Dec/2026:04:00:00 +0900] "GET /archive HTTP/2.0" 200 950 "-" "Googlebot/2.1"`+"\n",
	)

	// Frankfurt uses Caddy JSON access log
	frankfurtLog := filepath.Join(frankfurtDir, "access.log")
	if err := os.WriteFile(frankfurtLog, []byte(
		`{"ts":1796847000,"status":200,"size":500,"duration":0.015,"request":{"client_ip":"192.0.2.55","proto":"HTTP/2.0","method":"GET","host":"api.hoshi.moe","uri":"/v1/status","headers":{"User-Agent":["curl/8.7.1"]}}}`+"\n",
	), 0644); err != nil {
		t.Fatal(err)
	}

	tokyoSSH := startMockSFTPServer(t, tokyoDir, clientPub)
	defer tokyoSSH.closeFn()
	frankfurtSSH := startMockSFTPServer(t, frankfurtDir, clientPub)
	defer frankfurtSSH.closeFn()

	st, err := storage.New(filepath.Join(workDir, "hoshi-logs.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	// Point known_hosts to a nonexistent file so TOFU triggers cleanly.
	settings := storage.DefaultSettings()
	settings.KnownHostsPath = filepath.Join(workDir, "empty_known_hosts")
	settings.SSHConfigPath = filepath.Join(workDir, "empty_ssh_config")
	_ = st.SaveSettings(settings)

	srvTokyo, err := st.CreateServer(storage.Server{
		Name:          "tokyo-edge",
		Transport:     storage.TransportSSH,
		Host:          "127.0.0.1",
		Port:          tokyoSSH.port,
		Username:      "deploy",
		IdentityFile:  keyPath,
		HostKeyPolicy: storage.HostKeyTOFU,
		ReadMode:      storage.ReadModeSFTP,
		Enabled:       true,
		Sources: []storage.LogSource{{
			Name:           "nginx-dir",
			Path:           ".",
			GlobPattern:    "access.log*",
			Format:         parser.FormatConfig{Engine: "auto"},
			ReadCompressed: true,
			Enabled:        true,
		}},
	})
	if err != nil {
		t.Fatal(err)
	}

	srvFrankfurt, err := st.CreateServer(storage.Server{
		Name:              "frankfurt-api",
		Transport:         storage.TransportSSH,
		Host:              "127.0.0.1",
		Port:              frankfurtSSH.port,
		Username:          "deploy",
		IdentityFile:      keyPath,
		HostKeyPolicy:     storage.HostKeyTOFU,
		PinnedFingerprint: frankfurtSSH.hostFP,
		ReadMode:          storage.ReadModeSFTP,
		Enabled:           true,
		Sources: []storage.LogSource{{
			Name:           "caddy-json",
			Path:           "access.log",
			Format:         parser.FormatConfig{Engine: "auto"},
			ReadCompressed: true,
			Enabled:        true,
		}},
	})
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	mgr := syncer.New(ctx, st, nil)

	// 1. TOFU test on untrusted tokyo-edge MUST surface fingerprint and refuse silent trust
	testRes := sshconn.TestServer(ctx, srvTokyo, mgr.DialOptions(srvTokyo.ID, nil))
	if testRes.OK || testRes.UnknownHostKey == nil || testRes.UnknownHostKey.Fingerprint != tokyoSSH.hostFP {
		t.Fatalf("expected TOFU UnknownHostKey with fingerprint %s, got %+v", tokyoSSH.hostFP, testRes)
	}

	// 2. Wrong pinned fingerprint MUST trigger HostKeyMismatchError
	_ = st.PinServerFingerprint(srvTokyo.ID, "SHA256:WRONGFINGERPRINT")
	srvTokyo, _ = st.GetServer(srvTokyo.ID)
	badRes := sshconn.TestServer(ctx, srvTokyo, mgr.DialOptions(srvTokyo.ID, nil))
	if badRes.OK || badRes.HostKeyMismatch == nil {
		t.Fatalf("expected HostKeyMismatch, got %+v", badRes)
	}

	// 3. Pin real fingerprint -> TestServer succeeds!
	_ = st.PinServerFingerprint(srvTokyo.ID, tokyoSSH.hostFP)
	srvTokyo, _ = st.GetServer(srvTokyo.ID)
	okRes := sshconn.TestServer(ctx, srvTokyo, mgr.DialOptions(srvTokyo.ID, nil))
	if !okRes.OK || okRes.Mode != "sftp" {
		t.Fatalf("expected SFTP connection OK, got %+v", okRes)
	}

	// 4. SyncAll fetches BOTH servers concurrently (including .gz archive on tokyo!)
	runs := mgr.SyncAll(ctx, "test")
	if len(runs) != 2 {
		t.Fatalf("expected 2 sync runs, got %d", len(runs))
	}
	for _, r := range runs {
		if r.Status != "ok" {
			t.Fatalf("sync failed for %s: %s", r.ServerName, r.Error)
		}
	}

	stats, err := st.Stats(storage.QueryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if stats.TotalRequests != 4 || len(stats.ByServer) != 2 {
		t.Fatalf("expected 4 total requests across 2 servers (3 tokyo + 1 frankfurt), got %+v", stats)
	}

	// 5. Append one new line to tokyo access.log -> incremental sync adds ONLY +1 row
	f, err := os.OpenFile(tokyoLog, os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString(`blog.hoshi.moe 203.0.113.55 - - [10/Dec/2026:05:15:00 +0900] "GET /about HTTP/2.0" 404 320 "-" "Mozilla/5.0"` + "\n")
	_ = f.Close()

	incRun := mgr.SyncServer(ctx, srvTokyo.ID, "test")
	if incRun.Status != "ok" || incRun.RowsInserted != 1 {
		t.Fatalf("expected incremental +1 row, got %+v", incRun)
	}

	// 6. Simulate logrotate copytruncate (file replaced with new leading bytes) -> re-ingests from 0!
	if err := os.WriteFile(tokyoLog, []byte(
		`blog.hoshi.moe 198.51.100.88 - - [10/Dec/2026:06:00:00 +0900] "GET /rotated HTTP/2.0" 200 400 "-" "GPTBot/1.2"`+"\n",
	), 0644); err != nil {
		t.Fatal(err)
	}
	rotRun := mgr.SyncServer(ctx, srvTokyo.ID, "test")
	if rotRun.Status != "ok" || rotRun.RowsInserted != 1 {
		t.Fatalf("expected rotated +1 row, got %+v", rotRun)
	}

	// Verify frankfurt still untouched and total = 6
	finalStats, _ := st.Stats(storage.QueryFilter{})
	if finalStats.TotalRequests != 6 {
		t.Fatalf("expected 6 total requests, got %d", finalStats.TotalRequests)
	}
	resF, _ := st.QueryRequests(storage.QueryFilter{ServerIDs: []string{srvFrankfurt.ID}})
	if resF.Total != 1 || resF.Rows[0].ClientType != "cli" {
		t.Fatalf("frankfurt verification failed: %+v", resF)
	}
}

func TestRecursiveMultiSiteDiscovery_SFTP_And_Local(t *testing.T) {
	workDir := t.TempDir()
	keyPath, clientPub := generateClientKeyFile(t, workDir)

	// Build nested per-site log hierarchy:
	//   sites/blog/access.log        (match)
	//   sites/blog/error.log         (skip)
	//   sites/api/v1/api.access.log  (match, depth 3)
	//   sites/static/notes.txt       (skip)
	sitesRoot := filepath.Join(workDir, "sites")
	_ = os.MkdirAll(filepath.Join(sitesRoot, "blog"), 0755)
	_ = os.MkdirAll(filepath.Join(sitesRoot, "api", "v1"), 0755)
	_ = os.MkdirAll(filepath.Join(sitesRoot, "static"), 0755)

	_ = os.WriteFile(filepath.Join(sitesRoot, "blog", "access.log"), []byte(
		`blog.hoshi.moe 203.0.113.10 - - [10/Dec/2026:05:10:00 +0000] "GET /blog HTTP/2.0" 200 1200 "-" "Mozilla/5.0"`+"\n",
	), 0644)
	_ = os.WriteFile(filepath.Join(sitesRoot, "blog", "error.log"), []byte(
		`2026/12/10 05:10:00 [error] upstream timed out`+"\n",
	), 0644)
	_ = os.WriteFile(filepath.Join(sitesRoot, "api", "v1", "api.access.log"), []byte(
		`api.hoshi.moe 198.51.100.22 - - [10/Dec/2026:05:11:00 +0000] "POST /v1/ping HTTP/2.0" 201 64 "-" "curl/8.7.1"`+"\n",
	), 0644)
	_ = os.WriteFile(filepath.Join(sitesRoot, "static", "notes.txt"), []byte("ignore me\n"), 0644)

	mockSSH := startMockSFTPServer(t, workDir, clientPub)
	defer mockSSH.closeFn()

	st, err := storage.New(filepath.Join(workDir, "recursive.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	settings := storage.DefaultSettings()
	settings.KnownHostsPath = filepath.Join(workDir, "empty_kh")
	settings.SSHConfigPath = filepath.Join(workDir, "empty_cfg")
	_ = st.SaveSettings(settings)

	// 1. SFTP recursive vs non-recursive
	srvSFTPRec, err := st.CreateServer(storage.Server{
		Name:              "sftp-recursive",
		Transport:         storage.TransportSSH,
		Host:              "127.0.0.1",
		Port:              mockSSH.port,
		Username:          "deploy",
		IdentityFile:      keyPath,
		HostKeyPolicy:     storage.HostKeyTOFU,
		PinnedFingerprint: mockSSH.hostFP,
		ReadMode:          storage.ReadModeSFTP,
		Enabled:           true,
		Sources: []storage.LogSource{{
			Name:        "all-sites",
			Path:        "sites",
			GlobPattern: "*access*.log*",
			Recursive:   true,
			Format:      parser.FormatConfig{Engine: "auto"},
			Enabled:     true,
		}},
	})
	if err != nil {
		t.Fatal(err)
	}

	srvSFTPFlat, err := st.CreateServer(storage.Server{
		Name:              "sftp-flat",
		Transport:         storage.TransportSSH,
		Host:              "127.0.0.1",
		Port:              mockSSH.port,
		Username:          "deploy",
		IdentityFile:      keyPath,
		HostKeyPolicy:     storage.HostKeyTOFU,
		PinnedFingerprint: mockSSH.hostFP,
		ReadMode:          storage.ReadModeSFTP,
		Enabled:           true,
		Sources: []storage.LogSource{{
			Name:        "flat-sites",
			Path:        "sites",
			GlobPattern: "*access*.log*",
			Recursive:   false,
			Format:      parser.FormatConfig{Engine: "auto"},
			Enabled:     true,
		}},
	})
	if err != nil {
		t.Fatal(err)
	}

	// 2. LocalFS recursive (exercises FastRecursiveWalker)
	srvLocalRec, err := st.CreateServer(storage.Server{
		Name:      "local-recursive",
		Transport: storage.TransportLocal,
		Enabled:   true,
		Sources: []storage.LogSource{{
			Name:        "local-sites",
			Path:        sitesRoot,
			GlobPattern: "*access*.log*",
			Recursive:   true,
			Format:      parser.FormatConfig{Engine: "auto"},
			Enabled:     true,
		}},
	})
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	mgr := syncer.New(ctx, st, nil)

	runRec := mgr.SyncServer(ctx, srvSFTPRec.ID, "test")
	if runRec.Status != "ok" || runRec.FilesScanned != 2 || runRec.RowsInserted != 2 {
		t.Fatalf("expected SFTP recursive to scan 2 files and insert 2 rows, got %+v", runRec)
	}

	runFlat := mgr.SyncServer(ctx, srvSFTPFlat.ID, "test")
	if runFlat.Status != "ok" || runFlat.FilesScanned != 0 || runFlat.RowsInserted != 0 {
		t.Fatalf("expected SFTP non-recursive to scan 0 nested files, got %+v", runFlat)
	}

	runLocal := mgr.SyncServer(ctx, srvLocalRec.ID, "test")
	if runLocal.Status != "ok" || runLocal.FilesScanned != 2 || runLocal.RowsInserted != 2 {
		t.Fatalf("expected Local recursive to scan 2 files and insert 2 rows, got %+v", runLocal)
	}
}
