import React from "react";
import { Compass, GitBranch, Plus, Waves } from "lucide-react";
import type { TributarySummary } from "../types";

export interface RiverStreamMapProps {
  tributaries: TributarySummary[];
  activeLane: string;
  onSelectLane: (laneId: string) => void;
  onOpenNewTributary: () => void;
}

function tierDotClass(t: TributarySummary): string {
  if (t.status === "running") return "river-dot running";
  if (t.confluence_tier === "L2" || t.status === "error") return "river-dot l2";
  if (t.confluence_tier === "L1" || t.status === "needs_attention") return "river-dot l1";
  if (t.status === "cancelled") return "river-dot cancelled";
  return "river-dot l0";
}

function tierShortLabel(t: TributarySummary): string {
  if (t.status === "running") return "运行中";
  if (t.status === "cancelled") return "已取消";
  if (t.confluence_tier === "L2") return "L2";
  if (t.confluence_tier === "L1") return "L1";
  if (t.absorbed) return "已汇入";
  if (t.confluence_tier === "L0") return "L0";
  return "";
}

function acceptanceShortLabel(t: TributarySummary): string {
  const acc = t.acceptance;
  if (!acc?.has_spec) return "";
  if (!acc.has_evidence) return `验收 v${acc.spec_version ?? "?"} 未验证`;
  const total =
    acc.counts.passed +
    acc.counts.failed +
    acc.counts.unverified +
    acc.counts.pending_manual +
    acc.counts.blocked;
  return `验收 ${acc.counts.passed}/${total}`;
}

function acceptanceBadgeClass(t: TributarySummary): string {
  const acc = t.acceptance;
  if (acc?.all_required_passed) return "ok";
  if (acc?.has_evidence) return "warn";
  return "muted";
}

/**
 * 形态甲顶部极简「河道地图条」：
 * - 单一真源来自 SessionView.tributaries 与 tributary:updated 实时推送。
 * - 点击任意支流胶囊即可平滑潜入该支流独立对话视图。
 */
export const RiverStreamMap: React.FC<RiverStreamMapProps> = ({
  tributaries,
  activeLane,
  onSelectLane,
  onOpenNewTributary
}) => {
  return (
    <div className="river-map-strip" role="navigation" aria-label="河道地图">
      <button
        type="button"
        className={`river-chip main${activeLane === "main" ? " active" : ""}`}
        onClick={() => onSelectLane("main")}
      >
        <Compass size={12} />
        <span>主河道</span>
      </button>

      {tributaries.length > 0 && <span className="river-sep" aria-hidden="true" />}

      <div className="river-chips-scroll">
        {tributaries.map((t) => {
          const badge = tierShortLabel(t);
          return (
            <button
              key={t.id}
              type="button"
              className={`river-chip trib${activeLane === t.id ? " active" : ""}${t.confluence_tier === "L2" ? " is-l2" : ""}`}
              title={`${t.title}（${t.worker_profile}）`}
              onClick={() => onSelectLane(t.id)}
            >
              <span className={tierDotClass(t)} />
              <span className="river-chip-title truncate">{t.title}</span>
              {badge && <span className="river-chip-badge">{badge}</span>}
              {t.acceptance?.has_spec && (
                <span
                  className={`river-chip-acc ${acceptanceBadgeClass(t)}`}
                  title={t.acceptance.label}
                >
                  {acceptanceShortLabel(t)}
                </span>
              )}
            </button>
          );
        })}
      </div>

      <button
        type="button"
        className="river-new-btn"
        title="开启并行隔离支流（不阻塞主河道）"
        onClick={onOpenNewTributary}
      >
        <Plus size={12} />
        <span>新支流</span>
      </button>
    </div>
  );
};

export interface LiveTributaryWaterCardsProps {
  tributaries: TributarySummary[];
  onDiveIn: (tribId: string) => void;
}

/**
 * 主河道底部实时呈现正在运行的支流「活体水牌」，
 * 严格派生自 SessionView.tributaries，绝不向主河道 JSONL 写入临时假消息。
 */
export const LiveTributaryWaterCards: React.FC<LiveTributaryWaterCardsProps> = ({
  tributaries,
  onDiveIn
}) => {
  const running = tributaries.filter((t) => t.status === "running");
  if (running.length === 0) return null;

  return (
    <div className="water-cards-wrap">
      {running.map((t) => (
        <button
          key={t.id}
          type="button"
          className="water-card"
          onClick={() => onDiveIn(t.id)}
        >
          <span className="water-card-left">
            <Waves size={13} className="water-card-icon" />
            <span className="water-card-label">运行中支流</span>
            <span className="water-card-title truncate">{t.title}</span>
          </span>
          <span className="water-card-right">
            <span className="mono muted-sm">{t.worker_profile}</span>
            {t.worktree_branch && (
              <span className="water-card-branch mono">
                <GitBranch size={11} />
                <span>{t.worktree_branch.replace(/^dfs-flow\//, "")}</span>
              </span>
            )}
            <span className="pill jade">点击潜入</span>
          </span>
        </button>
      ))}
    </div>
  );
};
