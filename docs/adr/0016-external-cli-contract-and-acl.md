---
title: "ADR-0016: 外部 CLI 工具链契约边界与反腐层（ACL）架构"
date: 2026-12-30
status: accepted
decision-makers: ROM4n2
---

# ADR-0016：外部 CLI 工具链契约边界与反腐层（ACL）架构

> **演进关系**：本 ADR 继承 [ADR-0006](0006-modular-architecture-and-dependency-policy.md)（五层单向依赖 DAG）、[ADR-0009](0009-project-first-workbench-extensions-and-pragmatic-deps.md)（务实借用与扩展插槽）、[ADR-0013](0013-tiered-acceptance-checkpoint-and-authoritative-snapshot.md)（独立验收与候选 SHA 归属）及 [ADR-0015](0015-acp-first-native-agent-shell.md)（消费者无关协议 + 内部自有端口边界），锁定 `dfs-flow` 与外部验证 CLI（首个实例：`ROM4n2/defensive-cli`，#143 / PR #144）之间的扩展性与解耦契约。

## 1. 背景与问题陈述

`ROM4n2/defensive-cli` PR #144（`351d639`）落地了只读 `--json`（`schema_version: 1`、`read_only: true`）与零写入 `receipt` 快照（隔离临时 `GIT_OBJECT_DIRECTORY` + `GIT_OPTIONAL_LOCKS=0`）。在将 `dfs-flow` 从容错文本正则升级为结构化消费前，必须明确长期扩展边界：**究竟是 CLI 适应 Flow，还是 Flow 适应 CLI？**

两种二元极端均损害扩展性：
- **CLI 适应 Flow**：CLI 一旦为单一桌面工作台定制词表或 UI 状态，就会退化为私有后端，绑架终端脚本、CI、其他 IDE 与 Agent harness。
- **Flow 适应 CLI**：Flow 一旦将外部 CLI 的原始 JSON 字段或命令细节透穿到 L3/L4 视图，CLI 升级 `schema_version` 或未来接入其他门禁检查源时，工作台会被迫大改。

## 2. 决策内容

采用第三条路径：**消费者无关事实契约（Provider-Owned Wire Contract） + 消费者自有端口（Consumer-Owned Port） + 窄反腐层（ACL Adapter）**。

1. **CLI 侧（通用引擎）拥有版本化事实契约**
   - 保持自身领域词表（如 `status: current | expired | no_evidence | unknown`、`events[].detail`），不迎合单一 GUI 的词表或状态名。
   - 对外承诺语义化演进：`schema_version` 主版本内只增量加字段、不改已有字段语义；破坏性变更升主版本。
   - 仅吸收面向**所有机器消费者**的通用引擎能力（零写入/零锁、严格 `stdout`/`stderr` 分离、脱敏最小计数、可选轻量模式如 `receipt --json --no-tree`）。

2. **Flow 侧（工作台消费者）在 L2 维护窄反腐层（ACL）**
   - 在 `internal/app/dfs_cli_json.go` 中以**未导出** `v1` wire struct 解析外部 JSON，严禁将外部 wire 类型泄漏至 L3（`desktop-native/cmd`、`internal/controller`）或 L4（`desktop-native/internal/views`）。
   - **显式版本校验（Fail-Closed）**：忽略未知新增字段；遇到 `schema_version != 1` 时直接 fail-closed 为 `unknown`（`contract_mode: "schema-unsupported"`）并附升级提示，**绝不退回旧版文本正则**。文本解析降级仅限于不支持 `--json` 参数的旧版 CLI 二进制。
   - **消费者全权负责调度**：白名单文件监听、200–500ms 尾沿防抖、每 worktree 单飞两槽合并（`inFlight + dirty + epoch`）、跨 worktree 并发上限与后台 tab 静默均由 Flow 侧实现。

3. **通信形态按交互密度分层**
   - 低频快照查询与粗粒度命令采用无状态、短命、版本化 JSON CLI，避免常驻 daemon 带来的 Windows 进程回收、端口/防火墙与僵尸进程负担。
   - 若未来 `run` 等长操作需要实时结构化进度，优先演进为单向 NDJSON 事件流（对标 `go test -json` / `cargo --message-format=json`），不引入重型 BSP/RPC daemon。

4. **务实扩展（YAGNI）**
   - 当前仅存在单一外部 CLI 检查源（`N=1`），继续保留 `DFSToolchainBackend` 窄端口，不提前构建多 Provider 插件总线；但严守“L3/L4 只消费 Flow 自有领域值模型”的不变量。待第 2 个真实外部检查源（如 `gh` checks / `just` / `bazel`）出现时，再在 L2 平滑抽象为通用 `RepoGateProvider` 插槽。

## 3. 同业成熟经验参照

| 同类系统 | 通信形态 | 权责边界 | 对本项目的借鉴 |
| --- | --- | --- | --- |
| **Git ↔ VS Code / Zed / Lazygit** | 短命 CLI + `--porcelain=v2` + `--no-optional-locks` + `-uno` | Git 不迎合 GUI 词表，但提供无锁/跳过扫描等通用能力；GUI 包在 `SourceControlProvider` 后 | 零写入与 `--no-tree` 属通用引擎能力，不属于 Flow 定制 |
| **Cargo / Go ↔ IDE** | `cargo metadata --format-version 1 --no-deps`、`--message-format=json`、`go test -json` | CLI 拥有版本化快照/NDJSON 契约；IDE 负责映射与缓存 | 无状态 JSON 快照 + 按需单向 NDJSON 足以覆盖构建/验证工具 |
| **Terraform / SARIF ↔ 检查面板** | 带 `format_version` 的脱敏 JSON Schema | 主版本兼容约束 + 未知主版本拒绝盲解析 + 输出层脱敏 | `schema_version` fail-closed + 最小计数脱敏 + ACL 隔离 |
| **Agent ↔ Flow（ADR-0015）** | ACP 长连接双向 JSON-RPC | 仅高频/双向交互审批场景才上长连接；内部仍经自有 Port 隔离 | `dfs-cli` 低频只读查询不需要常驻 daemon |

## 4. 安全与架构红线

- **独立验收不可替代**：`dfs-cli` 本地回执、统计与事件仅供观测和门禁参考，绝不替代 Flow 对支流候选 SHA 的独立 A1 验收。
- **零硬依赖**：未安装外部 CLI 时静默降级（`Installed = false, err = nil`）。
- **脱敏边界**：上报草稿与对外证据剥离宿主机绝对路径；`impact_summary` 仅保留脱敏计数字段。
- **防自激监听**：严禁监听 `.git/objects/` 与 `*.lock`，子进程输出严格分离 `stdout` 与 `stderr`。
