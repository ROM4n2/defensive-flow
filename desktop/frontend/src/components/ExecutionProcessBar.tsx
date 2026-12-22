import React, { useMemo, useState } from "react";
import { ChevronDown, ChevronRight, ShieldAlert, Wrench } from "lucide-react";
import type { SessionToolEvent } from "../types";

export interface ExecutionProcessBarProps {
  /** 稳定消息 ID，用于确保折叠/展开 UI 状态与流式 delta 更新彻底隔离（规避 Zed 回归）。 */
  messageId: string;
  thinking?: string;
  thinkingMs?: number;
  tools?: SessionToolEvent[];
  live?: boolean;
  hasBody?: boolean;
}

function formatDurationSec(ms?: number): string {
  if (!ms || ms <= 0) return "";
  return `${(ms / 1000).toFixed(ms >= 10000 ? 0 : 1)}s`;
}

function toolLabel(t: SessionToolEvent): string {
  return t.title || t.path || t.summary || t.kind;
}

function toolDetail(t: SessionToolEvent): string {
  if (t.detail) return t.detail;
  return [
    t.path ? `路径: ${t.path}` : "",
    t.summary || "",
    t.status ? `状态: ${t.status}` : ""
  ]
    .filter(Boolean)
    .join("\n");
}

/**
 * 合并思考过程与工具调用的单行可折叠「执行过程」暗流条（ADR-0011）。
 * - 运行中仅滚单行最新动作，结束后默认收起。
 * - 展开状态由本组件独立持有（配合父级 key={messageId}），绝不被流式增量冲开。
 */
export const ExecutionProcessBar: React.FC<ExecutionProcessBarProps> = ({
  messageId,
  thinking = "",
  thinkingMs,
  tools = [],
  live = false,
  hasBody = false
}) => {
  const [open, setOpen] = useState(false);
  const [selectedToolIdx, setSelectedToolIdx] = useState<number | null>(null);

  const hasThinking = thinking.trim().length > 0;
  const visibleTools = useMemo(() => tools.slice(-24), [tools]);
  const hasTools = visibleTools.length > 0;

  if (!hasThinking && !hasTools) {
    return null;
  }

  const latestTool = hasTools ? visibleTools[visibleTools.length - 1] : null;
  const durLabel = formatDurationSec(thinkingMs);
  const parts: string[] = [];
  if (hasThinking) {
    parts.push(durLabel ? `思考 ${durLabel}` : live && !hasBody ? "思考中…" : "含思考");
  }
  if (hasTools) {
    parts.push(`${tools.length} 次工具`);
  }
  const summaryLabel = parts.join(" · ");
  const activeTicker =
    live && !open
      ? latestTool
        ? toolLabel(latestTool)
        : hasThinking && !hasBody
          ? "正在分析上下文…"
          : ""
      : "";
  const selectedTool = selectedToolIdx !== null ? visibleTools[selectedToolIdx] : null;

  return (
    <div className={`exec-process-bar${open ? " is-open" : ""}`} data-msg-id={messageId}>
      <button
        type="button"
        className="exec-process-head"
        onClick={() => setOpen((prev) => !prev)}
      >
        {open ? <ChevronDown size={12} /> : <ChevronRight size={12} />}
        {live && !hasBody && <span className="pulse-dot" />}
        <span className="exec-process-title">执行过程</span>
        <span className="exec-process-meta">{summaryLabel}</span>
        {activeTicker && (
          <span className="exec-process-ticker mono truncate">{activeTicker}</span>
        )}
      </button>

      {open && (
        <div className="exec-process-body">
          {hasThinking && (
            <div className="exec-process-section">
              <div className="exec-process-section-label">
                思考过程{durLabel ? `（${durLabel}）` : ""}
              </div>
              <pre className="chat-thinking-body">{thinking}</pre>
            </div>
          )}

          {hasTools && (
            <div className="exec-process-section">
              <div className="exec-process-section-label">
                工具调用（点击查看详情{tools.length > 24 ? `，仅展示最近 24/${tools.length} 条` : ""}）
              </div>
              <div className="chat-tools-row">
                {visibleTools.map((t, idx) => {
                  const isErr =
                    t.kind === "permission_denied" ||
                    t.status === "failed" ||
                    t.status === "error";
                  const isActive = selectedToolIdx === idx;
                  return (
                    <button
                      key={`${t.kind}-${idx}`}
                      type="button"
                      className={`chat-tool-pill${isErr ? " err" : ""}${isActive ? " active" : ""}`}
                      onClick={() => setSelectedToolIdx(isActive ? null : idx)}
                    >
                      {isErr ? <ShieldAlert size={11} /> : <Wrench size={11} />}
                      <span className="truncate">{toolLabel(t)}</span>
                      {isActive ? <ChevronDown size={10} /> : <ChevronRight size={10} />}
                    </button>
                  );
                })}
              </div>
              {selectedTool && (
                <pre className="chat-tool-detail">
                  {toolDetail(selectedTool) || "（无详细输出）"}
                </pre>
              )}
            </div>
          )}
        </div>
      )}
    </div>
  );
};
