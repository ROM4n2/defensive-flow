import React from "react";
import type { AttemptView, LogChunk, RunView } from "./types";

interface EvidencePanelProps {
  view: RunView;
  currentAttempt?: AttemptView;
  selectedAttempt: number;
  onSelectAttempt: (attempt: number) => void;
  logStream: "stdout" | "stderr";
  onChangeLogStream: (stream: "stdout" | "stderr") => void;
  logFilter: string;
  onChangeLogFilter: (value: string) => void;
  logLoading: boolean;
  logContent: string;
  filteredLog: string;
  logMeta: LogChunk | null;
  onLoadMore: () => void;
}

function shortSHA(sha?: string): string {
  if (!sha) return "—";
  return sha.length > 12 ? sha.slice(0, 12) : sha;
}

function outcomeBadge(attempt: AttemptView): { text: string; cls: string } {
  if (!attempt.report) return { text: "待验收", cls: "pill warn" };
  switch (attempt.report.outcome) {
    case "accepted":
      return { text: "验收通过", cls: "pill success" };
    case "rejected":
      return { text: "测试未通过", cls: "pill warn" };
    case "blocked":
      return { text: `阻断 (${attempt.report.reason})`, cls: "pill danger" };
    default:
      return { text: attempt.report.outcome, cls: "pill" };
  }
}

export const EvidencePanel: React.FC<EvidencePanelProps> = ({
  view,
  currentAttempt,
  onSelectAttempt,
  logStream,
  onChangeLogStream,
  logFilter,
  onChangeLogFilter,
  logLoading,
  logContent,
  filteredLog,
  logMeta,
  onLoadMore
}) => (
  <div className="column">
    <section className="card">
      <div className="card-header">
        <h2 className="card-title">独立验收证据核对</h2>
        <span className="pill">
          已完成轮次 {view.attempts?.length ?? 0} / {view.progress.attempt_limit}
        </span>
      </div>

      {!view.attempts || view.attempts.length === 0 ? (
        <p className="hint" style={{ margin: 0 }}>
          尚无候选提交与独立验收证据。确认任务并执行第 1 轮后，将在此展示候选 SHA、工作树洁净度、测试结论与日志。
        </p>
      ) : (
        <>
          <div className="tabs">
            {view.attempts.map((a) => {
              const badge = outcomeBadge(a);
              return (
                <button
                  key={a.attempt}
                  type="button"
                  className={`tab-btn ${currentAttempt?.attempt === a.attempt ? "active" : ""}`}
                  onClick={() => onSelectAttempt(a.attempt)}
                >
                  <span>第 {a.attempt} 轮</span>
                  <span className="pill">{a.source}</span>
                  <span className={badge.cls}>{badge.text}</span>
                </button>
              );
            })}
          </div>

          {currentAttempt && (
            <>
              <div className="kv-grid">
                <div className="kv-label">候选 SHA</div>
                <div className="kv-value mono">{currentAttempt.candidate}</div>
                <div className="kv-label">候选来源</div>
                <div className="kv-value">{currentAttempt.source}</div>
                <div className="kv-label">验收结论</div>
                <div className="kv-value">
                  <span className={outcomeBadge(currentAttempt).cls}>
                    {outcomeBadge(currentAttempt).text}
                  </span>
                  {currentAttempt.failure_reason && (
                    <span className="mono" style={{ marginLeft: 8 }}>
                      {currentAttempt.failure_reason}
                    </span>
                  )}
                </div>
                {currentAttempt.detail && (
                  <>
                    <div className="kv-label">目标用例状态</div>
                    <div className="kv-value mono">
                      {currentAttempt.detail.package}.{currentAttempt.detail.test} →{" "}
                      {currentAttempt.detail.target_status || "—"}（退出码：
                      {currentAttempt.detail.exit_code ?? "nil"}）
                    </div>
                    <div className="kv-label">独立工作树洁净</div>
                    <div className="kv-value">
                      检查前：{currentAttempt.detail.clean_before ? "干净" : "异常"} | 检查后：
                      {currentAttempt.detail.clean_after ? "干净" : "异常"}
                    </div>
                    {currentAttempt.detail.failures && currentAttempt.detail.failures.length > 0 && (
                      <>
                        <div className="kv-label">失败用例列表</div>
                        <div className="kv-value mono">
                          {currentAttempt.detail.failures.join(", ")}
                        </div>
                      </>
                    )}
                    <div className="kv-label">stdout SHA-256</div>
                    <div className="kv-value mono">
                      {shortSHA(currentAttempt.detail.stdout_sha256)}（
                      {currentAttempt.detail.stdout_bytes} B）
                    </div>
                    <div className="kv-label">stderr SHA-256</div>
                    <div className="kv-value mono">
                      {shortSHA(currentAttempt.detail.stderr_sha256)}（
                      {currentAttempt.detail.stderr_bytes} B）
                    </div>
                  </>
                )}
                {currentAttempt.diagnostic_log && (
                  <>
                    <div className="kv-label">执行器诊断日志</div>
                    <div className="kv-value mono">
                      {currentAttempt.diagnostic_log}（仅供排错，不作为验收依据）
                    </div>
                  </>
                )}
              </div>

              {currentAttempt.report && (
                <>
                  <div className="log-controls">
                    <div className="tabs" style={{ marginBottom: 0 }}>
                      <button
                        type="button"
                        className={`tab-btn ${logStream === "stdout" ? "active" : ""}`}
                        onClick={() => onChangeLogStream("stdout")}
                      >
                        stdout.log
                      </button>
                      <button
                        type="button"
                        className={`tab-btn ${logStream === "stderr" ? "active" : ""}`}
                        onClick={() => onChangeLogStream("stderr")}
                      >
                        stderr.log
                      </button>
                    </div>
                    <input
                      className="input"
                      style={{ maxWidth: 220 }}
                      value={logFilter}
                      onChange={(e) => onChangeLogFilter(e.target.value)}
                      placeholder="按关键词过滤日志行…"
                    />
                  </div>

                  <pre className="log-box">
                    {logLoading && !logContent
                      ? "加载证据日志中…"
                      : filteredLog || "（该日志流为空或无匹配行）"}
                  </pre>

                  {logMeta && (
                    <div className="log-controls" style={{ marginTop: 8 }}>
                      <span className="hint mono">
                        已加载 {logMeta.next} / {logMeta.total} 字节
                      </span>
                      {!logMeta.eof && (
                        <button
                          type="button"
                          className="btn"
                          disabled={logLoading}
                          onClick={onLoadMore}
                        >
                          {logLoading ? "加载中…" : "加载更多（64 KiB）"}
                        </button>
                      )}
                    </div>
                  )}
                </>
              )}
            </>
          )}
        </>
      )}
    </section>
  </div>
);
