# 项目协作规则

## 项目概况

- 模块路径：`github.com/ROM4n2/defensive-flow`
- 语言：Go 1.27.3；`desktop-native/` 为纯 Go MyGo 原生桌面工作台（ADR-0014）
- 定位：面向个人开发者的 **ACP 优先原生 Agent GUI 外壳 + 河道并行支流工作台**（ADR-0010/0011/0015）。主河道直接透出原生 Agent 能力（斜杠命令、模型/模式切换、上下文用量与交互式权限审批），只读/计划模式为可选试验开关；并行支流在隔离 Worktree 中执行，分级汇流、绝不自动合并。

## 常用命令

- 全量验收（生成 Stop 回执）：`dfs-cli run`
- 根模块测试：`go test ./...`
- 原生桌面测试：`Push-Location desktop-native; go test -race -count=1 ./...; Pop-Location`
- 原生桌面打包与自检：`pwsh -NoProfile -File desktop-native/scripts/build-windows.ps1`
- 统一 CLI 入口：`go run ./cmd/dfs-flow wb <repo|agents|sessions|diff> [--json]`

## 目录职责

- `cmd/dfs-flow/`：CLI 唯一入口（`wb <repo|agents|sessions|diff>`），`--json` 输出 Envelope v1。
- `internal/app/`：CLI 与桌面端共享编排层（协议封套、`SuggestedAction`、会话/支流协调、项目注册 `projects.go`、`catalog.go`、扩展槽 `extensions.go`、生命周期钩子 `hooks.go`、诊断日志 `diaglog.go`、Diff/Graph/Files/Terminal 与原子持久化 `fsutil.go`）。
- `internal/workflow/`：跨层共享纯值类型与校验（零 I/O）。
- `internal/evidence/` 与 `internal/verifier/`：可选后台安全带，按需触发，非前台阻塞门禁。
- `internal/proc/`：统一跨平台子进程运行时（进程组/Job Object 回收、空闲/上限超时、`CachedLookPath`）。
- `internal/workspace/`：Git 探测、工作树隔离、提交 Diff / Working-Tree Diff 适配器。
- `internal/executor/`：可插拔执行器与有状态会话运行时（ACP 长连接优先、CLI 候补、权限回调与可选只读策略）。
- `internal/arch_test.go` 与 `internal/arch_hygiene_test.go`：静态守护单向依赖 DAG（Rule 1–9）及域命名/子包导入/统一检索/大文件棘轮门禁（Rule 10–13）。
- `desktop-native/`：唯一正式桌面入口（独立纯 Go MyGo 子模块，仅导入 `internal/app` 与 `internal/workflow`）。
- `docs/architecture.md`、`docs/adr/`、`docs/specs/`、`docs/research/`（入口 `docs/research/README.md`）、`docs/roadmap.md`、`docs/project.md`。

## 架构红线

- **ACP 优先与零 Hook 污染（ADR-0010/0015）**：主河道以 ACP 为主、CLI 候补，严禁 Hook/Skill 污染模型上下文；主河道原生外壳依赖交互式权限审批与 Working-Tree Diff（只读/计划模式为可选试验开关）；并行支流写操作一律走隔离 Worktree，绝不自动合并。
- **原生桌面规范（ADR-0014）**：UI 直接复用 MyGo 内置控件（`markdown.Stream`、`editor.DiffView`、只读 `editor.View`、`ui.Segmented`、`ui.Dialog`、`ui.Shortcut`）；UI Go 文件守 `<= 250` 行软预算、`<= 350` 行硬上限；后台信号写入经 `ui.Current().Post` 投递；Wails/React 已退场。
- **有状态会话优先**：优先复用长驻 ACP 会话或 CLI `resume` 与探测缓存。
- **模块化与单向依赖 DAG**：
  - 入口层（`cmd/dfs-flow`、`desktop-native`）仅依赖 `internal/app` 及值类型，禁穿透底层包。
  - 叶子包（`proc`/`workspace`/`executor`/`verifier`/`evidence`）禁反向依赖 `internal/app`。
  - `internal/workflow` 保持零 I/O；外部子进程统一经 `internal/proc`，禁裸调 `os/exec.Command`。
  - 禁止上帝文件；扩展新执行器、验收器、面板或钩子须经插槽与注册表接入。

## 编码前强制三查（Pre-Code Reuse Gate）

每次新增 UI 交互、通用工具或协议能力前，**必须按顺序核查以下三项，严禁跳过直接手写**：

1. **查底座原生 API（`go doc`）**：优先直接复用 `egoist/mygo` 内置能力（如 `Element.ContextMenu`、`ui.PopoverMenuButton`、`Element.Drag`/`OnDrop`、`Element.OnFileDrop`/`OnFileDragHover`、`ui.ShortcutText`、`mygo.Dialog.Save`、`ui.AlertDialog`、`editor.State.Selection`），禁止重复自造菜单、弹窗、拖拽或选区器。
2. **查仓内公共能力真源（[docs/architecture.md](architecture.md) §2.5）**：模糊检索统一走 `controller.FuzzyMatchText`/`FuzzyRankIndices`（封装 `sahilm/fuzzy`）；敏感脱敏统一走 `app.RedactSensitiveText` + `redactHostPaths`；证据引用统一走 `controller.EvidenceQuote` 与 `extractEditorQuote`/`extractFileEditorQuote`；导航历史统一走 `controller.NavHistory`。
3. **查 `go.mod` 与成熟 OSS 库**：先查现有依赖与 [docs/research/README.md](research/README.md)，再查 MIT/Apache-2.0/BSD 成熟 Go 库并在计划说明后引入。

## 命名与分层硬红线（机械门禁限死）

- **严禁按波次/里程碑/临时标签命名**：禁止新增 `*_wave*`、`*_m[0-9]*`、`*_ux*.go` 文件或 `Wave*State`/`UXState`/`*Actions` 结构体；新文件与类型一律按长期稳定**业务域**命名（如 `state_navigation.go`、`wire_composer_media.go`、`search_match.go`）。
- **严禁杂乱引用穿透**：`desktop-native/internal/controller` 禁导 `github.com/egoist/mygo/...`；`desktop-native/internal/views` 禁导 `os`/`os/exec`/`io/fs`/`net/http`/`regexp`/MyGo 根包或 `plugins/...`/`github.com/sahilm/fuzzy`；除 `search_match.go` 与 `chat_search.go` 外禁手写 `strings.Contains(strings.ToLower(...), ...)`。以上规则与大文件棘轮已由 `internal/arch_hygiene_test.go`（Rule 10–13）与 `views_guardrails_test.go` 在 `go test` / `dfs-cli run` / CI 机械阻断。

## 依赖与复用策略（ADR-0009/0015）

- **务实借用，禁止手造轮子**：不追求“零依赖”；协议栈、Agent 适配器（如 `acp-go-sdk`、`codex-acp`、`claude-agent-acp`）、解析与复杂渲染优先直接引用成熟的 MIT/Apache-2.0/BSD/ISC 开源库或官方/社区组件，避免自造半成品与上帝文件。
- **前置核查与准入**：新增/升级依赖前经 `go list`/`npm view`/`context7` 核查并在计划说明；禁止从 AGPL-3.0 复制代码；重型/CGO 底座依赖须在 `docs/adr/` 记录；修改上游 `replace` 须经评审（`internal/arch_test.go` 守护未审视 `replace`）。

## 编码与协作约定

- 默认安全底线：并行支流在隔离 Git Worktree 中写入、绝不自动合并、不修改外部 Agent 全局配置。
- 协议与规则单一真源在 `internal/app`；`wb --json` 在成功与失败路径都向 `stdout` 输出单个合法 Envelope v1，`stderr` 不重复打印错误。
- 文档与注释使用中文；代码标识符遵循 Go 惯例；立项/ADR/调研先查 `docs/architecture.md` 与 `docs/research/README.md`，严守 5 层单向依赖、反上帝文件预算与渐进式披露。
- 提交前运行 `dfs-cli run`（不提交构建产物、运行输出目录或凭据文件）。
