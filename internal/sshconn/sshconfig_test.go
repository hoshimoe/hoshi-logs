package sshconn

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

func TestSSHConfigDiscoveryAndInclude(t *testing.T) {
	dir := t.TempDir()
	confD := filepath.Join(dir, "conf.d")
	if err := os.MkdirAll(confD, 0755); err != nil {
		t.Fatal(err)
	}

	incFile := filepath.Join(confD, "edge.conf")
	if err := os.WriteFile(incFile, []byte(`
Host tokyo-edge
    HostName 203.0.113.10
    User deploy
    Port 2222
    ProxyJump bastion
`), 0600); err != nil {
		t.Fatal(err)
	}

	mainFile := filepath.Join(dir, "config")
	if err := os.WriteFile(mainFile, []byte(`
Include conf.d/*.conf

Host bastion
    HostName 198.51.100.1
    User ops

Host *.internal !skip.internal
    User internal-ops

Host *
    User default-user
    Port 2200
    IdentityFile ~/.ssh/id_ed25519
`), 0600); err != nil {
		t.Fatal(err)
	}

	hosts, err := ListSSHHosts(mainFile)
	if err != nil {
		t.Fatalf("ListSSHHosts: %v", err)
	}
	if len(hosts) != 2 {
		t.Fatalf("expected 2 concrete hosts (tokyo-edge, bastion), got %d: %+v", len(hosts), hosts)
	}

	resolved := ResolveSSHConfig(mainFile, "tokyo-edge")
	if resolved.HostName != "203.0.113.10" || resolved.User != "deploy" || resolved.Port != 2222 || resolved.ProxyJump != "bastion" {
		t.Fatalf("unexpected resolved tokyo-edge: %+v", resolved)
	}

	bastion := ResolveSSHConfig(mainFile, "bastion")
	// Inherits Port 2200 from Host * because bastion didn't set Port!
	if bastion.HostName != "198.51.100.1" || bastion.User != "ops" || bastion.Port != 2200 {
		t.Fatalf("unexpected resolved bastion: %+v", bastion)
	}

	if r := ResolveSSHConfig(mainFile, "web.internal"); r.User != "internal-ops" {
		t.Fatalf("wildcard match failed: %+v", r)
	}
	if r := ResolveSSHConfig(mainFile, "skip.internal"); r.User != "default-user" {
		t.Fatalf("negated pattern should not match: %+v", r)
	}
}

func TestShellQuoteSafety(t *testing.T) {
	got := shellQuote("/var/log/nginx/a'b $(rm -rf /).log")
	want := `'/var/log/nginx/a'\''b $(rm -rf /).log'`
	if got != want {
		t.Fatalf("shellQuote = %q, want %q", got, want)
	}
}

func TestSSHConfigUserKnownHostsAndHostKeyAlias(t *testing.T) {
	dir := t.TempDir()
	khFile := filepath.Join(dir, "custom_known_hosts")

	pub1, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sshPub1, err := ssh.NewPublicKey(pub1)
	if err != nil {
		t.Fatal(err)
	}
	pub2, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sshPub2, err := ssh.NewPublicKey(pub2)
	if err != nil {
		t.Fatal(err)
	}

	line := knownhosts.Line([]string{"198.51.100.42"}, sshPub1) + "\n"
	if err := os.WriteFile(khFile, []byte(line), 0600); err != nil {
		t.Fatal(err)
	}

	cfgPath := filepath.Join(dir, "config")
	if err := os.WriteFile(cfgPath, []byte(`
Host edge-v6
    HostName 2001:db8::42
    HostKeyAlias 198.51.100.42
    User ops
    UserKnownHostsFile `+filepath.ToSlash(khFile)+`
`), 0600); err != nil {
		t.Fatal(err)
	}

	res := ResolveSSHConfig(cfgPath, "edge-v6")
	if res.HostKeyAlias != "198.51.100.42" {
		t.Fatalf("HostKeyAlias = %q, want 198.51.100.42", res.HostKeyAlias)
	}
	if len(res.UserKnownHostsFiles) != 1 || filepath.Clean(res.UserKnownHostsFiles[0]) != filepath.Clean(khFile) {
		t.Fatalf("UserKnownHostsFiles = %+v, want [%s]", res.UserKnownHostsFiles, khFile)
	}

	cb := buildHostKeyCallback("strict", "", res.UserKnownHostsFiles, filepath.Join(dir, "missing_global"), res.HostKeyAlias, res.Port)
	remote := &net.TCPAddr{IP: net.ParseIP("2001:db8::42"), Port: 22}

	if err := cb("[2001:db8::42]:22", remote, sshPub1); err != nil {
		t.Fatalf("expected trusted host key via UserKnownHostsFile + HostKeyAlias, got %v", err)
	}

	algos := preferredHostKeyAlgos("", res.UserKnownHostsFiles, filepath.Join(dir, "missing_global"), res.HostName, res.HostKeyAlias, res.Port)
	if len(algos) != 1 || algos[0] != ssh.KeyAlgoED25519 {
		t.Fatalf("preferredHostKeyAlgos = %+v, want [%s]", algos, ssh.KeyAlgoED25519)
	}

	err = cb("[2001:db8::42]:22", remote, sshPub2)
	var mis *HostKeyMismatchError
	if !errors.As(err, &mis) {
		t.Fatalf("expected HostKeyMismatchError for wrong key, got %v", err)
	}

	cbUnknown := buildHostKeyCallback("strict", "", nil, filepath.Join(dir, "missing_global"), "", 22)
	err = cbUnknown("203.0.113.9:22", remote, sshPub1)
	var unk *HostKeyUnknownError
	if !errors.As(err, &unk) {
		t.Fatalf("expected HostKeyUnknownError, got %v", err)
	}
}
