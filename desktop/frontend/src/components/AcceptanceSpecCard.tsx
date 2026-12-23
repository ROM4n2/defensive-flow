import React from "react";
import {
  AlertTriangle,
  CheckCircle2,
  FileText,
  Loader2,
  Play,
  ShieldCheck
} from "lucide-react";
import type { AcceptanceView, CriterionEvidence, CriterionSpec } from "../types";

export interface AcceptanceSpecCardProps {
  view: AcceptanceView;
  busy?: string;
  logLoadingId?: string;
  onConfirmManual?: (
    criterionId: string,
    candidateSha: string,
    specVersion: number
  ) => Promise<boolean>;
  onReadLog?: (criterionId: string) => void;
}

function shortSHA(sha?: string): string {
  if (!sha) return "-";
  return sha.length > 12 ? sha.slice(0, 12) : sha;
}

function statusLabel(status: string): string {
  switch (status) {
    case "passed":
      return "通过";
    case "failed":
      return "失败";
    case "pending_manual":
      return "待人工确认";
    case "blocked":
      return "阻断";
    default:
      return "未验证";
  }
}

function evidenceFor(view: AcceptanceView, criterionId: string): CriterionEvidence | undefined {
  return view.table?.items.find((item) => item.criterion_id === criterionId);
}

function effectiveStatus(criterion: CriterionSpec, evidence?: CriterionEvidence): string {
  if (evidence?.status) return evidence.status;
  if (criterion.kind === "manual") return "pending_manual";
  return "unverified";
}

export const AcceptanceSpecCard: React.FC<AcceptanceSpecCardProps> = ({
  view,
  busy,
  logLoadingId,
  onConfirmManual,
  onReadLog
}) => {
  if (!view.has_spec || !view.spec) {
    return (
      <div className="acceptance-spec-card">
        <div className="acceptance-spec-head">
          <ShieldCheck size={14} />
          <span className="acceptance-spec-title">尚未确认验收规约</span>
        </div>
        <div className="acceptance-spec-meta mono">{view.summary}</div>
      </div>
    );
  }

  const criteria = view.spec.criteria ?? [];
  const canConfirmManual =
    Boolean(onConfirmManual) &&
    view.is_current &&
    view.has_evidence &&
    Boolean(view.candidate_sha) &&
    Boolean(view.spec_version);

  return (
    <div className="acceptance-spec-card">
      <div className="acceptance-spec-head">
        <ShieldCheck size={14} />
        <span className="acceptance-spec-title">验收规约 v{view.spec_version}</span>
        <span
          className={`acceptance-badge ${
            view.all_required_passed ? "ok" : view.has_evidence ? "warn" : "muted"
          }`}
        >
          {view.all_required_passed ? "必过项通过" : view.has_evidence ? "存在未满足项" : "未验证"}
        </span>
        {!view.is_current && <span className="acceptance-badge muted">历史版本</span>}
      </div>

      <div className="acceptance-spec-meta mono">
        <span>候选 {shortSHA(view.candidate_sha)}</span>
        <span>规约 SHA {shortSHA(view.spec_sha256)}</span>
        <span>通过 {view.counts.passed} · 待人工 {view.counts.pending_manual} · 失败 {view.counts.failed} · 未验证 {view.counts.unverified} · 阻断 {view.counts.blocked}</span>
      </div>

      {view.gate_reason && (
        <div className="acceptance-spec-meta">
          <AlertTriangle size={12} />
          <span>{view.gate_reason}</span>
        </div>
      )}

      <div className="acceptance-criteria">
        {criteria.map((criterion) => {
          const evidence = evidenceFor(view, criterion.id);
          const status = effectiveStatus(criterion, evidence);
          const manualBusy = busy === `manual:${criterion.id}`;
          const logBusy = logLoadingId === criterion.id;
          const canManual =
            criterion.kind === "manual" &&
            evidence?.status === "pending_manual" &&
            canConfirmManual &&
            Boolean(onConfirmManual);
          const canLog = Boolean(onReadLog) && Boolean(evidence?.evidence_ref);
          return (
            <div key={criterion.id} className="acceptance-criterion">
              <div className="acceptance-criterion-main">
                <div className="acceptance-criterion-title-row">
                  {status === "passed" ? (
                    <CheckCircle2 size={13} />
                  ) : status === "failed" || status === "blocked" ? (
                    <AlertTriangle size={13} />
                  ) : (
                    <ShieldCheck size={13} />
                  )}
                  <span className="acceptance-criterion-title">{criterion.title || criterion.id}</span>
                  <span className={`acceptance-status ${status}`}>{statusLabel(status)}</span>
                  <span className="pill">{criterion.kind}</span>
                  <span className="pill">{criterion.required ? "必过" : "可选"}</span>
                </div>
                <div className="acceptance-criterion-meta mono">
                  <span>id {criterion.id}</span>
                  <span>候选 {shortSHA(evidence?.candidate_sha ?? view.candidate_sha)}</span>
                  <span>规约 v{evidence?.spec_version ?? view.spec_version}</span>
                  <span>证据 {evidence?.evidence_ref || "-"}</span>
                  {evidence?.reused_from && <span>复用 {evidence.reused_from}</span>}
                </div>
                {(evidence?.summary || criterion.description) && (
                  <div className="acceptance-criterion-summary">
                    {evidence?.summary || criterion.description}
                  </div>
                )}
              </div>
              <div className="acceptance-criterion-actions">
                {canLog && (
                  <button
                    className="btn sm"
                    type="button"
                    disabled={logBusy}
                    onClick={() => onReadLog?.(criterion.id)}
                  >
                    {logBusy ? <Loader2 size={12} className="spin" /> : <FileText size={12} />}
                    <span>{logBusy ? "读取中…" : "查看日志"}</span>
                  </button>
                )}
                {canManual && (
                  <button
                    className="btn sm jade"
                    type="button"
                    disabled={manualBusy}
                    onClick={() =>
                      void onConfirmManual?.(
                        criterion.id,
                        view.candidate_sha!,
                        view.spec_version!
                      )
                    }
                  >
                    {manualBusy ? <Loader2 size={12} className="spin" /> : <Play size={12} />}
                    <span>{manualBusy ? "确认中…" : "人工确认"}</span>
                  </button>
                )}
              </div>
            </div>
          );
        })}
      </div>

      {view.history && view.history.length > 0 && (
        <div className="acceptance-history">
          {view.history.map((h) => (
            <div key={h.spec_version} className="acceptance-history-item">
              <span className="mono">v{h.spec_version}</span>
              <span className="mono">{shortSHA(h.spec_sha256)}</span>
              <span>{h.summary || (h.has_table ? "已有证据" : "未验证")}</span>
            </div>
          ))}
        </div>
      )}
    </div>
  );
};
