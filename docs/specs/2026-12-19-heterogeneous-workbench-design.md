# 异构多 Agent 四角色工作台（阶段 1-2 最小接口契约）

- 日期：2026-12-19
- 状态：APPROVED（已拍板，进入 `dfs-plan`）
- 关联决策：[ADR 0007](../adr/0007-heterogeneous-multi-agent-roles-and-acp.md)

## 1. 目标与边界

用最小可运行的后端垂直闭环，把 `dfs-flow` 从单文件 Go 试点升级为**异构多 Agent 原生控制面**：
- **强脑规划 (`Planner`)** -> **人工确认方案** -> **性价比手改多文件 (`Builder`)** -> **通用命令独立验收 (`Verifier`)** -> **强脑审查 Diff (`Reviewer`)** -> **人工交付 / 重做 / 一键换 Agent 接管**。
- 阶段 2 先在 Go 引擎 + `wb --json` CLI 上跑通真实仓库闭环（本机实测 `agy acp` / `codex` + `opencode acp --pure`）；阶段 3 再将这套已锁定的 `internal/app` 契约直接接到 `desktop/` Wails 桌面工作台。

### 明确不在本次阶段 1-2 范围内（Out of Scope）
- 阶段 3 桌面端 UI 改造与前端样式（阶段 2 仅保持 `desktop/bridge` 编译与契约测试通过）。
- 多子任务自动拆解、并行多 Worktree 与冲突合并。
- A2A 远端 HTTP Agent 协议适配与跨机调度。
- 崩溃断点自动续跑（留作真实闭环狗食稳定后的独立增量）。
- GUI-only 客户端（如 CodeBuddy 桌面 IDE、Trae 桌面 IDE）的模拟点击驱动。

---

## 2. 阶段与闸门状态机（`internal/workflow`，纯内存零 I/O）

### 2.1 固定阶段与角色
```go
type Stage string
const (
    Intake   Stage = "intake"
    Plan     Stage = "plan"
    Build    Stage = "build"
    Verify   Stage = "verify"
    Review   Stage = "review"
    Complete Stage = "complete"
)

type Role string
const (
    RolePlanner  Role = "planner"
    RoleBuilder  Role = "builder"
    RoleReviewer Role = "reviewer"
)

type Gate string
const (
    GateNone            Gate = ""
    GateConfirmPlan     Gate = "confirm_plan"
    GateReviewDelivery  Gate = "review_delivery"
    GateReviewRejection Gate = "review_rejection"
)
```

### 2.2 状态流转（封闭集合，模型不可自由跳转）
```mermaid
flowchart LR
    Intake["intake (已初始化)"] -->|RunPlan| Plan["plan (Planner 生成方案)"]
    Plan -->|方案就绪| ConfirmPlan["plan / confirm_plan (人工审方案)"]
    ConfirmPlan -->|ConfirmPlan| Build["build (待执行 Builder)"]
    ConfirmPlan -->|ReturnPlan + 意见| Plan
    Build -->|Builder 产出洁净 SHA| Verify["verify (独立 Worktree 验收)"]
    Verify -->|验收失败| Reject["build / review_rejection"]
    Verify -->|验收通过且配置了 Reviewer| Review["review (Reviewer 审 Diff)"]
    Verify -->|验收通过且未配置 Reviewer| Deliver["verify / review_delivery"]
    Review -->|approve| Deliver2["review / review_delivery"]
    Review -->|reject + 意见| Reject
    Reject -->|重试 / 换 Builder Profile| Build
    Deliver -->|ConfirmDelivery| Complete["complete"]
    Deliver2 -->|ConfirmDelivery| Complete
    Deliver -->|ReturnCandidate + 意见| Build
    Deliver2 -->|ReturnCandidate + 意见| Build
```

- 取消 `attemptLimit = 2` 硬编码：由任务字段 `max_attempts` 配置（默认 `3`，上限 `10`）。
- 取消“同一次运行禁止切换执行器”限制：每次 `Attempt` 独立记录实际使用的 `BuilderProfile`；每次 `PlanAttempt` 记录 `PlannerProfile`；每次 `ReviewReport` 记录 `ReviewerProfile`。

---

## 3. 真实工程任务与 AgentProfile 契约

### 3.1 `workflow.Task`（`schema_version = 4`）
```go
type RoleBindings struct {
    Planner  string `json:"planner"`            // 必填，AgentProfile ID
    Builder  string `json:"builder"`            // 必填，AgentProfile ID
    Reviewer string `json:"reviewer,omitempty"` // 可选，留空则跳过 AI 审查直通人工交付闸门
}

type VerifySpec struct {
    Kind    string   `json:"kind"`              // "command"（默认）| "go-test"
    Command []string `json:"command,omitempty"` // Kind=="command" 必填，显式 argv（不经暗箱 shell 拼接）
    Package string   `json:"package,omitempty"` // 仅 Kind=="go-test" 使用
    Test    string   `json:"test,omitempty"`    // 仅 Kind=="go-test" 使用
}

type Task struct {
    SchemaVersion int          `json:"schema_version"` // 4
    Revision      string       `json:"revision"`
    Brief         string       `json:"brief"`          // 真实需求描述
    Acceptance    string       `json:"acceptance"`     // 验收标准
    BaseSHA       string       `json:"base_sha"`       // 40 位小写十六进制基线提交
    Scope         []string     `json:"scope,omitempty"`// 可选，允许修改的相对路径前缀白名单；空表示整仓允许
    Verify        VerifySpec   `json:"verify"`
    Roles         RoleBindings `json:"roles"`
    MaxAttempts   int          `json:"max_attempts,omitempty"` // 默认 3
}
```
> 约束：`Verify.Command` 采用显式 `[]string`（如 `["go", "test", "./..."]` 或 `["pnpm", "test"]`），由 `internal/proc` 直接执行，杜绝 shell 注入与跨平台引号转义坑。

### 3.2 `executor.AgentProfile` 与默认内置探测
```go
type Protocol string
const (
    ProtocolACP Protocol = "acp"
    ProtocolCLI Protocol = "cli"
)

type AgentProfile struct {
    ID       string            `json:"id"`
    Label    string            `json:"label"`
    Protocol Protocol          `json:"protocol"` // "acp" | "cli"
    Driver   string            `json:"driver"`   // "acp" | "codex" | "claude" | "cli-template"
    Command  string            `json:"command"`  // 可执行文件名或路径
    Args     []string          `json:"args,omitempty"`
    Model    string            `json:"model,omitempty"`
    Roles    []workflow.Role   `json:"roles"`    // 允许担任的角色集合
    Env      map[string]string `json:"env,omitempty"`
}
```
内置默认 Profile 集合（启动时只读探测 `CachedLookPath`，绝不修改用户全局配置）：
1. `agy-acp`：`protocol=acp`，`command=agy`，`args=["acp"]`，角色 `[planner, builder, reviewer]`
2. `opencode-acp`：`protocol=acp`，`command=opencode`，`args=["acp", "--pure"]`，角色 `[planner, builder, reviewer]`
3. `codex-cli`：`protocol=cli`，`driver=codex`，`command=codex`，角色 `[planner, builder, reviewer]`（`reviewer` 走 `codex exec review`）
4. `claude-cli`：`protocol=cli`，`driver=claude`，`command=claude`，角色 `[planner, builder, reviewer]`
5. 用户自定义扩展文件（可选，如运行目录外只读加载 `agents.json`）：后续 CodeBuddy CLI/ACP 或自定义 DeepSeek 配置直接加一条 JSON Profile 即可，零改代码。

---

## 4. 正交插槽最小接口契约

### 4.1 `internal/proc`（增补流式进程接口，守住唯一 `os/exec` 出口）
```go
type Process interface {
    Stdin() io.WriteCloser
    Stdout() io.ReadCloser
    Stderr() io.ReadCloser
    TouchActivity()
    Wait() (Result, error)
    Terminate(grace time.Duration) error
}

type Starter interface {
    Start(ctx context.Context, spec Spec) (Process, error)
}
```
`osRunner` 同时实现 `Runner` 与 `Starter`，复用意图一致的 Windows Job Object / Unix PGID 归属与活动感知空闲/绝对上限超时。

### 4.2 `internal/executor`（角色感知 + ACP 协议层硬控权）
```go
type PermissionMode string
const (
    PermReadOnly      PermissionMode = "read_only"      // Planner / Reviewer：仅放行只读工具
    PermWorktreeWrite PermissionMode = "worktree_write" // Builder：仅放行工作树内读写
)

type InvokeRequest struct {
    Role           workflow.Role
    Profile        AgentProfile
    WorkDir        string
    Permission     PermissionMode
    Prompt         string         // 控制面拼装的纯净单角色任务载荷（零 Skill/Hook）
    AllowedScope   []string       // Builder 阶段可选路径范围参考
    DiagnosticLog  io.Writer
}

type InvokeResult struct {
    Text           string         // Agent 最终文本输出（Planner 方案 / Reviewer 结论）
    ToolEvents     int            // 观测到的工具调用次数
    DeniedRequests int            // 协议层拦截的越权请求次数
    Version        string
}

type Invoker interface {
    Invoke(ctx context.Context, req InvokeRequest) (InvokeResult, error)
}
```
- **ACP 权限策略（Fail-Closed）**：
  - `PermReadOnly`：仅批准 ACP 中明确标记为只读类（`read` / `search`）的权限请求；任何 `edit` / `delete` / `execute` / 未知类型一律拒绝并计入 `DeniedRequests`。
  - `PermWorktreeWrite`：校验请求附带的目标路径必须位于 `WorkDir` 内（规范化防 `..` 逃逸），且若配置了 `AllowedScope` 须匹配前缀；越界一律拒绝。
- **结构化产物解析**：
  - `Planner` 产出写入运行目录 `plan/rev-<n>.md`（含目标、改动清单、验证点与风险）；
  - `Reviewer` 要求返回严格 JSON 块（`verdict: "approve"|"reject"`, `summary`, `issues[]`），解析失败归类为**协议故障**（停留在 `review`，不伪造成代码通过或业务打回）。

### 4.3 `internal/verifier`（新增 `CommandVerifier`）
- 保持 `verifier.Verifier` 接口签名不变，新增 `CommandVerifier`（按 `Task.Verify.Kind == "command"` 路由）：
  - 在 `workspace` 分离检出的候选 SHA 独立 Worktree 内通过 `proc.Runner` 执行 `Task.Verify.Command`；
  - 执行前后均调用 `CheckClean` 校验 HEAD、分离态与洁净度；
  - 输出规范 `result.json` + 完整日志 + SHA-256 哈希；退出码 0 判 `pass`，非零且 `Fault == FaultNone` 判 `reject`，超时/取消/进程错误返回基础设施错误。

### 4.4 `internal/workspace`（多文件真实提交）
- 将 `CommitEdit`（单文件）升级为 `CommitChanges(ctx, treeDir, baseSHA, allowedScope []string, message string)`：
  - 扫描工作树全部修改/新增/删除文件（含未跟踪文件，排除 `.git`）；
  - 若 `allowedScope` 非空，校验每条改动路径均落在白名单前缀内，越界则拒绝提交并返回明确越界列表；
  - 空改动（无 diff）或 Agent 私自变更了 HEAD（违背协调器唯一提交原则）则报错停止；
  - 生成单父洁净候选提交 SHA 并交由 `Verifier` 独立检出验收。

### 4.5 `internal/app` 与 `wb --json` 新增/调整用例
- `Service.ProbeAgents(ctx) ([]AgentAvailability, error)`：探测已注册 `AgentProfile` 在本机是否可执行（供 CLI 与未来桌面端下拉框使用）。
- `Service.RunPlan(ctx, PlanRequest)`：在 `intake`（或 `plan` 退回后）调用 `Planner` 生成方案，落盘 `plan/rev-<n>.md`，停在 `plan / confirm_plan`。
- `Service.ConfirmPlan(ctx, ConfirmPlanRequest)`：人工拍板方案，推进 `plan -> build`（可附带人类对方案的补充修订）。
- `Service.ReturnPlan(ctx, ReturnPlanRequest)`：打回方案并附意见，停回 `plan` 待重跑（支持换 `Planner` Profile）。
- `Service.ExecuteStep(ctx, StepRequest)`：在 `build` 阶段支持可选 `OverrideBuilder` / `OverrideReviewer` 实现**显式换手**，连续完成 `Build -> Commit -> Verify -> (可选 Review)`，按结果停在 `review_delivery` 或 `review_rejection`。
- CLI 子命令保持一致风格（全部支持 `--json` 单 Envelope v1 输出）：
  - `wb agents`（查看本机可用 Profile）
  - `wb init` / `wb plan` / `wb confirm-plan` / `wb return-plan` / `wb step [--builder <profile>] [--reviewer <profile>]` / `wb deliver` / `wb return` / `wb inspect` / `wb diff` / `wb logs` / `wb unlock`

---

## 5. 阶段 2 狗食验收标准（真实闭环，非仅单测）

1. **自动化单元测试与架构门禁全绿**：`go test -count=1 ./...`、`cd desktop && go test -count=1 ./...`、静态 DAG / `os/exec` 出口 / `go.mod` 白名单检查全通过；含 fake ACP stdio server 的端到端测试（覆盖只读拦截、Worktree 写入、取消回收进程树、换手接管）。
2. **本机真实异构闭环实测**：在一个真实多文件仓库中，以 **`agy-acp` 或 `codex-cli` 当 Planner/Reviewer + `opencode-acp` 当 Builder**，通过 `wb` CLI 完整走完 `init -> plan -> confirm-plan -> step(build+verify+review) -> deliver`（含一次真实失败或换手重试证据）。

## 6. Fog of War（进入实现前需在阶段 2 首步实测确认）

- `agy acp` 与 `opencode acp --pure` 在 Windows stdio 下的 `session/new` 参数细节及退出行为（阶段 2 实现 `internal/executor/acp` 时第一时间用极小探针单测现场实测，不靠猜测）。
