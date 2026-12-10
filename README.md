<div align="center">

<p>
  <img src="docs/assets/hero-banner.png" alt="Hoshi Logs — Celestial Multi-Server Access Observatory over SSH" width="100%">
</p>

<h1>Hoshi Logs</h1>

<p>
  <strong>Local-first, zero-server-install, multi-server web access log &amp; request attribution observatory over SSH.</strong>
</p>

<p>
  <strong>English</strong> ·
  <a href="README.zh-TW.md">繁體中文</a> ·
  <a href="README.zh-CN.md">简体中文</a> ·
  <a href="README.ja.md">日本語</a>
</p>

<p>
  <a href="https://github.com/hoshimoe/hoshi-logs/releases"><img src="https://img.shields.io/github/v/release/hoshimoe/hoshi-logs?include_prereleases&style=flat-square&color=4c5cb2&label=release" alt="Release"></a>
  <a href="https://github.com/hoshimoe/hoshi-logs/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/hoshimoe/hoshi-logs/ci.yml?style=flat-square&label=CI" alt="CI"></a>
  <img src="https://img.shields.io/badge/Go-CGO__ENABLED%3D0-3b9eb3?style=flat-square" alt="Pure Go Static Binary">
  <a href="LICENSE"><img src="https://img.shields.io/github/license/hoshimoe/hoshi-logs?style=flat-square&color=a87a34" alt="MIT License"></a>
</p>

</div>

Run one single static binary on your own machine (`127.0.0.1:26830`) and pull, live-tail, and attribute access logs from any number of remote **Nginx**, **Apache**, or **Caddy** servers over standard **SSH** — without installing any agent, daemon, container, or log shipper on your servers.

---

## Screenshots

### Celestial Observatory — Night & Day Modes

<table>
  <tr>
    <td width="50%">
      <img src="docs/screenshots/observatory-night.png" alt="Hoshi Logs Night Mode Observatory with 3D Origin Globe and KPI Grid">
      <p align="center"><sub><strong>Night Mode (Astral)</strong> — 3D Origin Globe, 6-metric KPI grid, single-line fleet scope</sub></p>
    </td>
    <td width="50%">
      <img src="docs/screenshots/observatory-day.png" alt="Hoshi Logs Day Mode Observatory with warm parchment Celestia theme">
      <p align="center"><sub><strong>Day Mode (Astral)</strong> — Warm parchment paper, celestial blooms &amp; 6 bloom palettes</sub></p>
    </td>
  </tr>
</table>

### Interactive 3D Globe Drill-Down, AI Attribution & SSH Fleet

<table>
  <tr>
    <td width="50%">
      <img src="docs/screenshots/globe-expanded.png" alt="Expanded Interactive 3D Origin Globe with Japan country distribution breakdown">
      <p align="center"><sub><strong>Expanded 3D Globe</strong> — Click any beacon for city, ASN, server &amp; client breakdown</sub></p>
    </td>
    <td width="50%">
      <img src="docs/screenshots/attribution.png" alt="Visitor and AI Crawler Attribution Analytics in Lilac palette">
      <p align="center"><sub><strong>Request Attribution (Lilac)</strong> — Humans vs. AI crawlers, bots, ISP/Cloud/CDN &amp; ASNs</sub></p>
    </td>
  </tr>
  <tr>
    <td colspan="2">
      <img src="docs/screenshots/fleet-servers.png" alt="Multi-server SSH Fleet and Group management dashboard">
      <p align="center"><sub><strong>SSH Fleet &amp; Groups</strong> — Zero-install SFTP / Exec+sudo log collection, recursive globs &amp; group filtering</sub></p>
    </td>
  </tr>
</table>

---

## Why `hoshi-logs`?

- **Zero Server-Side Installation**: Connects directly from your workstation to any Linux, BSD, or macOS server over standard SSH.
  - **Pipelined SFTP Incremental Pull (default)**: Tracks per-server `(server_id, source_id, remote_path)` offsets + 64-byte file fingerprints to handle `logrotate` and `copytruncate` cleanly, streams with concurrent SFTP reads, supports **multi-path & recursive directory scanning**, `!` glob exclusions, per-source **ingest path exclusions** (e.g. `/healthz`), and rotated `.gz`, `.bz2`, and `.xz` archives.
  - **SSH Exec + Optional `sudo -n` Fallback**: Automatically handles root-owned log directories (such as `/var/log/nginx/` owned by `root:adm 0640`) and provides real-time streaming via `tail -F`.
  - **Immediate Focus Auto-Sync**: Switching back to the dashboard window automatically pulls newly appended logs from all enabled servers.
- **Native `~/.ssh/config` & SSH Agent Integration**:
  - One-click import from your local `~/.ssh/config` — full support for `Include`, wildcards, `IdentityFile`, per-host `UserKnownHostsFile`, `HostKeyAlias`, multi-hop `ProxyJump` bastions, and OpenSSH-compatible `known_hosts` key-algorithm negotiation.
  - Integrates with your OS SSH Agent (`\\.\pipe\openssh-ssh-agent` on Windows, `$SSH_AUTH_SOCK` on macOS/Linux) and safe TOFU SHA-256 fingerprint pinning — credentials are never stored in plaintext in SQLite.
- **Multi-Server & Group Native**:
  - Organize servers into custom **Groups** (via batch SSH import, quick card tagger, or group rename/merge), filter the entire observatory, 3D globe, attribution, and ledger by group or individual server, and trigger group-level incremental syncs.
  - All timestamps are normalized to **UTC Unix epoch integers**, keeping cross-timezone server graphs and queries exact.
  - Deterministic deduplication prevents duplicate rows on reconnects or rotation boundaries.
- **True Request Attribution**:
  - Distinguishes **Human Visitors** from **AI Crawlers** (`GPTBot`, `ClaudeBot`, `PerplexityBot`, `Bytespider`, etc.), **Search Engines**, **SEO Bots**, **CLI/HTTP libraries**, and **Monitors**, alongside accurate OS & Browser detection.
  - Separates `vhost` from `referer_host`.
  - **Offline MaxMind DB (`.mmdb`) IP Intelligence**: Instant local GeoIP + ASN/Org + Network Type (`ISP` / `Cloud` / `CDN` / `Private`) with GeoLite2 or DB-IP databases, plus an optional rate-limited online fallback.
- **Celestial Observatory UI**:
  - Interactive, expandable **3D Origin Globe** with traffic arcs, city beacons, regional fly-to presets, and per-country distribution drill-down.
  - Full 6-palette **Hoshi Celestia** theme (`Astral`, `Lilac`, `Rose`, `Sky`, `Peach`, `Mint`), zero-FOUC 3-way appearance selection (`Day`, `Night`, `System`), 4 built-in UI languages (`EN`, `繁體中文`, `简体中文`, `日本語`), inline Quick Search (`/`), slide-over Request Inspector, and keyboard shortcuts.
- **Single Static Binary**: Pure-Go (`CGO_ENABLED=0`), embedded pure-Go SQLite (`modernc.org/sqlite`), strict CSP (zero `'unsafe-inline'`, zero Node.js runtime).

---

## Quick Start

### Pre-Built Release Binaries

Each published GitHub Release attaches deterministic static archives (`hoshi-logs_<version>_<os>_<arch>.tar.gz` / `.zip`), `THIRD_PARTY_NOTICES.txt`, `SHA256SUMS`, and GitHub build-provenance attestations across 22 Linux, macOS, Windows, and BSD targets:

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

By default, `hoshi-logs` binds strictly to `127.0.0.1:26830`, retains logs locally for **365 days** (`0` = forever; stored only in your local SQLite DB with zero remote disk usage), and opens the dashboard automatically.

1. Open the **Fleet** tab and click **Import from `~/.ssh/config`** (or **Add Server**).
2. Click **Test SSH** — on first connection to a new host, inspect and pin its SHA-256 host key fingerprint (TOFU), and pick any auto-discovered web log paths (or click **Browse...** to explore remote directories).
3. Click **Sync Now** (or **Live Tail** on any server) to pull logs incrementally.

---

## CLI Subcommands

```sh
# Start local web UI (default subcommand)
hoshi-logs serve --listen 127.0.0.1:26830 --db ./data/hoshi-logs.db --open

# One-shot incremental sync for all servers or a specific server
hoshi-logs sync
hoshi-logs sync --server tokyo-edge-01

# List concrete hosts parsed from ~/.ssh/config
hoshi-logs ssh-hosts

# Import a local log file or rotated archive (.log / .gz / .bz2 / .xz)
hoshi-logs import --file ./access.log.1.gz --server local-nginx --format auto

# Test a built-in or custom Nginx ($var) / Apache (%format) pattern
hoshi-logs test-pattern --engine custom \
  --pattern '$host $remote_addr [$time_iso8601] "$request" $status $body_bytes_sent' \
  --line 'blog.example.org 203.0.113.5 [2026-12-09T20:10:00Z] "GET / HTTP/2.0" 200 1024'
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
| `custom` | Supports both Nginx `$variable` templates (including quoted & multi-upstream fields) and Apache `%format` (`LogFormat`) directives |

---

## Filter Syntax

Every filter box supports comma-separated terms and `!` negation to exclude matches:

- `status`: `4xx`, `500`, `!404, !304`
- `path`: `!/static, !/favicon.ico, !/healthz`
- `ip`: `!127.0.0.1, !10.0.0.`
- `client_type`: `ai_bot`, `!human`
- Source `glob_pattern`: `*access.log*, !*-control.access.log*, !*-internal.access.log*`
- Source `exclude_paths`: `/healthz, /metrics` (dropped before SQLite ingest)

---

## Offline GeoIP & ASN Setup (Optional)

For instant, 100% offline country + ASN + Cloud/CDN/ISP attribution, download MaxMind GeoLite2 or DB-IP `.mmdb` files and set their paths in **Settings → IP Intelligence & GeoIP** (mode: `mmdb` or `hybrid`).

---

## License

Released under the [MIT License](LICENSE). Bundled **Cormorant Garamond** italic Latin subset is licensed under the SIL Open Font License 1.1 (`internal/web/assets/fonts/OFL-CormorantGaramond.txt`).
