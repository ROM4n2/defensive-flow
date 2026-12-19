import React from "react";
import { DiffTab } from "./DiffTab";
import { PlanTab } from "./PlanTab";
import type { AppError, AttemptView, LogChunk, RunView } from "./types";

export type PanelTab = "evidence" | "diff" | "review" | "plan";
export type LogStream = "stdout" | "stderr" | "diagnostic";

interface EvidencePanelProps {
  view: RunView;
  activeTab: PanelTab;
  onChangeTab: (tab: PanelTab) => void;
  currentAttempt?: AttemptView;
  selectedAttempt: number;
  onSelectAttempt: (attempt: number) => void;
  selectedPlanRevision: number;
  onSelectPlanRevision: (rev: number) => void;
  logStream: LogStream;
  onChangeLogStream: (stream: LogStream) => void;
  logFilter: string;
  onChangeLogFilter: (value: string) => void;
  logLoading: boolean;
  logContent: string;
  filteredLog: string;
  logMeta: LogChunk | null;
  onLoadMore: () => void;
  onError: (err: AppError) => void;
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

function reviewBadge(attempt: AttemptView): { text: string; cls: string } | null {
  if (!attempt.review) return null;
  return attempt.review.verdict === "approve"
    ? { text: "审查通过", cls: "pill success" }
    : { text: "审查打回", cls: "pill danger" };
}

function severityPill(severity?: string): string {
  switch ((severity || "").toLowerCase()) {
    case "high":
    case "error":
    case "critical":
    case "blocker":
      return "pill danger";
    case "medium":
    case "warn":
    case "warning":
      return "pill warn";
    default:
      return "pill";
  }
}

export const EvidencePanel: React.FC<EvidencePanelProps> = ({
  view,
  activeTab,
  onChangeTab,
  currentAttempt,
  onSelectAttempt,
  selectedPlanRevision,
  onSelectPlanRevision,
  logStream,
  onChangeLogStream,
  logFilter,
  onChangeLogFilter,
  logLoading,
  logContent,
  filteredLog,
  logMeta,
  onLoadMore,
  onError
}) => {
  const attempts = view.attempts ?? [];
  const planCount = view.plan_revisions?.length ?? 0;

  return (
    <div className="column">
      <section className="card">
        <div className="card-header">
          <h2 className="card-title">核对视图</h2>
          <span className="pill">
            方案 v{planCount} · 轮次 {attempts.length} / {view.progress.attempt_limit}
          </span>
        </div>

        <div className="tabs">
          <button
            type="button"
            className={`tab-btn ${activeTab === "evidence" ? "active" : ""}`}
            onClick={() => onChangeTab("evidence")}
          >
            验收与日志
          </button>
          <button
            type="button"
            className={`tab-btn ${activeTab === "diff" ? "active" : ""}`}
            onClick={() => onChangeTab("diff")}
          >
            候选 Diff
          </button>
          <button
            type="button"
            className={`tab-btn ${activeTab === "review" ? "active" : ""}`}
            onClick={() => onChangeTab("review")}
          >
            审查报告
            {currentAttempt?.review && (
              <span className={reviewBadge(currentAttempt)!.cls}>
                {reviewBadge(currentAttempt)!.text}
              </span>
            )}
          </button>
          <button
            type="button"
            className={`tab-btn ${activeTab === "plan" ? "active" : ""}`}
            onClick={() => onChangeTab("plan")}
          >
            方案修订 ({planCount})
          </button>
        </div>

        {activeTab !== "plan" && attempts.length > 0 && (
          <div className="tabs">
            {attempts.map((a) => {
              const badge = outcomeBadge(a);
              const rev = reviewBadge(a);
              return (
                <button
                  key={a.attempt}
                  type="button"
                  className={`tab-btn ${currentAttempt?.attempt === a.attempt ? "active" : ""}`}
                  onClick={() => onSelectAttempt(a.attempt)}
                >
                  <span>第 {a.attempt} 轮</span>
                  <span className="pill">{a.builder_profile}</span>
                  <span className={badge.cls}>{badge.text}</span>
                  {rev && <span className={rev.cls}>{rev.text}</span>}
                </button>
              );
            })}
          </div>
        )}

        {activeTab === "plan" && (
          <PlanTab
            view={view}
            selectedRevision={selectedPlanRevision}
            onSelectRevision={onSelectPlanRevision}
            onError={onError}
          />
        )}

        {activeTab === "diff" && (
          <DiffTab view={view} currentAttempt={currentAttempt} onError={onError} />
        )}

        {activeTab === "review" && (
          <>
            {!currentAttempt ? (
              <p className="hint" style={{ margin: 0 }}>
                尚无候选轮次。
              </p>
            ) : !currentAttempt.review ? (
              <p className="hint" style={{ margin: 0 }}>
                第 {currentAttempt.attempt} 轮尚无独立审查报告（可能跳过了 Reviewer、独立验收未通过，或运行尚未进入审查阶段）。
              </p>
            ) : (
              <div>
                <div className="kv-grid" style={{ marginBottom: 12 }}>
                  <div className="kv-label">审查结论</div>
                  <div className="kv-value">
                    <span className={reviewBadge(currentAttempt)!.cls}>
                      {currentAttempt.review.verdict}
                    </span>
                  </div>
                  <div className="kv-label">Reviewer</div>
                  <div className="kv-value mono">{currentAttempt.review.reviewer_profile}</div>
                  {currentAttempt.review.artifact && (
                    <>
                      <div className="kv-label">报告文件</div>
                      <div className="kv-value mono">{currentAttempt.review.artifact}</div>
                    </>
                  )}
                  <div className="kv-label">审查摘要</div>
                  <div className="kv-value">{currentAttempt.review.summary}</div>
                </div>

                {currentAttempt.review.issues && currentAttempt.review.issues.length > 0 ? (
                  <ul className="event-list">
                    {currentAttempt.review.issues.map((issue, i) => (
                      <li key={i} className="event-item">
                        <div className="event-head">
                          <span className={severityPill(issue.severity)}>
                            {issue.severity || "info"}
                          </span>
                          {issue.file && <span className="mono">{issue.file}</span>}
                        </div>
                        <div style={{ marginTop: 4 }}>{issue.message}</div>
                      </li>
                    ))}
                  </ul>
                ) : (
                  <p className="hint" style={{ margin: 0 }}>
                    未列出具体审查问题。
                  </p>
                )}
              </div>
            )}
          </>
        )}

        {activeTab === "evidence" && (
          <>
            {attempts.length === 0 ? (
              <p className="hint" style={{ margin: 0 }}>
                尚无候选提交与独立验收证据。确认方案并执行第 1 轮后，将在此展示候选 SHA、验收明细与日志。
              </p>
            ) : (
              currentAttempt && (
                <>
                  <div className="kv-grid">
                    <div className="kv-label">候选 SHA</div>
                    <div className="kv-value mono">{currentAttempt.candidate}</div>
                    <div className="kv-label">Builder</div>
                    <div className="kv-value mono">{currentAttempt.builder_profile}</div>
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
                        <div className="kv-label">验收方式</div>
                        <div className="kv-value mono">
                          {currentAttempt.detail.kind === "go-test"
                            ? `go-test: ${currentAttempt.detail.package}.${currentAttempt.detail.test} → ${currentAttempt.detail.target_status || "—"}`
                            : `command: ${(currentAttempt.detail.argv ?? []).join(" ")}`}
                          （退出码：{currentAttempt.detail.exit_code ?? "nil"}）
                        </div>
                        {currentAttempt.detail.failures && currentAttempt.detail.failures.length > 0 && (
                          <>
                            <div className="kv-label">失败用例</div>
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
                        <div className="kv-label">诊断日志</div>
                        <div className="kv-value mono">
                          {currentAttempt.diagnostic_log}（仅供排错，不作为验收依据）
                        </div>
                      </>
                    )}
                  </div>

                  {(currentAttempt.report || currentAttempt.diagnostic_log) && (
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
                          <button
                            type="button"
                            className={`tab-btn ${logStream === "diagnostic" ? "active" : ""}`}
                            disabled={!currentAttempt.diagnostic_log}
                            onClick={() => onChangeLogStream("diagnostic")}
                          >
                            diagnostic.log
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
                          ? "加载日志中…"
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
              )
            )}
          </>
        )}
      </section>
    </div>
  );
};
