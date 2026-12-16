# dfs-flow

面向个人开发者的多 Agent 编码工作台。你只和龙头确认需求，流程把 ADR、计划、实现候选提交和独立验收串起来。最终形态是中文优先的独立桌面应用，并保留 CLI 给人和 Agent 操作。

**当前状态：M1 真实 Git 试点与 M2 工作台闭环均已实现。** `demo` 不调用模型或读写现有仓库；`trial` 为一次性真实 Git 试点；`wb` 为带人工闸门与目录锁的 v3 工作台流程（与独立 Wails v3 桌面子模块共用 `internal/app`）。进展见[阶段交付](docs/project.md#阶段交付)与 [ADR 0004](docs/adr/0004-desktop-workbench-and-shared-app.md)。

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

## 工作台模式（M2 `wb` 与独立桌面端）

M2 在保持根模块零第三方 Go 依赖的前提下，新增共享应用层 `internal/app` 与 `schema_version = 3`（`mode = "workbench"`）运行记录：保持固定五阶段不变，增加正交人工闸门（`confirm_task`、`review_delivery`、`review_rejection`）和排他目录锁 `run.lock`。CLI 与桌面端操作同一运行目录；`status` 兼容只读回放 v1（`simulation`）、v2（`trial`）与 v3（`workbench`）。

### CLI 分步与人工闸门示例

```sh
# 1. 初始化运行目录（停在 intake / confirm_task，不创建工作树也不调用执行器）
go run ./cmd/dfs-flow wb init --repo REPO --spec task.json --out NEW_DIR --builder claude

# 2. 查看实时状态（支持传入运行目录或 run.json）
go run ./cmd/dfs-flow status --json NEW_DIR

# 3. 人工核对 task.json SHA-256 后确认任务（可加 --run 立即执行第 1 轮）
go run ./cmd/dfs-flow wb confirm --dir NEW_DIR --confirm CONFIRMED_SHA256

# 4. 执行受控单轮 Builder + 独立 Verifier（通过后停在 verify / review_delivery）
go run ./cmd/dfs-flow wb step --dir NEW_DIR --builder claude

# 5a. 核对候选 SHA 与证据后确认交付（不自动合并；旧候选 SHA 会被 stale_candidate 拒绝）
go run ./cmd/dfs-flow wb deliver --dir NEW_DIR --candidate CANDIDATE_SHA

# 5b. 或填写具体修改意见退回（首轮默认回到 build / review_rejection 供第 2 轮修复；加 --stop 直接停止）
go run ./cmd/dfs-flow wb return --dir NEW_DIR --candidate CANDIDATE_SHA --reason "退回原因"
```

### 独立桌面子模块（Windows 实验壳）

桌面壳位于独立子模块 `desktop/`（Wails v3.0.0 + Vite/React/TypeScript，前端构建产物通过 `embed.FS` 内嵌），与根 `go.mod` 隔离，不影响根模块零依赖构建与 Linux CI：

```sh
pnpm --dir desktop/frontend install
pnpm --dir desktop/frontend typecheck
pnpm --dir desktop/frontend build
cd desktop && go test -count=1 ./... && go build -o ../bin/dfs-flow-desktop.exe .
```

**当前状态说明**：桌面端目前仅完成架构隔离、服务绑定与基础功能打通，界面可读性与交互体验仍较粗糙，尚未达到日常使用标准；后续将作为独立 UX 专项重构。日常实验与审计当前优先使用上述 `dfs-flow wb` / `dfs-flow status` CLI 入口。

## 产品边界

- `dfs-flow` 负责角色、阶段、交接和退回。
- `dfs-cli` 是后续的验收入口之一；它不负责派发，现有项目不改。
- `agent-runtime` 暂时不作为依赖，也不改造。Agent 自带的账号、配置和订阅保持原状。
- 不自动合并，不给 Agent 写入全局技能、MCP 或 hooks。第一版不承诺多租户、分布式调度或通用 DAG。

先看 [产品立项和首个里程碑](docs/project.md)，再看 [ADR 0001](docs/adr/0001-go-and-desktop.md)。
