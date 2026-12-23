import React from "react";
import {
  AlertTriangle,
  Loader2,
  Play,
  RefreshCw,
  ShieldCheck,
  X
} from "lucide-react";
import { useAcceptanceEvidence } from "../hooks/useAcceptanceEvidence";
import { AcceptanceSpecCard } from "./AcceptanceSpecCard";

export interface AcceptanceEvidenceDrawerProps {
  sessionId: string;
  tributaryId: string;
  title?: string;
  onClose: () => void;
}

export const AcceptanceEvidenceDrawer: React.FC<AcceptanceEvidenceDrawerProps> = ({
  sessionId,
  tributaryId,
  title,
  onClose
}) => {
  const acceptance = useAcceptanceEvidence(sessionId, tributaryId, true);
  const { view, loading, error, busy, log, logLoadingId } = acceptance;

  return (
    <div className="acceptance-drawer-overlay" onClick={onClose}>
      <div
        className="acceptance-drawer"
        role="dialog"
        aria-label="验收证据详情"
        onClick={(event) => event.stopPropagation()}
      >
        <div className="acceptance-drawer-head">
          <div className="acceptance-drawer-title-row">
            <ShieldCheck size={15} />
            <span className="acceptance-drawer-title">
              {title ? `验收证据 · ${title}` : "验收证据"}
            </span>
            {view && (
              <span
                className={`acceptance-badge ${
                  view.all_required_passed ? "ok" : view.has_evidence ? "warn" : "muted"
                }`}
              >
                {view.summary}
              </span>
            )}
          </div>
          <button
            className="btn sm acceptance-drawer-close"
            type="button"
            onClick={onClose}
            aria-label="关闭验收证据"
          >
            <X size={13} />
          </button>
        </div>

        <div className="acceptance-toolbar">
          <button
            className="btn sm"
            type="button"
            disabled={loading || busy === "verify"}
            onClick={() => void acceptance.refresh()}
          >
            {loading ? <Loader2 size={12} className="spin" /> : <RefreshCw size={12} />}
            <span>刷新</span>
          </button>
          <button
            className="btn sm jade"
            type="button"
            disabled={busy === "verify" || !view?.has_spec}
            onClick={() => void acceptance.verify()}
          >
            {busy === "verify" ? <Loader2 size={12} className="spin" /> : <Play size={12} />}
            <span>{busy === "verify" ? "核验中…" : "独立检出核验"}</span>
          </button>
        </div>

        <div className="acceptance-drawer-body">
          {error && (
            <div className="acceptance-error">
              <AlertTriangle size={13} />
              <span>{error.message}</span>
            </div>
          )}

          {loading && !view ? (
            <div className="acceptance-spec-meta">
              <Loader2 size={13} className="spin" />
              <span>正在读取验收规约与证据…</span>
            </div>
          ) : view ? (
            <AcceptanceSpecCard
              view={view}
              busy={busy}
              logLoadingId={logLoadingId}
              onConfirmManual={acceptance.confirmManual}
              onReadLog={(criterionId) => void acceptance.readLog(criterionId)}
            />
          ) : null}

          {log && (
            <div className="acceptance-log-panel">
              <div className="acceptance-log-head">
                <div className="acceptance-criterion-title-row">
                  <span className="acceptance-criterion-title mono">{log.criterion_id}</span>
                  <span className={`acceptance-status ${log.status}`}>{log.status}</span>
                  <span className="pill">{log.kind}</span>
                </div>
                <button
                  className="btn sm"
                  type="button"
                  onClick={acceptance.clearLog}
                >
                  收起日志
                </button>
              </div>
              <div className="acceptance-criterion-meta mono">
                <span>候选 {log.candidate_sha}</span>
                <span>规约 v{log.spec_version}</span>
                <span>证据 {log.evidence_ref || "-"}</span>
                {log.reused_from && <span>复用 {log.reused_from}</span>}
                <span>退出码 {log.exit_code ?? "-"}</span>
                {log.truncated && <span>输出已截断</span>}
              </div>
              {log.argv && log.argv.length > 0 && (
                <div className="acceptance-log-argv mono">{log.argv.join(" ")}</div>
              )}
              {log.stdout && <pre className="acceptance-log-pre">{log.stdout}</pre>}
              {log.stderr && <pre className="acceptance-log-pre error-text">{log.stderr}</pre>}
            </div>
          )}
        </div>
      </div>
    </div>
  );
};
