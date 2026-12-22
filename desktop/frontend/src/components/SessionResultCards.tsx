import React, { useState } from "react";
import {
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  Copy,
  FileDiff,
  GitBranch,
  Loader2,
  Play,
  Terminal,
  XCircle
} from "lucide-react";
import type { SessionVerifyCard, WorkerDispatchCard } from "../types";

export const WorkerResultCardView: React.FC<{
  card: WorkerDispatchCard;
  onInspectDiff: (card: WorkerDispatchCard) => void;
  onRunVerify: () => Promise<boolean> | void;
  onOpenWorktreeTerminal: (dir: string) => Promise<boolean> | void;
  onCopyText: (text: string, label: string) => void;
}> = ({ card, onInspectDiff, onRunVerify, onOpenWorktreeTerminal, onCopyText }) => {
  const [busyKey, setBusyKey] = useState("");
  const shortSHA = card.commit_sha ? card.commit_sha.slice(0, 8) : "";
  const totalAdd = (card.files ?? []).reduce((acc, f) => acc + f.additions, 0);
  const totalDel = (card.files ?? []).reduce((acc, f) => acc + f.deletions, 0);

  const runAction = async (key: string, fn: () => Promise<boolean> | void) => {
    if (busyKey) return;
    setBusyKey(key);
    try {
      await fn();
    } finally {
      setBusyKey("");
    }
  };

  return (
    <div className="worker-card">
      <div className="worker-card-head">
        <span className="worker-card-title">
          <GitBranch size={13} />
          <span>Worker · {card.profile_id}</span>
        </span>
        <span className={`pill${card.error ? " red" : card.no_edit ? "" : " jade"}`}>
          {card.error ? "提交异常" : card.no_edit ? "无文件改动" : `commit ${shortSHA}`}
        </span>
      </div>

      <div className="worker-card-brief">{card.brief}</div>

      {card.files && card.files.length > 0 && (
        <div className="worker-files-list">
          <div className="worker-files-meta">
            <span>改动 {card.files.length} 个文件</span>
            <span className="mono">
              <span className="diff-add">+{totalAdd}</span>{" "}
              <span className="diff-del">-{totalDel}</span>
            </span>
          </div>
          {card.files.slice(0, 8).map((f) => (
            <div key={f.path} className="worker-file-row mono">
              <span className="truncate">{f.path}</span>
              <span>
                <span className="diff-add">+{f.additions}</span>{" "}
                <span className="diff-del">-{f.deletions}</span>
              </span>
            </div>
          ))}
        </div>
      )}

      {card.error && <div className="chat-error-text">{card.error}</div>}

      <div className="worker-card-actions">
        {card.commit_sha && (
          <button className="btn sm" type="button" onClick={() => onInspectDiff(card)}>
            <FileDiff size={12} />
            <span>核对 Diff</span>
          </button>
        )}
        {card.worktree_dir && (
          <button
            className="btn sm"
            type="button"
            disabled={busyKey === "verify"}
            onClick={() => void runAction("verify", onRunVerify)}
          >
            {busyKey === "verify" ? <Loader2 size={12} className="spin" /> : <Play size={12} />}
            <span>{busyKey === "verify" ? "运行中…" : "运行测试"}</span>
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
            {busyKey === "term" ? <Loader2 size={12} className="spin" /> : <Terminal size={12} />}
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
                "已复制本地合并命令（不自动合并）"
              )
            }
          >
            <Copy size={12} />
            <span>复制合并命令</span>
          </button>
        )}
      </div>
    </div>
  );
};

export const VerifyResultCardView: React.FC<{ card: SessionVerifyCard; currentSHA?: string }> = ({ card, currentSHA }) => {
  const historical = Boolean(card.stale || (currentSHA !== undefined && card.commit_sha !== currentSHA));
  const [open, setOpen] = useState(!card.passed);
  const cmdStr = card.command.join(" ");
  return (
    <div className={`verify-card${historical ? "" : card.passed ? " pass" : " fail"}`}>
      <button type="button" className="verify-card-head" onClick={() => setOpen((o) => !o)}>
        <span className="verify-card-left">
          {card.passed ? <CheckCircle2 size={13} /> : <XCircle size={13} />}
          <span className="mono truncate">{cmdStr}</span>
        </span>
        <span className="verify-card-right">
          {card.commit_sha && <span className="muted-sm mono" title={card.commit_sha}>{card.commit_sha.slice(0, 8)}</span>}
          <span className={`pill${historical ? "" : card.passed ? " jade" : " red"}`}>
            {historical ? `历史结果 · ${card.passed ? "通过" : `退出码 ${card.exit_code}`}` : card.passed ? "通过" : `退出码 ${card.exit_code}`}
          </span>
          <span className="muted-sm mono">{(card.duration_ms / 1000).toFixed(1)}s</span>
          {open ? <ChevronDown size={12} /> : <ChevronRight size={12} />}
        </span>
      </button>
      {open && card.output && <pre className="chat-tool-detail">{card.output}</pre>}
    </div>
  );
};
