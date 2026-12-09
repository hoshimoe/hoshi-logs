package sshconn

import (
	"os"
	"path/filepath"
	"testing"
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
