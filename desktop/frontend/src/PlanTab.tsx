import React, { useEffect, useState } from "react";
import { workbenchApi } from "./api";
import type { AppError, LogChunk, PlanRevision, RunView } from "./types";

interface PlanTabProps {
  view: RunView;
  selectedRevision: number;
  onSelectRevision: (rev: number) => void;
  onError: (err: AppError) => void;
}

function revBadge(rev: PlanRevision): { text: string; cls: string } {
  if (rev.confirmed) return { text: "已确认", cls: "pill success" };
  if (rev.feedback) return { text: "已打回", cls: "pill warn" };
  return { text: "待确认", cls: "pill primary" };
}

export const PlanTab: React.FC<PlanTabProps> = ({
  view,
  selectedRevision,
  onSelectRevision,
  onError
}) => {
  const revisions = view.plan_revisions ?? [];
  const activeRev =
    revisions.find((r) => r.revision === selectedRevision) ??
    revisions[revisions.length - 1];

  const [chunk, setChunk] = useState<LogChunk | null>(null);
  const [loading, setLoading] = useState(false);

  useEffect(() => {
    if (!activeRev) {
      setChunk(null);
      return;
    }
    let cancelled = false;
    setLoading(true);
    void workbenchApi
      .readPlanArtifact(view.run_dir, activeRev.revision)
      .then((res) => {
        if (cancelled) return;
        if (res.error) {
          setChunk(null);
          onError(res.error);
          return;
        }
        setChunk(res.chunk ?? null);
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [view.run_dir, activeRev?.revision, activeRev?.artifact, onError]);

  if (revisions.length === 0) {
    return (
      <p className="hint" style={{ margin: 0 }}>
        尚无 Planner 方案修订。在左侧点击「生成第 1 版方案」后，将在此展示方案正文、修订对比与打回意见。
      </p>
    );
  }

  return (
    <div>
      <div className="tabs">
        {revisions.map((rev) => {
          const badge = revBadge(rev);
          return (
            <button
              key={rev.revision}
              type="button"
              className={`tab-btn ${activeRev?.revision === rev.revision ? "active" : ""}`}
              onClick={() => onSelectRevision(rev.revision)}
            >
              <span>第 {rev.revision} 版</span>
              <span className="pill">{rev.planner_profile}</span>
              <span className={badge.cls}>{badge.text}</span>
            </button>
          );
        })}
      </div>

      {activeRev && (
        <>
          <div className="kv-grid" style={{ marginBottom: 10 }}>
            <div className="kv-label">规划器</div>
            <div className="kv-value mono">{activeRev.planner_profile}</div>
            <div className="kv-label">方案文件</div>
            <div className="kv-value mono">{activeRev.artifact}</div>
            {activeRev.feedback && (
              <>
                <div className="kv-label">打回意见</div>
                <div className="kv-value">{activeRev.feedback}</div>
              </>
            )}
          </div>

          {chunk && !chunk.eof && (
            <div className="banner warn" style={{ margin: "0 0 10px" }}>
              <div className="banner-body">
                <div className="banner-title">方案正文超过 64 KiB，已截断展示</div>
                <div className="banner-detail">
                  当前显示 {chunk.next} / {chunk.total} 字节：{chunk.path}
                </div>
              </div>
            </div>
          )}

          <pre className="plan-box">
            {loading ? "加载方案正文中…" : chunk?.content || "（方案正文为空）"}
          </pre>
        </>
      )}
    </div>
  );
};
