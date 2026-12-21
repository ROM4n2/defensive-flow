# 设计规格：项目优先工作台、先聊再锁契约与声明式扩展架构

- **日期**：2026-12-21
- **状态**：已批准（2026-12-21，`Ctrl+K` 命令面板确认采用 `cmdk`）
- **关联决策**：[ADR 0009](../adr/0009-project-first-workbench-extensions-and-pragmatic-deps.md)
- **前置修复**：输出目录 `SuggestRunDir -> Init` 统一入口修复与应用级诊断日志（已完成）

---

## 1. 目标与背景

当前桌面端虽然已经具备三栏布局、结构化事件流、纯 Git Graph 与角色对话，但「从零开始干活」的入口仍然别扭：
1. 用户必须先点开「新建任务」大表单，在第 0 秒手填需求描述、验收标准与验证命令；
2. 底层实现细节「运行输出目录」直接暴露在表单里；
3. 左侧栏只能从已有运行记录反向分组，不能像 VS Code / Codex 那样先选本地文件夹添加项目、看代码与 Git Graph，再直接开聊。

本规格目标：在不破坏 `dfs-flow` 核心防线（**隔离 Worktree、冻结契约后指定 SHA 独立验收、绝不自动合并**）的前提下，将桌面端重塑为「**添加项目 → 零表单开聊 → Planner 起草方案与契约 → 确认闸门冻结契约并进入隔离执行**」的自然流程，并落地轻量、可插拔的声明式扩展架构与务实依赖策略。

---

## 2. 成熟平台对标与架构吸收矩阵

| 维度 | 成熟平台参考做法（2026-12-21 调研） | `dfs-flow` 本期吸收 | 刻意不采纳（避免过度设计） |
| --- | --- | --- | --- |
| **项目与会话入口** | **VS Code 1.106+ Agent Sessions**：以 workspace/folder 为容器，会话挂在项目下，绑定 worktree；**Vibe Kanban**：本地元数据库管理任务与隔离 worktree | 左侧栏「添加项目」独立持久化，支持空项目常驻；项目行一键 `+` 零表单开启会话；输出目录彻底静默托管 | 多机云同步 / 远程 Agent 编排控制台 |
| **规划→执行交接** | **VS Code Plan Mode**：先只读调研与澄清，产出结构化 `plan.md`，点击 *Start Implementation* 才切入改代码 | 草稿态直接与 Planner 只读对话；Planner 自动起草方案 Markdown 与可选 ` ```dfs-contract ` 草案；`ConfirmPlan` 闸门内联微调后冻结契约进 `build` | 跳过契约确认直接无约束自动改主分支 |
| **Agent 接入与解耦** | **Zed ACP**：JSON-RPC over stdio 标准协议与统一注册表 | 继续沿用已有 `ACPDriver` + `ProfileRegistry`，并支持项目/用户级声明式配置 | 自建专有长连接 Agent 协议 |
| **扩展与插件边界** | **VS Code Contribution Points**：声明（`package.json`）与运行时激活分离；**OpenCode**：Server/UI 分层；**Claude Code**：`plugin.json` 清单 + JSON stdin / exit code 确定性 Hooks | 在 `internal/app` 落地 `WorkbenchExtensionRegistry`（声明 `panels`、`commands`、`detectors`、`hooks`、`agents`）、`RepoDetectorPort` 与 `LifecycleHookPort`（V1 内存事件总线） | 本期不建进程外插件宿主、WASM 沙箱或插件市场 |

---

## 3. 务实依赖评估与政策修订

本次设计遵循 [ADR 0009 §3.3](../adr/0009-project-first-workbench-extensions-and-pragmatic-deps.md) 的务实分级评审制（修订原 ADR-0006 硬编码白名单）：

### 3.1 政策与门禁调整（批准后在 Phase 1 同步落地）
- **`AGENTS.md`**：将「依赖准入白名单（精确仅允许 `golang.org/x/sys` 与 `acp-go-sdk`）」更新为「务实分级评审制（标准库优先；官方扩展库及 MIT/Apache-2.0/BSD/ISC 轻量库经评估可直引；重型框架/CGO/底座变更须 ADR；严禁 AGPL-3.0）」。
- **`internal/arch_test.go`**：移除硬编码 `isAllowedRootModule` 白名单断言；保留并强化单向依赖 DAG、`internal/proc` 唯一 `os/exec` 出口、禁止残留 `internal/trial`、禁止 `go.mod` `replace` 指令。

### 3.2 本里程碑候选依赖评估
| 领域 | 候选方案 | 许可证 / 体量 / 传递依赖 | 结论 |
| --- | --- | --- | --- |
| Go 后端扩展清单与钩子 | 标准库 `encoding/json` + `sync` + 现有 `internal/proc` | 标准库（0 新依赖） | **采用标准库**：声明式清单与内存总线体量小，无需重型框架 |
| Go 后端文件监听（项目热刷新） | `github.com/fsnotify/fsnotify` | BSD-3-Clause，跨平台轻量 | **本期暂缓**：按需刷新与事件驱动已满足体验；出现高频自动刷新痛点后再评估直引 |
| 前端 `Ctrl+K` 命令面板 | `cmdk`（MIT，约 4KB gzip，依赖 `@radix-ui/react-dialog`） | MIT / 小体量 | **已批准采用 `cmdk`**：模糊打分排序、分组自动隐藏、键盘导航与无障碍开箱即用 |
| 前端图标 / Markdown / 高亮 / 拖拽分栏 | 已有 `lucide-react`、`react-markdown` + `remark-gfm`、`prism-react-renderer`、`react-resizable-panels` | 均为 MIT，已在 `desktop/frontend/package.json` | **全部复用** |

---

## 4. 核心领域模型与状态机演进（v4 单轨收敛）

### 4.1 Project 注册模型（`workbench-index.json`）

在现有 `RunIndex` 结构上平滑增补 `Projects` 字段（零破坏读取已有文件）：

```go
type ProjectEntry struct {
    Repo           string    `json:"repo"`
    Name           string    `json:"name"`
    AddedAt        time.Time `json:"added_at"`
    LastOpenedAt   time.Time `json:"last_opened_at"`
    Pinned         bool      `json:"pinned,omitempty"`
    DetectedStack  string    `json:"detected_stack,omitempty"`
    DefaultVerify  []string  `json:"default_verify,omitempty"`
}
```

- **服务端用例**（全部落在 `internal/app`）：
  - `AddProject(ctx, repoPath)`：只读探测 Git 仓库根目录、分支、洁净度与 `RepoDetectorPort` 推荐技术栈/验证命令，规范化去重后写入 `workbench-index.json`。
  - `RemoveProject(repoPath)`：仅从注册表移出项目（不删除仓库与任何历史运行目录）。
  - `InspectProject(ctx, repoPath)`：只读返回 `ProjectInfo`（Git 状态、技术栈探测结果、推荐验证命令列表、关联运行数）。
  - `ListRuns` 输出的 `ProjectGroup` 改为**以注册项目 + 已有运行仓库并集**分组，确保空项目也会稳定呈现在左侧项目树。

### 4.2 草稿态与延迟契约冻结（`contract_frozen`）

在现有 `schema_version = 4` 内单轨演进，不新增 `schema_version = 5`：

```text
  [添加项目 (AddProject)]
            │
            ▼
  [新建任务/会话 (InitDraft)]  ── 仅需 repo（brief 可选），静默创建运行目录
            │                     contract_frozen = false
            │                     落盘：run.json + draft.json（无 task.json，spec_sha256 == ""）
            ▼
   ┌────► intake / plan（草稿态，零表单阻力）
   │        │  - 用户可随时向 Planner 提问、补充背景或调整约束（dialogue.local.json）
   │        │  - Planner 只读分析仓库，生成 plan/rev-<n>.md 与可选 ```dfs-contract JSON 块
   │        │  - 系统自动解析并安全更新 draft.json（解析缺失则标 draft_incomplete，不判失败）
   └────────┘
            │
   [ConfirmPlan 闸门（可内联编辑 brief / acceptance / verify / scope / roles）]
            │  - 统一经 workflow.ValidateTask 严格校验
            │  - 原子写入只读 task.json，计算并锁定 spec_sha256，置 contract_frozen = true
            │  - 触发 LifecycleHook 事件 plan.confirmed
            ▼
   build -> verify -> review -> complete（100% 沿用现有不可变证据校验与人工闸门）
```

**关键数据文件与字段约定**：
- `draft.json`（仅 `contract_frozen == false` 时可编辑）：
  ```go
  type TaskDraft struct {
      Brief       string                `json:"brief,omitempty"`
      Acceptance  string                `json:"acceptance,omitempty"`
      BaseSHA     string                `json:"base_sha"`
      Scope       []string              `json:"scope,omitempty"`
      Verify      workflow.VerifySpec   `json:"verify,omitempty"`
      Roles       workflow.RoleBindings `json:"roles"`
      MaxAttempts int                   `json:"max_attempts,omitempty"`
      Incomplete  bool                  `json:"incomplete,omitempty"`
      Missing     []string              `json:"missing,omitempty"`
      UpdatedAt   time.Time             `json:"updated_at"`
  }
  ```
- **Planner 结构化契约块提取**：
  - `buildPlannerPrompt` 指导 Planner 在 Markdown 方案末尾附带可选围栏块：
    ````markdown
    ```dfs-contract
    {
      "brief": "简明需求摘要",
      "acceptance": "可检验的验收标准",
      "verify": { "kind": "command", "command": ["go", "test", "./..."] },
      "scope": ["internal/app"]
    }
    ```
    ````
  - 解析器仅提取最后一个合法的 `dfs-contract` 块，合并进 `draft.json`（不覆盖用户在确认卡已手工锁定的非空字段，除非用户显式点击「采用方案建议」）；若缺失或 JSON 非法，记录诊断日志并设置 `Incomplete = true` 及 `Missing` 字段列表，方案 Markdown 仍正常展示。
- **平滑兼容已有未发版 v4 记录**：
  - `loadWorkbench` 读取旧 `run.json` 时，若磁盘存在 `task.json` 且 `spec_sha256` 非空（即字段 `contract_frozen` 缺失的历史运行），自动视为 `contract_frozen = true`，保证既有测试与已有试用数据零损坏。
- **严格校验不变量**：
  - 一旦 `contract_frozen == true`（以及 `build` / `verify` / `review` / `complete` 全部阶段），`task.json` 与 `spec_sha256` 强制存在且通过 `evidence.ParseTask` 与 `replayWorkbench` 逐项重放校验；禁止反向解冻。
  - `ActionState` 增加明确字段（如 `CanEditDraft`、`CanConfirmPlan`、`DraftMissing`），前端与 CLI 只读消费，严禁客户端自行推导。

---

## 5. 可扩展插件与插槽架构

在 `internal/app` 中建立统一、轻量、无进程级全局可变状态的扩展面，与现有 `ProfileRegistry`、`RunSource`、`TerminalPort` 对齐：

### 5.1 四组核心扩展接口

1. **`RepoDetectorPort`（技术栈与验证命令探测器）**
   ```go
   type RepoProfile struct {
       Stack             string   `json:"stack"`              // go / node / rust / python / unknown
       PackageManager    string   `json:"package_manager,omitempty"`
       SuggestedVerify   []string `json:"suggested_verify,omitempty"`
       CandidateCommands [][]string `json:"candidate_commands,omitempty"`
       Confidence        string   `json:"confidence"`         // high / medium / low
       Signals           []string `json:"signals,omitempty"`  // 命中的标志文件（如 go.mod）
   }
   type RepoDetector interface {
       ID() string
       Detect(repoRoot string) (RepoProfile, bool)
   }
   ```
   - 内置实现：`GoDetector`（`go.mod` → `go test ./...`）、`NodeDetector`（`package.json` → 识别 `pnpm`/`npm`/`yarn`/`bun` 及 `scripts.test`）、`RustDetector`（`Cargo.toml` → `cargo test`）、`PythonDetector`（`pyproject.toml`/`pytest.ini` → `uv run pytest` 或 `pytest`）。
   - 支持在构造 `Service` 时通过 `Dependencies.RepoDetectors` 注入或扩展自定义探测器。

2. **`WorkbenchExtensionRegistry`（声明式贡献点注册表）**
   ```go
   type PanelContribution struct {
       ID       string `json:"id"`       // graph / diff / files / logs / future: terminal / pr
       Title    string `json:"title"`
       Icon     string `json:"icon,omitempty"`
       Scope    string `json:"scope"`    // project / run / both
       Order    int    `json:"order"`
       BuiltIn  bool   `json:"built_in"`
   }
   type CommandContribution struct {
       ID       string `json:"id"`       // project.add / run.new / settings.open / diag.export ...
       Title    string `json:"title"`
       Category string `json:"category"`
       Shortcut string `json:"shortcut,omitempty"`
       When     string `json:"when,omitempty"` // hasProject / hasRun / always
   }
   type ExtensionManifest struct {
       ID       string                `json:"id"`
       Name     string                `json:"name"`
       Version  string                `json:"version"`
       Panels   []PanelContribution   `json:"panels,omitempty"`
       Commands []CommandContribution `json:"commands,omitempty"`
   }
   ```
   - 后端暴露 `ListExtensions() []ExtensionManifest`（同时返回合并排序后的面板与命令列表）。
   - 前端右栏检查器标签、命令面板（`Ctrl+K`）均读取该清单驱动；未来接入内置 ConPTY 终端或 PR 审阅插件只需注册一个新 Manifest 与对应视图组件。

3. **`LifecycleHookPort`（确定性生命周期钩子）**
   ```go
   type HookEventName string
   const (
       HookRunCreated     HookEventName = "run.created"
       HookPlanConfirmed  HookEventName = "plan.confirmed"
       HookVerifyFinished HookEventName = "verify.finished"
       HookReviewFinished HookEventName = "review.finished"
       HookRunDelivered   HookEventName = "run.delivered"
   )
   type HookPayload struct {
       Event     HookEventName     `json:"event"`
       RunDir    string            `json:"run_dir,omitempty"`
       Repo      string            `json:"repo,omitempty"`
       Stage     workflow.Stage    `json:"stage,omitempty"`
       Candidate string            `json:"candidate,omitempty"`
       Meta      map[string]string `json:"meta,omitempty"`
       Timestamp time.Time         `json:"timestamp"`
   }
   type LifecycleHook interface {
       ID() string
       Events() []HookEventName
       OnEvent(ctx context.Context, payload HookPayload) error
   }
   ```
   - 对齐 Claude Code 确定性 JSON payload 契约：V1 落地接口、事件分发器与内存总线（钩子异常仅记入应用级诊断日志，不阻断主状态机）；未来可按需挂载通过 `internal/proc` 隔离执行的外部命令钩子。

4. **既有正交插槽（保持一致）**
   - `executor.ProfileRegistry`（ACP / CLI Agent 注册与默认角色绑定）
   - `app.TerminalPort`（外部终端与预留会话型插件接口）
   - `app.RunSource`（最近索引 / 扫描根运行发现）

---

## 6. VS Code 风格桌面端 UX 与信息架构

### 6.1 左侧栏（Project-First）
- **主操作按钮**：「**添加项目**」（调起原生文件夹选择器 → 静默执行 `AddProject` → 自动选中并展开该项目）。
- **项目树**：
  - 每个项目行展示项目名、当前 Git 分支与洁净度小点；悬停/右侧提供一键 **`+` 新建任务（零弹窗）** 与移出项目按钮。
  - 空项目直接显示提示「点击 `+` 或在右侧输入想法开始第一个任务」。
  - 历史任务缩进在对应项目下，显示精简标题（`draft.brief` 或 `task.brief`，未填时显示「新讨论草稿」）、阶段/待处理圆点与相对时间。
- **底部精简工具栏**：Agents 管理、`Ctrl+K` 命令面板入口、设置（内含「存储根目录」「额外扫描目录」「诊断日志 Debug」）。
- 「打开运行目录」与手写 `task.json` 导入退居设置/命令面板高级入口，不再占据主视觉。

### 6.2 中间主工作区（零表单开聊 → 共创 → 拍板）
- **未选中任何项目**：极简欢迎页（仅「添加项目」与「进入演示」两个主动作 + 最近项目卡片）。
- **选中项目、未选中任务（空项目或项目概览态）**：
  - 顶部展示项目名、仓库路径、Git 分支与 `RepoDetector` 识别出的技术栈/推荐验证命令徽章；
  - 中央为简洁的对话开场输入框（「描述你想在这个项目里做什么…」，附 Planner / Builder 快捷胶囊），按 `Enter` 即静默创建草稿运行并直接发送首条消息给 Planner。
- **草稿态（`intake` / `plan`，`contract_frozen == false`）**：
  - 上方紧凑流程条高亮「讨论与规划」；
  - 主体融合结构化事件流与 Planner 对话/方案 Markdown；
  - 方案产出后出现紧凑可编辑的**「方案与契约确认卡」**：预填 Planner 起草（及 `RepoDetector` 兜底）的需求摘要、验收标准、验证命令与可选 `scope`，缺项时以柔和提示标出；支持行内直接修改后点击**「确认方案并进入隔离实现」**（原子冻结契约并推进 `build`）。
- **已冻结态（`build` / `verify` / `review` / `complete`）**：
  - 完整保留现有受控单轮执行、结构化流、独立验收、可选代码审查与人工确认交付体验。

### 6.3 右侧检查器（项目级开箱即看）
- 选中项目即可只读浏览**文件树**与**Git Graph**，不必先建任务。
- 标签栏由 `WorkbenchExtensionRegistry` 声明驱动（默认顺序：`Git Graph`、`改动 Diff`、`文件与摘要`、`测试输出`）；在仅选中项目无任务时自动隐藏无数据的任务专属标签（如 `改动 Diff` / `测试输出`）。

### 6.4 统一命令面板（`Ctrl+K` / `Ctrl+Shift+P`）
- 键盘优先快捷入口：添加项目、新建任务、切换项目、切换检查器面板、打开外部终端、打开设置/诊断日志、导入已有 `task.json`、打开已有运行目录。

---

## 7. 四类已知缺陷前置检查

1. **错误分类宽度**：`AddProject` / `InitDraft` / `UpdateDraft` / `ConfirmPlan` 区分永久性 `input` 错误（非 Git 目录、缺少必填验证命令、路径重叠）与可重试 `executor`/`timeout` 错误；Planner 契约块解析失败降级为 `draft.Incomplete = true` 并写入应用级诊断日志，绝不吞掉根因或误判整轮规划失败。
2. **取消上下文清理**：草稿态触发 Planner 对话/规划被取消时，落盘流事件、记录诊断日志与释放 `run.lock` 统一使用 `context.WithoutCancel` + 有界超时上下文，避免草稿会话锁死。
3. **绝对进度语义**：项目的待处理计数、任务列表状态桶、`contract_frozen` 标志及 `ProgressState` 均直接由磁盘权威快照与只读 `git status/log` 派生，重开窗口结果完全一致。
4. **单一真源**：契约校验仅走 `workflow.ValidateTask`；输出目录创建仅走 `prepareInitOutDir`；扩展清单仅由 `WorkbenchExtensionRegistry` 输出；技术栈探测仅由 `RepoDetectorPort` 提供；前端与 CLI 严禁复制第二份状态机或校验逻辑。

---

## 8. Fog of War 与 Out of Scope

- **Out of Scope（本期明确不做）**：
  - 进程外第三方插件加载器、动态 `.dll`/`.so`/WASM 插件宿主及插件市场；
  - 外部命令型 `LifecycleHook` 的沙箱执行器（V1 仅交付接口契约与内存事件总线）；
  - 内置 ConPTY + `xterm.js` 交互终端（继续经由 `TerminalPort` 按需独立立项）；
  - 自动合并分支、远端 PR 创建或多人协作同步。
- **Fog of War（待真机狗食后按证据决策）**：
  - 不同模型（`codex-cli`、`claude-cli`、`opencode-acp`）对 ` ```dfs-contract ` 块遵循率的实测数据；
  - `cmdk` 与轻量原生命令面板在多项目大列表下的体感差异；
  - 若高频切换外部编辑器改代码，是否需要补充 `fsnotify` 自动刷新项目树。

---

## 9. 分阶段实施路径（审批通过后移交 `dfs-plan`）

- **Phase 1 — 政策更新、领域收敛与扩展插槽（后端）**
  - 更新 `AGENTS.md` 与 `internal/arch_test.go`（务实依赖政策，保留 DAG 与唯一 `os/exec` 护栏）；
  - `internal/workflow` 与 `internal/app` 落地 `contract_frozen`、`TaskDraft`、`InitDraft`、`UpdateDraft`、`ConfirmPlan` 冻结逻辑及平滑兼容；
  - `internal/app/catalog.go` 增补 `ProjectEntry` 与 `AddProject`/`RemoveProject`/`InspectProject`；
  - 新增 `internal/app/detector.go`、`internal/app/extensions.go`、`internal/app/hooks.go` 与对应单测。
- **Phase 2 — Bridge 接口与桌面端 UX 重构（前端）**
  - `desktop/bridge` 暴露项目、草稿、探测器与扩展清单方法并接入诊断日志追踪；
  - `desktop/frontend` 重构左侧栏（Project-First）、空项目概览/零表单开聊入口、草稿态方案与契约内联确认卡、项目级只读右栏与 `Ctrl+K` 命令面板。
- **Phase 3 — 验证与真机狗食**
  - 重建 `bin/dfs-flow.exe` 与 `bin/dfs-flow-desktop.exe`，执行全量 `dfs-cli run`；
  - 使用本地 `coKernel` 仓库实测「添加项目 → 直接开聊 → Planner 起草 → 确认冻结 → 隔离实现与验收」。
