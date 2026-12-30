# FLOW-C2 / #16：Windows 人工接管交互终端后继续原进程（SPEC）

> 基准日期：`2026-12-31` | 状态：已确认实施 | 关联：[Issue #16](https://github.com/ROM4n2/defensive-flow/issues/16)、[架构宪章](../architecture.md)、[research/06](../research/06-roadmap-oss-reuse-and-modular-contracts.md)、[research/08](../research/08-workbench-terminal-telemetry-benchmark.md)。

## 1. 目标与边界

仅对用户在任务 Worktree 内**显式选中**的命令启用受控交互终端，解决“确实需要人工按键时静默卡死”与“人工处理后从头重跑”的问题。

- **做**：显式命令启动、单进程 ConPTY 托管、Agent/Human 输入归属互斥、等待人工与运行卡死区分、有界人工等待超时与显式取消、UI 视图挂载/解绑不杀后台进程、非敏感夹具 `-race` 端到端证明。
- **不做**：默认 ACP/CLI 轮次自动拦截、`dfs-cli run`/Stop/CI 交互化、通用终端平台、自动回复交互提示、长会话压缩、将密码/验证码/Token 写入 Agent 上下文/日志/回放。

## 2. 对标结论（Crush v1.0.0 vs `dfs-flow #16`）

> 许可边界：`charmbracelet/crush` 为 `NOASSERTION`（FSL），**仅借鉴交互设计理念，绝不复制源码**；底层库 `github.com/charmbracelet/x/conpty@v0.2.0` 与 `github.com/egoist/mygo@v1.0.0-beta.19` 均为 MIT。

| 维度 | Crush v1.0.0 | `dfs-flow #16` 设计 |
| --- | --- | --- |
| 输入归属互斥 | Agent 驱动期面板只读；`Ctrl+T` 切换归属 | 状态机 `running_agent` ↔ `awaiting_human` ↔ `human_active` ↔ `resumed_agent`；人接管期 Agent 写入返回 `ErrInputOwnedByHuman`，Agent 控制期 UI 键盘只读 |
| 凭据与秘密边界 | 鼓励在终端内输密码/2FA 并回传转录 | **严禁凭据进入 Agent 上下文、日志或回放**；UI 显式提示“不用于密码/验证码/Token，请走外部登录”；人工击键原文绝不记入 Agent 可见输出 |
| 进程树回收 | 依赖终端关闭信号 | Windows 强制 `CREATE_SUSPENDED` 挂起启动并绑定 `internal/proc` Job Object（`KILL_ON_JOB_CLOSE`），杜绝孙进程逃逸 |
| 等待人工 vs 卡死 | 工具层 `wait_seconds` 轮询 | 扩展 `proc.Monitor`：`PauseIdle`/`ResumeIdle` 暂停空闲卡死检测，独立走有界 `HumanWaitTimeout` + `CeilingTimeout` + 显式取消 |

## 3. 五层架构落点

| 层级 | 文件 | 职责边界 |
| --- | --- | --- |
| **L0 `internal/workflow`** | `interactive_terminal.go` | 纯零 I/O 值类型：`TerminalInputOwner`、`InteractiveTerminalPhase`、`InteractiveTerminalSnapshot`、`IsInteractiveTerminalFinal`、`CloneInteractiveTerminalSnapshot` |
| **L1 `internal/proc`** | `pty.go`、`pty_windows.go`、`pty_other.go`、`monitor.go`、`proc.go` | `x/conpty@v0.2.0` + `CREATE_SUSPENDED` + Job Object 托管；`FaultHumanWaitTimeout`、`ErrHumanWaitTimeout`、`Monitor.PauseIdle/ResumeIdle`；非 Windows 返回 `ErrPTYUnsupported` |
| **L2 `internal/app`** | `interactive_terminal.go`（接入 `Service.CloseSessions`） | 显式启动校验、常驻 drain + 64KB 环形回放缓冲、输入归属互斥锁、非杀进程 `InteractiveViewerConn`、有界人工等待超时与显式取消、不记录人工击键原文 |
| **L3 `desktop-native/internal/controller` + `cmd`** | `ports.go`、`interactive_terminal_ctrl.go`、`wire_terminal_pane.go`、`wire_interactive_term.go` | `InteractiveTerminalBackend` 端口与薄透传；经 MyGo `Options.Conn` 挂载 Ghostty 视图；状态订阅经 `w.post` 投递；关闭标签仅解绑 viewer |
| **L4 `desktop-native/internal/views`** | `state_terminal.go`、`terminal_drawer.go`、`terminal_interactive_bar.go` | 渲染任务/Worktree/等待原因/输入归属徽章、接管/交回/中止按钮与非凭据安全提示；无头单测零 DLL/网络依赖 |

## 4. Windows ConPTY 四个硬坑与防护

1. **64KB 匿名管道写阻塞死锁**：L2 独立 goroutine 持续 drain ConPTY 输出并写入 64KB 环形缓冲，UI 未挂载或切标签绝不阻塞子进程。
2. **僵尸 `conhost.exe` 与孙进程逃逸**：取消/超时/正常退出时严格按 `TerminateJobObject`（或进程退出）→ `waitTreeExit` → `ConPty.Close()` → 关句柄顺序收口。
3. **`mygo/plugins/terminal` 关闭语义陷阱**：`terminal.Close()` 会调用 `Conn.Close()`，故 L2 提供的 `attachConn.Close()` **只解绑 UI 观察者，绝不杀死后台 ConPTY 进程**；且 `attachConn.Write()` 仅在 `Owner == human` 时透传按键。
4. **窗口尺寸同步**：`attachConn` 实现 `Resize(cols, rows int) error`，随抽屉拖拽实时同步至 `ConPty.Resize`。

## 5. 最小验收证明（非敏感 Windows Go 夹具）

1. **同进程与单次启动**：夹具仅在启动时输出一次 `STARTUP_TOKEN=<id> PID=<pid>` 与 `STEP1_DONE`；交回 Agent 后继续完成 `STEP2_DONE`，验证 `PID` 未变且 `STARTUP_COUNT=1`。
2. **输入归属双向互斥**：`human_active` 期 Agent 写返回 `ErrInputOwnedByHuman`；`running_agent` 期 UI viewer 写被阻断。
3. **等待区分与有界取消**：停在提示处超过 `IdleTimeout` 不误判卡死；超过 `HumanWaitTimeout` 返回 `timed_out` 并回收进程树；显式取消返回 `cancelled`，**绝不误报退出码 0**。
4. **秘密边界与非交互基线**：`AgentVisibleOutput` 不含人工击键原文；`dfs-cli run`、Stop 与 CI 保持完全非交互。
