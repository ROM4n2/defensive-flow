# dfs-flow

面向个人开发者的多 Agent 编码工作台。你只和龙头确认需求，流程把 ADR、计划、实现候选提交和独立验收串起来。最终形态是中文优先的独立桌面应用，并保留 CLI 给人和 Agent 操作。

**当前状态：M1 真实 Git 试点、M2 工作台闭环与 M3a Agent 调用闭环（统一协议封套、只读观测与残留锁安全恢复）均已实现。** `demo` 不调用模型或读写现有仓库；`trial` 为一次性真实 Git 试点；`wb` 为带人工闸门、目录锁、统一 `--json` 协议与只读观测/锁恢复的 v3 工作台流程（与独立 Wails v3 桌面子模块共用 `internal/app`）。进展见[阶段交付](docs/project.md#阶段交付)与 [ADR 0004](docs/adr/0004-desktop-workbench-and-shared-app.md)、[ADR 0005](docs/adr/0005-cli-agent-contract-and-lock-recovery.md)。

## 快速开始

需要 Go 1.26 或更高版本，无第三方 Go 依赖：

```sh
go test ./...
go run ./cmd/dfs-flow demo
```

演示会打印保存的 `run.json` 路径。用它查看状态，或让脚本读取 JSON：

```sh
go run ./cmd/dfs-flow status --json "<上一步打印的 run.json 路径>"
```

如需固定输出目录，给 `demo` 加 `--out <尚不存在的目录>`。已有目录不会被覆盖。`demo` 依次记录：需求确认 → ADR 与计划 → 第一份候选被拒 → 第二份候选通过。两份候选标识都是模拟值，不是 Git commit。

## 真实试点

仅对**本人授权、可信、无外部依赖的单模块 Go 练习仓库**运行。需要本机 Git、可提交的身份和已登录的执行器。先确认代码、钩子、测试和模型可见内容；工作树隔离不是执行沙箱。不要用生产仓库或含敏感数据的任务。

**默认执行器已改为 Claude Code。** 旧脚本若要维持原来的服务端，请明确传 `--builder codex`。一次运行只用一个执行器，不自动切换。Windows 直接启动原生程序，Claude Code 还会查找用户默认 npm 安装目录中的 `claude.exe`。详见 [ADR 0003](docs/adr/0003-builder-selection.md)。

1. 在仓库外准备 UTF-8、无 BOM 的 `task.json`。基准为原仓库干净的 HEAD。可选的 `seed_sha` 必须是基准的单父直接后继；未提供则删除整个字段。替换示例里的占位值，两者均为 40 位小写 SHA-1。已有测试必须可运行；只允许改动一个已跟踪的普通非测试 Go 文件。
2. 人工核对任务、提交和测试。在 PowerShell 中用 `(Get-FileHash .\task.json -Algorithm SHA256).Hash.ToLowerInvariant()` 查看摘要，明确确认后将该值填入命令。改动任务后必须重新确认。不要把即时计算的摘要直接管道传给执行命令。
3. 指定仓库、任务文件及**尚不存在**的输出目录（父目录须已存在，且在所有工作树之外）。

```json
{
  "schema_version": 1,
  "revision": "1",
  "brief": "升序排序副本，保留 nil 与非 nil 空切片的区别",
  "acceptance": "TestEmpty 和全套测试通过，不改变输入",
  "adr": "只用标准库",
  "plan": "只修改 Sorted 的复制逻辑",
  "base_sha": "<基准 SHA>",
  "seed_sha": "<可选的已知失败 A 的 SHA>",
  "edit_path": "sort.go",
  "package": "example.org/sorttrial",
  "test": "TestEmpty"
}
```

```sh
go run ./cmd/dfs-flow trial --builder claude --repo REPO --spec task.json --confirm CONFIRMED_SHA256 --out NEW_DIR
go run ./cmd/dfs-flow status --json NEW_DIR/run.json
```

### 验收和证据边界

- 有预置 A 时先独立验 A；否则调用 Builder。执行器通过 stdin 获取任务和限长失败用例摘要，每次限 10 分钟。Claude Code 使用非交互模式，仅提供 Read 和 Edit，预授权读取实现与同名测试、编辑实现。路径各段须以英文字母、数字或下划线开头，其余字符还可用点和连字符。Codex 使用 `codex exec --ephemeral --sandbox workspace-write`。
- 只由协调器在专属分支提交。每个候选使用新的 detached 工作树执行 `go test -count=1 -json ./...`，限 120 秒。指定包的目标用例必须实际通过，全套也必须通过。`attempts[].source` 标记预置或执行器来源（`seed`、`claude`、`codex`），不能用来判断底层模型。
- 只有明确测试失败才允许一次修复。第二次拒绝留在 build，异常原地停止，不自动重试。trial 仅成功交付时退出 0；status 成功只代表记录可读且通过一致性检查，要另看 `stage` 和 `stop_reason`。不支持断点恢复。超时不保证所有子进程已退出，人工检查前不要复用目录。
- 保留原始任务、每轮 `attempts/N/result.json`、stdout/stderr 日志、阶段快照和最终 `run.json`。status 按任务摘要、各轮键、报告和日志摘要只读回放，不调用 Git、测试或模型。缺失最终记录不算成功。摘要可检出不一致，不是对抗整套记录伪造的数字签名。
- 输出仅供本地审计；`workspace.local.json` 包含宿主路径，`claude-N.local.log` 或 `codex-N.local.log` 记录执行器诊断，不作为验收依据，可能含敏感信息，勿直接分享。工作树留在用户目录下的 `.codex/worktrees/trial-<run_id>/`。不自动合并、推送或清理。

## 工作台模式（`wb` 与独立桌面端）

工作台在保持根模块零第三方 Go 依赖的前提下，由共享应用层 `internal/app` 与 `schema_version = 3`（`mode = "workbench"`）运行记录支撑：保持固定五阶段不变，增加正交人工闸门（`confirm_task`、`review_delivery`、`review_rejection`）、排他目录锁 `run.lock` 与统一应用协议。CLI 与桌面端操作同一运行目录；顶层 `status` 兼容只读回放 v1（`simulation`）、v2（`trial`）与 v3（`workbench`）。

### CLI 分步与人工闸门示例

```sh
# 0. 只读探测本地 Git 仓库（head_sha、clean 与可编辑文件）
go run ./cmd/dfs-flow wb repo --repo REPO --json

# 1. 初始化运行目录（停在 intake / confirm_task，不创建工作树也不调用执行器）
go run ./cmd/dfs-flow wb init --repo REPO --spec task.json --out NEW_DIR --builder claude

# 2. 统一只读核验：阶段、闸门、动作位、锁状态与证据（支持传入运行目录或 run.json）
go run ./cmd/dfs-flow wb inspect --dir NEW_DIR --json

# 3. 人工核对 task.json SHA-256 后确认任务（可加 --run 立即执行第 1 轮）
go run ./cmd/dfs-flow wb confirm --dir NEW_DIR --confirm CONFIRMED_SHA256

# 4. 执行受控单轮 Builder + 独立 Verifier（通过后停在 verify / review_delivery；Ctrl+C / SIGTERM 优雅取消）
go run ./cmd/dfs-flow wb step --dir NEW_DIR --builder claude

# 5. 核对证据：候选 Diff、证据日志与执行器诊断日志
go run ./cmd/dfs-flow wb diff --dir NEW_DIR --json
go run ./cmd/dfs-flow wb diff --dir NEW_DIR --attempt 2 --against prev --stat-only --json
go run ./cmd/dfs-flow wb logs --dir NEW_DIR --attempt 2 --stream stdout --tail 4096 --json

# 6a. 核对候选 SHA 与证据后确认交付（不自动合并；旧候选 SHA 会被 stale_candidate 拒绝）
go run ./cmd/dfs-flow wb deliver --dir NEW_DIR --candidate CANDIDATE_SHA --json

# 6b. 或填写具体修改意见退回
#     任务确认闸门只退回任务（不接受 --candidate，退回即停机）
go run ./cmd/dfs-flow wb return --dir NEW_DIR --reason "退回原因" --json
#     交付/拒绝闸门退回候选（必须带 --candidate；要继续下一轮不要加 --stop）
go run ./cmd/dfs-flow wb return --dir NEW_DIR --candidate CANDIDATE_SHA --reason "退回原因" --json
#     需要直接停止运行时附加 --stop
go run ./cmd/dfs-flow wb return --dir NEW_DIR --candidate CANDIDATE_SHA --reason "退回原因" --stop --json
```

`wb init` 也可省略 `--spec`，改用 `--brief`、`--acceptance`、`--adr`、`--plan`、`--edit-path`、`--package`、`--test`、`--base-sha` 等表单参数直接构造任务。

### 统一 JSON 协议（Envelope v1）

所有 `wb <subcommand> --json` 在成功、业务拒绝、系统故障与取消路径都向 `stdout` 输出**单个**合法 JSON 封套，失败时进程退出码为 `1` 且不再往 `stderr` 重复打印错误文本；人类可读模式（不带 `--json`）保持成功写 `stdout`、失败写 `stderr` 并退出 `1`。顶层 `dfs-flow status [--json]` 保持 M1/M2 既有输出不变，统一协议读入口为 `wb inspect --dir <RUN_DIR> --json`。

```json
{
  "protocol_version": 1,
  "ok": true,
  "command": "wb inspect",
  "data": { "...": "RunView / DiffView / LogChunk / UnlockResult / RepoInfo" }
}
```

`wb step --json` 在阻断、故障或取消时仍输出合法封套：`ok` 为 `false`，`data` 为可得的最新工作台 `RunView`（无法取得只读快照时省略：运行目录不可读、记录损坏或非 v3 工作台记录），`error` 含根因 `code`、`detail`、`log_path` 与 `suggested_action`。`wb confirm --run` 的 step 阶段失败时 `command` 仍回显 `wb confirm`，`data` 为 step 视图。

`wb return` 在任务确认闸门只退回任务，传 `--candidate` 会返回 `input` 错误而不是被静默忽略；`--stop` 在该闸门与默认停止语义一致。

`error.suggested_action` 为闭集枚举：`none`、`refresh`、`confirm_task`、`execute_step`、`review_gate`、`inspect_diff`、`inspect_logs`、`unlock_stale`、`fix_input`。错误码包括 `input`、`git`、`executor`、`timeout`、`process`、`build_error`、`incomplete`、`evidence`、`drift`、`attempt_limit`、`user_returned`、`cancelled`、`run_locked`、`lock_active`、`stale_candidate` 与 `stale_gate`；例如 `run_locked` 遇失活锁时 `suggested_action` 为 `unlock_stale`，活锁时为 `refresh`。

### 只读观测与残留锁恢复

- **`wb repo --repo REPO [--json]`**：只读探测本地 Git 仓库（`head_sha`、`clean` 与可编辑文件），带超时保护。
- **`wb diff --dir DIR [--attempt N | --candidate SHA] [--against base|prev] [--path P] [--stat-only] [--max-bytes N] [--json]`**：只读比较 `run.json` 已登记候选提交，默认 `base_sha..最新候选`；`--attempt` 与 `--candidate` 互斥，`--against prev` 对比上一轮增量（首轮自动退化为 `base`）；补丁默认截断 64 KiB、上限 256 KiB，返回 `truncated` 与完整 `total_bytes`；不读取工作区未提交文件，源仓库被移动或删除时返回 `git` 错误且不影响 `inspect` / `logs`。
- **`wb logs --dir DIR [--attempt N] --stream stdout|stderr|diagnostic [--offset B | --tail B] [--limit B] [--json]`**：分块或尾部读取证据日志与执行器诊断日志（`<source>-<attempt>.local.log`）；`--attempt 0` 或省略取最新轮，`--offset` 与 `--tail` 互斥，单次读取上限 64 KiB，拒绝越界路径与符号链接。
- **`wb unlock --dir DIR [--force --reason "原因"] [--json]`**：`run.lock` 记录 `pid`、`host` 与随机 `lock_id`，`inspect` 实时输出 `lock.status` 四态（`unlocked` / `active` / `stale` / `unknown`）与 `actions.can_unlock_stale`。默认仅清理 `stale` 失活锁并在删除前复核 `lock_id` 防竞态；`active` 活锁或 `unknown` 跨主机/旧版锁必须显式 `--force --reason`。解锁不修改 `run.json`，实际移除锁时向本机 `lock-audit.local.log` 追加一行 JSON 审计。

### 独立桌面子模块（Windows 实验壳）

桌面壳位于独立子模块 `desktop/`（Wails v3.0.0 + Vite/React/TypeScript，前端构建产物通过 `embed.FS` 内嵌），与根 `go.mod` 隔离，不影响根模块零依赖构建与 Linux CI：

```sh
pnpm --dir desktop/frontend install
pnpm --dir desktop/frontend typecheck
pnpm --dir desktop/frontend build
cd desktop && go test -count=1 ./... && go build -o ../bin/dfs-flow-desktop.exe .
```

**当前状态说明**：`desktop/bridge` 已对齐 M3a 的 `ReadLog`（含 `diagnostic`）、`ReadCandidateDiff`、`Unlock`、`LockInfo` 四态与 `AppError.suggested_action`；前端界面与交互体验仍保持 M2 形态，尚未达到日常使用标准，后续将作为独立 UX 专项重构。日常实验与审计当前优先使用上述 `dfs-flow wb` / `dfs-flow status` CLI 入口。

## 产品边界

- `dfs-flow` 负责角色、阶段、交接和退回。
- `dfs-cli` 是后续的验收入口之一；它不负责派发，现有项目不改。
- `agent-runtime` 暂时不作为依赖，也不改造。Agent 自带的账号、配置和订阅保持原状。
- 不自动合并，不给 Agent 写入全局技能、MCP 或 hooks。第一版不承诺多租户、分布式调度或通用 DAG。

先看 [产品立项和首个里程碑](docs/project.md)，再看 [ADR 0001](docs/adr/0001-go-and-desktop.md)。
