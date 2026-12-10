# hoshi-logs

**English** · [繁體中文](README.zh-TW.md)

**A local-first, zero-server-install, multi-server web access log & request attribution tool over SSH.**

Run one single static binary on your own machine (`127.0.0.1:26830`) and pull, live-tail, and analyze access logs from any number of remote Nginx, Apache, or Caddy servers over SSH — without installing any agent, daemon, container, or log shipper on your servers.

---

## Why `hoshi-logs`?

- **Zero Server-Side Installation**: Connects from your local computer to any Linux/BSD/macOS server using standard SSH.
  - **SFTP Incremental Pull (default)**: Tracks per-server `(server_id, source_id, remote_path)` offsets + 64-byte file fingerprints to handle `logrotate` and `copytruncate` cleanly, supports **multi-path & recursive directory scanning** (for per-site split access logs), and imports rotated `.gz`, `.bz2`, and `.xz` archives.
  - **SSH Exec + Optional `sudo -n` Fallback**: Automatically handles root-owned log directories (like `/var/log/nginx/` owned by `root:adm 0640`) and provides live streaming via `tail -F` with zero server setup.
  - **Immediate Focus Auto-Sync**: Switching back to the dashboard window/tab automatically pulls newly appended logs from all enabled servers.
- **Native `~/.ssh/config` & SSH Agent Integration**:
  - One-click import of hosts from your local `~/.ssh/config` (including `Include`, wildcards, `IdentityFile`, and multi-hop `ProxyJump` bastions).
  - Uses your OS SSH Agent (`\\.\pipe\openssh-ssh-agent` on Windows, `$SSH_AUTH_SOCK` on macOS/Linux) and safe TOFU host-key fingerprint pinning — credentials are never stored in plaintext in SQLite.
- **Multi-Server & Group Native**:
  - Organize servers into custom **Groups** (via batch `~/.ssh/config` import, quick card tagger, or group rename/merge), filter the entire observatory, 3D globe, attribution, and ledger by group or individual server, and trigger group-level incremental syncs.
  - All timestamps are normalized to **UTC Unix epoch integers**, keeping cross-timezone server graphs and filters exact.
  - Deterministic deduplication prevents duplicate rows on reconnects or rotation boundaries.
- **True Request Attribution**:
  - Classifies **Human vs. AI Crawlers** (`GPTBot`, `ClaudeBot`, `PerplexityBot`, `Bytespider`, ...), **Search Engines**, **SEO Bots**, **CLI/HTTP libraries**, and **Monitors**, plus accurate OS/Browser detection.
  - Separates `vhost` from `referer_host`.
  - **Offline MaxMind DB (`.mmdb`) IP Intelligence**: Instant local GeoIP + ASN/Org + Network Type (`ISP` / `Cloud` / `CDN` / `Private`) with GeoLite2 or DB-IP databases, plus an optional rate-limited online fallback.
- **Celestial Observatory UI & 3D Globe**:
  - Interactive, expandable **3D Origin Globe** with traffic arcs, city beacons, regional fly-to presets, and per-country distribution drill-down.
  - Full 6-palette Hoshi Celestia theme (`Astral`, `Lilac`, `Rose`, `Sky`, `Peach`, `Mint`) with zero-FOUC 3-way appearance selection (`Day`, `Night`, `System`), inline Quick Search (`/`), slide-over Request Inspector, and keyboard shortcuts.
- **Single Static Binary**: Pure-Go (`CGO_ENABLED=0`), embedded pure-Go SQLite (`modernc.org/sqlite`), modular vanilla JS/CSS UI with strict CSP (no `'unsafe-inline'`, no Node.js runtime).

---

## Quick Start

### Pre-Built Release Binaries

Each published GitHub Release attaches deterministic static archives (`hoshi-logs_<version>_<os>_<arch>.tar.gz` / `.zip`), `THIRD_PARTY_NOTICES.txt`, `SHA256SUMS`, and GitHub build-provenance attestations for Linux, macOS, Windows, and BSD platforms:

```sh
sha256sum -c SHA256SUMS --ignore-missing
gh attestation verify hoshi-logs_* -R hoshimoe/hoshi-logs
```

### Build from Source

With [hoshi-build](https://github.com/Hoshivel/hoshi-build):

```sh
hoshi test
hoshi build
```

Or standard Go:

```sh
CGO_ENABLED=0 go build -trimpath -o hoshi-logs ./cmd/hoshi-logs
```

### Run the Local Dashboard

```sh
./hoshi-logs            # starts at http://127.0.0.1:26830 and opens your browser automatically
./hoshi-logs --no-open  # headless / no browser auto-open
hoshi dev -open         # live development mode via hoshi-build
```

By default, `hoshi-logs` binds strictly to `127.0.0.1:26830`, retains logs locally for **365 days** (`0` = forever; stored only in your local SQLite DB with zero server disk usage), and opens the dashboard automatically.

1. Open the **Servers** tab and click **Import from `~/.ssh/config`** (or **Add Server**).
2. Click **Test SSH** — on first connection to a new host, inspect and pin its SHA-256 host key fingerprint (TOFU), and pick any auto-discovered web log paths (or click **Browse...** to browse remote directories).
3. Click **Sync All** (or **Live Tail** on any server) to pull logs incrementally.

---

## CLI Subcommands

```sh
# Start local web UI (default subcommand)
hoshi-logs serve --listen 127.0.0.1:26830 --db ./data/hoshi-logs.db --open

# One-shot incremental sync for all servers or a specific server
hoshi-logs sync
hoshi-logs sync --server tokyo-edge

# List concrete hosts parsed from ~/.ssh/config
hoshi-logs ssh-hosts

# Import a local log file or rotated archive (.log / .gz / .bz2 / .xz)
hoshi-logs import --file ./access.log.1.gz --server local-nginx --format auto

# Test a built-in or custom Nginx ($var) / Apache (%format) pattern
hoshi-logs test-pattern --engine custom \
  --pattern '$host $remote_addr [$time_iso8601] "$request" $status $body_bytes_sent' \
  --line 'blog.example.com 203.0.113.5 [2026-12-09T20:10:00Z] "GET / HTTP/2.0" 200 1024'
```

---

## Supported Log Formats

| Engine | Presets / Notes |
|---|---|
| `auto` | Auto-detects Caddy JSON, generic Nginx/Traefik JSON, Nginx `vhost_combined`, Apache `vhost_combined`, standard `combined`, and Apache `common` |
| `nginx` | `combined`, `vhost_combined`, `timed` (with `$request_time`), `json` |
| `apache` | `common`, `combined`, `vhost_combined` |
| `caddy` | `json` (Caddy structured HTTP access log) |
| `json` | Generic structured JSON access logs (Nginx JSON, Traefik JSON, etc.) |
| `custom` | Supports both Nginx `$variable` templates and Apache `%format` (`LogFormat`) directives |

---

## Filter Syntax

Every filter box supports comma-separated terms and `!` negation to exclude matches:

- `status`: `4xx`, `500`, `!404, !304`
- `path`: `!/static, !/favicon.ico, !/healthz`
- `ip`: `!127.0.0.1, !10.0.0.`
- `client_type`: `ai_bot`, `!human`

---

## Offline GeoIP & ASN Setup (Optional)

For instant, 100% offline country + ASN + Cloud/CDN/ISP attribution, download MaxMind GeoLite2 or DB-IP `.mmdb` files and set their paths in **Settings → IP Intelligence & GeoIP** (mode: `mmdb` or `hybrid`).

---

## License

Released under the [MIT License](LICENSE). Bundled **Cormorant Garamond** italic Latin subset is licensed under the SIL Open Font License 1.1 (`internal/web/assets/fonts/OFL-CormorantGaramond.txt`).
