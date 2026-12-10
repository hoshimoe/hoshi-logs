// Package sshconn implements zero-server-install SSH/SFTP and SSH-exec log access,
// ~/.ssh/config parsing, cross-platform SSH agent integration, ProxyJump tunneling,
// and TOFU / known_hosts verification.
package sshconn

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// DiscoveredHost describes one concrete Host entry parsed from ~/.ssh/config.
type DiscoveredHost struct {
	Alias         string   `json:"alias"`
	HostName      string   `json:"hostname"`
	User          string   `json:"user"`
	Port          int      `json:"port"`
	IdentityFiles []string `json:"identity_files,omitempty"`
	ProxyJump     string   `json:"proxy_jump,omitempty"`
}

// ResolvedConfig holds the effective SSH parameters for a target alias/host.
type ResolvedConfig struct {
	HostName            string
	User                string
	Port                int
	IdentityFiles       []string
	ProxyJump           string
	IdentitiesOnly      bool
	UserKnownHostsFiles []string
	HostKeyAlias        string
}

type configBlock struct {
	patterns            []string
	hostName            string
	user                string
	port                int
	identityFiles       []string
	proxyJump           string
	identitiesOnly      *bool
	userKnownHostsFiles []string
	hostKeyAlias        string
}

// DefaultSSHConfigPath returns ~/.ssh/config.
func DefaultSSHConfigPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".ssh", "config")
}

// DefaultKnownHostsPath returns ~/.ssh/known_hosts.
func DefaultKnownHostsPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".ssh", "known_hosts")
}

// ExpandPath expands leading ~/ to the current user's home directory.
func ExpandPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	if p == "~" {
		if home, err := os.UserHomeDir(); err == nil {
			return home
		}
		return p
	}
	if strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[2:])
		}
	}
	return p
}

// ListSSHHosts parses configPath (defaulting to ~/.ssh/config) and returns all
// concrete Host aliases with their effective merged parameters.
func ListSSHHosts(configPath string) ([]DiscoveredHost, error) {
	if strings.TrimSpace(configPath) == "" {
		configPath = DefaultSSHConfigPath()
	}
	blocks, err := parseSSHConfigFile(ExpandPath(configPath), 0)
	if err != nil {
		if os.IsNotExist(err) {
			return []DiscoveredHost{}, nil
		}
		return nil, err
	}

	seen := map[string]bool{}
	var aliases []string
	for _, b := range blocks {
		for _, pat := range b.patterns {
			if strings.HasPrefix(pat, "!") || strings.ContainsAny(pat, "*?") {
				continue
			}
			if !seen[pat] {
				seen[pat] = true
				aliases = append(aliases, pat)
			}
		}
	}

	out := make([]DiscoveredHost, 0, len(aliases))
	for _, alias := range aliases {
		resolved := resolveFromBlocks(blocks, alias)
		hostName := resolved.HostName
		if hostName == "" {
			hostName = alias
		}
		port := resolved.Port
		if port <= 0 {
			port = 22
		}
		out = append(out, DiscoveredHost{
			Alias:         alias,
			HostName:      hostName,
			User:          resolved.User,
			Port:          port,
			IdentityFiles: resolved.IdentityFiles,
			ProxyJump:     resolved.ProxyJump,
		})
	}
	return out, nil
}

// ResolveSSHConfig resolves effective SSH parameters for alias from configPath.
func ResolveSSHConfig(configPath, alias string) ResolvedConfig {
	if strings.TrimSpace(configPath) == "" {
		configPath = DefaultSSHConfigPath()
	}
	blocks, err := parseSSHConfigFile(ExpandPath(configPath), 0)
	if err != nil {
		return ResolvedConfig{HostName: alias, Port: 22}
	}
	return resolveFromBlocks(blocks, alias)
}

func resolveFromBlocks(blocks []configBlock, alias string) ResolvedConfig {
	var res ResolvedConfig
	for _, b := range blocks {
		if !matchesHostPatterns(b.patterns, alias) {
			continue
		}
		// Per ssh_config(5), the first obtained value for each single-valued parameter wins.
		if res.HostName == "" && b.hostName != "" {
			res.HostName = strings.ReplaceAll(b.hostName, "%h", alias)
		}
		if res.User == "" && b.user != "" {
			res.User = b.user
		}
		if res.Port == 0 && b.port > 0 {
			res.Port = b.port
		}
		if res.ProxyJump == "" && b.proxyJump != "" && !strings.EqualFold(b.proxyJump, "none") {
			res.ProxyJump = b.proxyJump
		}
		if !res.IdentitiesOnly && b.identitiesOnly != nil {
			res.IdentitiesOnly = *b.identitiesOnly
		}
		if len(res.UserKnownHostsFiles) == 0 && len(b.userKnownHostsFiles) > 0 {
			for _, kh := range b.userKnownHostsFiles {
				expanded := ExpandPath(kh)
				if expanded != "" {
					res.UserKnownHostsFiles = append(res.UserKnownHostsFiles, expanded)
				}
			}
		}
		if res.HostKeyAlias == "" && b.hostKeyAlias != "" {
			res.HostKeyAlias = strings.ReplaceAll(b.hostKeyAlias, "%h", alias)
		}
		for _, idf := range b.identityFiles {
			expanded := ExpandPath(idf)
			if expanded != "" {
				res.IdentityFiles = append(res.IdentityFiles, expanded)
			}
		}
	}
	if res.Port <= 0 {
		res.Port = 22
	}
	return res
}

func parseSSHConfigFile(path string, depth int) ([]configBlock, error) {
	if path == "" || depth > 5 {
		return nil, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var blocks []configBlock
	var cur *configBlock
	sshDir := filepath.Dir(path)

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, val := splitSSHDirective(line)
		if key == "" {
			continue
		}
		switch strings.ToLower(key) {
		case "include":
			for _, pat := range strings.Fields(val) {
				p := ExpandPath(pat)
				if !filepath.IsAbs(p) {
					p = filepath.Join(sshDir, p)
				}
				matches, _ := filepath.Glob(p)
				for _, m := range matches {
					if incBlocks, err := parseSSHConfigFile(m, depth+1); err == nil {
						blocks = append(blocks, incBlocks...)
					}
				}
			}
		case "host":
			if cur != nil {
				blocks = append(blocks, *cur)
			}
			cur = &configBlock{patterns: strings.Fields(val)}
		case "match":
			// End current Host block; Match blocks are skipped for safety.
			if cur != nil {
				blocks = append(blocks, *cur)
				cur = nil
			}
		default:
			if cur == nil {
				cur = &configBlock{patterns: []string{"*"}}
			}
			val = strings.Trim(val, `"`)
			switch strings.ToLower(key) {
			case "hostname":
				if cur.hostName == "" {
					cur.hostName = val
				}
			case "user":
				if cur.user == "" {
					cur.user = val
				}
			case "port":
				if cur.port == 0 {
					if p, err := strconv.Atoi(val); err == nil && p > 0 {
						cur.port = p
					}
				}
			case "identityfile":
				cur.identityFiles = append(cur.identityFiles, val)
			case "proxyjump":
				if cur.proxyJump == "" {
					cur.proxyJump = val
				}
			case "identitiesonly":
				v := strings.EqualFold(val, "yes") || strings.EqualFold(val, "true")
				if cur.identitiesOnly == nil {
					cur.identitiesOnly = &v
				}
			case "userknownhostsfile":
				if len(cur.userKnownHostsFiles) == 0 {
					for _, tok := range strings.Fields(val) {
						tok = strings.Trim(tok, `"`)
						if tok == "" || strings.EqualFold(tok, "none") || tok == "/dev/null" {
							continue
						}
						cur.userKnownHostsFiles = append(cur.userKnownHostsFiles, tok)
					}
				}
			case "hostkeyalias":
				if cur.hostKeyAlias == "" {
					cur.hostKeyAlias = val
				}
			}
		}
	}
	if cur != nil {
		blocks = append(blocks, *cur)
	}
	return blocks, scanner.Err()
}

func splitSSHDirective(line string) (string, string) {
	// Strip inline comments not inside quotes
	inQuotes := false
	for i := 0; i < len(line); i++ {
		if line[i] == '"' {
			inQuotes = !inQuotes
		} else if line[i] == '#' && !inQuotes {
			line = strings.TrimSpace(line[:i])
			break
		}
	}
	for i := 0; i < len(line); i++ {
		if line[i] == ' ' || line[i] == '\t' || line[i] == '=' {
			key := strings.TrimSpace(line[:i])
			val := strings.TrimSpace(strings.TrimLeft(line[i:], " \t="))
			return key, val
		}
	}
	return "", ""
}

func matchesHostPatterns(patterns []string, target string) bool {
	matched := false
	for _, pat := range patterns {
		neg := false
		if strings.HasPrefix(pat, "!") {
			neg = true
			pat = pat[1:]
		}
		if wildcardMatch(pat, target) {
			if neg {
				return false
			}
			matched = true
		}
	}
	return matched
}

func wildcardMatch(pattern, s string) bool {
	// Simple glob matching supporting * and ?
	px, sx := 0, 0
	starIdx, matchIdx := -1, 0
	for sx < len(s) {
		if px < len(pattern) && (pattern[px] == '?' || pattern[px] == s[sx]) {
			px++
			sx++
		} else if px < len(pattern) && pattern[px] == '*' {
			starIdx = px
			matchIdx = sx
			px++
		} else if starIdx != -1 {
			px = starIdx + 1
			matchIdx++
			sx = matchIdx
		} else {
			return false
		}
	}
	for px < len(pattern) && pattern[px] == '*' {
		px++
	}
	return px == len(pattern)
}
