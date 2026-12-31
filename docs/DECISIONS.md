# 工程决策与默认取舍指南（Decisions & Default Judgments）

> 定位：面向未来 Agent 的**技术取舍速查表**，沉淀已解决问题的默认判断与边界，避免就历史已定决策反复询问。
> 使用原则：按需查表，**不引入新审批或新流程**；具体分层、契约与细则以 [architecture.md](architecture.md) 与对应 ADR 为准，本文只记取舍结论与失效边界。
> **权限边界声明**：本文仅授予**技术方案取舍**的默认判断，**绝不扩大操作权限**——破坏性 git/fs 操作、push/merge/release、未白名单外写、修改受保护配置（`.dfs.toml`/hooks/CI）、新增/升级外部依赖或付费在线调用，仍受全局规则与宿主审批闸门约束。

**性质标记**：`[明确]` = 现行规则/ADR/机械门禁硬要求；`[稳定]` = 跨多仓多轮迭代反复验证的长期偏好；`[推断]` = 由提交/PR/Issue 行为高度一致推断，遇冲突先核证。
**范围标记**：`全 DFS` = 跨 `dfs-flow`/`dfs-cli`/`dfs-skills`/`dfs-eval`/`dfs-brain` 通用；`dfs-flow` = 本仓特定。

---

## 1. 自主决策分诊与冲突处理

| 档位 | 触发条件 | 动作 |
| --- | --- | --- |
| **直接决定并推进** | 目标清楚、风险低、命中下表默认选择且未触及例外条件与操作权限边界 | 按默认选择直接实现并跑对应验证，不在设计细节上发问 |
| **先做最小验证再定** | 证据不足、存在未复现假设、性能归因不明、外部驱动/框架行为待核实，或跨仓规则看似冲突 | 先查一手源码/既有测试，或用本地脱敏/合成夹具做最小可控探针（不改主线、不发付费请求）；拿到区分性事实后再决定或收敛成二选一 |
| **必须询问决策者** | ① 触及审批闸门（新增/升级依赖、改公开契约/门禁、破坏性操作、push/merge/release、付费实测）；② 最小验证后不同选择仍会**显著改变产品目标、安全/数据风险或长期维护成本**；③ 需豁免现行 ADR 或机械门禁 | 给出实测事实、2–3 个具象方案的取舍代价与明确推荐项，请求拍板 |

**主动舍弃（叫停）准则 `[稳定 · 全 DFS]`**：
- 实测显示瓶颈不在目标环节（如 `#12` 启动预热）、A/B 对照无净收益且成本上升（如 `#15` 额外复审）、原生工具已足够（如 `cli#43` 暂缓 LPT/DAG 调度器）、或当前仅单一实例 `N=1`（如 [ADR-0016](adr/0016-external-cli-contract-and-acl.md) 不提前做多 Provider 总线）→ **主动停止并记录结论，不继续投入**。
- 仅凭外部新闻/宣传数字/论文自报收益、缺少本地可复现痛点与独立验收定义的需求 → **只记索引、不立项、不抢排期**（`#27`、`cli#93`）。

---

## 2. 高频技术选择默认矩阵

### 2.1 架构与模块边界

| 决策场景 | 默认选择（性质 · 范围） | 例外条件 | 证据来源 |
| --- | --- | --- | --- |
| 分层与依赖方向 | **严格单向依赖 DAG + 模块化单体**；业务规则/状态裁决只留唯一真源（L0–L2），入口层/UI 仅透传渲染，叶子包正交不反向依赖；机械测试强制守护 `[明确 · 全 DFS]` | 仅当出现真实跨工具链/跨进程故障隔离需求且经 ADR 批准，才拆独立模块或服务（`brain ADR-0012`） | [ADR-0006](adr/0006-modular-architecture-and-dependency-policy.md)、[architecture.md](architecture.md) §1、`cli ADR-0002`、`eval ADR-0005` |
| 先跑通 vs 先搭重型框架/门禁 | **先用最小真实路径跑通核心闭环**，再按真实观测缺口叠加安全带与抽象；不做推测性通用框架、DAG 编排器或进程外插件宿主 `[稳定 · 全 DFS]` | 涉及资金/安全/破坏性越界或核心验收不变量时，安全边界不可后补 | [ADR-0009](adr/0009-project-first-workbench-extensions-and-pragmatic-deps.md) §3.2、[ADR-0010](adr/0010-conversational-coordinator-architecture.md)、`eval AGENTS.md` |
| 扩展新能力（执行器/检查器/面板/钩子） | 经既有**消费方小接口（1–3 方法）或声明式注册表插槽**接入；`N=1` 时保持窄端口，出现第 2 个真实实例再抽象通用接口 `[稳定 · 全 DFS]` | 新增全新扩展轴且影响主循环时先补 SPEC/ADR | [architecture.md](architecture.md) §3、[ADR-0016](adr/0016-external-cli-contract-and-acl.md) §2.4、`cli ARCHITECTURE.md` §4 |
| 跨工具边界通信（如 Flow ↔ `dfs-cli`） | **Provider 拥有版本化事实契约 + Consumer 在 L2 维护窄 ACL + 未知主版本 Fail-Closed**；低频快照用短命 JSON CLI，实时流按需用单向 NDJSON，不建常驻 daemon `[明确 · 全 DFS]` | 高频双向交互审批（如 Agent 会话）走长连接协议（ACP） | [ADR-0016](adr/0016-external-cli-contract-and-acl.md)、[ADR-0015](adr/0015-acp-first-native-agent-shell.md) |
| 主河道交互与通道选型 | **ACP 优先（长连接复用 + 原生能力驱动 UI）、CLI 候补**；零 Hook/Skill 上下文污染；桌面端坚持**纯 Go MyGo 单入口**（隔离在 `desktop-native/` L3 子模块），不回退 WebView/双 GUI `[明确 · dfs-flow]` | 批量/无人值守或无 ACP 适配器的 Agent 走 CLI；真实交互卡点走 ConPTY 通道（`#16`） | [ADR-0010](adr/0010-conversational-coordinator-architecture.md)、[ADR-0014](adr/0014-mygo-native-desktop-migration.md)、[ADR-0015](adr/0015-acp-first-native-agent-shell.md) |
| 用户体验与信息呈现 | **L0 静默极简 → L1 摘要/清单 → L2 详情深钻**渐进披露；默认不暴露内部实现概念（如运行目录/nanoUSD/多份 JSON）；CLI 非 TTY 通道零进度刷屏、仅高信号异常插队 `[稳定 · 全 DFS]` | 明确要求 `--verbose` 或交互式 TTY 时放宽实时反馈 | [architecture.md](architecture.md) §5、`cli AGENTS.md`、`eval ADR-0005`、`skills#16` |

### 2.2 依赖选型与开源复用

| 决策场景 | 默认选择（性质 · 范围） | 例外条件 | 证据来源 |
| --- | --- | --- | --- |
| 写新功能前的复用顺序 | **强制阶梯**：① 现有原生工具/SDK 内置原语（`git`、`go test`、`mygo` 组件）→ ② 标准库 → ③ 仓内既有真源（如 [architecture.md](architecture.md) §2.5）→ ④ 成熟宽松许可 OSS 库（MIT/Apache-2.0/BSD/ISC），拒绝重复造脆弱轮子 `[明确 · 全 DFS]` | 明确证实内置/开源方案存在不可绕过缺口或部署限制，方可自写并在计划注明理由 | `AGENTS.md` 三查、[ADR-0009](adr/0009-project-first-workbench-extensions-and-pragmatic-deps.md) §3.3、`cli ARCHITECTURE.md` §5、`skills#22` |
| 第三方依赖准入与隔离 | **务实分级评审，不搞零依赖教条，也拒重型框架与传递依赖爆炸**；重型/CGO/底座级依赖或 `replace` 须走 ADR/评审；GUI 依赖隔离在 `desktop-native/` 不污染根模块；外部适配工具（如 `codex-acp`）锁在项目本地目录，不改全局环境/PATH `[明确+推断 · 全 DFS]` | 严禁复制或引入 AGPL-3.0/非宽松商限源码（如 BSL-1.1 仅借鉴机制，见 `#26`）；新增/升级依赖均需经审批门禁 | [ADR-0009](adr/0009-project-first-workbench-extensions-and-pragmatic-deps.md)、[ADR-0014](adr/0014-mygo-native-desktop-migration.md)、[ADR-0015](adr/0015-acp-first-native-agent-shell.md) §2.5、`#26` |
| 上游库/框架缺陷处置 | 默认不 fork、不维护长期大补丁（`Zero-Patch` 优先）；先最小复现并查上游 Issue，优先用已有内置控件绕开 `[明确 · dfs-flow]` | 阻断核心场景且无替代方案时，可经 ADR/评审放开 `arch_test` 引入受控小补丁 | [ADR-0014](adr/0014-mygo-native-desktop-migration.md) §2、[ADR-0015](adr/0015-acp-first-native-agent-shell.md) §2.5 |
| 多模块仓依赖升级提交 | 同步更新所有关联 `go.mod` 并合并为**单条可 bisect 提交**，拒绝割裂的自动依赖 PR `[推断 · dfs-flow]` | 各子模块升级存在独立风险需分批验证时拆 PR | PR `#51` → `#52`（`2ecae23`） |

### 2.3 性能优化、并发与缓存

| 决策场景 | 默认选择（性质 · 范围） | 例外条件 | 证据来源 |
| --- | --- | --- | --- |
| 启动性能优化前 | **先测量归因（拆清准备/启动/握手/IO/执行各段），先消除冗余工作（如重复 Git spawn、冷启动、重复探测），再考虑缓存或并发**；不以语言特性或二进制体积推断性能 `[明确 · 全 DFS]` | 已知低成本显性冗余（如 `LookPath` 缓存、单飞合流）可直接修并附前后实测 | `cli AGENTS.md`、`#12`、`cli#127`、PR `#31`/`#48`、`ea159d6` |
| 缓存、短路与锁优化 | 动手前**先反向检索既有安全/E2E 回归测试**（如 `#103`/`#117`），确认不削弱失效、隔离与 fail-closed 不变量；缓存必须有界（条数/字节上限）且损坏/漂移时安全失效回退 `[明确 · 全 DFS]` | 经实测确需调整不变量时，必须单独评审并更新契约测试 | `cli AGENTS.md`、`cli ADR-0008`、`skills#16` |
| 并发与调度 | 优先复用原生并发（`go test -p/-parallel`）或**小规模有界并发**（固定 worker 上限 + 确定性顺序汇总）；严禁在无 >=20% 可测长尾收益前自造 LPT/DAG 调度器 `[稳定 · 全 DFS]` | 实测存在显著独立长尾且原生并发无法覆盖时再专项立项 | `cli ADR-0005` §3、`cli ADR-0008` §7、PR `#31` |
| 平台性能选型（如重型架构迁移） | 先在隔离分支/Worktree 做**同机等价发布构建对比（N 次采样 + 真机关键交互 HITL）**，确认显著净收益且零阻断后再立 ADR 迁移 `[稳定 · dfs-flow]` | 小范围局部替换且可分钟级回退时无需独立原型分支 | `#19`、[ADR-0014](adr/0014-mygo-native-desktop-migration.md) |

### 2.4 安全、隔离与权限边界

| 决策场景 | 默认选择（性质 · 范围） | 例外条件 | 证据来源 |
| --- | --- | --- | --- |
| 写操作、合并与全局配置底线 | 并行支流写操作一律走**隔离 Git Worktree**；**绝不自动合并**；**绝不修改外部 Agent 全局配置**；所有子进程统一经受控进程层（`internal/proc` / `internal/process`）回收进程树 `[明确 · 全 DFS]` | 主河道作为原生 Agent 外壳允许在工作区交互（配交互式权限审批 + 脏区检测 + Working-Tree Diff）；用户显式开启「只读/计划模式（试验）」时强制只读 | [ADR-0002](adr/0002-git-verification.md)、[ADR-0010](adr/0010-conversational-coordinator-architecture.md)、[ADR-0015](adr/0015-acp-first-native-agent-shell.md) |
| 权限与状态裁决归属 | **由可信执行边界与后端权威状态强制执行**，不靠提示词、UI 隐藏或模型自述；严格模式下守卫未知/失效即拒启（Fail-Closed）；已撤权限/旧审批不得因重试、重连、交接或 `/compact` 复活 `[明确 · 全 DFS]` | 非严格普通对话模式接受“进程内内置工具无法事前拦截、靠事后脏区检测发现”的已知代价（[ADR-0015](adr/0015-acp-first-native-agent-shell.md) §3） | `#18`、`#62`、PR `#29`/`#30`/`#63` |
| 安全边界诚实声明 | **不夸大隔离能力**：Worktree ≠ OS 沙箱，Windows Job Object 进程回收 ≠ 硬内存沙箱（`cli#48`），进程退出/自报完成 ≠ 验收通过，测试通过 ≠ 形式证明；未验证的平台或能力标 `unknown`/`UNVERIFIED` `[明确 · 全 DFS]` | 危险实验须在 VM 或已验证硬资源边界（如 `WSL --memory`）内运行 | [ADR-0013](adr/0013-tiered-acceptance-checkpoint-and-authoritative-snapshot.md)、`cli#48`、`#18`、`#26` |
| 敏感信息与导出脱敏 | 凭据不传给无关工具子进程；诊断日志、事件流、对外草稿与会话导出统一经单一脱敏真源剥离密钥与宿主机绝对路径；未知/坏 `schema_version` 拒绝盲解析并保留现场 `[明确 · 全 DFS]` | 仅本机用户显式请求查看非敏感路径时在本地 UI 展示 | [architecture.md](architecture.md) §2.5、[ADR-0013](adr/0013-tiered-acceptance-checkpoint-and-authoritative-snapshot.md)、[ADR-0016](adr/0016-external-cli-contract-and-acl.md)、`cli ADR-0008` |
| 取消/超时清理与持久化 | 取消或超时后的子进程回收、锁释放、终态落盘与缓存失效一律使用**独立非取消上下文**（`context.WithoutCancel` + 有界超时），采用原子替换写盘 `[明确 · 全 DFS]` | 无例外 | [ADR-0009](adr/0009-project-first-workbench-extensions-and-pragmatic-deps.md)–[0014](adr/0014-mygo-native-desktop-migration.md) 四类缺陷核查、`cli ADR-0005`/`0008`、`eval ADR-0005` |

### 2.5 测试与验证

| 决策场景 | 默认选择（性质 · 范围） | 例外条件 | 证据来源 |
| --- | --- | --- | --- |
| 日常验证 vs 交接验收 | 迭代期用最窄定向测试快反；交接/Stop 前在最终工作树跑一次裸 `dfs-cli run`；高风险改动（权限/持久化/并发/核心验收）须对精确候选 SHA 做独立检出验收，**绝不靠 `t.Skip`/空壳断言/削弱门禁放绿** `[明确 · 全 DFS]` | 最终工作树已有有效同树回执且无新增改动时直接复用，不重复跑 | 全局规则 §2/§4、`AGENTS.md`、`dfs-exec/SKILL.md`、PR `#22`/`#25` |
| 共享规则的回归覆盖 | 修改跨引擎/跨通道共享规则（脱敏、反馈、选测、守卫、压缩）时，为**每个受管辖变体**（如 Go/Python/Node、TTY/非 TTY、ACP/CLI、正反例）补齐回归夹具 `[明确 · 全 DFS]` | 单一引擎私有路径只测该路径 | `cli AGENTS.md`、`skills#16`、`#62`/PR `#63` |
| 离线夹具 vs 真实付费模型测试 | **默认先用本地确定性夹具/合成仓库验证正反例**；不主动发起付费或在线模型调用、不建无收益的大矩阵 `[明确+推断 · 全 DFS]` | 涉及真实协议握手/外部宿主兼容抽查（如 `#15`/`#19`/`#62`）时，用单样本最小范围，涉及付费须先获授权 | `#12`、`#15`、`#18`、`#26`、`#62`、`eval AGENTS.md` |
| 未复现的偶发挂起/竞态 | 先查标准库/上游源码证伪，再用受控最小探针复现；**仍未复现则诚实标 `UNVERIFIED` 并仅补最小阶段可观测性**，严禁靠猜测打补丁或单纯拉长 sleep 掩盖竞态 `[明确 · 全 DFS]` | Windows `-race` 冷启动等已证实环境基线偏移（非逻辑竞态）可改为事件同步点或合理调整夹具启动裕量 | `cli AGENTS.md`、`cli ADR-0005` §6、`skills#16`、`f5d3b1c`/`d4a457` |

### 2.6 重构、命名与退场清理

| 决策场景 | 默认选择（性质 · 范围） | 例外条件 | 证据来源 |
| --- | --- | --- | --- |
| Bugfix 与重构边界 | **严格分离 Bugfix 与重构**，不混在同一个改动里；不碰无关代码 `[明确 · 全 DFS]` | 极小局部提取为修复所必需且不扩大回归面时除外 | 全局规则 §4、`cli AGENTS.md`、PR `#59` |
| 文件体积与拆分方式 | **按修改原因和稳定业务域拆分**（Go 业务 <=450–500 行、MyGo UI 软 <=250 / 硬 <=350 行）；监控大文件禁止继续追加逻辑（Rule 13 棘轮只降不升）；禁建 `utils`/`common`/`shared` 垃圾袋包 `[明确 · 全 DFS]` | 单一内聚纯表/协议文件确需超限时须给理由，但不得绕过机械棘轮 | [architecture.md](architecture.md) §4、`internal/arch_hygiene_test.go`、`cli ARCHITECTURE.md` §3 |
| 文件与类型命名 | **严格按长期稳定业务域命名**，严禁按波次/里程碑/临时标签命名（`wave_*`、`mN_*`、`*_ux.go`、`Wave*State` 等，Rule 10 阻断） `[明确 · 全 DFS]` | 仅允许在文档/PR 标题/路线图记录波次进度，不得渗入源码标识符 | `AGENTS.md`、`internal/arch_hygiene_test.go`、PR `#61`、`skills#22` |
| 旧架构/未发版路径退场 | **拒绝长期双轨**：未发版或新入口达 100% `PARITY` 与验收后，**单个 PR 整块删除旧实现**并增补 `arch_test` 防回归护栏 `[稳定 · 全 DFS]` | 迁移过渡期（如 ADR-0010/0014）先冻结旧路径只修阻断 Bug，达退出门禁后再整块切删 | [ADR-0006](adr/0006-modular-architecture-and-dependency-policy.md)、[ADR-0010](adr/0010-conversational-coordinator-architecture.md) §3.2、[ADR-0014](adr/0014-mygo-native-desktop-migration.md) M4、PR `#13`/`#38` |

### 2.7 评审与实验对照

| 决策场景 | 默认选择（性质 · 范围） | 例外条件 | 证据来源 |
| --- | --- | --- | --- |
| 代码评审聚焦点 | 只读审查**具体可观测风险与证据**（假绿/空壳测试、越权/绕路、双实现漂移、取消未清理、错误分类过宽）；**风格偏好不阻断交付**；复审仅查原反例与新引入风险，不反复扩大战线 `[明确 · 全 DFS]` | 重大架构/安全边界变更进入独立冷审查并要求零红牌 | `dfs-review/SKILL.md`、PR `#34`/`#36` |
| 对照实验与 A/B 评测 | **冻结基线（任务/SHA/提示/配置/单次首候选零挑选）+ 独立无污染验收 + 同步记录成功率、返工、耗时与成本**；单题/单平台样本明确标注外推边界，绝不把过程指标当结果 `[明确 · 全 DFS]` | 探索性定性探针明确标注非基准，不作性能承诺 | `#15`、`#19`、`eval ADR-0006`/`0007`、`specs/2026-12-28-p2-investigations.md` |

### 2.8 Issue 立项、排期与外部借鉴

| 决策场景 | 默认选择（性质 · 范围） | 例外条件 | 证据来源 |
| --- | --- | --- | --- |
| 外部实践/新工具借鉴 | 先沉淀至唯一追踪索引（`#27` / `cli#93`），只记来源、机制、许可证与去向；**不直接开实现单、不改既定路线图** `[明确 · 全 DFS]` | 仅可复现的致命缺陷（假绿/越权/数据丢失/恢复错）或真实阻断开发刚需，立即开独立 Bug/修复单 | `#27`、`cli#93`、`#21` |
| 新功能/优化立项门槛 | 必须写清**现有痛点、候选复用、明确非目标（Out of Scope）、最小可复现验收与可接受成本**；不确定收益的先立 `[Investigation]` 调研单（只验证不改主线） `[稳定 · 全 DFS]` | 已有明确契约的缺陷修复或路线内波次直接进实施 | `#12`/`#15`/`#16`/`#18`/`#19`/`#62`、`cli#93` |
| 跨仓重复出现的工程教训 | 先在当前仓完成闭环，再将可复用的上游 CLI 缺陷/能力或通用 Agent 规则沉淀至 `ROM4n2/defensive-cli` / `ROM4n2/defensive-skills`（查重 + 脱敏） `[明确+推断 · 全 DFS]` | 仅属本仓私有 UI/业务的规则留在本仓 `AGENTS.md` 或 `arch_test`，不污染通用工具链 | 全局规则 §4、`skills#16`/`#22`、`cli#143`/`#151` |

---

## 3. 已失效 / 降级的历史决策（禁止回退或误引用）

| 历史决策 | 现行状态 | 当前有效替代 | 来源 |
| --- | --- | --- | --- |
| 根模块绝对「零第三方依赖」与 `arch_test` 硬编码模块白名单 | **已废弃** | 务实分级评审（标准库 → 轻量宽松许可 OSS → 重型/CGO 走 ADR），禁 AGPL-3.0 与未审 `replace` | [ADR-0004](adr/0004-desktop-workbench-and-shared-app.md)/[0005](adr/0005-cli-agent-contract-and-lock-recovery.md)/[0006](adr/0006-modular-architecture-and-dependency-policy.md) → [ADR-0009](adr/0009-project-first-workbench-extensions-and-pragmatic-deps.md) |
| 六阶段硬线性状态机与第 0 秒/`ConfirmPlan` 强制契约冻结 | **已删除退场** | 对话式主河道 + 并行隔离支流（快通道与可选 `AcceptanceSpec` 双态共存） | [ADR-0001](adr/0001-go-and-desktop.md)/[0007](adr/0007-heterogeneous-multi-agent-roles-and-acp.md)/[0009](adr/0009-project-first-workbench-extensions-and-pragmatic-deps.md) → [ADR-0010](adr/0010-conversational-coordinator-architecture.md)/[0011](adr/0011-river-flow-parallel-tributaries-and-confluence.md)/[0013](adr/0013-tiered-acceptance-checkpoint-and-authoritative-snapshot.md) & M6 |
| Wails v3 + React 19 桌面端 | **已整块退场** | `desktop-native/` 纯 Go MyGo 唯一正式桌面入口（Rule 9 防回归） | [ADR-0001](adr/0001-go-and-desktop.md)/[0004](adr/0004-desktop-workbench-and-shared-app.md)/[0008](adr/0008-structured-event-stream-git-graph-and-delivery-workbench.md) → [ADR-0014](adr/0014-mygo-native-desktop-migration.md) & PR `#38` |
| 主河道默认强制切换 `plan`/只读模式 | **已降级为可选试验开关（默认关）** | 主河道作原生 Agent 外壳，靠交互式 `RequestPermission` + 脏区检测 + Diff 可见性兜底 | [ADR-0012](adr/0012-coordinator-containment-ephemeral-mcp-and-working-tree-diff.md) → §5 修正 → [ADR-0015](adr/0015-acp-first-native-agent-shell.md) |
| 绝对「零补丁」教条 | **已软化为默认偏好** | 默认不打补丁，确需时经评审放开 `arch_test` | [ADR-0014](adr/0014-mygo-native-desktop-migration.md) → [ADR-0015](adr/0015-acp-first-native-agent-shell.md) §2.5 |
| 未发版项目保留 v1/v2 `demo`/`trial`/多版本兼容 | **已废弃** | 未发版单轨收敛，直接删旧路径 | [ADR-0005](adr/0005-cli-agent-contract-and-lock-recovery.md) → [ADR-0006](adr/0006-modular-architecture-and-dependency-policy.md) |
| `dfs-eval` 11 碎包 + Harbor/Python 7 跳桥 | **已替代** | 严格三层 5 包漏斗 + 直连 Docker 2 跳 + 可剥离 Magpie | `dfs-eval` `ADR-0004` → `ADR-0005` |

---

## 4. 一次性 / 情境选择（勿泛化为长期铁律）

| 决策项 | 当时情境与边界 | 切勿误推为 | 来源 |
| --- | --- | --- | --- |
| 全仓升级 `Go 1.27.3` | 因 `egoist/mygo` beta 最低工具链要求与单工具链一致而触发 | “总是主动追最新 Go 小版本” | [ADR-0014](adr/0014-mygo-native-desktop-migration.md) §3.2 |
| `FLOW-D1` 仅在 Windows 做 `N=5` 基准 | 受限于当前主力平台与阶段范围 | “Windows 实测等于 macOS/Linux 全平台验收” | `#19`、[ADR-0014](adr/0014-mygo-native-desktop-migration.md) §5 |
| `FLOW-C4 / #15` 本地 `qwen3.5:4b` 单题复审实验 | 仅证明同小模型复审无净收益，暂不加默认步骤 | “跨引擎强模型复审在任何高风险场景都永远无效” | `#15`、`specs/2026-12-28-p2-investigations.md` |
| `FLOW-C3 / #12` 暂缓预热池 | 首次本地样本中 Worktree 准备占 77%，无真实慢握手数据 | “永远不做预热”（若实测某驱动握手占主导且支持延迟绑目录可重评） | `#12`、`specs/2026-12-28-p2-investigations.md` |
| `dfs-flow` 暂缓 `fsnotify` 与递归分屏树 | 规避 Windows 句柄锁（先用聚焦刷新）与复杂分屏维护债 | “永远禁用文件监听或双栏对照” | `research/08`、`research/10`、[roadmap.md](roadmap.md) |
