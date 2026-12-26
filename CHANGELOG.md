# Changelog

本项目遵循 [Semantic Versioning 2.0.0](https://semver.org/lang/zh-CN/)。

## [v0.1.0-beta.6] - 2026-12-26

- 保存并应用只提交一次，重载失败时保留编辑内容，区分版本冲突、订阅预览失效与重载后保存失败。
- 清理与方案精确匹配的旧版 SM· 全局进程和 TUN 规则，保留其他规则与专用入口。
- 打包时检查界面资源是否完整，避免启动时提示缺少界面资源。

## [v0.1.0-beta.5] - 2026-12-25

深度内存优化与极致轻量化。

### 优化
- **移除 SQLite / wazero WASM 依赖**：存储层改为原子写入的本地 JSON 文件（`catalog.json`），彻底消除常驻 WebAssembly 虚拟机内存开销（Go 主进程大幅瘦身，EXE 体积显著减小）。
- **Go 运行时内存调优**：启用 `debug.SetGCPercent(30)` 与 `debug.SetMemoryLimit(48MiB)`，启动稳定后及最小化到托盘时自动执行 `FreeOSMemory()` + `SetProcessWorkingSetSize` 归还空闲物理页。
- **WebView2 内存优化**：禁用独立的 WebView2 GPU 合成进程（`WebviewGpuIsDisabled: true`），并限制 V8 堆上限与后台扩展。

## [v0.1.0-beta.1] - 2026-12-25

首个公开测试版（Go + Vue 3 + Wails v2 原生桌面架构）。

### 新增
- **Clash 共享内核接管**：通过异步 `OVERLAPPED` Windows 命名管道与 Mihomo 控制接口协同工作，动态探测外部保留端口与档案策略组，支持强制接管二次确认（自动备份至 `script-backups/`）与一键还原。
- **订阅与节点管理**：支持本地 YAML 与 HTTPS 订阅链接导入，独立抽屉编辑与节点筛选分页表格。
- **策略组与专用端口**：支持创建多个 `127.0.0.1` 专属端口入口、批量并发测速并在下拉选项展示/排序延迟。
- **分流规则**：支持 `DOMAIN-SUFFIX`、`DOMAIN`、`DOMAIN-KEYWORD`、`IP-CIDR`/`IP-CIDR6`（自动 `,no-resolve`）、`GEOSITE`、拖拽排序、置顶与批量粘贴导入；支持运行中进程可视化选择器。
- **实时连接观测**：支持筛选、自动刷新（3s）、断开连接，以及一键将域名或进程加入分流规则。
- **无密码 JSON 备份同步**：导出/导入 `.pm.json`，默认剥离本机环境字段，支持覆盖同步。
- **桌面体验**：浅色/深色/跟随系统三态主题、紧凑密度、纯 Go Win32 原生文件对话框与可选系统托盘。
