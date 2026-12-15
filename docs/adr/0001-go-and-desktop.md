# ADR 0001：Go 核心，CLI 与独立桌面界面共用工作流

- 状态：已决策
- 日期：2026-12-15

## 决定

用 Go 承担流程状态、执行器适配、Git 工作区和验收证据；CLI 是可脚本化的控制入口。首版使用固定阶段，不让模型决定任意转移，也不提前设计通用 DAG。真实运行产生候选 SHA，只有对应 SHA 的验证可以放行，检查结果应能追溯到执行命令和日志。

桌面阶段优先用 Wails：独立窗口，不要求用户进浏览器；界面使用系统 WebView，不宣称是系统原生控件。桌面与 CLI 共用应用接口，GUI 不另存一份业务状态。Go CLI 按 OS/架构构建，桌面端单独核验各平台依赖；Git 和实际 Agent 不是内置组件。

## 取舍

TypeScript 能更快复用现有上游，但这个项目要以可讲清楚的 Go 业务实现为核心。TAKT 借鉴的是角色权限、阶段转换和失败回路；Agetor 借鉴结构化交接和可阅读的证据；Magpie 借鉴 Go 核心与桌面界面分层。本仓库初始代码不复制上述项目代码。公开发布及许可证是独立决定，不从参考项目继承。

## 参考

- TAKT 工作流：https://github.com/nrslib/takt/blob/main/docs/workflows.md
- Agetor Pipeline：https://github.com/alamops/agetor/blob/v1.2.4/README.md#pipelines
- Magpie：https://github.com/yetone/magpie
- Wails 架构：https://wails.io/concepts/architecture/
