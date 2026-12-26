# ProxyManager

> 当前版本：**`v0.1.0-beta.6`**（公开测试版 / Pre-release）。接口、数据格式与界面仍在迭代中，欢迎反馈问题与建议。

**ProxyManager** 是一款面向 Windows 的原生桌面代理分流管理工具（**Go + Vue 3 + Wails v2**）。它直接协同本机正在运行的 **Clash Verge Rev / Mihomo** 主内核工作，无需启动额外常驻内核，即可可视化管理多个专用本地回环入口、策略组、域名 / IP-CIDR / GeoSite / 应用进程分流规则，并提供一键巡检、批量测速、实时连接观测与无密码 JSON 多设备同步能力。

## 核心特性

- **零额外内核，协同接管**：通过 Windows 命名管道（异步 `OVERLAPPED`）与 Mihomo 控制接口通信，动态探测外部保留端口与档案策略组，热加载生效；若检测到非空白或外部修改的扩展脚本，需用户二次确认并自动备份原脚本到 `script-backups/` 后才覆盖接管，支持一键还原接入前配置。
- **多端口专用入口**：除 Clash 默认端口外，可按需创建多个 `127.0.0.1:<port>` 专属混合端口，分别绑定不同策略组或独立域名分流规则，适合浏览器多配置文件 / 隔离环境使用。
- **完整规则与进程分流**：
  - 规则类型：`DOMAIN-SUFFIX`、`DOMAIN`、`DOMAIN-KEYWORD`、`IP-CIDR` / `IP-CIDR6`（自动补全 `,no-resolve`）、`GEOSITE`。
  - 支持拖拽排序、置顶高优先级、批量粘贴导入、重复规则校验。
  - 内置纯 Go Win32 运行中进程选择器，一键勾选添加应用进程分流。
- **测速与实时连接观测**：
  - 概览页一键并发巡检所有入口（出口 IP / 地区 / 延迟）。
  - 策略组抽屉支持并发批量测速，延迟直接显示在节点下拉选项中并支持按延迟排序。
  - 实时连接列表支持搜索筛选、自动刷新（3s）、断开连接，以及一键将域名或进程加入分流规则。
- **多设备同步（无密码 JSON）**：导出/导入 `.pm.json` 备份文件（默认剥离本机 `ClashHome` 与安装状态），导入支持「覆盖同步」，多台设备反复同步不产生重复订阅。
- **原生桌面体验**：支持浅色 / 深色 / 跟随系统三态主题、标准 / 紧凑密度、纯 Go Win32 原生文件对话框（不隐藏主窗口）及可选系统托盘。

## 系统要求

- **操作系统**：Windows 10 / 11（x64）
- **运行依赖**：Microsoft Edge WebView2 Runtime（Win11 默认自带）、Clash Verge Rev（Mihomo 内核，规则模式）

## 快速上手

1. 前往 [Releases](../../releases) 下载最新 `proxymanager-desktop-win-x64.zip` 并解压到独立可写目录。
2. 双击运行 `ProxyManager.exe`。
3. 首次启动确认创建本机资料库（默认位于 `%LOCALAPPDATA%\ProxyManager\desktop`）。
4. 在 **「订阅与节点」** 点击「添加订阅」，导入本地 YAML 文件或 HTTPS 订阅链接。
5. 在 **「分流配置」** 添加策略组、专用端口及域名/进程规则，点击 **「保存并应用」** 即可热加载到 Clash。
6. 如需排查问题或命令行接管/回退，可使用随包的 `proxymanager-cli.exe`：

```powershell
# 查看当前帮助与参数
.\proxymanager-cli.exe --help

# 应用或还原共享分流配置
.\proxymanager-cli.exe --apply-shared
.\proxymanager-cli.exe --revert-shared
```

## 从源码构建

### 环境要求

- Go（版本见 `src/Go/go.mod`）
- Node.js 24+ 与 npm
- PowerShell 7（`pwsh`）
- Microsoft Edge（运行离线 Playwright UI 验收时需要）

### 构建步骤

```powershell
# 仅构建前端并运行离线 UI 验收测试（demo / empty / edit / missing）
pwsh -NoProfile -File .\scripts\build-desktop.ps1 -FrontendOnly

# 完整构建 Windows x64 桌面端与 CLI（输出目录必须位于仓库外且不存在）
pwsh -NoProfile -File .\scripts\build-desktop.ps1 -Destination C:\temp\pm-out -Test
```

## 版本规划

- **`v0.1.0-beta.x`**（当前）：公开测试版，验证 Windows x64 桌面端核心接管、规则分流、UI 交互与多设备同步。
- **`v0.2.0-rc.x`**：候选稳定版，收敛稳定性、补充更多文档与边界测试。
- **`v1.0.0`**：首个正式稳定版。

## 安全与隐私

- 本项目**不内置任何代理节点或订阅源**，所有数据仅存储在用户本机 `catalog.json` 资料库中。
- 导出的 `.pm.json` 备份文件及生成的移动端 YAML 含明文节点凭据，请妥善保管，**切勿提交到公开仓库**。
- 安全漏洞请勿公开提交 Issue，详情见 [SECURITY.md](SECURITY.md)。

## 许可证

本项目基于 [MIT License](LICENSE) 开源。第三方依赖许可证见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。