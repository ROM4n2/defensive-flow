import React, { useMemo } from "react";
import type { AttemptView, LogChunk } from "../types";

export type LogStream = "stdout" | "stderr" | "diagnostic";

interface TestOutputTabProps {
  attempts: AttemptView[];
  selectedAttempt: number;
  stream: LogStream;
  content: string;
  meta: LogChunk | null;
  filter: string;
  loading: boolean;
  onChangeAttempt: (attempt: number) => void;
  onChangeStream: (stream: LogStream) => void;
  onChangeFilter: (filter: string) => void;
  onLoadMore: () => void;
}

export const TestOutputTab: React.FC<TestOutputTabProps> = ({
  attempts,
  selectedAttempt,
  stream,
  content,
  meta,
  filter,
  loading,
  onChangeAttempt,
  onChangeStream,
  onChangeFilter,
  onLoadMore
}) => {
  const filteredContent = useMemo(() => {
    const q = filter.trim().toLowerCase();
    if (!q || !content) return content;
    return content
      .split(/\r?\n/)
      .filter((line) => line.toLowerCase().includes(q))
      .join("\n");
  }, [content, filter]);

  return (
    <div className="tab-pane">
      <div className="sub-toolbar">
        <div className="seg-group">
          {(["stdout", "stderr", "diagnostic"] as LogStream[]).map((s) => (
            <button
              key={s}
              type="button"
              className={`seg-btn${stream === s ? " active" : ""}`}
              onClick={() => onChangeStream(s)}
            >
              {s}
            </button>
          ))}
        </div>
        <div className="sub-toolbar-right">
          {attempts.length > 0 && (
            <select
              className="compact-select"
              value={selectedAttempt}
              onChange={(e) => onChangeAttempt(Number(e.target.value))}
            >
              {attempts.map((a) => (
                <option key={a.attempt} value={a.attempt}>
                  第 {a.attempt} 轮
                </option>
              ))}
            </select>
          )}
          <input
            className="tree-search"
            style={{ width: 132 }}
            value={filter}
            onChange={(e) => onChangeFilter(e.target.value)}
            placeholder="关键词过滤…"
          />
        </div>
      </div>

      <div className="rt-scroll">
        <p className="explainer">
          这里展示独立验收命令（例如 <code>go test</code> / <code>dfs-cli run</code>）的真实输出，与模型自述完全隔离。
        </p>

        {loading && !content ? (
          <div className="empty-state">正在读取测试输出…</div>
        ) : !filteredContent ? (
          <div className="empty-state">当前流暂无输出内容。</div>
        ) : (
          <pre className="console-wrap">{filteredContent}</pre>
        )}

        {meta && !meta.eof && (
          <div style={{ marginTop: 10, display: "flex", justifyContent: "space-between", alignItems: "center" }}>
            <span className="muted-sm">
              已加载 {meta.next} / {meta.total} 字节
            </span>
            <button className="btn sm" type="button" disabled={loading} onClick={onLoadMore}>
              加载更多
            </button>
          </div>
        )}
      </div>
    </div>
  );
};
