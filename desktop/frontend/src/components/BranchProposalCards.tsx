import React, { useState } from "react";
import { CheckCircle2, GitBranch, Loader2, Play, X } from "lucide-react";
import type { AgentEntry, BranchProposal } from "../types";

export interface BranchProposalCardsProps {
  messageId: string;
  proposals: BranchProposal[];
  builderOptions: AgentEntry[];
  defaultWorker: string;
  onLaunch: (messageId: string, proposalId: string, workerProfile: string) => Promise<boolean>;
  onDismiss: (messageId: string, proposalId: string) => Promise<boolean>;
  onDiveIn: (tribId: string) => void;
}

export const BranchProposalCards: React.FC<BranchProposalCardsProps> = ({
  messageId,
  proposals,
  builderOptions,
  defaultWorker,
  onLaunch,
  onDismiss,
  onDiveIn
}) => {
  const [workerById, setWorkerById] = useState<Record<string, string>>({});
  const [busyById, setBusyById] = useState<Record<string, boolean>>({});
  const [launchingAll, setLaunchingAll] = useState(false);

  if (!proposals || proposals.length === 0) return null;

  const pending = proposals.filter((p) => p.status === "proposed");

  const runLaunch = async (p: BranchProposal) => {
    if (busyById[p.id]) return;
    setBusyById((prev) => ({ ...prev, [p.id]: true }));
    const picked = workerById[p.id] || p.worker_profile || defaultWorker;
    try {
      await onLaunch(messageId, p.id, picked);
    } finally {
      setBusyById((prev) => ({ ...prev, [p.id]: false }));
    }
  };

  const runDismiss = async (p: BranchProposal) => {
    if (busyById[p.id]) return;
    setBusyById((prev) => ({ ...prev, [p.id]: true }));
    try {
      await onDismiss(messageId, p.id);
    } finally {
      setBusyById((prev) => ({ ...prev, [p.id]: false }));
    }
  };

  const handleLaunchAll = async () => {
    if (launchingAll || pending.length === 0) return;
    setLaunchingAll(true);
    try {
      await Promise.all(pending.map((p) => runLaunch(p)));
    } finally {
      setLaunchingAll(false);
    }
  };

  return (
    <div className="proposal-cards-wrap">
      <div className="proposal-wrap-head">
        <span className="proposal-wrap-title">
          <GitBranch size={13} />
          <span>协调者拟派并行支流（{proposals.length}）</span>
        </span>
        {pending.length >= 2 && (
          <button
            className="btn sm jade"
            type="button"
            disabled={launchingAll}
            onClick={() => void handleLaunchAll()}
          >
            {launchingAll ? <Loader2 size={12} className="spin" /> : <Play size={12} />}
            <span>全部启动 ({pending.length})</span>
          </button>
        )}
      </div>

      {proposals.map((p) => {
        const busy = Boolean(busyById[p.id]);
        const selectedWorker = workerById[p.id] || p.worker_profile || defaultWorker;

        if (p.status === "launched") {
          return (
            <div key={p.id} className="proposal-card is-launched">
              <div className="proposal-card-row">
                <span className="proposal-status-ok">
                  <CheckCircle2 size={13} />
                  <span>已派发支流：{p.title}</span>
                </span>
                {p.tributary_id && (
                  <button
                    className="btn sm"
                    type="button"
                    onClick={() => onDiveIn(p.tributary_id!)}
                  >
                    <GitBranch size={12} />
                    <span>潜入支流</span>
                  </button>
                )}
              </div>
            </div>
          );
        }

        if (p.status === "dismissed") {
          return (
            <div key={p.id} className="proposal-card is-dismissed">
              <span>已忽略拟派支流：{p.title}</span>
            </div>
          );
        }

        return (
          <div key={p.id} className="proposal-card">
            <div className="proposal-card-head">
              <strong>{p.title}</strong>
            </div>
            <div className="proposal-brief">{p.brief}</div>
            <div className="proposal-card-actions">
              <label className="chip-select">
                <span>Worker</span>
                <select
                  value={selectedWorker}
                  disabled={busy}
                  onChange={(e) =>
                    setWorkerById((prev) => ({ ...prev, [p.id]: e.target.value }))
                  }
                >
                  {builderOptions.map((a) => (
                    <option key={a.profile.id} value={a.profile.id}>
                      {a.profile.id}
                    </option>
                  ))}
                  {selectedWorker &&
                    !builderOptions.some((a) => a.profile.id === selectedWorker) && (
                      <option value={selectedWorker}>{selectedWorker}</option>
                    )}
                </select>
              </label>
              <button
                className="btn sm jade"
                type="button"
                disabled={busy}
                onClick={() => void runLaunch(p)}
              >
                {busy ? <Loader2 size={12} className="spin" /> : <Play size={12} />}
                <span>{busy ? "启动中…" : "启动支流"}</span>
              </button>
              <button
                className="btn sm ghost-btn"
                type="button"
                disabled={busy}
                onClick={() => void runDismiss(p)}
              >
                <X size={12} />
                <span>忽略</span>
              </button>
            </div>
          </div>
        );
      })}
    </div>
  );
};
