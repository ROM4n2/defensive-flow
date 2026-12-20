import React, { useMemo } from "react";
import { GitBranch, GitCommitHorizontal } from "lucide-react";
import type { GitGraphNode, GitGraphView } from "../types";

interface GitGraphTabProps {
  graph: GitGraphView | null;
  loading: boolean;
  error?: string;
  selectedSHA?: string;
  onSelectCommit: (node: GitGraphNode) => void;
}

const LANE_COLORS = ["#2F6F6D", "#A23B30", "#3D6080", "#8C6526", "#5E4F7D"];

interface PositionedRow {
  node: GitGraphNode;
  lane: number;
  edges: { fromLane: number; toLane: number; color: string }[];
}

/** 根据 parent 拓扑做轻量列分配，绘制类似 VS Code Git Graph 的 SVG 轨道。 */
function computeGraphLanes(nodes: GitGraphNode[]): { rows: PositionedRow[]; maxLanes: number } {
  const active: string[] = [];
  const rows: PositionedRow[] = [];
  let maxLanes = 1;

  for (const node of nodes) {
    let lane = active.indexOf(node.sha);
    if (lane === -1) {
      lane = active.length;
      active.push(node.sha);
    }
    const edges: { fromLane: number; toLane: number; color: string }[] = [];
    const parents = node.parents ?? [];

    // 当前提交由其父提交接管轨道（多父 merge 提交新增右侧分支轨）
    if (parents.length === 0) {
      active.splice(lane, 1);
    } else {
      active[lane] = parents[0];
      edges.push({ fromLane: lane, toLane: lane, color: LANE_COLORS[lane % LANE_COLORS.length] });
      for (let p = 1; p < parents.length; p++) {
        const parentSHA = parents[p];
        let pLane = active.indexOf(parentSHA);
        if (pLane === -1) {
          pLane = active.length;
          active.push(parentSHA);
        }
        edges.push({
          fromLane: lane,
          toLane: pLane,
          color: LANE_COLORS[pLane % LANE_COLORS.length]
        });
      }
    }

    // 合并重复指向同一 parent 的空余列
    const dedup = new Set<string>();
    for (let i = active.length - 1; i >= 0; i--) {
      if (dedup.has(active[i])) {
        active.splice(i, 1);
      } else {
        dedup.add(active[i]);
      }
    }

    if (active.length > maxLanes) maxLanes = active.length;
    rows.push({ node, lane, edges });
  }
  return { rows, maxLanes: Math.max(maxLanes, 1) };
}

function formatCommitTime(raw?: string): string {
  if (!raw) return "";
  const d = new Date(raw);
  if (Number.isNaN(d.getTime())) return "";
  return d.toLocaleString("zh-CN", {
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit"
  });
}

export const GitGraphTab: React.FC<GitGraphTabProps> = ({
  graph,
  loading,
  error,
  selectedSHA,
  onSelectCommit
}) => {
  const { rows, maxLanes } = useMemo(
    () => computeGraphLanes(graph?.nodes ?? []),
    [graph?.nodes]
  );

  if (loading && !graph) {
    return <div className="empty-state">正在读取仓库 Git 提交图…</div>;
  }
  if (error) {
    return <div className="empty-state error-text">{error}</div>;
  }
  if (!graph || rows.length === 0) {
    return <div className="empty-state">当前仓库暂无可展示的提交记录。</div>;
  }

  const laneStep = 16;
  const graphWidth = Math.max(40, maxLanes * laneStep + 14);
  const rowH = 54;

  return (
    <div className="rt-scroll">
      <div className="graph-meta-bar">
        <span className="graph-branch">
          <GitBranch size={13} />
          <span>{graph.branch || "DETACHED"}</span>
        </span>
        <span className="muted-sm">
          共 {rows.length} 条提交{graph.truncated ? "（已截断）" : ""} · 点击候选提交查看 Diff
        </span>
      </div>

      <div className="git-graph-list">
        {rows.map(({ node, lane, edges }) => {
          const cx = 12 + lane * laneStep;
          const cy = rowH / 2;
          const color = node.is_delivered || node.verify_outcome === "accepted"
            ? "#2F6F6D"
            : node.verify_outcome === "rejected"
              ? "#A23B30"
              : LANE_COLORS[lane % LANE_COLORS.length];
          const isSelected = selectedSHA === node.sha;

          return (
            <button
              key={node.sha}
              type="button"
              className={`graph-row${isSelected ? " active" : ""}${node.is_current_candidate ? " candidate" : ""}`}
              onClick={() => onSelectCommit(node)}
              title={`${node.sha}\n${node.subject}`}
            >
              <svg
                className="graph-lane-svg"
                width={graphWidth}
                height={rowH}
                viewBox={`0 0 ${graphWidth} ${rowH}`}
                aria-hidden="true"
              >
                {edges.map((edge, idx) => {
                  const x1 = 12 + edge.fromLane * laneStep;
                  const x2 = 12 + edge.toLane * laneStep;
                  if (x1 === x2) {
                    return (
                      <line
                        key={idx}
                        x1={x1}
                        y1={cy}
                        x2={x2}
                        y2={rowH}
                        stroke={edge.color}
                        strokeWidth={1.8}
                        strokeOpacity={0.72}
                      />
                    );
                  }
                  return (
                    <path
                      key={idx}
                      d={`M ${x1} ${cy} C ${x1} ${rowH - 8}, ${x2} ${cy + 8}, ${x2} ${rowH}`}
                      fill="none"
                      stroke={edge.color}
                      strokeWidth={1.6}
                      strokeOpacity={0.65}
                    />
                  );
                })}
                {(node.parents?.length ?? 0) > 0 && (
                  <line
                    x1={cx}
                    y1={0}
                    x2={cx}
                    y2={cy}
                    stroke={color}
                    strokeWidth={1.8}
                    strokeOpacity={0.35}
                  />
                )}
                <circle
                  cx={cx}
                  cy={cy}
                  r={node.is_current_candidate || node.is_base ? 5.5 : 4.2}
                  fill={node.is_current_candidate ? color : "#FFFDF9"}
                  stroke={color}
                  strokeWidth={2}
                />
              </svg>

              <div className="graph-row-content">
                <div className="graph-row-top">
                  <span className="graph-subject">{node.subject}</span>
                </div>
                <div className="graph-row-sub">
                  <span className="mono graph-sha">
                    <GitCommitHorizontal size={11} />
                    {node.short_sha}
                  </span>
                  {node.is_base && <span className="pill">基准</span>}
                  {node.attempt ? (
                    <span className="pill jade">
                      第 {node.attempt} 轮{node.builder_profile ? ` · ${node.builder_profile}` : ""}
                    </span>
                  ) : null}
                  {node.verify_outcome === "accepted" && <span className="pill jade">验收通过</span>}
                  {node.verify_outcome === "rejected" && <span className="pill red">验收未过</span>}
                  {node.review_verdict === "approve" && <span className="pill jade">审查通过</span>}
                  {node.review_verdict === "reject" && <span className="pill red">审查驳回</span>}
                  {node.is_delivered && <span className="pill jade">已交付</span>}
                  {!node.is_delivered && node.is_current_candidate && (
                    <span className="pill amber">当前候选</span>
                  )}
                  {node.refs?.slice(0, 2).map((ref) => (
                    <span key={ref} className="pill ref-pill">
                      {ref}
                    </span>
                  ))}
                  <span className="graph-author">
                    {node.author} {formatCommitTime(node.committed_at)}
                  </span>
                </div>
              </div>
            </button>
          );
        })}
      </div>
    </div>
  );
};
