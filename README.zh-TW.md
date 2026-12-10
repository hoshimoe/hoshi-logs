# hoshi-logs

[English](README.md) · **繁體中文**

**本機執行、伺服器零安裝、透過 SSH 連線管理的多伺服器網頁存取日誌與請求歸因工具。**

只需在自己電腦執行單一靜態執行檔（預設監聽 `127.0.0.1:26830`），即可透過 SSH 直接拉取或即時監看多台 Nginx、Apache、Caddy 伺服器的存取日誌——**遠端伺服器不需安裝任何代理程式、容器或日誌轉發服務**。

---

## 核心特色

- **遠端伺服器零安裝**：直接從本機透過標準 SSH 取得任意伺服器日誌：
  - **SFTP 增量拉取（預設）**：以 `(server_id, source_id, remote_path)` 獨立追蹤讀取位址與檔案前 64 bytes 指紋，正確偵測 `logrotate` 與 `copytruncate`，支援**多路徑、多檔案與遞迴子目錄掃描**（適用按站點分檔的日誌結構），並支援匯入 `.gz`、`.bz2`、`.xz` 輪轉壓縮檔。
  - **SSH Exec + 選用 `sudo -n` 模式**：解決 `/var/log/nginx/` 等目錄預設 `root:adm 0640` 權限問題，並支援以原生 `tail -F` 即時串流追蹤。
  - **視窗回焦自動同步**：切回儀表板分頁或視窗時立即自動拉取各伺服器新增的增量日誌。
- **原生整合 `~/.ssh/config` 與 SSH Agent**：
  - 支援一鍵從本機 `~/.ssh/config` 匯入主機（支援 `Include`、萬用字元、`IdentityFile` 與多層 `ProxyJump` 跳板機）。
  - 自動銜接系統 SSH Agent（Windows OpenSSH Agent 具名管線 / macOS 與 Linux `SSH_AUTH_SOCK`）與 TOFU 主機金鑰指紋驗證——資料庫絕不落地保存明文密碼。
- **原生多伺服器與主機分組架構**：
  - 支援自訂**主機分組**（`~/.ssh/config` 批次指定、卡片一鍵切換與分組改名合併），可按分組或單台主機即時篩選全站統計、3D 地球儀、歸因剖析與明細，並支援單獨同步指定分組。
  - 所有時間戳一律正規化為 **UTC Unix 秒數整數**，跨時區多台伺服器的趨勢圖與時間篩選完全對齊。
  - 內建確定性去重雜湊，斷線重連或輪轉邊界不重複寫入。
- **請求來源歸因**：
  - 區分人類瀏覽器、**AI 爬蟲**（`GPTBot`、`ClaudeBot`、`PerplexityBot`、`Bytespider` 等）、搜尋引擎、SEO 工具、CLI／函式庫與監控探針，並分離 `vhost` 與 `referer_host`。
  - 支援 **離線 MaxMind MMDB**（GeoLite2 / DB-IP City + ASN），毫秒級完成國家、ASN／組織與網路類型（`ISP`／`Cloud`／`CDN`／`Private`）歸因；亦可選擇線上 API 後備或完全離線模式。
- **星穹觀測台介面與互動式 3D 地球儀**：
  - 可拖曳、縮放與全螢幕展開的 **3D 來源地球儀**，即時呈現連線弧光、城市光點與單一國家詳細分佈抽屜。
  - 完整收錄 6 套 Hoshi 星穹配色（星穹、暮紫、緋櫻、晴空、朝霞、翠微）與零閃白三段外觀選擇（日間／夜間／跟隨系統），內建即時快速搜尋（`/`）、側滑請求詳情檢視器與鍵盤快捷鍵。
- **單一純 Go 靜態執行檔**：`CGO_ENABLED=0`、內嵌純 Go SQLite（`modernc.org/sqlite`）與模組化前端（嚴格 CSP、零 `'unsafe-inline'`、免 Node.js）。

---

## 快速開始

### 下載多端預編譯二進位檔

每次發佈 GitHub Release 時會自動建置並附上 Linux、macOS、Windows 與 BSD 全平台的靜態壓縮包（含 `THIRD_PARTY_NOTICES.txt`、`SHA256SUMS` 與 GitHub 建置溯源簽章）：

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

### 啟動本機介面

```sh
./hoshi-logs            # 預設於 http://127.0.0.1:26830 啟動並自動開啟瀏覽器
./hoshi-logs --no-open  # 停用自動開啟瀏覽器
hoshi dev -open         # 使用 hoshi-build 啟動開發模式並自動開啟瀏覽器
```

預設僅綁定 `127.0.0.1:26830`，日誌預設於**本機保留 365 天**（`0` = 永久，僅存於本機 SQLite，不佔用遠端伺服器空間）：
1. 切換至 **伺服器（Servers）** 分頁，點選 **從 `~/.ssh/config` 匯入** 或 **新增伺服器**。
2. 點選 **測試 SSH**：首次連線會顯示伺服器 SHA-256 主機指紋供確認釘選（TOFU），連線成功後可直接點選自動偵測到的日誌路徑，或在來源設定中用遠端目錄瀏覽器選檔。
3. 點選 **全部同步（Sync All）** 或對單台伺服器開啟 **即時監看（Live Tail）**。

---

## CLI 指令

```sh
# 啟動本機 Web 儀表板（預設子命令）
hoshi-logs serve --listen 127.0.0.1:26830 --db ./data/hoshi-logs.db --open

# 單次增量同步（全部或指定伺服器）
hoshi-logs sync
hoshi-logs sync --server tokyo-edge

# 列出 ~/.ssh/config 中偵測到的主機
hoshi-logs ssh-hosts

# 匯入本機日誌或壓縮輪轉檔（.log / .gz / .bz2 / .xz）
hoshi-logs import --file ./access.log.1.gz --server local-nginx --format auto

# 測試內建或自訂格式（支援 Nginx $變數 與 Apache %格式）
hoshi-logs test-pattern --engine custom \
  --pattern '$host $remote_addr [$time_iso8601] "$request" $status $body_bytes_sent' \
  --line 'blog.example.com 203.0.113.5 [2026-12-09T20:10:00Z] "GET / HTTP/2.0" 200 1024'
```

---

## 授權

以 [MIT License](LICENSE) 釋出。
