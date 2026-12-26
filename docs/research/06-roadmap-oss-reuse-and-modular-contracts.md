# 06 · Issue #21 演进路线、OSS 复用核查与模块化契约审计

> 基准日期：`2026-12-22` | 证据等级：Tier A（本机 `go list -m -json` / 仓内源码 / GitHub API / 事故日志实查）/ Tier B（Issue #21 及其子 Issue 契约）。
>
> **使用原则**：后续进入 `FLOW-A1`–`FLOW-D2` 任意子 Issue 的 SPEC / Plan 前，先查本文与 [docs/architecture.md](../architecture.md)，**仅对版本升级或未覆盖的新盲区做增量核查，严禁重复调研**。

## 1. Issue #21 演进波次与共享契约依赖（`2026-12-22`）

| 波次 | 子 Issue | 核心目标与依赖 | 共享契约归属 |
| --- | --- | --- | --- |
| **Wave 0** | 总纲 [#21](https://github.com/ROM4n2/defensive-flow/issues/21) | 合并 PR #13（`63d92964`）后立项 `ADR-0013` + `architecture.md` + `FLOW-A1` SPEC | 统一 `Tributary` 状态/规约/检查点/事件骨架 |
| **Wave 1（P0）** | **FLOW-A1 / [#10](https://github.com/ROM4n2/defensive-flow/issues/10)** | 版本化验收规约 + 独立 Checkout 逐条证据表 + 同 `(SHA, SpecVersion)` 复用 + 人工闸门 | `AcceptanceSpec`、`AcceptanceEvidenceTable` |
| **Wave 2A（P1）** | **FLOW-B1 / [#14](https://github.com/ROM4n2/defensive-flow/issues/14)** + **FLOW-B3 / [#17](https://github.com/ROM4n2/defensive-flow/issues/17)** | 版本化检查点与中断后只读归属核对（历史样本 CI 回归后再做跨 Agent 摘要交接）；权威快照 + `state_version` + 生命周期事件归一化 + 重开恢复 | `SchemaVersion`（严拒未知版本）、`AttemptID`、`StateVersion` |
| **Wave 2B（P1，可并行）** | **FLOW-B2 / [#18](https://github.com/ROM4n2/defensive-flow/issues/18)** | 单平台单执行器严格权限守卫、守卫未知拒启、凭据隔离、Reviewer 强制只读 | 独立 Worktree，遵守 CLI #48 隔离诚实边界 |
| **Wave 3（P2 · 2026-12-26 调整）** | **D1 [#19](https://github.com/ROM4n2/defensive-flow/issues/19)（前置）**；C1 [#11](https://github.com/ROM4n2/defensive-flow/issues/11) / [#26]（UI 待 #19）；C3 [#12](https://github.com/ROM4n2/defensive-flow/issues/12) / C4 [#15](https://github.com/ROM4n2/defensive-flow/issues/15)（可独立并行）；C2 [#16](https://github.com/ROM4n2/defensive-flow/issues/16)（有真实卡点才做） | Wails 真任务闭环基线 + 独立 worktree MyGo 原生原型选型（见 [07-mygo-native-ui-feasibility.md](07-mygo-native-ui-feasibility.md)）；其余项复用 A1/B3（C4 另需 B2）契约 | 独立选型分支不改主线；`#11/#26` UI 实现待 `#19` 结论 |
| **Wave 4（P3，条件触发）** | **D2 [#20](https://github.com/ROM4n2/defensive-flow/issues/20)** | Android 伴侣只读/审批（D1 非 D2 硬依赖，暂不立项） | 待业务闭环稳定后按条件触发 |

## 2. 仓内可复用资产清单（Tier A，`2026-12-22` 源码核验）

| 适用任务 | 仓内资产与精确位置 | 可直接复用能力 | 当前缺口 |
| --- | --- | --- | --- |
| **A1 (#10)** | [internal/workspace/types.go](../../internal/workspace/types.go#L65-L74) | `Session.Checkout`（独立分离检出）与 `Session.CheckClean`（前后洁净度校验） | `tributary_exec.go:415` 当前原地跑 `BuilderDir()`，未接通独立 Checkout |
| **A1 (#10)** | [internal/verifier/command.go](../../internal/verifier/command.go) | 显式 argv 执行、超时、洁净度漂移检测与 `result.json` 复读校验 | 缺少 `CriterionChecker` 注册表与 `artifact` 检查器 |
| **A1 (#10)** | [internal/evidence/evidence.go](../../internal/evidence/evidence.go) | `WriteCanonicalJSON`（排他写 + fsync）、`DecodeCanonical`、`Sum`（SHA-256） | 缺少版本化规约与逐条证据表存储（`acceptance_store.go`） |
| **B1 (#14)** | [internal/app/fsutil.go](../../internal/app/fsutil.go) | `writeAtomicJSON`（含 Windows 瞬态 rename 重试）与 `readRegularFile` | `tributary.go:216` 将未知/0 版本默认补 `1`，不会拒绝未知未来版本 |
| **B2 (#18)** | [internal/executor/policy.go](../../internal/executor/policy.go)、[internal/executor/acp_containment.go](../../internal/executor/acp_containment.go) | `isPathAllowed`（防 `..`/悬空 symlink/`.git`）、`evaluatePermission`（Fail-Closed）、`openCodeReadOnlyConfigJSON` | 缺少统一严格模式预检与工具子进程凭据剥离 |
| **B2 (#18)** | [internal/proc/proc_windows.go](../../internal/proc/proc_windows.go) | 挂起启动 + Job Object `KILL_ON_JOB_CLOSE` 进程树回收 | 仅进程树回收，**不等于硬内存沙箱** |
| **B3 (#17)** | [internal/executor/stream.go](../../internal/executor/stream.go)、[internal/app/session.go](../../internal/app/session.go) | `StreamEvent`、`SessionDeltaEvent`、Wails v3 事件推送 | 缺少 `state_version` 单调序号与快照-增量缺口重同步 |
| **C1 (#11)** | [desktop/frontend/node_modules/@git-diff-view/react/index.d.ts](../../desktop/frontend/node_modules/@git-diff-view/react/index.d.ts#L1225-L1271) | **已内置 `DiffViewWithMultiSelect`**（`enableMultiSelect`、`onMultiSelectComplete`、`diffViewAddWidget`、`renderWidgetLine`） | 未接入业务草稿引用（**0 新依赖**即可落地 C1） |

## 3. 外部 OSS 复用前置核查表（Tier A，`2026-12-22` 实测）

| 目标任务 | 候选库与版本 | 许可证 | 传递依赖与 `.mod` 核查结果 | 决策 |
| --- | --- | --- | --- | --- |
| **A1 (#10)** 产物 `**` 递归 glob | `github.com/bmatcuk/doublestar/v4@v4.10.7` | MIT | `go 1.16`，**0 传递依赖**（弥补 stdlib `filepath.Match` 不支持 `**` 的缺口） | **已批准，于 A1 `dfs-exec` 阶段引入 `go.mod`** |
| **B1 (#14)** 跨进程文件锁（可选） | `github.com/gofrs/flock@v0.13.2` | BSD-3-Clause | `go 1.26.0`，运行时仅依赖仓内已有的 `golang.org/x/sys`（`testify`/`yaml` 仅测试用） | 备选 L2，仅当纯目录锁无法满足时引入 |
| **C2 (#16)** Windows ConPTY（条件触发） | `github.com/charmbracelet/x/conpty@v0.2.0` | MIT | `go 1.24.0`，仅依赖仓内已有的 `golang.org/x/sys` | 备选 L2，优于停留在 2024 年的 `UserExistsError/conpty@v0.1.4`；**P0/P1 不引入** |
| **C1 (#11)** Diff 行选与引用 Widget | `@git-diff-view/react@0.1.8`（已安装） | MIT | 见 `desktop/frontend/package.json` | **直接复用，0 新依赖** |
| **C3 (#12)** 阶段耗时统计 | Go 标准库 `time.Now()` 单调时钟 | — | 零依赖 | **直接复用，0 新依赖** |

## 4. 明确不引入清单（Issue #21 非目标红线）

依据 Issue #21 及其子 Issue（`#10`、`#12`、`#14`、`#17`、`#18`、`#19`、`#20`）约定，当前阶段明确**不引入**：

- `harness9` SDK、`AG-UI` SDK、`A2A` 协议执行器（仅借鉴其设计语义，不接 SDK）
- `jillclimb` 运行时、`AgentMemory` 服务与向量数据库、`openai-go` SDK、`localdive`
- 形式证明器（A1 仅预留只读 `formal_proof` 类型枚举，测试通过绝不得标注为「形式证明」）
- 自研跨平台 OS 沙箱、凭据代理、公网中继、通用多终端平台
- 根模块引入 MyGo（`#19` 仅在条件触发后以独立 Windows 小样评估）

## 5. 隔离边界实证教训：`ROM4n2/defensive-cli#48`（Tier A，`2026-12-22`）

- **事实定位**：[ROM4n2/defensive-cli#48](https://github.com/ROM4n2/defensive-cli/issues/48)（`2026-12-22` 事故记录）。一个解析 14 个微型 `.py` 样本的 `gotreesitter v0.59.0` 候选实验将提交内存推高至 **54.9–63.0 GB**，在 Win11 自动管理页文件下引发外壳崩溃与蓝屏 `0x3B`；**尝试使用 Windows Job Object 设 1.2 GB 上限隔离未生效**。
- **对 `dfs-flow` B2 (`#18`) 的硬约束**：
  1. Git Worktree ≠ OS 沙箱；Windows Job Object（`internal/proc/proc_windows.go`）只保证进程树回收，**绝不宣称其等于硬内存/资源隔离**。
  2. 严格模式必须验证守卫真实生效；守卫缺失、不支持或初始化失败时拒绝启动，严禁静默降级至无守卫模式。
  3. 危险或未知外部二进制实验必须在已验证硬内存边界的 VM 或 `WSL --memory` 中运行，并配合硬超时与内存看门狗。
  4. 未完成真机阻断验证的平台一律不标称支持严格模式。

## 6. 代码体积审计基线（`2026-12-22` 实测）

当前体积前 4 位的生产源码文件为（已登记至 [docs/architecture.md](../architecture.md#4-反上帝文件行数预算与监控清单2026-12-22-实测) 监控清单）：

- `internal/app/tributary_exec.go`：`708` 行
- `internal/app/session.go`：`667` 行
- `desktop/frontend/src/components/CoordinatorChat.tsx`：`654` 行
- `desktop/frontend/src/App.tsx`：`464` 行

**演进原则**：A1/B1/B2/B3 全部以职责单一的新模块与独立 hook 接入，原有大文件仅保留极薄委托调用。
