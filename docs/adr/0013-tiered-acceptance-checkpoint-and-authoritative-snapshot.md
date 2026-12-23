---
title: "ADR-0013: 统一支流状态契约、分级逐条验收证据、版本化检查点与五层模块化红线"
date: 2026-12-22
status: accepted
decision-makers: ROM4n2
---

# ADR-0013：统一支流状态契约、分级逐条验收证据、版本化检查点与五层模块化红线

> **演进关系**：本 ADR 延续并扩展 [ADR 0002](0002-git-verification.md)、[ADR 0009](0009-project-first-workbench-extensions-and-pragmatic-deps.md)、[ADR 0011](0011-river-flow-parallel-tributaries-and-confluence.md) 与 [ADR 0012](0012-coordinator-containment-ephemeral-mcp-and-working-tree-diff.md)，坚持单轨河道并行支流模型，**不恢复 M6 已退场的旧线性双轨流水线**。分层与接口归属见 [docs/architecture.md](../architecture.md)，OSS 复用与实证核查见 [06-roadmap-oss-reuse-and-modular-contracts.md](../research/06-roadmap-oss-reuse-and-modular-contracts.md)。

## 1. 背景与问题陈述

PR #13 已合并至 `main`（`63d92964`），正式确立了「主河道只读协调 + 临时 MCP 派工 + 并行隔离支流 + Working-Tree Diff」底座。但按 [Issue #21](https://github.com/ROM4n2/defensive-flow/issues/21) 演进路线迈向可信交付时，存在三类结构性缺口：

1. **支流验证仍停留在原地布尔值**：[tributary_exec.go](../../internal/app/tributary_exec.go#L415-L430) 当前在 `wsSess.BuilderDir()` 原地执行单条命令并落 `VerifyPassed` 布尔值，尚未接通仓内已有的独立干净检出（`workspace.Session.Checkout`）与逐条规约/证据表；「仓库测试全绿」无法证明任务的必需产物与人工检查项已满足。
2. **版本化契约与跨波次状态未统一**：[tributary.go](../../internal/app/tributary.go#L216-L218) 缺失 `state_version` 与 `attempt_id`，且在 `SchemaVersion == 0` 时默认补 `1` 而**不拒绝未知未来 schema 版本**。若 `FLOW-A1 (#10)`、`FLOW-B1 (#14)`、`FLOW-B3 (#17)` 各自演进局部字段，将导致中途破坏性返工与审批/候选归属漂移。
3. **核心文件体积逼近膨胀线**：`tributary_exec.go`（708 行）、`session.go`（667 行）、`CoordinatorChat.tsx`（654 行）、`App.tsx`（464 行）已进入 [docs/architecture.md](../architecture.md#4-反上帝文件行数预算与监控清单2026-12-22-实测) 监控清单；若不先立分层与反上帝文件红线，后续多波次需求极易堆成耦合上帝文件。

## 2. 决策驱动因素

- **单一权威状态与审批契约**：A1、B1、B3 围绕同一 `Tributary` 状态、版本与候选/尝试归属契约演进，绝不各自维护两套状态机。
- **五层单向依赖与反上帝文件**：严格按 L0–L4 分层、L1 叶子包正交解耦、新功能走扩展插槽与独立文件/Hook。
- **渐进式披露**：日常快通道保持极简无打扰；可信交付按 `L0 汇总徽章 → L1 逐条清单 → L2 日志/产物详情` 逐层展开。
- **务实开源复用（ADR-0009）**：优先复用仓内资产与标准库，仅在真实缺口处引入 MIT/BSD 轻量无冗余依赖，严守 Issue #21 非目标红线。
- **诚实安全边界与人工闸门**：保留人工闸门且绝不自动合并；遵守 [CLI #48](https://github.com/ROM4n2/defensive-cli/issues/48) 教训，不将进程回收或 worktree 夸大为硬资源沙箱。

## 3. 备选方案

### 3.1 立项文档与契约冻结粒度

- **Option A（采纳）：1 份跨波次共享契约 `ADR-0013` + 按波次逐份落 SPEC**
  - **优点**：一次性锁死 A1/B1/B3 共享的数据骨架与五层模块化边界，避免中途推翻 schema；同时把依赖实测结果的 P2/P3 留待后续，遵循 YAGNI。
  - **缺点**：每进入新波次前需补写该波次的独立 SPEC 与 `dfs-plan`，增加少量文档节奏成本。
- **Option B（否决）：一次性写完 P0–P2 全部 8 个子 Issue 的完整 SPEC**
  - **优点**：理论上一览无余。
  - **缺点**：P2（`C2`/`C3`/`C4`）高度依赖 A1/B2/B3 的真实运行与观测数据，提前写死必然失真并造成大面积返工。
- **Option C（否决）：不写总契约 ADR，按子 Issue 各自演进 schema**
  - **优点**：首轮文档最短。
  - **缺点**：A1/B1/B3 对候选归属、版本号与未知版本拒绝策略容易各写一套，触发重复迁移与状态冲突。

### 3.2 `FLOW-A1 / #10` 融入河道支流模型的方式

- **Option A（采纳）：快通道 + 可验证交付双态共存于 `Tributary`**
  - **优点**：保留 ADR-0010/0011 日常探索与小改的零表单流畅体验；需要可信交付的支流挂载不可变版本化 `AcceptanceSpec`，经独立干净检出执行逐条验收并阻断未全满足的汇流/交付闸门。
  - **缺点**：前端与后端需清晰区分「无规约快通道」与「带规约可验证支流」，避免用户误把快通道无证据状态看成“已通过”。
- **Option B（否决）：所有支流派工前强制填写完整逐条验收规约**
  - **优点**：状态模型单一。
  - **缺点**：严重破坏日常对话式探索与一行小修体验，违背 Issue #21「按风险保持快通道」原则。

### 3.3 产物检查（`artifact`）匹配能力与依赖准入

- **Option A（采纳）：相对路径精确匹配 + `github.com/bmatcuk/doublestar/v4@v4.10.7`（MIT，0 传递依赖）支持 `**` 递归 glob**
  - **优点**：避免手写脆弱递归 glob 轮子，零传递依赖、跨 Windows/Unix 路径稳定（**仅在 A1 编码阶段 `dfs-exec` 引入 `go.mod`**）。
  - **缺点**：引入 1 个轻量直接依赖，且匹配前后仍须自检路径逃逸与符号链接。
- **Option B（否决）：仅用 Go 标准库支持精确路径匹配**
  - **优点**：根 `go.mod` 零变更。
  - **缺点**：Go `filepath.Match` 不支持 `**`，面对构建产物目录（如 `dist/**/*.js`）无法表达通用验收条件。

## 4. 决策结论

全面采纳 **3.1 Option A、3.2 Option A 与 3.3 Option A**：

1. **统一 `Tributary` 跨波次契约骨架**：
   - **Wave 1（A1 / #10）**：新增不可变版本化 `AcceptanceSpec`（`spec_version`、稳定 `criterion_id`、`command`/`artifact`/`manual` 类型、预留只读 `formal_proof` 但绝不把测试通过标为形式证明）与 `AcceptanceEvidenceTable`（绑定 `CandidateSHA + SpecVersion + SpecSHA256`）。
   - **Wave 2A（B1 / #14 + B3 / #17）**：为检查点与持久化元数据引入独立于应用版本的 `SchemaVersion`，**严格拒绝未知未来版本并保留现场**；引入 `AttemptID`、Worktree 与候选归属核对及 CI 历史样本回归；引入单调递增 `StateVersion` 服务后端权威快照与桌面离线重开只读恢复，归一化 ACP/CLI 生命周期事件。
   - **Wave 2B（B2 / #18，独立 Worktree 并行）**：严格模式启动前验证守卫真实生效（未知/失败即拒启）、工具子进程凭据剥离、Reviewer 执行边界强制只读；显式声明 **Job Object 回收 ≠ 硬内存沙箱**，危险实验须在 VM 或 `WSL --memory` 下运行。
2. **固化五层模块化宪章**：将分层图、Struct/Port 归属矩阵、扩展插槽与反上帝文件行数预算永久沉淀至 [docs/architecture.md](../architecture.md)，所有新子系统均以独立文件和窄委托接口接入。
3. **三层渐进式披露**：`L0` 河道胶囊与汇流卡紧凑摘要 → `L1` 逐条验收/证据抽屉 → `L2` 单条命令/日志/产物按需深钻。

## 5. 影响、权衡与合规护栏

- **正面影响**：
  - 消除「测试全绿但漏产物/未人工确认却放行」的错放风险。
  - A1/B1/B3 共享同一契约底座，后续波次无需返工迁移核心状态。
  - 调研结论、架构图与路线依赖全部落盘成路由索引，避免跨会话重复调研与文件膨胀。
- **负面影响与缓解**：
  - **双态支流认知风险**：带规约支流与快通道支流共存可能让用户混淆「已完成」与「验收通过」→ 缓解：历史记录与快通道支流在 UI/CLI 一律明确标注 `无验收规约 / 未验证`，绝不显示绿色“已验收通过”。
  - **glob 越界与符号链接风险**：`doublestar/v4` 仅负责路径模式匹配，不负责安全边界 → 缓解：`artifact_checker.go` 必须在匹配前后执行绝对路径/相对路径规范化、`..`、`.git` 与 `EvalSymlinks` 逃逸拦截。
- **机械合规护栏**：
  - `internal/arch_test.go`：持续守护 5 层单向依赖 DAG、`internal/proc` 唯一 `os/exec` 出口与 M6 退场护栏。
  - `internal/frontend_css_test.go`：持续守护前端根视口与 CSS 类名契约。
  - `dfs-cli run`：全量根模块、`desktop/bridge` 与卫生/体积阈值验收；B1 起增加历史检查点样本 CI 固定回归。

## 6. 四类已知缺陷前置核查（Known Defect Classes Pre-Check）

1. **错误分类宽度**：明确区分永久错误（未知 `schema_version`、规约非法、路径/符号链接逃逸、必需产物缺失、守卫不支持）与可重试故障（瞬态进程超时、临时 Git 锁），日志与 UI 透传根因，严禁笼统吞错或将永久失败伪装成可重试。
2. **取消上下文清理**：验收/支流被取消或中断时，清理独立检出 Worktree、写入最终 `cancelled`/`blocked` 证据记录与释放锁一律使用 `context.WithoutCancel(ctx)` + 有界超时。
3. **绝对进度语义**：通过/失败/未验证/待人工计数与闸门放行资格全部由当前 `(CandidateSHA, SpecVersion)` 的磁盘证据表实时派生；重开、无改动重跑或规约升版后计数恒准，旧 SHA 或旧规约永不沿用。
4. **单一真源（SSOT）**：规约校验规则仅在 `internal/workflow`；证据完整性与版本拒绝仅在 `internal/evidence`；逐条裁定仅在 `internal/verifier`；闸门资格仅在 `internal/app`。CLI 与前端 UI 仅做透传与渲染，不重复实现判定逻辑。

## 7. 参考与证据分级

- **Tier A（仓内源码与实测，`2026-12-22`）**：
  - [docs/architecture.md](../architecture.md)、[06-roadmap-oss-reuse-and-modular-contracts.md](../research/06-roadmap-oss-reuse-and-modular-contracts.md)
  - [internal/app/tributary.go](../../internal/app/tributary.go#L206-L220)、[internal/app/tributary_exec.go](../../internal/app/tributary_exec.go#L415-L430)
  - [internal/workspace/types.go](../../internal/workspace/types.go#L65-L74)、[internal/verifier/command.go](../../internal/verifier/command.go)、[internal/evidence/evidence.go](../../internal/evidence/evidence.go)
  - [ROM4n2/defensive-cli#48](https://github.com/ROM4n2/defensive-cli/issues/48)（Windows Job Object 与内存隔离实证事故）
- **Tier B（演进契约，`2026-12-22`）**：
  - [Issue #21](https://github.com/ROM4n2/defensive-flow/issues/21) 及子 Issue `#10`、`#14`、`#17`、`#18`
