---
title: "ADR-0017: 桌面端引入纯 Go Mermaid 矢量图渲染（go-mermaid）"
date: 2027-01-02
status: accepted
decision-makers: ROM4n2
---

# ADR-0017：桌面端引入纯 Go Mermaid 矢量图渲染（go-mermaid）

> **演进关系**：遵循 [ADR-0009](0009-project-first-workbench-extensions-and-pragmatic-deps.md)（务实分级依赖准入）与 [ADR-0014](0014-mygo-native-desktop-migration.md)（纯 Go MyGo 单入口、零 WebView2、GUI 依赖隔离在 `desktop-native/`），记录准入 `github.com/xmengnet/go-mermaid@v0.2.0`（MIT）以支持原生 Mermaid SVG 矢量图渲染的依据与隔离边界。

## 1. 背景与问题陈述

`dfs-flow` 的架构文档、协调者回复与右侧产物预览面板高频出现 Mermaid `flowchart`、`sequenceDiagram`、`stateDiagram-v2` 与 `classDiagram`。此前因 MyGo `v1.0.0-beta.19` 未内置 Mermaid 布局器，桌面端暂降级为结构统计徽章与只读源码，阅读复杂链路图体验受限。

经核验，MyGo `ui.ParseSVG` + `ui.Image(svg)` 原生支持 SVG `<text>` 标签且无需 WebView2 或 CGO，因此只需一个能直接输出纯净 SVG（不含 `<foreignObject>`）的纯 Go 布局渲染库。

## 2. 候选方案与同机隔离探针实测

探针使用真实五层 DAG 中文 `flowchart TD`（取自 [docs/architecture.md](../architecture.md#L12-L37)）及中文 `sequenceDiagram`、`stateDiagram-v2`、`classDiagram`，基于 `CGO_ENABLED=0` + `mygo@v1.0.0-beta.19` 对照基线二进制（`12.32 MB`）：

| 候选方案（均为 MIT） | 传递依赖 | 二进制体积增量 | MyGo `ui.ParseSVG` 兼容 | 实测结论 |
| --- | --- | ---: | --- | --- |
| **`github.com/xmengnet/go-mermaid@v0.2.0`** | **0 新增**（仅复用 MyGo 已有的 `x/image`、`x/sys`、`x/text`） | **`+5.22 MB`**（`12.32 → 17.54 MB`） | **4 / 4 全部 `unsup=[]`** | **采用**：热渲染 `0.53–4.68 ms`，中文节点与连线清晰锐利 |
| `github.com/bvolpato/mermaid-go-renderer@v0.16.0` | `goja`、`regexp2`、`go-text/typesetting`、`sourcemap`、`pprof` | `+49.45 MB`（`12.32 → 61.77 MB`） | 4 / 4 含未支持项（`arch`/`state`/`class` 输出 `<foreignObject>`、`filter` 与 CSS 选择器） | **否决**：体积爆炸且节点中文文字丢失成空框 |
| `dop251/goja` + 内嵌 `beautiful-mermaid` JS bundle（Alma 模式） | `goja` + Node/Bun 构建链 + 二进制 `.js.gz` | 偏重 | 需自建 SVG 适配/绘制 | **暂缓**：维护成本高，当前纯 Go 方案已满足需求 |
| `github.com/AlexanderGrooff/mermaid-ascii` | 拉入 `gin`、`cobra`、`logrus`、`sonic`、`validator` 等 | 传递依赖爆炸 | 仅 ASCII 字符画 | **否决**：违反务实轻量依赖原则 |

## 3. 决策内容与隔离边界

1. **严格隔离在 `desktop-native/go.mod`**：不污染根模块 `go.mod` 与 CLI；不引入任何 `replace` 指令（保持 `internal/arch_test.go` Rule 8 Zero-Patch Gate）。
2. **单点可替换适配器**：仅允许 [mermaid_render.go](../../desktop-native/internal/controller/mermaid_render.go) 直接导入 `github.com/xmengnet/go-mermaid`，封装：
   - `maxMermaidSourceBytes = 128 KiB` 输入上限；
   - `64` 条有界内存缓存（按 `(dark, source)` 键值隔离）；
   - `defer recover()` 将底层解析/布局异常转为普通 `error`，绝不崩溃桌面进程。
3. **视图层安全回退不变量**（[mermaid_view.go](../../desktop-native/internal/views/mermaid_view.go)）：
   - `ui.ParseSVG` 若返回错误、`len(svg.Unsupported()) > 0` 或无效尺寸，以及流式围栏块尚未闭合（`b.Open() == true`）时，一律自动回退展示只读源码与轻量提示，绝不渲染空框。
   - 在聊天消息流、`docs/*.md` 文档预览与右侧「预览」面板（`artifact_preview_tab.go`）统一挂接，支持浅/深色主题跟随、`图形 / 源码` 切换与缩放（`50%–200%`）。

## 4. 风险与退出条件

- `xmengnet/go-mermaid` 目前处于早期活跃迭代（`0 stars`，长英文词偶有折行硬断字），但因封装在单文件窄适配器内且全程具备源码回退兜底，风险可控。
- 若后续上游停更或出现无法绕开的布局严重缺陷，可直接替换 `controller/mermaid_render.go` 底层实现或回退为源码模式，不影响 L0–L2 与视图契约。
