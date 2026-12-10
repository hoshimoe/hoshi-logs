<div align="center">

<p>
  <img src="docs/assets/hero-banner.png" alt="Hoshi Logs — ローカルファースト・SSHマルチサーバーアクセスログ＆3D地球儀観測ツール" width="100%">
</p>

<h1>Hoshi Logs</h1>

<p>
  <strong>ローカルファースト・サーバー側インストール不要・SSH 経由のマルチサーバー Web アクセスログ＆属性分析観測台。</strong>
</p>

<p>
  <a href="README.md">English</a> ·
  <a href="README.zh-TW.md">繁體中文</a> ·
  <a href="README.zh-CN.md">简体中文</a> ·
  <strong>日本語</strong>
</p>

<p>
  <a href="https://github.com/hoshimoe/hoshi-logs/releases"><img src="https://img.shields.io/github/v/release/hoshimoe/hoshi-logs?include_prereleases&style=flat-square&color=4c5cb2&label=release" alt="Release"></a>
  <a href="https://github.com/hoshimoe/hoshi-logs/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/hoshimoe/hoshi-logs/ci.yml?style=flat-square&label=CI" alt="CI"></a>
  <img src="https://img.shields.io/badge/Go-CGO__ENABLED%3D0-3b9eb3?style=flat-square" alt="Pure Go Static Binary">
  <a href="LICENSE"><img src="https://img.shields.io/github/license/hoshimoe/hoshi-logs?style=flat-square&color=a87a34" alt="MIT License"></a>
</p>

</div>

手元のマシンで単一の静的バイナリ（既定 `127.0.0.1:26830`）を起動するだけで、複数のリモート **Nginx**・**Apache**・**Caddy** サーバーから標準 **SSH** 経由でアクセスログを差分取得・ライブ追跡・可視化できます。**サーバー側へのエージェント・コンテナ・ログ転送ツールの導入は一切不要です。**

---

## スクリーンショット

### 星穹観測台 — 夜間・日間モード

<table>
  <tr>
    <td width="50%">
      <img src="docs/screenshots/observatory-night.png" alt="Hoshi Logs 夜間モード星穹観測台と3D地球儀">
      <p align="center"><sub><strong>夜間モード（星穹 Astral）</strong>— 3D 発信元地球儀、6 指標 KPI グリッド、1 行スコープバー</sub></p>
    </td>
    <td width="50%">
      <img src="docs/screenshots/observatory-day.png" alt="Hoshi Logs 日間モードの温かみのある紙質星穹デザイン">
      <p align="center"><sub><strong>日間モード（星穹 Astral）</strong>— 紙の質感とブルーム光彩、6 種の星穹パレット</sub></p>
    </td>
  </tr>
</table>

### 展開式 3D 地球儀・AI クローラー属性分析・SSH サーバー管理

<table>
  <tr>
    <td width="50%">
      <img src="docs/screenshots/globe-expanded.png" alt="展開式 3D 地球儀と日本地域の詳細内訳ドロワー">
      <p align="center"><sub><strong>展開式 3D 地球儀</strong>— ビーコンをクリックして都市・ASN・受信サーバー・属性内訳を展開</sub></p>
    </td>
    <td width="50%">
      <img src="docs/screenshots/attribution.png" alt="暮紫パレットでの人間・AIクローラー・ASN属性分析">
      <p align="center"><sub><strong>属性分析（暮紫 Lilac）</strong>— 人間 vs AI クローラー・検索 Bot・ISP / Cloud / CDN・ASN</sub></p>
    </td>
  </tr>
  <tr>
    <td colspan="2">
      <img src="docs/screenshots/fleet-servers.png" alt="マルチサーバー SSH フリートおよびグループ管理画面">
      <p align="center"><sub><strong>SSH サーバー＆グループ管理</strong>— ゼロインストール SFTP / Exec+sudo 収集、再帰スキャンとグループ絞り込み</sub></p>
    </td>
  </tr>
</table>

---

## 主な特徴

- **サーバー側へのインストール不要**：手元の端末から標準 SSH で Linux / BSD / macOS サーバーへ直接接続します。
  - **並列パイプライン SFTP 差分取得（既定）**：`(server_id, source_id, remote_path)` 単位でオフセットと先頭 64 バイトの指紋を追跡し、`logrotate` や `copytruncate` を正確に処理。**複数パス・再帰ディレクトリスキャン**、`!` 除外グロブ、取り込み前の**ノイズパス除外**（例：`/healthz`）、ローテート済み `.gz` / `.bz2` / `.xz` 圧縮ログに対応します。
  - **SSH Exec + オプション `sudo -n` フォールバック**：`root:adm 0640` 権限の `/var/log/nginx/` 等も安全に読み取り、`tail -F` によるリアルタイムストリーミングにも対応。
  - **フォーカス復帰時の即時自動同期**：ダッシュボードウィンドウへ戻った瞬間に有効な全サーバーの差分ログを自動取得します。
- **`~/.ssh/config` と SSH Agent のネイティブ統合**：
  - ローカルの `~/.ssh/config` からワンクリックでインポート可能（`Include`・ワイルドカード・`IdentityFile`・ホスト別 `UserKnownHostsFile`・`HostKeyAlias`・多段 `ProxyJump` 踏み台・OpenSSH 互換の鍵アルゴリズムネゴシエーションに完全対応）。
  - OS の SSH Agent（Windows OpenSSH Agent 名前付きパイプ / macOS・Linux `SSH_AUTH_SOCK`）および安全な TOFU SHA-256 フィンガープリント固定に対応し、SQLite に平文パスワードを保存しません。
- **マルチサーバー＆グループ標準対応**：
  - サーバーを任意の**グループ**に整理でき（一括インポート時の指定、カードからの切替、グループ名変更・統合）、観測台・3D 地球儀・属性分析・アクセス明細をグループ単位または単体サーバー単位で即座に絞り込めます。
  - すべてのタイムスタンプを **UTC Unix 秒整数**へ正規化するため、異なるタイムゾーンのサーバー群も正確に同期表示。決定論的重複排除ハッシュにより再接続時の重複登録を防止します。
- **高精度なリクエスト属性分析**：
  - 人間ビジター、**AI クローラー**（`GPTBot`、`ClaudeBot`、`PerplexityBot`、`Bytespider` 等）、検索エンジン、SEO Bot、CLI / HTTP ライブラリ、監視プローブを自動分類し、`vhost` と `referer_host` を厳密に分離。
  - **オフライン MaxMind MMDB**（GeoLite2 / DB-IP City + ASN）により、国・ASN／組織・ネットワーク種別（`ISP` / `Cloud` / `CDN` / `Private`）をローカルで高速解決。オンライン API フォールバックや完全オフライン運用も選択可能です。
- **星穹観測台 UI ＆ 3D 地球儀**：
  - ドラッグ・ズーム・全画面展開に対応した **3D 発信元地球儀**で、通信アーク・都市ビーコン・国別詳細ドロワーを直感的に探索できます。
  - 6 種の **Hoshi 星穹パレット**（星穹・暮紫・緋桜・晴空・朝霞・翠微）、フラッシュ防止の 3 択外観モード（日間・夜間・システム）、4 言語 UI（日本語・English・繁體中文・简体中文）、クイック検索（`/`）、スライド詳細インスペクターを搭載。
- **単一静的バイナリ**：Pure Go（`CGO_ENABLED=0`）、組み込み Pure Go SQLite（`modernc.org/sqlite`）、厳格な CSP（`'unsafe-inline'` 不使用・Node.js 不要）。

---

## クイックスタート

### ビルド済みバイナリのダウンロード

各 GitHub Release には Linux・macOS・Windows・BSD 向け 22 ターゲットの再現可能な静的アーカイブ、`THIRD_PARTY_NOTICES.txt`、`SHA256SUMS`、および GitHub ビルド来歴証明（attestation）が添付されます：

```sh
sha256sum -c SHA256SUMS --ignore-missing
gh attestation verify hoshi-logs_* -R hoshimoe/hoshi-logs
```

### ソースからビルド

[hoshi-build](https://github.com/Hoshivel/hoshi-build) を使用する場合：

```sh
hoshi test
hoshi build
```

標準の Go コマンドを使用する場合：

```sh
CGO_ENABLED=0 go build -trimpath -o hoshi-logs ./cmd/hoshi-logs
```

### ローカルダッシュボードの起動

```sh
./hoshi-logs            # http://127.0.0.1:26830 で起動しブラウザを自動で開きます
./hoshi-logs --no-open  # ブラウザ自動起動を無効化
hoshi dev -open         # hoshi-build による開発モード起動
```

既定では `127.0.0.1:26830` のみにバインドされ、ログは**ローカルに 365 日間保持**されます（`0` で無期限／ローカル SQLite のみに保存されサーバー容量を消費しません）。

1. **サーバー（Fleet）** タブを開き、**`~/.ssh/config` からインポート**（または **サーバー追加**）をクリック。
2. **SSH テスト** を実行し、初回接続ホストの SHA-256 フィンガープリントを確認・信頼（TOFU）した上で、自動検出されたログパスを選択（リモートディレクトリブラウザーも利用可能）。
3. **今すぐ同期**（または **ライブ追跡**）をクリックしてログを差分取得します。

---

## CLI サブコマンド

```sh
# ローカル Web UI を起動（既定サブコマンド）
hoshi-logs serve --listen 127.0.0.1:26830 --db ./data/hoshi-logs.db --open

# 全サーバーまたは指定サーバーの単発差分同期
hoshi-logs sync
hoshi-logs sync --server tokyo-edge-01

# ~/.ssh/config から解析したホスト一覧を表示
hoshi-logs ssh-hosts

# ローカルのログまたは圧縮ローテートファイルを取り込む（.log / .gz / .bz2 / .xz）
hoshi-logs import --file ./access.log.1.gz --server local-nginx --format auto

# 組み込みまたはカスタムログ形式（Nginx $変数 / Apache %形式）を検証
hoshi-logs test-pattern --engine custom \
  --pattern '$host $remote_addr [$time_iso8601] "$request" $status $body_bytes_sent' \
  --line 'blog.example.org 203.0.113.5 [2026-12-09T20:10:00Z] "GET / HTTP/2.0" 200 1024'
```

---

## 対応ログ形式

| エンジン | プリセット・補足 |
|---|---|
| `auto` | Caddy JSON、Nginx / Traefik JSON、Nginx `vhost_combined`、Apache `vhost_combined`、標準 `combined`、Apache `common` を自動判定 |
| `nginx` | `combined`、`vhost_combined`、`timed`（`$request_time` 付き）、`json` |
| `apache` | `common`、`combined`、`vhost_combined` |
| `caddy` | `json`（Caddy 構造化 HTTP アクセスログ） |
| `json` | 汎用構造化 JSON アクセスログ（Nginx JSON、Traefik JSON など） |
| `custom` | Nginx `$variable` テンプレート（引用符付き・複数 upstream 値対応）および Apache `%format`（`LogFormat`）形式の両方に対応 |

---

## フィルター構文

すべてのフィルター欄でカンマ区切りと `!` による除外指定が利用できます：

- `status`: `4xx`, `500`, `!404, !304`
- `path`: `!/static, !/favicon.ico, !/healthz`
- `ip`: `!127.0.0.1, !10.0.0.`
- `client_type`: `ai_bot`, `!human`
- ソース `glob_pattern`: `*access.log*, !*-control.access.log*, !*-internal.access.log*`
- ソース `exclude_paths`: `/healthz, /metrics`（SQLite 取り込み前に除外）

---

## オフライン GeoIP・ASN 設定（任意）

完全オフラインで国・ASN・Cloud / CDN / ISP 属性を高速解決したい場合は、MaxMind GeoLite2 または DB-IP の `.mmdb` ファイルを用意し、**設定 → IP 属性・GeoIP 設定** でパスを指定してください（モード：`mmdb` または `hybrid`）。

---

## ライセンス

[MIT License](LICENSE) の下で公開されています。同梱の **Cormorant Garamond** イタリック書体サブセットは SIL Open Font License 1.1（`internal/web/assets/fonts/OFL-CormorantGaramond.txt`）に基づきます。
