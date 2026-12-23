import React, { useState } from "react";
import {
  AlertTriangle,
  ArrowDownLeft,
  CheckCircle2,
  Copy,
  FileDiff,
  GitBranch,
  Loader2,
  Play,
  ShieldCheck,
  Sparkles,
  Terminal,
  Waves
} from "lucide-react";
import type { ConfluenceCard } from "../types";
import { AcceptanceEvidenceDrawer } from "./AcceptanceEvidenceDrawer";

export interface ConfluenceCardViewProps {
  card: ConfluenceCard;
  sessionId?: string;
  onDiveIn: (tribId: string) => void;
  onAbsorb: (tribId: string) => Promise<boolean>;
  onInspectDiff: (card: ConfluenceCard) => void;
  onRunVerify: (tribId: string) => Promise<boolean>;
  onOpenWorktreeTerminal: (dir: string) => Promise<boolean>;
  onCopyText: (text: string, label: string) => void;
}

const TIER_META: Record<string, { label: string; cls: string }> = {
  L0: { label: "L0 · 平静汇流", cls: "tier-l0" },
  L1: { label: "L1 · 支流内消化", cls: "tier-l1" },
  L2: { label: "L2 · 需主河道共议", cls: "tier-l2" }
};

export const ConfluenceCardView: React.FC<ConfluenceCardViewProps> = ({
  card,
  sessionId,
  onDiveIn,
  onAbsorb,
  onInspectDiff,
  onRunVerify,
  onOpenWorktreeTerminal,
  onCopyText
}) => {
  const [busyKey, setBusyKey] = useState<string>("");
  const [showAcceptance, setShowAcceptance] = useState(false);
  const meta = TIER_META[card.tier] ?? { label: card.tier || "汇流", cls: "tier-l0" };
  const totalAdd = (card.files ?? []).reduce((acc, f) => acc + f.additions, 0);
  const totalDel = (card.files ?? []).reduce((acc, f) => acc + f.deletions, 0);
  const shortSHA = card.commit_sha ? card.commit_sha.slice(0, 8) : "";
  const acceptance = card.acceptance;
  const acceptanceBadgeClass = acceptance?.all_required_passed
    ? "ok"
    : acceptance?.has_evidence
      ? "warn"
      : "muted";

  const runAction = async (key: string, fn: () => Promise<boolean>) => {
    if (busyKey) return;
    setBusyKey(key);
    try {
      await fn();
    } finally {
      setBusyKey("");
    }
  };

  return (
    <div className={`confluence-card ${meta.cls}`}>
      <div className="confluence-head">
        <div className="confluence-title-row">
          {card.tier === "L2" ? <AlertTriangle size={14} /> : <Waves size={14} />}
          <span className="confluence-title">{card.title}</span>
          <span className={`confluence-tier-pill ${meta.cls}`}>{meta.label}</span>
        </div>
        <div className="confluence-meta mono">
          <span>{card.worker_profile}</span>
          {shortSHA && <span>commit {shortSHA}</span>}
          {card.no_edit && <span>无代码改动</span>}
          {!card.no_edit && (card.files?.length ?? 0) > 0 && (
            <span>
              {card.files!.length} 文件{" "}
              <span className="diff-add">+{totalAdd}</span>{" "}
              <span className="diff-del">-{totalDel}</span>
            </span>
          )}
          {card.verify_ran && (
            <span className={card.verify_passed ? "verify-ok" : "verify-bad"}>
              {card.verify_passed ? "验证通过" : `验证失败(${card.verify_exit_code})`}
            </span>
          )}
          {acceptance && (
            <span
              className={`acceptance-badge ${acceptanceBadgeClass}`}
              title={acceptance.gate_reason || acceptance.label}
            >
              {acceptance.label}
            </span>
          )}
        </div>
      </div>

      {card.reason && <div className="confluence-reason">{card.reason}</div>}

      {card.summary && <div className="confluence-summary">{card.summary}</div>}

      {card.systemic_suggestion && (
        <div className="confluence-systemic">
          <div className="confluence-systemic-head">
            <Sparkles size={12} />
            <span>体系改进建议（主动上浮）</span>
          </div>
          <div className="confluence-systemic-body">{card.systemic_suggestion}</div>
        </div>
      )}

      <div className="confluence-actions">
        <button
          className="btn sm"
          type="button"
          onClick={() => onDiveIn(card.tributary_id)}
        >
          <GitBranch size={12} />
          <span>潜入支流</span>
        </button>

        <button
          className={`btn sm${card.absorbed ? "" : " jade"}`}
          type="button"
          disabled={card.absorbed || busyKey === "absorb"}
          onClick={() => void runAction("absorb", () => onAbsorb(card.tributary_id))}
        >
          {busyKey === "absorb" ? (
            <Loader2 size={12} className="spin" />
          ) : card.absorbed ? (
            <CheckCircle2 size={12} />
          ) : (
            <ArrowDownLeft size={12} />
          )}
          <span>{card.absorbed ? "已汇入主线" : "汇入主线"}</span>
        </button>

        {card.commit_sha && (
          <button
            className="btn sm"
            type="button"
            onClick={() => onInspectDiff(card)}
          >
            <FileDiff size={12} />
            <span>核对 Diff</span>
          </button>
        )}

        {card.worktree_dir && (
          <button
            className="btn sm"
            type="button"
            disabled={busyKey === "verify"}
            onClick={() => void runAction("verify", () => onRunVerify(card.tributary_id))}
          >
            {busyKey === "verify" ? <Loader2 size={12} className="spin" /> : <Play size={12} />}
            <span>{busyKey === "verify" ? "运行中…" : "运行测试"}</span>
          </button>
        )}

        {sessionId && acceptance && (
          <button
            className="btn sm"
            type="button"
            onClick={() => setShowAcceptance(true)}
          >
            <ShieldCheck size={12} />
            <span>验收详情</span>
          </button>
        )}

        {card.worktree_dir && (
          <button
            className="btn sm"
            type="button"
            disabled={busyKey === "term"}
            onClick={() =>
              void runAction("term", () => onOpenWorktreeTerminal(card.worktree_dir!))
            }
          >
            {busyKey === "term" ? (
              <Loader2 size={12} className="spin" />
            ) : (
              <Terminal size={12} />
            )}
            <span>{busyKey === "term" ? "打开中…" : "打开 Worktree"}</span>
          </button>
        )}

        {card.commit_sha && (
          <button
            className="btn sm"
            type="button"
            onClick={() =>
              onCopyText(
                `git merge --ff-only ${card.commit_sha}`,
                "已复制本地合并命令（绝不自动合并）"
              )
            }
          >
            <Copy size={12} />
            <span>复制合并命令</span>
          </button>
        )}
      </div>

      {showAcceptance && sessionId && (
        <AcceptanceEvidenceDrawer
          sessionId={sessionId}
          tributaryId={card.tributary_id}
          title={card.title}
          onClose={() => setShowAcceptance(false)}
        />
      )}
    </div>
  );
};
