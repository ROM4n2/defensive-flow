# 项目协作规则

## 项目概况

- 模块路径：`github.com/ROM4n2/defensive-flow`
- 语言：Go 1.27.3；`desktop-native/` 为纯 Go MyGo 原生桌面工作台（ADR-0014）
- 定位：面向个人开发者的 **ACP 优先原生 Agent GUI 外壳 + 河道并行支流工作台**（ADR-0010/0011/0015）。主河道透出原生 Agent 能力（斜杠命令、模型/模式切换、上下文用量、交互式权限审批），只读/计划模式为默认关闭的试验开关；并行支流在隔离 Worktree 中执行，分级汇流、绝不自动合并。

## 按需阅读路由（Progressive Disclosure）

动手做方案取舍、改跨模块结构或写新能力前，按需直达对应真源，无需通读全仓文档：

- **技术取舍与默认判断**：[docs/DECISIONS.md](docs/DECISIONS.md)（自主分诊、8 域默认选择、已失效 ADR 与一次性选择清单）
- **架构分层与仓内复用真源**：[docs/architecture.md](docs/architecture.md)（五层单向 DAG、§2.5 公共能力真源、§3 扩展插槽、§4 反上帝文件预算）
- **调研沉淀、路线与决策记录**：[docs/research/README.md](docs/research/README.md)、[docs/roadmap.md](docs/roadmap.md)、[docs/adr/](docs/adr/)（起草 ADR/SPEC 或调研前先查）

## 常用命令

- 全量验收（生成 Stop 回执）：`dfs-cli run`
- 根模块测试：`go test ./...`
- 原生桌面测试：`Push-Location desktop-native; go test -race -count=1 ./...; Pop-Location`
- 原生桌面打包与自检：`pwsh -NoProfile -File desktop-native/scripts/build-windows.ps1`
- 统一 CLI 入口：`go run ./cmd/dfs-flow wb <repo|agents|sessions|diff> [--json]`

## 目录职责

- `cmd/dfs-flow/`：CLI 唯一入口（`wb <repo|agents|sessions|diff>`），`--json` 在成功与失败路径均向 `stdout` 输出单个合法 Envelope v1（`stderr` 不重复报错）。
- `internal/app/`：CLI 与桌面端共享编排层与协议/规则单一真源（协议封套、`SuggestedAction`、会话/支流协调、项目注册 `projects.go`、`catalog.go`、扩展槽 `extensions.go`、生命周期钩子 `hooks.go`、诊断日志 `diaglog.go`、Diff/Graph/Files/Terminal 与原子持久化 `fsutil.go`）。
- `internal/workflow/`：跨层共享纯值类型与校验（零 I/O）。
- `internal/evidence/` 与 `internal/verifier/`：可选后台安全带，按需触发，非前台阻塞门禁。
- `internal/proc/`：统一跨平台子进程运行时（进程组/Job Object 回收、空闲/上限超时、`CachedLookPath`）。
- `internal/workspace/`：Git 探测、工作树隔离、提交 Diff / Working-Tree Diff 适配器。
- `internal/executor/`：可插拔执行器与有状态会话运行时（ACP 长连接优先、CLI 候补、权限回调与可选只读策略）。
- `internal/speech/`：双插槽语音听写叶子包。
- `internal/arch_test.go` 与 `internal/arch_hygiene_test.go`：静态守护单向依赖 DAG（Rule 1–9）及域命名/子包导入/统一检索/大文件棘轮门禁（Rule 10–13）。
- `desktop-native/`：唯一正式桌面入口（独立纯 Go MyGo 子模块，仅导入 `internal/app` 与 `internal/workflow`）。
- `docs/`：`DECISIONS.md`、`architecture.md`、`adr/`、`specs/`、`research/`（入口 `research/README.md`）、`roadmap.md`、`project.md`。

## 架构与安全红线

- **ACP 优先、零 Hook 污染与安全底线（ADR-0010/0015）**：主河道以 ACP 为主、CLI 候补（优先复用长驻会话、CLI `resume` 与探测缓存），严禁 Hook/Skill 污染模型上下文；主河道依赖交互式权限审批与 Working-Tree Diff（只读/计划模式为可选试验开关）；并行支流写操作一律走隔离 Git Worktree、绝不自动合并、绝不修改外部 Agent 全局配置。
- **原生桌面规范（ADR-0014）**：直接复用 MyGo 内置控件（`markdown.Stream`、`editor.DiffView`、只读 `editor.View`、`ui.Segmented`、`ui.Dialog`、`ui.Shortcut`）；UI Go 文件守 `<= 250` 行软预算、`<= 350` 行硬上限；后台信号写入经 `ui.Current().Post` 投递；Wails/React 已退场。
- **五层单向依赖 DAG**：
  - 入口层（`cmd/dfs-flow`、`desktop-native`）仅依赖 `internal/app` 及 `internal/workflow`，禁穿透底层叶子包。
  - 叶子包（`proc`/`workspace`/`executor`/`verifier`/`evidence`/`speech`）禁反向依赖 `internal/app`。
  - `internal/workflow` 零 I/O；外部子进程统一经 `internal/proc`，禁裸调 `os/exec.Command`。
  - 禁上帝文件；扩展新执行器、验收器、面板或钩子须经插槽与注册表接入。

## 编码前强制三查与依赖准入（Pre-Code Reuse Gate · ADR-0009/0015）

每次新增 UI 交互、通用工具或协议能力前，**必须按顺序核查，严禁跳过直接手写**：

1. **底座原生 API（`go doc`）**：优先复用 `egoist/mygo` 内置能力（`Element.ContextMenu`、`ui.PopoverMenuButton`、`Element.Drag`/`OnDrop`、`Element.OnFileDrop`/`OnFileDragHover`、`ui.ShortcutText`、`mygo.Dialog.Save`、`ui.AlertDialog`、`editor.State.Selection`），禁自造菜单、弹窗、拖拽或选区器。
2. **仓内公共真源（[docs/architecture.md](docs/architecture.md) §2.5）**：模糊检索统一走 `controller.FuzzyMatchText`/`FuzzyRankIndices`（封装 `sahilm/fuzzy`）；敏感脱敏统一走 `app.RedactSensitiveText` + `redactHostPaths`；证据引用统一走 `controller.EvidenceQuote` 与 `extractEditorQuote`/`extractFileEditorQuote`；导航历史统一走 `controller.NavHistory`。
3. **成熟 OSS 务实借用**：先查 `go.mod` 与 [docs/research/README.md](docs/research/README.md)；不追求“零依赖”，协议栈、Agent 适配器（如 `acp-go-sdk`、`codex-acp`、`claude-agent-acp`）、解析与复杂渲染优先引用成熟 MIT/Apache-2.0/BSD/ISC 库。新增/升级依赖前经 `go list`/`npm view`/`context7` 核查并在计划说明；禁复制 AGPL-3.0 代码；重型/CGO 依赖须记入 `docs/adr/`；修改上游 `replace` 须经评审（`internal/arch_test.go` 守护）。

## 命名、分层与协作门禁

- **域命名（Rule 10）**：严禁按波次/里程碑/临时标签命名文件或类型（`*_wave*`、`*_m[0-9]*`、`*_ux*.go`、`Wave*State`/`UXState`/`*Actions`），一律按长期稳定**业务域**命名（如 `state_navigation.go`、`wire_composer_media.go`、`search_match.go`）。
- **子包导入、统一检索与文件棘轮（Rule 11–13）**：`desktop-native/internal/controller` 禁导 `github.com/egoist/mygo/...`；`desktop-native/internal/views` 禁导 `os`/`os/exec`/`io/fs`/`net/http`/`regexp`/MyGo 根包或 `plugins/...`/`github.com/sahilm/fuzzy`；除 `search_match.go` 与 `chat_search.go` 外禁手写 `strings.Contains(strings.ToLower(...), ...)`。以上规则与大文件棘轮由 `internal/arch_hygiene_test.go` 与 `views_guardrails_test.go` 在 `go test` / `dfs-cli run` / CI 机械阻断。
- **协作与提交**：文档与注释使用中文，代码标识符遵循 Go 惯例；提交前运行 `dfs-cli run`，不提交构建产物、运行输出目录或凭据文件。
