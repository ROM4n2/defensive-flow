import React from "react";
import { Check, ShieldAlert, X } from "lucide-react";
import type { PendingAction, TributarySnapshot } from "../types";

export interface GuardApprovalBannerProps {
  tributary: TributarySnapshot;
  approvals: PendingAction[];
  busyKey: string;
  onResolveApproval: (tribId: string, action: PendingAction, allow: boolean) => Promise<boolean>;
}

/**
 * 严格守卫渐进式横幅（Wave 2B FLOW-B2 #18）：
 * - 常态静默无噪；仅在存在待审批 guard_approval 或 paused_guard_failure 时展示紧凑提示。
 */
export const GuardApprovalBanner: React.FC<GuardApprovalBannerProps> = ({
  tributary,
  approvals,
  busyKey,
  onResolveApproval
}) => {
  const isPaused =
    tributary.phase === "paused_guard_failure" ||
    tributary.guard_state === "paused_guard_failure";

  if (!isPaused && approvals.length === 0) {
    return null;
  }

  return (
    <div className="guard-banner">
      {isPaused && (
        <div className="guard-banner-paused">
          <ShieldAlert size={14} />
          <span className="guard-banner-title">
            严格守卫已暂停（paused_guard_failure）· 策略 {tributary.policy_version || "default"}，已阻断后续受保护操作
          </span>
        </div>
      )}
      {approvals.map((action) => {
        const busy = busyKey === `guard:${action.action_id}`;
        return (
          <div key={action.action_id} className="guard-banner-item">
            <div className="guard-banner-info">
              <span className="guard-banner-title">{action.title}</span>
              <span className="guard-banner-meta">
                策略 {action.policy_version || "-"} · 尝试 {action.attempt_id || "-"}
                {action.reason ? ` · ${action.reason}` : ""}
              </span>
            </div>
            <div className="guard-banner-actions">
              <button
                className="btn sm jade"
                type="button"
                disabled={busy}
                onClick={() => void onResolveApproval(tributary.tributary_id, action, true)}
              >
                <Check size={12} />
                <span>允许一次</span>
              </button>
              <button
                className="btn sm"
                type="button"
                disabled={busy}
                onClick={() => void onResolveApproval(tributary.tributary_id, action, false)}
              >
                <X size={12} />
                <span>拒绝</span>
              </button>
            </div>
          </div>
        );
      })}
    </div>
  );
};
