# ProxyManager 架构说明

ProxyManager 采用纯桌面架构：**Go + Wails v2 + Vue 3 (TypeScript / Naive UI)**，协同本机运行的 **Clash Verge Rev / Mihomo** 主内核工作。

## 目录结构

```text
├── config/                 # 配置示例（proxymanager.example.yaml）
├── docs/                   # 架构文档
├── examples/               # 示例订阅文件
├── scripts/                # 构建脚本（build-desktop.ps1）
├── src/
│   ├── Frontend/           # Vue 3 + TypeScript + Vite + Naive UI
│   │   ├── App.vue         # 主布局、运行概览、实时连接、订阅抽屉与设置中心
│   │   ├── Shared.vue      # 策略组、专用端口、分流规则、应用进程与预览抽屉
│   │   ├── RuleTable.vue   # 分流规则表格（自适应高度、分页、批量粘贴、排序）
│   │   ├── DesktopList.vue # 订阅与节点通用表格（自适应高度、分页、筛选）
│   │   ├── api.ts          # Wails Desktop 绑定封装
│   │   ├── ui.ts           # 全局确认框与 Toast 提示
│   │   └── style.css       # 双模主题与布局样式
│   └── Go/
│       ├── cmd/
│       │   ├── proxymanager/      # Wails v2 桌面入口、系统托盘、Win32 原生对话框
│       │   └── proxymanager-cli/  # CLI 工具（接管/还原/离线校验）
│       └── internal/
│           ├── core/              # 配置、订阅解析、规则编译、`catalog.json` 原子写入资料库、JSON 同步
│           └── clash/             # Mihomo 命名管道客户端、端口巡检、批量测速、进程枚举、脚本渲染
└── tests/
    ├── desktop.mjs         # Playwright 离线 UI 回归测试（demo/empty/edit/missing）
    └── desktop-cases.json  # 共享规则测试用例
```

## 核心数据流

1. **资料库层（`internal/core`）**：管理订阅、节点、策略组、专用端口、规则与本地安装状态，通过修订号（`Revision`）防止并发覆盖。
2. **内核协同层（`internal/clash`）**：
   - Windows 通过异步 `OVERLAPPED` 命名管道直连 Mihomo Controller API。
   - 动态探测外部保留端口与档案策略组，避免硬编码冲突。
   - 渲染独立的扩展脚本并记录哈希；检测到外部修改时默认拒绝，仅在用户显式确认 `Force` 后备份原脚本并接管。
3. **前端交互层（`src/Frontend`）**：
   - 通过 `window.go.main.Desktop` 调用后端 `State()` / `List()` / `Command()`。
   - 所有新增/编辑表单与规则预览统一采用右侧抽屉，所有表格/列表统一采用自适应视口高度内部滚动与分页。