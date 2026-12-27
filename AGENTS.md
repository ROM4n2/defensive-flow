# 项目协作规则

## 项目概况

- 模块路径：`github.com/ROM4n2/defensive-flow`
- 语言：Go 1.27.3，根模块遵循 ADR-0009 分级依赖策略；`desktop-native/` 为独立纯 Go MyGo 原生桌面子模块（ADR-0014，Wails v3 + React 19 已于 Wave M4 整块退场）
- 定位：面向个人开发者的**对话式协调者多 Agent 工作台**（ADR-0010/0011/0012）。单轨形态甲「河道并行支流与分级汇流」（主河道只读护栏 + 临时 MCP 派工 + 非阻塞隔离支流 + Working-Tree/PR Diff），底层 `Project -> Session -> Tributaries` 预留 ADE 与扩展插槽。

## 常用命令

- 全量验收（生成 Stop 回执）：`dfs-cli run`
- 根模块测试：`go test ./...`
- 原生桌面测试：`Push-Location desktop-native; go test -race -count=1 ./...; Pop-Location`
- 原生桌面打包与自检：`pwsh -NoProfile -File desktop-native/scripts/build-windows.ps1`
- 统一 CLI 入口：`go run ./cmd/dfs-flow wb <repo|agents|sessions|diff> [--json]`

## 目录职责

- `cmd/dfs-flow/`：CLI 唯一入口（`wb <repo|agents|sessions|diff>`），`--json` 输出 Envelope v1。
- `internal/app/`：CLI 与桌面端共享编排层（协议封套、`SuggestedAction`、会话/支流协调、项目注册 `projects.go`、`catalog.go`、扩展槽 `extensions.go`、生命周期钩子 `hooks.go`、诊断日志 `diaglog.go`、Diff/Graph/Files/Terminal 与原子持久化 `fsutil.go`）。
- `internal/workflow/`：跨层共享纯值类型与校验（零 I/O，已退场硬阶段状态机）。
- `internal/evidence/` 与 `internal/verifier/`：可选后台安全带，按需触发，非前台阻塞门禁。
- `internal/proc/`：统一跨平台子进程运行时（进程组/Job Object 回收、空闲/上限超时、`CachedLookPath`）。
- `internal/workspace/`：Git 探测、工作树隔离、提交 Diff / Working-Tree Diff 适配器。
- `internal/executor/`：可插拔执行器与有状态会话运行时（ACP 长连接复用、CLI `resume`、只读权限策略）。
- `internal/arch_test.go`：静态包依赖 DAG、`os/exec` 出口、`go.mod` `replace`、Zero-Patch Gate、M6 与 ADR-0014 Wails 退场护栏。
- `desktop-native/`：唯一正式桌面入口（独立纯 Go MyGo 子模块，零补丁 `v1.0.0-beta.16`，仅导入 `internal/app` 与 `internal/workflow`）。
- `docs/architecture.md`、`docs/adr/`、`docs/specs/`、`docs/research/`（入口 `docs/research/README.md`）、`docs/roadmap.md`、`docs/project.md`。

## 架构红线

- **对话优先与零 Hook 污染（ADR-0010/0011/0012）**：主河道只读护栏 + 临时 MCP 派工（`dispatch_tributary`），改动走隔离 Worktree，严禁 Hook/Skill 污染模型上下文。
- **原生桌面与 Zero-Patch Gate（ADR-0014）**：UI 直接复用 MyGo 内置控件（`markdown.Stream`、`editor.DiffView`、只读 `editor.View`、`ui.Segmented`、`ui.Dialog`、`ui.Shortcut`）；`desktop-native/go.mod` 严禁指向 MyGo 的 `replace`；UI Go 文件守 `<= 250` 行软预算、`<= 350` 行硬上限；后台信号写入一律经 `ui.Current().Post` 投递；Wails/React 已退场，禁止回归。
- **有状态会话优先**：优先复用长驻 ACP 会话或 CLI `resume` 与探测缓存。
- **模块化与单向依赖 DAG**：
  - 入口层（`cmd/dfs-flow`、`desktop-native`）仅依赖 `internal/app` 及值类型，禁穿透底层包。
  - 叶子包（`proc`/`workspace`/`executor`/`verifier`/`evidence`）禁反向依赖 `internal/app`。
  - `internal/workflow` 保持零 I/O；外部子进程统一经 `internal/proc`，禁裸调 `os/exec.Command`。
  - 禁止上帝文件；扩展新执行器、验收器、面板或钩子须经插槽与注册表接入。
- **开源复用前置门禁（OSS Reuse Gate）**：协议栈、解析/渲染与可复用运行时动手前须经 `go list`/`pnpm view`/`context7` 核查并在计划附核查表；禁从 AGPL-3.0 复制代码，禁未审视 `replace`。

## 依赖准入策略（ADR 0009）

1. L1 标准库优先（仅限胶水与薄编排）；标准协议与复杂渲染优先复用成熟开源库。
2. L2 常规轻量库（`golang.org/x/*` 与无 CGO 的 MIT/Apache-2.0/BSD/ISC 库）经评估直引。
3. L3 重型/CGO/底座级依赖须先在 `docs/adr/` 论证；MIT 裁剪须保留声明与来源 SHA。

## 编码与协作约定

- 默认轻量安全底线：写操作在隔离 Git Worktree 中进行、绝不自动合并、不修改外部 Agent 全局配置。
- 协议与规则单一真源在 `internal/app`；`wb --json` 在成功与失败路径都向 `stdout` 输出单个合法 Envelope v1，`stderr` 不重复打印错误。
- 文档与注释使用中文；代码标识符遵循 Go 惯例；立项/ADR/调研先查 `docs/architecture.md` 与 `docs/research/README.md`，严守 5 层单向依赖、反上帝文件预算与渐进式披露。
- 提交前运行 `dfs-cli run`（不提交构建产物、运行输出目录或凭据文件）。
