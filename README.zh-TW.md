<div align="center">

<p>
  <img src="docs/assets/hero-banner.png" alt="Hoshi Logs — 本機多伺服器 SSH 存取日誌與 3D 星圖觀測台" width="100%">
</p>

<h1>Hoshi Logs</h1>

<p>
  <strong>本機優先、遠端零安裝、透過 SSH 連線管理的多伺服器網頁存取日誌與請求歸因觀測台。</strong>
</p>

<p>
  <a href="README.md">English</a> ·
  <strong>繁體中文</strong> ·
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

只需在自己電腦執行單一靜態執行檔（預設監聽 `127.0.0.1:26830`），即可透過標準 **SSH** 直接拉取、即時監看並剖析多台 **Nginx**、**Apache**、**Caddy** 伺服器的存取日誌——**遠端伺服器完全不需安裝任何代理程式、容器或日誌轉發服務**。

---

## 介面預覽

### 星穹觀測台 — 夜間與日間模式

<table>
  <tr>
    <td width="50%">
      <img src="docs/screenshots/observatory-night.png" alt="Hoshi Logs 夜間模式星穹觀測台與 3D 地球儀">
      <p align="center"><sub><strong>夜間模式（星穹 Astral）</strong>— 3D 來源地球儀、6 項核心指標與精簡單行主機篩選列</sub></p>
    </td>
    <td width="50%">
      <img src="docs/screenshots/observatory-day.png" alt="Hoshi Logs 日間模式溫潤紙質星穹主題">
      <p align="center"><sub><strong>日間模式（星穹 Astral）</strong>— 溫潤紙質感、星雲光暈與 6 套星穹配色</sub></p>
    </td>
  </tr>
</table>

### 展開式 3D 地球儀、AI 爬蟲歸因與 SSH 主機管理

<table>
  <tr>
    <td width="50%">
      <img src="docs/screenshots/globe-expanded.png" alt="展開式 3D 來源地球儀與日本國家細項分佈抽屜">
      <p align="center"><sub><strong>展開式 3D 地球儀</strong>— 點擊任意光點檢視城市、ASN、受訪主機與訪客歸因分佈</sub></p>
    </td>
    <td width="50%">
      <img src="docs/screenshots/attribution.png" alt="暮紫配色下的訪客組成與 AI 爬蟲歸因剖析">
      <p align="center"><sub><strong>歸因剖析（暮紫 Lilac）</strong>— 人類訪客 vs. AI 爬蟲、搜尋引擎、ISP／雲端／CDN 與 ASN</sub></p>
    </td>
  </tr>
  <tr>
    <td colspan="2">
      <img src="docs/screenshots/fleet-servers.png" alt="多伺服器 SSH 遠端主機與分組管理畫面">
      <p align="center"><sub><strong>遠端主機與分組管理</strong>— 零安裝 SFTP / Exec+sudo 拉取、遞迴掃描、排除規則與分組篩選</sub></p>
    </td>
  </tr>
</table>

---

## 核心特色

- **遠端伺服器零安裝**：直接從本機透過標準 SSH 連線至任意 Linux、BSD 或 macOS 伺服器：
  - **併發管線 SFTP 增量拉取（預設）**：以 `(server_id, source_id, remote_path)` 獨立追蹤讀取偏移量與前 64 bytes 指紋，正確應對 `logrotate` 與 `copytruncate`，支援**多路徑、遞迴子目錄掃描**、`!` 排除規則、匯入期**雜訊路徑過濾**（如 `/healthz`）以及 `.gz`、`.bz2`、`.xz` 輪轉壓縮檔。
  - **SSH Exec + 選用 `sudo -n` 模式**：自動處理 `/var/log/nginx/` 等 `root:adm 0640` 權限目錄，並支援以原生 `tail -F` 即時串流追蹤。
  - **視窗回焦自動同步**：切回儀表板視窗或分頁時，立即自動拉取所有啟用伺服器的最新增量日誌。
- **原生整合 `~/.ssh/config` 與 SSH Agent**：
  - 一鍵從本機 `~/.ssh/config` 匯入主機，完整支援 `Include`、萬用字元、`IdentityFile`、主機專屬 `UserKnownHostsFile`、`HostKeyAlias`、多層 `ProxyJump` 跳板機與 OpenSSH `known_hosts` 金鑰演算法協商。
  - 自動銜接系統 SSH Agent（Windows OpenSSH Agent 具名管線 / macOS 與 Linux `SSH_AUTH_SOCK`）與 TOFU SHA-256 主機指紋釘選——資料庫絕不保存明文密碼。
- **原生多伺服器與主機分組架構**：
  - 支援自訂**主機分組**（SSH 批次匯入指定、卡片一鍵切換、分組改名合併），可按分組或單台主機篩選全站統計、3D 地球儀、歸因剖析與請求明細，並支援按分組同步。
  - 所有時間戳統一正規化為 **UTC Unix 秒數整數**，跨時區多台伺服器圖表完全對齊；內建確定性去重雜湊，輪轉或重連不重複入庫。
- **精準請求歸因**：
  - 區分人類瀏覽器、**AI 爬蟲**（`GPTBot`、`ClaudeBot`、`PerplexityBot`、`Bytespider` 等）、搜尋引擎、SEO 爬蟲、CLI 工具與監控探針，並分離 `vhost` 與 `referer_host`。
  - 支援 **離線 MaxMind MMDB**（GeoLite2 / DB-IP City + ASN），毫秒級完成國家、ASN／組織與網路類型（`ISP`／`Cloud`／`CDN`／`Private`）解析；亦可選線上 API 後備或完全離線模式。
- **星穹觀測台 UI**：
  - 支援拖曳、縮放與全螢幕展開的 **3D 來源地球儀**，呈現流量弧光、城市光點與單國詳細分佈抽屜。
  - 內建 6 套 **Hoshi 星穹配色**（星穹、暮紫、緋櫻、晴空、朝霞、翠微）、零閃白三段外觀選擇（日間／夜間／跟隨系統）、4 國介面語系（繁體中文、简体中文、English、日本語）、即時快速搜尋（`/`）與側滑請求詳情抽屜。
- **單一純 Go 靜態執行檔**：`CGO_ENABLED=0`、內嵌純 Go SQLite（`modernc.org/sqlite`）、嚴格 CSP（零 `'unsafe-inline'`、免 Node.js）。

---

## 快速開始

### 下載多端預編譯二進位檔

每次發佈 GitHub Release 時會自動建置並附上 Linux、macOS、Windows 與 BSD 共 22 個平台目標的靜態壓縮包（含 `THIRD_PARTY_NOTICES.txt`、`SHA256SUMS` 與 GitHub 建置溯源簽章）：

```sh
sha256sum -c SHA256SUMS --ignore-missing
gh attestation verify hoshi-logs_* -R hoshimoe/hoshi-logs
```

### 自行建置

使用 [hoshi-build](https://github.com/Hoshivel/hoshi-build)：

```sh
hoshi test
hoshi build
```

或標準 Go 指令：

```sh
CGO_ENABLED=0 go build -trimpath -o hoshi-logs ./cmd/hoshi-logs
```

### 啟動本機儀表板

```sh
./hoshi-logs            # 預設於 http://127.0.0.1:26830 啟動並自動開啟瀏覽器
./hoshi-logs --no-open  # 停用自動開啟瀏覽器
hoshi dev -open         # 使用 hoshi-build 啟動開發模式並自動開啟瀏覽器
```

預設僅綁定 `127.0.0.1:26830`，日誌預設於**本機保留 365 天**（`0` = 永久，僅存於本機 SQLite，不佔用遠端伺服器空間）：
1. 切換至 **遠端主機** 分頁，點選 **從 `~/.ssh/config` 匯入** 或 **新增伺服器**。
2. 點選 **測試 SSH**：首次連線可檢視並釘選伺服器 SHA-256 指紋（TOFU），連線後可直接挑選自動偵測的日誌路徑或用遠端目錄瀏覽器選檔。
3. 點選 **立即同步** 或對單台主機開啟 **即時監看（Live Tail）**。

---

## CLI 指令

```sh
# 啟動本機 Web 儀表板（預設子命令）
hoshi-logs serve --listen 127.0.0.1:26830 --db ./data/hoshi-logs.db --open

# 單次增量同步（全部或指定伺服器）
hoshi-logs sync
hoshi-logs sync --server tokyo-edge-01

# 列出 ~/.ssh/config 中偵測到的主機
hoshi-logs ssh-hosts

# 匯入本機日誌或壓縮輪轉檔（.log / .gz / .bz2 / .xz）
hoshi-logs import --file ./access.log.1.gz --server local-nginx --format auto

# 測試內建或自訂格式（支援 Nginx $變數 與 Apache %格式）
hoshi-logs test-pattern --engine custom \
  --pattern '$host $remote_addr [$time_iso8601] "$request" $status $body_bytes_sent' \
  --line 'blog.example.org 203.0.113.5 [2026-12-09T20:10:00Z] "GET / HTTP/2.0" 200 1024'
```

---

## 授權

以 [MIT License](LICENSE) 釋出。內嵌之 **Cormorant Garamond** 字體子集依 SIL Open Font License 1.1 授權（`internal/web/assets/fonts/OFL-CormorantGaramond.txt`）。
