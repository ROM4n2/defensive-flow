# Design Specification: FLOW-D1（Issue #19）Wails 闭环基线与 MyGo 原生 UI 原型选型实验

**Date**: 2026-12-26 | **Status**: APPROVED | **Classification**: Bounded Feasibility Investigation & Dual-Track Experiment Contract（非迁移 ADR） | **Target Path**: `docs/specs/2026-12-26-flow-d1-mygo-prototype-and-wails-baseline-design.md` | **Issues**: [#19](https://github.com/ROM4n2/defensive-flow/issues/19), [#21](https://github.com/ROM4n2/defensive-flow/issues/21) | **Research**: [07-mygo-native-ui-feasibility.md](../research/07-mygo-native-ui-feasibility.md) | **Charter**: [docs/architecture.md](../architecture.md)

---

## 1. Problem Statement & User Value

- **Why build this**: Wave 0–2 已完成后端权威快照、独立验收规约、严格权限守卫、可移植交接与测试提速（PR `#28`–`#32`）。在投入 `#11`（Diff/证据引用到草稿）和 `#26`（Agent 就绪/能力/配置来源诊断）的桌面 UI 实现前，必须先用低成本同机实验确认桌面技术路线：继续维护 Wails v3 + React 19（WebView2 + 17 个 npm 依赖 + TS 状态镜像），还是在无补丁前提下分阶段迁往纯 Go 的 MyGo 原生 GPU UI。
- **Target Scenario & Persona**: 在 Windows 11/10 上日常使用 `dfs-flow` 编排多 Agent 并行支流的个人开发者，高频操作包括阅读流式 Markdown 回复、审阅多文件 Git Diff、查看万行级构建/验收日志、输入中文指令与粘贴片段、以及确认人工审批闸门。
- **Cost of Doing Nothing / Blindly Migrating**:
  - 不做选型直接做 `#11`/`#26` UI：若后续迁移，需要写两遍界面。
  - 盲目直接迁移 MyGo：可能踩中上游 beta 缺陷、中文 IME/OLE 粘贴回归，或被迫像 Alma 一样长期维护数 MB 的框架补丁（`mygo.patch`）。

## 2. Dual-Lens Trade-Off Matrix

| 方案 | 复杂度 | 维护/运行成本 | YAGNI 与 beta 风险 | 结论 |
| --- | --- | --- | --- | --- |
| **A. 维持现状（Wails v3 + React 19）** | 低（零新增技术栈） | 保留 WebView2 子进程内存、17 个 npm 依赖与 TS 手写镜像 | 低（但错失验证原生 Go UI 净收益的机会） | 作为线 1 基线对照 |
| **B. 双轨并行选型（Wails 闭环基线 + 独立 `exp/mygo-proto` worktree 原型 + 硬 Go/No-Go 决策门）** | 中（一次性实验模块，完全可逆） | 零主线侵入、零根 `go.mod` 变更；用同机同数据量化净收益 | 可控（不达标即停，删除 worktree 零残留） | **-> Recommended（本 SPEC 锁定方案）** |
| **C. 直接全量重写 / 长期维护双正式 GUI** | 高 | 极高（双重修复、状态契约分叉） | 极高（违反 `#19`/`#21` 红线） | 明确拒绝 |

### User Journey（实验价值闭环 `<= 3` 步）
1. **跑通 Wails 基线**：在当前生产入口用共享合成夹具完成端到端任务闭环与性能采样，得出基线事实。
2. **跑通 MyGo 原型**：在 `.worktrees/exp-mygo-proto` 独立分支上用同一份共享夹具渲染 4 个核心视图并完成 Windows IME/DPI/打包检查与同机采样。
3. **执行决策门**：对照原始量化数据与阻断项清单做出 `Go`（进入 `ADR-0014` 逐页迁移规划）或 `No-Go`（保留 Wails 并归档阻塞证据）结论。

## 3. Architecture, Isolation & Dual-Track Contract

### 3.1 六点模块化核查（`docs/architecture.md` §6）
1. **DAG 与叶子正交**：MyGo 原型位于 L3 入口层，仅直接调用 L2 `internal/app` 与 L0 `internal/workflow`，禁止穿透导入任何 L1 叶子包（`proc`/`workspace`/`executor`/`verifier`/`evidence`）。
2. **反上帝文件预算**：原型代码按页面拆分至 `experiments/mygo-proto/` 下内聚文件，单个 Go 文件控制 `<= 450` 行；不修改监控清单中的任何主线文件（`tributary_exec.go`、`session.go`、`CoordinatorChat.tsx`、`App.tsx`）。
3. **扩展插槽复用**：仅复用现有 `internal/app` 公共服务与 `SubscribeStateEvents` / `GetSessionSnapshot` 权威事件接口，不新增工作流引擎或并行状态机。
4. **业务逻辑解耦**：UI 仅做权威状态只读投影与指令转发，绝不自算验收通过、`gate_eligible` 或重派资格。
5. **渐进式披露**：默认视图保持简洁（L0 河道状态汇总 → L1 展开任务/Diff/证据列表 → L2 深钻单条日志或 Hunk 详情）。
6. **开源复用前置门禁**：已完成 [07-mygo-native-ui-feasibility.md](../research/07-mygo-native-ui-feasibility.md) 核查；原型直接复用 `ui/editor.DiffView`、`ui/markdown.Stream` 与 `ui.NewTester`，零额外第三方渲染库。

### 3.2 线 1：现有 Wails 生产入口闭环验收
- **运行对象**：`main` 上未修改的 `desktop/` 生产入口（发布构建）。
- **Stage 1A（默认，零付费模型消耗）**：使用临时合成 Git 仓库 + 确定性模拟/脚本化执行器走通完整业务链：`CreateSession -> 派工支流 -> 可移植交接预览与确认 -> 产出候选 SHA -> A1 独立检出 Verifier -> 人工汇流闸门（不自动合并）`，并在验收中/待人工节点执行**关闭重开桌面端**，核验权威快照恢复且无重复派工。
- **Stage 1B（可选，须用户单独明确授权）**：1 条小型真实模型需求端到端实测；未获授权前严禁触发付费模型请求。
- **采集记录**：独立验收通过/错放计数、人工介入次数（不含正常规约确认与最终合并决策）、重派次数、各阶段耗时、交互痛点清单，以及与线 2 **完全同一份合成夹具**下的 Windows 资源/性能基线数据（见 §3.4）。

### 3.3 线 2：独立分支/Worktree 的 MyGo 原生原型
- **隔离位置**：git 分支 `exp/mygo-proto`，检出至 `.worktrees/exp-mygo-proto`（已被 `.git/info/exclude` 忽略）。
- **独立 Go 模块**：`experiments/mygo-proto/go.mod`：
  - `go 1.27.3`（本机实测 `go1.27.4 windows/amd64`；用户已于 `2026-12-26` 预批准后续在 `#19` 判定 `Go -> ADR-0014` 时将全仓最低 Go 版本升至 `1.27`，本选型阶段 `main` 的 `go.mod` / `desktop/go.mod` 暂保持 `go 1.26.0`，避免无结论前改动根锁文件与触发 `ci.yml` 的 `go-version-file` 升级）；
  - `require github.com/egoist/mygo v1.0.0-beta.16`（固定版本，Zero-Patch Gate 严禁 `replace` 指向魔改副本）；
  - `replace github.com/ROM4n2/defensive-flow => ../..`（仅存在于实验子模块，绝不触碰根 `go.mod` 与 [internal/arch_test.go](../../internal/arch_test.go)）。
- **安全边界**：不接入真实执行器、不修改外部 Agent 全局配置、不改变核心工作流或持久化结构。
- **4 个必选对照视图与语义面**（消费 §3.4 同一份脱敏/合成数据集）：
  1. **任务列表与待办队列**：展示会话、`TributarySnapshot` 阶段、当前 `candidate_sha`、A1 验收 L0 汇总与 `PendingAction` 待人工项；严守 `ExecutorExited != AcceptancePassed`。
  2. **流式聊天 Markdown**：基于 `ui/markdown.Stream` 分块增量喂入，覆盖中文混排与全角强调、未闭合代码块/粗体/链接、表格、语法高亮、代码块内置 `CopyButton`、跨块选区与 `Copy as Markdown`（`Shift+Ctrl+C`）。
  3. **多文件 Git Diff 查看器**：基于 `ui/editor.DiffView`（`ParsePatch` + `SetPatchFiles`/`SetPatch`），覆盖新增/删除/改名文件、`DiffSplit` ⇄ `DiffUnified` 切换（经 `ui.Dynamic` 重挂载）、候选 SHA 归属徽章、`>= 2,000` 行大补丁、行选区与复制反馈；规避并验证上游 `#2863`/`#3260` 行为。
  4. **长验证日志与权威快照审批模拟器**：渲染 `>= 10,000` 行日志并支持滚动与选区复制；模拟回放重复/乱序/跳号（缺口）`state_version`、旧 `attempt_id` 迟到事件、候选 SHA 变更作废旧审批、以及断开重连只读重同步（零重复派工）。
- **Windows 日常可用性与打包核查项**：
  - 中文 IME 组合态输入、候选窗跟随、中途切换焦点/点击提交、取消组合态及 OLE 剪贴板粘贴（专项回归 Alma `9506da8` 同类问题）；
  - 键盘导航（`Tab`/方向键/快捷键）、焦点稳定、选区与复制反馈；
  - Windows `100%` 与 `150%` DPI 清晰度与布局裁切检查（留心上游 `#4234` 跨屏缩放风险）；
  - 重点排查上游已知风险在真实场景是否复现：`#1471`（长富文本回收丢选区）、`#4401`（`Options.Code` 信号告警）、`#4487`（`TabPanel` 嵌 `ui.Row` 闪退）、`#4386`（触控板待机后停摆）、`#4598`（大文件加载耗时）；
  - 纯 Go 打包：`CGO_ENABLED=0 go tool mygo build` 产出独立 Windows `.exe`（并单独记录是否启用/跳过 NSIS 安装器 `-skip-installer`）；
  - 无窗口回归测试：`ui.NewTester` 覆盖核心交互、状态不变量与 `len(tt.Untracked()) == 0`。

### 3.4 共享合成夹具与同机量测协议
- **确定性共享夹具**（双轨字节级一致，不含任何真实源码或秘密）：
  - **多文件 Git Diff 夹具**：包含新增文件、删除文件、改名文件、以及单文件 `>= 2,000` 行混合增删改 hunk 的 unified patch 与对应 `old/new` 文本；
  - **流式 Markdown 夹具**：含中文正文、`*`/`**` 紧邻全角标点、未闭合围栏代码块、Markdown 表格、引用块及分块到达时序脚本；
  - **长日志夹具**：`>= 10,000` 行构建/测试日志（含长行与 ANSI/普通失败锚点）；
  - **快照与事件异常序列（Golden Delta Vectors）**：覆盖 `version <= local`（丢弃）、`version == local + 1`（应用）、`version > local + 1`（重同步）、旧 `attempt_id`（忽略）、候选 SHA 变更（旧审批失效）与 `exited`（不置通过）。
- **同机量测协议（同一台 Windows 主机、同等发布构建）**：
  - 每项计时与内存指标至少重复 `N = 5` 次，保留原始 JSON/CSV（落盘至 `.dfs/dogfood/issue-19/`，已被 `.git/info/exclude` 忽略），报告中位数与 min–max 区间；
  - 指标清单：① 冷启动至首帧可操作耗时；② 空闲与加载大夹具后的**进程树总内存**（Private Working Set 与 Commit，Wails 须汇总主进程 + 全部 `msedgewebview2.exe` 子进程）；③ 大 Diff/长日志滚动响应与复制反馈；④ 首次与二次增量构建耗时；⑤ 依赖数量与维护面对比；
  - **反误导约束**：记录可执行文件体积供参考，但**绝不把应用体积等价于运行性能**。

## 4. Edge Cases, Resilience & Four Known Defect Classes Pre-Check

1. **Error-classification width（错误分类宽度）**：原型与闭环验收中发生的任何失败，须明确归类为 `framework_defect`（MyGo 本身缺陷，附最小复现与上游 Issue 查重）、`prototype_bug`（原型实现问题）或 `env_gap`（本机环境限制），保留原始错误输出与退出码，禁止吞错或仅记状态码。
2. **Cancelled-context teardown（取消路径清理）**：窗口关闭或实验退出时，使用独立非取消收尾逻辑解除 `SubscribeStateEvents` 订阅并停止合成流喂入 goroutine，严禁在后台 goroutine 直接读写 MyGo 信号（遵守 `beta.16` `#4496` 主线程约束）。
3. **Progress semantics（进度语义）**：实验计数器、流式进度、日志行数、`state_version` 与验收 `passed/total` 一律展示绝对权威值，不使用本地累加值，确保重连/重开后读数准确。
4. **One rule, two implementations（同一规则双实现）**：当前 `applyStateDelta` 完整调和逻辑位于 TS（[snapshotReconciler.ts](../../desktop/frontend/src/hooks/snapshotReconciler.ts#L31-L97)），Go L0 仅具基础比较函数（[internal/workflow/snapshot.go](../../internal/workflow/snapshot.go#L168-L189)）。本实验通过同一组 Golden Delta Vectors 同时验证线 1（TS）与线 2（Go）行为一致；若决策门判定 `Go` 并启动 `ADR-0014`，第一项重构即为将完整 `ApplyStateDelta` 收敛至 L0 `internal/workflow` 单一真源。

## 5. Hard Go / No-Go Decision Gate & Verification Strategy

### 5.1 立即判定 No-Go 条件（触发任意 1 条即保留 Wails，记录阻塞点与停止条件）
1. 违反 **Zero-Patch Gate**：Windows 核心功能（渲染、Diff、Markdown、IME、粘贴或打包）必须依赖 fork 或给 `egoist/mygo` 打源码补丁才能可用。
2. 中文 IME 输入/候选窗/提交/粘贴、键盘焦点导航、选区复制或 `100%/150%` DPI 存在阻断日常使用的缺陷。
3. 多文件 patch 渲染、未闭合流式 Markdown、或权威快照/审批不变量出现无法绕开的崩溃或错误语义。
4. `CGO_ENABLED=0` Windows 发布构建失败，或同机实测相对 Wails 在冷启动、进程树内存与维护成本上无显著净收益。

### 5.2 判定 Go 条件（必须同时满足，才另立 `ADR-0014` 与逐页迁移 `SPEC/PLAN`）
1. 严格零 MyGo 补丁（`v1.0.0-beta.16` 原版可用）。
2. 同机同数据发布构建实测呈现可复核的显著净收益，原始数据留档完整。
3. 4 个对照视图、Windows IME/键盘/DPI/打包核查及全部快照/审批不变量均通过（`ui.NewTester` + 真实 Windows 窗口）。
4. 具备明确的 beta 变更隔离方案（固定版本 + 无窗口回归测试覆盖升级兼容）。
5. **退场约束**：即使判定 Go，也须待新入口通过全部原有验收后才移除 Wails/React，**禁止长期维护两套正式 GUI**。

### 5.3 上游缺陷处理约定
遇真实 MyGo 框架缺陷时，先编写最小合成复现并在 `egoist/mygo` 搜索开放/已关闭 Issue 核查重复；如需向外提交 Issue 或 PR，必须先向用户申请明确审批。

## 6. Fog of War & Out of Scope

- **Fog of War（待实测揭盲，禁止臆测）**：
  - 本机 Wails（含 WebView2 子进程树）与 MyGo（D3D11）的真实冷启动、内存与构建耗时差值；
  - `v1.0.0-beta.16` 在无补丁状态下是否已彻底覆盖 Alma `9506da8` 所修的 Windows IME/OLE 粘贴场景；
  - `ui/editor/patch.go` 的具体导出方法签名及大补丁（`>= 2,000` 行）在 Windows D3D11 下的滚动帧率；
  - `#19` 选型报告完成后，是保持 Wails 做 `#11`/`#26` UI，还是立项 `ADR-0014` 分页迁往 MyGo。
- **Explicit Non-Goals（明确非目标）**：
  - 不在 `main` 根模块或 `desktop/go.mod` 引入 MyGo，不升级主线 Go 版本；
  - 不在本轮全量迁移正式 UI 或提前删除 Wails/React；
  - 不接入真实付费模型执行器（Stage 1B 需单独授权）、不重写后端编排层或独立验收流程；
  - 不涵盖 macOS/Linux 跨平台验收、Android 伴侣（`#20`）或交互终端接管（`#16`）。

## Self-Review Checklist
- [x] Zero `TODO` / `TBD` placeholders
- [x] Ladder of Reuse verified（复用 `internal/app`、`internal/workflow`、`ui/editor.DiffView`、`ui/markdown.Stream`、`ui.NewTester`）
- [x] Four Known Defect Classes addressed（见 §4）
- [x] Six-Point Modularity Checklist addressed（见 §3.1）
- [x] Zero-Patch Gate 与独立分支/worktree 隔离边界清晰锁定
