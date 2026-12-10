<div align="center">

<p>
  <img src="docs/assets/hero-banner.png" alt="Hoshi Logs — 本地多服务器 SSH 访问日志与 3D 星图观测台" width="100%">
</p>

<h1>Hoshi Logs</h1>

<p>
  <strong>本地优先、服务端零安装、基于 SSH 的多服务器 Web 访问日志与请求归因观测台。</strong>
</p>

<p>
  <a href="README.md">English</a> ·
  <a href="README.zh-TW.md">繁體中文</a> ·
  <strong>简体中文</strong> ·
  <a href="README.ja.md">日本語</a>
</p>

<p>
  <a href="https://github.com/hoshimoe/hoshi-logs/releases"><img src="https://img.shields.io/github/v/release/hoshimoe/hoshi-logs?include_prereleases&style=flat-square&color=4c5cb2&label=release" alt="Release"></a>
  <a href="https://github.com/hoshimoe/hoshi-logs/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/hoshimoe/hoshi-logs/ci.yml?style=flat-square&label=CI" alt="CI"></a>
  <img src="https://img.shields.io/badge/Go-CGO__ENABLED%3D0-3b9eb3?style=flat-square" alt="Pure Go Static Binary">
  <a href="LICENSE"><img src="https://img.shields.io/github/license/hoshimoe/hoshi-logs?style=flat-square&color=a87a34" alt="MIT License"></a>
</p>

</div>

只需在自己电脑运行单个静态可执行文件（默认监听 `127.0.0.1:26830`），即可通过标准 **SSH** 直接拉取、实时追踪并分析任意数量远程 **Nginx**、**Apache**、**Caddy** 服务器的访问日志——**远程服务器无需安装任何代理、守护进程、容器或日志采集器**。

---

## 界面预览

### 星穹观测台 — 夜间与日间模式

<table>
  <tr>
    <td width="50%">
      <img src="docs/screenshots/observatory-night.png" alt="Hoshi Logs 夜间模式星穹观测台与 3D 地球仪">
      <p align="center"><sub><strong>夜间模式（星穹 Astral）</strong>— 3D 来源地球仪、6 项核心指标与简洁单行主机筛选栏</sub></p>
    </td>
    <td width="50%">
      <img src="docs/screenshots/observatory-day.png" alt="Hoshi Logs 日间模式纸质星穹主题">
      <p align="center"><sub><strong>日间模式（星穹 Astral）</strong>— 温润纸质感、星云光晕与 6 套星穹配色</sub></p>
    </td>
  </tr>
</table>

### 展开式 3D 地球仪、AI 爬虫归因与 SSH 集群管理

<table>
  <tr>
    <td width="50%">
      <img src="docs/screenshots/globe-expanded.png" alt="展开式 3D 来源地球仪与国家详细分布抽屉">
      <p align="center"><sub><strong>展开式 3D 地球仪</strong>— 点击任意光点下钻查看城市、ASN、受访主机与访客构成</sub></p>
    </td>
    <td width="50%">
      <img src="docs/screenshots/attribution.png" alt="暮紫配色下的访客与 AI 爬虫归因剖析">
      <p align="center"><sub><strong>归因剖析（暮紫 Lilac）</strong>— 人类访客 vs. AI 爬虫、搜索引擎、ISP／云厂商／CDN 与 ASN</sub></p>
    </td>
  </tr>
  <tr>
    <td colspan="2">
      <img src="docs/screenshots/fleet-servers.png" alt="多服务器 SSH 远程主机与分组管理页面">
      <p align="center"><sub><strong>远程主机与分组管理</strong>— 零安装 SFTP / Exec+sudo 采集、递归扫描、排除规则与分组筛选</sub></p>
    </td>
  </tr>
</table>

---

## 核心特性

- **远程服务器零安装**：直接从本地通过标准 SSH 连接任意 Linux、BSD 或 macOS 服务器：
  - **并发管线 SFTP 增量拉取（默认）**：按 `(server_id, source_id, remote_path)` 独立记录偏移量与文件前 64 bytes 指纹，精准应对 `logrotate` 与 `copytruncate`；支持**多路径与递归子目录扫描**、`!` 通配排除、入库前**噪声路径过滤**（如 `/healthz`）以及 `.gz`、`.bz2`、`.xz` 轮转压缩包。
  - **SSH Exec + 可选 `sudo -n` 回退**：自动应对 `/var/log/nginx/` 等 `root:adm 0640` 权限目录，并支持原生 `tail -F` 实时流式追踪。
  - **窗口回焦自动同步**：切回仪表板窗口或标签页时立即自动拉取各启用服务器的新增日志。
- **原生整合 `~/.ssh/config` 与 SSH Agent**：
  - 一键从本地 `~/.ssh/config` 导入主机，完整支持 `Include`、通配符、`IdentityFile`、单主机 `UserKnownHostsFile`、`HostKeyAlias`、多跳 `ProxyJump` 跳板机与 OpenSSH 兼容的主机密钥算法协商。
  - 自动接入系统 SSH Agent（Windows OpenSSH Agent 命名管道 / macOS 与 Linux `SSH_AUTH_SOCK`）与安全 TOFU SHA-256 指纹固定——SQLite 中绝不保存明文密码。
- **原生多服务器与主机分组**：
  - 支持自定义**主机分组**（SSH 批量导入指定、卡片一键切换、分组重命名与合并），可按分组或单台主机实时筛选全站统计、3D 地球仪、归因剖析与请求明细，并支持按分组触发增量同步。
  - 所有时间戳统一归一化为 **UTC Unix 秒级整数**，跨时区服务器图表完全对齐；内置确定性去重哈希，重连或轮转边界不重复入库。
- **真实请求归因**：
  - 精准区分人类访客、**AI 爬虫**（`GPTBot`、`ClaudeBot`、`PerplexityBot`、`Bytespider` 等）、搜索引擎、SEO 工具、CLI 库与监控探针，并分离 `vhost` 与 `referer_host`。
  - 支持 **离线 MaxMind MMDB**（GeoLite2 / DB-IP City + ASN），毫秒级完成国家、ASN／组织与网络类型（`ISP`／`Cloud`／`CDN`／`Private`）归因，也支持限速在线 API 回退或 100% 离线模式。
- **星穹观测台界面**：
  - 可拖拽、缩放与全屏展开的 **3D 来源地球仪**，实时展现流量弧光、城市光点与单国分布下钻抽屉。
  - 完整内置 6 套 **Hoshi 星穹配色**（星穹、暮紫、绯樱、晴空、朝霞、翠微）、零闪白三段外观选择（日间／夜间／跟随系统）、4 种界面语言（简体中文、繁體中文、English、日本語）、内联快速搜索（`/`）与侧滑请求详情抽屉。
- **单个纯 Go 静态二进制**：`CGO_ENABLED=0`、内嵌纯 Go SQLite（`modernc.org/sqlite`）、严格 CSP（零 `'unsafe-inline'`、无需 Node.js）。

---

## 快速开始

### 下载多平台预编译二进制

每次发布 GitHub Release 均会自动构建并附带 Linux、macOS、Windows 与 BSD 共 22 个目标平台的静态压缩包（含 `THIRD_PARTY_NOTICES.txt`、`SHA256SUMS` 与 GitHub 构建溯源证明）：

```sh
sha256sum -c SHA256SUMS --ignore-missing
gh attestation verify hoshi-logs_* -R hoshimoe/hoshi-logs
```

### 从源码构建

使用 [hoshi-build](https://github.com/Hoshivel/hoshi-build)：

```sh
hoshi test
hoshi build
```

或标准 Go 命令：

```sh
CGO_ENABLED=0 go build -trimpath -o hoshi-logs ./cmd/hoshi-logs
```

### 启动本地仪表板

```sh
./hoshi-logs            # 默认在 http://127.0.0.1:26830 启动并自动打开浏览器
./hoshi-logs --no-open  # 禁用自动打开浏览器
hoshi dev -open         # 使用 hoshi-build 启动开发模式并自动打开浏览器
```

默认仅监听 `127.0.0.1:26830`，日志默认在**本地保留 365 天**（`0` = 永久，仅保存在本地 SQLite，不占用远程服务器磁盘）：
1. 切换到 **远程主机** 标签页，点击 **从 `~/.ssh/config` 导入** 或 **添加服务器**。
2. 点击 **测试 SSH**：首次连接新主机时检查并固定其 SHA-256 指纹（TOFU），随后勾选自动发现的日志路径或通过远程目录浏览器选择路径。
3. 点击 **立即同步** 或为任意服务器开启 **实时追踪（Live Tail）**。

---

## CLI 子命令

```sh
# 启动本地 Web 仪表板（默认子命令）
hoshi-logs serve --listen 127.0.0.1:26830 --db ./data/hoshi-logs.db --open

# 单次增量同步（全部或指定服务器）
hoshi-logs sync
hoshi-logs sync --server tokyo-edge-01

# 列出从 ~/.ssh/config 解析到的主机
hoshi-logs ssh-hosts

# 导入本地日志或压缩轮转文件（.log / .gz / .bz2 / .xz）
hoshi-logs import --file ./access.log.1.gz --server local-nginx --format auto

# 测试内置或自定义格式（支持 Nginx $变量 与 Apache %格式）
hoshi-logs test-pattern --engine custom \
  --pattern '$host $remote_addr [$time_iso8601] "$request" $status $body_bytes_sent' \
  --line 'blog.example.org 203.0.113.5 [2026-12-09T20:10:00Z] "GET / HTTP/2.0" 200 1024'
```

---

## 支持的日志格式

| 引擎 | 预设 / 说明 |
|---|---|
| `auto` | 自动识别 Caddy JSON、Nginx/Traefik JSON、Nginx `vhost_combined`、Apache `vhost_combined`、标准 `combined` 与 Apache `common` |
| `nginx` | `combined`、`vhost_combined`、`timed`（含 `$request_time`）、`json` |
| `apache` | `common`、`combined`、`vhost_combined` |
| `caddy` | `json`（Caddy 结构化 HTTP 访问日志） |
| `json` | 通用结构化 JSON 访问日志（Nginx JSON、Traefik JSON 等） |
| `custom` | 同时支持 Nginx `$variable` 模板（含带引号与多上游字段）与 Apache `%format`（`LogFormat`）指令 |

---

## 筛选语法

所有筛选输入框均支持逗号分隔多项，并以 `!` 前缀排除匹配项：

- `status`：`4xx`, `500`, `!404, !304`
- `path`：`!/static, !/favicon.ico, !/healthz`
- `ip`：`!127.0.0.1, !10.0.0.`
- `client_type`：`ai_bot`, `!human`
- 日志源 `glob_pattern`：`*access.log*, !*-control.access.log*, !*-internal.access.log*`
- 日志源 `exclude_paths`：`/healthz, /metrics`（在写入 SQLite 前直接过滤）

---

## 离线 GeoIP 与 ASN 配置（可选）

如需 100% 本地离线、毫秒级国家 + ASN + Cloud/CDN/ISP 归因，请下载 MaxMind GeoLite2 或 DB-IP 的 `.mmdb` 文件，并在 **设置 → IP 归因与 GeoIP** 中填写路径（模式选择 `mmdb` 或 `hybrid`）。

---

## 开源许可

基于 [MIT License](LICENSE) 发布。内置的 **Cormorant Garamond** 字体子集遵循 SIL Open Font License 1.1（`internal/web/assets/fonts/OFL-CormorantGaramond.txt`）。
