import React, { useEffect, useState } from "react";
import { AlertTriangle, Check, ShieldAlert, X } from "lucide-react";
import type { HandoffEnvelope, HandoffPreview, HandoffRiskFlag } from "../types";

export interface HandoffPreviewModalProps {
  envelope?: HandoffEnvelope;
  preview: HandoffPreview;
  availableProfiles?: string[];
  busy?: boolean;
  onCancel: () => void;
  onConfirm: (opts: { targetProfile?: string; confirmedByUser: boolean; expectedContentSHA256: string }) => Promise<void>;
}

const RISK_LABELS: Record<HandoffRiskFlag, string> = {
  stale_candidate: "候选已过期",
  stale_spec: "规约已漂移",
  stale_policy: "策略版本已变更",
  cross_project: "跨项目交接",
  scope_expanded: "范围/角色扩大",
  duplicate: "重复信封",
  guard_paused: "守卫已暂停",
  capability_revoked: "能力已撤权",
  untrusted_origin: "来源不可信",
  incompatible_schema: "版本不兼容"
};

/**
 * 渐进式交接预览弹窗（FLOW-B1 Phase 2 #14）：
 * - 纯展示后端只读裁决与脱敏摘要，不在前端重复判定逻辑；
 * - 需显式确认时强制勾选可撤销绑定后才启用「确认接续」。
 */
export const HandoffPreviewModal: React.FC<HandoffPreviewModalProps> = ({
  envelope,
  preview,
  availableProfiles = [],
  busy = false,
  onCancel,
  onConfirm
}) => {
  const [targetProfile, setTargetProfile] = useState(envelope?.target.executor_profile || "");
  const [confirmed, setConfirmed] = useState(!preview.requires_explicit_approval);

  useEffect(() => {
    setTargetProfile(envelope?.target.executor_profile || "");
    setConfirmed(!preview.requires_explicit_approval);
  }, [preview.handoff_id, preview.requires_explicit_approval, envelope?.target.executor_profile]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape" && !busy) onCancel();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [busy, onCancel]);

  const riskFlags = preview.risk_flags || [];
  const blocked = !preview.can_accept;
  const profileOverridden = Boolean(
    targetProfile &&
      envelope?.target.executor_profile &&
      targetProfile !== envelope.target.executor_profile
  );
  const effectiveRequiresApproval = preview.requires_explicit_approval || profileOverridden;
  const canSubmit = !blocked && !busy && (!effectiveRequiresApproval || confirmed);
  const digest = preview.content_sha256 || envelope?.content_sha256 || "";

  return (
    <div
      className="modal-mask"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget && !busy) onCancel();
      }}
    >
      <div className="modal" role="dialog" aria-modal="true" aria-label="交接信封只读预览">
        <div className="modal-head">
          <div style={{ display: "flex", alignItems: "center", gap: 8 }}>
            {blocked ? <ShieldAlert size={16} /> : <AlertTriangle size={16} />}
            <h3>交接信封只读预览</h3>
            <span className={`pill${blocked ? " red" : effectiveRequiresApproval ? " amber" : " jade"}`}>
              {preview.verdict}
            </span>
          </div>
          <button className="icon-btn" type="button" disabled={busy} onClick={onCancel} aria-label="关闭">
            <X size={14} />
          </button>
        </div>

        <div className="modal-body">
          <div className="field-hint">
            信任边界：{preview.trust_boundary} · 将以新尝试启动（不恢复外部 CLI 会话，不继承旧审批或旧验收）。
          </div>

          {riskFlags.length > 0 && (
            <div className="chip-inline-row">
              {riskFlags.map((flag) => (
                <span key={flag} className={`pill${flag === "guard_paused" || flag === "capability_revoked" || flag === "incompatible_schema" || flag === "untrusted_origin" ? " red" : " amber"}`}>
                  {RISK_LABELS[flag] || flag}
                </span>
              ))}
            </div>
          )}

          {preview.reasons && preview.reasons.length > 0 && (
            <ul style={{ margin: 0, paddingLeft: 18, fontSize: 12 }}>
              {preview.reasons.map((reason, idx) => (
                <li key={idx}>{reason}</li>
              ))}
            </ul>
          )}

          {envelope && (
            <div style={{ fontSize: 12, display: "grid", gap: 4 }}>
              <div><strong>ID：</strong>{envelope.handoff_id}（{envelope.kind}）</div>
              <div><strong>目标：</strong>{envelope.goal}</div>
              <div>
                <strong>来源 → 目标：</strong>
                {envelope.source.role} ({envelope.source.executor_profile || "-"}) → {envelope.target.role} ({targetProfile || "默认"})
              </div>
              {envelope.target.allowed_scope && envelope.target.allowed_scope.length > 0 && (
                <div><strong>允许范围：</strong>{envelope.target.allowed_scope.join(", ")}</div>
              )}
              {envelope.candidate_sha && (
                <div><strong>候选 SHA：</strong><code className="mono">{envelope.candidate_sha.slice(0, 12)}</code></div>
              )}
              {envelope.spec_version ? (
                <div><strong>验收规约：</strong>v{envelope.spec_version}</div>
              ) : null}
              {envelope.blocking_reason && (
                <div><strong>阻塞原因：</strong>{envelope.blocking_reason}</div>
              )}
              {envelope.unfinished_items && envelope.unfinished_items.length > 0 && (
                <div>
                  <strong>未完成项：</strong>
                  {envelope.unfinished_items.join("；")}
                </div>
              )}
              {digest && (
                <div title={digest}>
                  <strong>摘要绑定：</strong><code className="mono">{digest.slice(0, 16)}…</code>
                </div>
              )}
            </div>
          )}

          {!blocked && availableProfiles.length > 0 && (
            <label style={{ fontSize: 12, display: "flex", flexDirection: "column", gap: 4 }}>
              <span>接收执行器</span>
              <select
                value={targetProfile}
                disabled={busy}
                onChange={(e) => {
                  const next = e.target.value;
                  setTargetProfile(next);
                  const nextOverridden = Boolean(
                    next &&
                      envelope?.target.executor_profile &&
                      next !== envelope.target.executor_profile
                  );
                  if (preview.requires_explicit_approval || nextOverridden) {
                    setConfirmed(false);
                  }
                }}
              >
                <option value="">保持信封默认</option>
                {availableProfiles.map((id) => (
                  <option key={id} value={id}>{id}</option>
                ))}
              </select>
            </label>
          )}

          {!blocked && effectiveRequiresApproval && (
            <label style={{ fontSize: 12, display: "flex", gap: 6, alignItems: "flex-start" }}>
              <input
                type="checkbox"
                checked={confirmed}
                disabled={busy}
                onChange={(e) => setConfirmed(e.target.checked)}
              />
              <span>
                我已核对最小脱敏摘要与范围，签署针对本次交接与摘要的可撤销绑定（撤权后立即失效）。
              </span>
            </label>
          )}
        </div>

        <div className="modal-foot">
          <button className="btn sm" type="button" disabled={busy} onClick={onCancel}>
            取消
          </button>
          <button
            className="btn sm jade"
            type="button"
            disabled={!canSubmit}
            onClick={() =>
              void onConfirm({
                targetProfile: targetProfile || undefined,
                confirmedByUser: effectiveRequiresApproval ? confirmed : false,
                expectedContentSHA256: digest
              })
            }
          >
            <Check size={12} />
            <span>{busy ? "启动中…" : "确认接续"}</span>
          </button>
        </div>
      </div>
    </div>
  );
};
