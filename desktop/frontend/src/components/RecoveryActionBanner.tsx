import React, { useState } from "react";
import { AlertTriangle, CheckCircle2, ChevronDown, ChevronRight, FolderOpen, RefreshCw, ShieldAlert, XCircle } from "lucide-react";
import type { TributarySnapshot } from "../types";

export interface RecoveryActionBannerProps {
  tributary: TributarySnapshot;
  busyKey: string;
  onReconcile: (tribId: string) => Promise<boolean>;
  onClaimCandidate: (tribId: string, attemptId?: string) => Promise<boolean>;
  onAbandonAttempt: (tribId: string, attemptId?: string) => Promise<boolean>;
  onOpenWorktree: (dir: string) => Promise<boolean>;
}

/**
 * 渐进式异常恢复横幅（Wave 2A FLOW-B1 #14 + FLOW-B3 #17）：
 * - 常态支流保持静默无噪；仅 needs_confirmation / incompatible_schema / corrupt_record 时出现紧凑提示；
 * - 点击展开观测到的 Git 现场事实，并明确区分「执行器已退出」与「独立验收通过」。
 */
export const RecoveryActionBanner: React.FC<RecoveryActionBannerProps> = ({
  tributary,
  busyKey,
  onReconcile,
  onClaimCandidate,
  onAbandonAttempt,
  onOpenWorktree
}) => {
  const [expanded, setExpanded] = useState(false);
  const recovery = tributary.recovery;
  const needsBanner =
    tributary.phase === "needs_confirmation" ||
    recovery?.disposition === "needs_confirmation" ||
    recovery?.disposition === "incompatible_schema" ||
    recovery?.disposition === "corrupt_record";

  if (!needsBanner || !recovery) {
    return null;
  }

  const isIncompatible = recovery.disposition === "incompatible_schema";
  const isCorrupt = recovery.disposition === "corrupt_record";
  const busy = Boolean(busyKey);
  const headline = isIncompatible
    ? `检查点版本不兼容（磁盘 v${recovery.disk_schema_version ?? "?"} · 支持 v${recovery.supported_min ?? 1}..v${recovery.supported_max ?? 1}）`
    : isCorrupt
      ? "检查点记录损坏（原文件已原样保留）"
      : "恢复现场待人工确认（未清理工作树、未自动重派）";

  return (
    <div className="recovery-banner">
      <div className="recovery-banner-head">
        <button
          className="recovery-toggle"
          type="button"
          onClick={() => setExpanded((v) => !v)}
        >
          {expanded ? <ChevronDown size={13} /> : <ChevronRight size={13} />}
          {isIncompatible || isCorrupt ? <ShieldAlert size={14} /> : <AlertTriangle size={14} />}
          <span className="recovery-title">{headline}</span>
        </button>
        <div className="recovery-status-pills">
          {tributary.executor_exited && (
            <span className="recovery-pill">
              执行器已退出（{tributary.executor_outcome || "exited"}）
            </span>
          )}
          <span className={tributary.acceptance?.all_required_passed ? "recovery-pill ok" : "recovery-pill warn"}>
            {tributary.acceptance?.all_required_passed ? "独立验收通过" : "尚未通过独立验收"}
          </span>
        </div>
      </div>

      {recovery.reason && <div className="recovery-reason">{recovery.reason}</div>}

      <div className="recovery-actions">
        {!isIncompatible && !isCorrupt && recovery.can_claim_candidate && (
          <button
            className="btn sm jade"
            type="button"
            disabled={busy}
            onClick={() => void onClaimCandidate(tributary.tributary_id, recovery.attempt_id)}
          >
            <CheckCircle2 size={12} />
            <span>认领当前候选并独立验收</span>
          </button>
        )}
        {!isIncompatible && !isCorrupt && (
          <button
            className="btn sm"
            type="button"
            disabled={busy}
            onClick={() => void onReconcile(tributary.tributary_id)}
          >
            <RefreshCw size={12} />
            <span>重新核对</span>
          </button>
        )}
        {recovery.worktree_path && (
          <button
            className="btn sm"
            type="button"
            disabled={busy}
            onClick={() => void onOpenWorktree(recovery.worktree_path!)}
          >
            <FolderOpen size={12} />
            <span>打开目录人工处理</span>
          </button>
        )}
        {!isIncompatible && !isCorrupt && (
          <button
            className="btn sm"
            type="button"
            disabled={busy}
            onClick={() => void onAbandonAttempt(tributary.tributary_id, recovery.attempt_id)}
          >
            <XCircle size={12} />
            <span>放弃旧尝试</span>
          </button>
        )}
      </div>

      {expanded && (
        <div className="recovery-facts">
          <div className="recovery-fact-row">
            <span>预期分支</span>
            <span className="mono">{recovery.expected_branch || "-"}</span>
          </div>
          <div className="recovery-fact-row">
            <span>实际分支</span>
            <span className="mono">{recovery.actual_branch || "-"}</span>
          </div>
          <div className="recovery-fact-row">
            <span>起始提交</span>
            <span className="mono">{recovery.start_sha ? recovery.start_sha.slice(0, 12) : "-"}</span>
          </div>
          <div className="recovery-fact-row">
            <span>当前 HEAD</span>
            <span className="mono">{recovery.head_sha ? recovery.head_sha.slice(0, 12) : "-"}</span>
          </div>
          {(recovery.dirty_paths?.length ?? 0) > 0 && (
            <div className="recovery-fact-row">
              <span>未提交文件</span>
              <span className="mono">{recovery.dirty_paths!.slice(0, 6).join(", ")}</span>
            </div>
          )}
        </div>
      )}
    </div>
  );
};
