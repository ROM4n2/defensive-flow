import React, { useEffect, useMemo, useState } from "react";
import { Copy, ExternalLink, FileDiff, GitBranch, GitCommitHorizontal, X } from "lucide-react";
import { workbenchApi } from "../api";
import type { CommitDetail, GitGraphNode, GitGraphView } from "../types";

interface GitGraphTabProps {
  graph: GitGraphView | null;
  repo?: string;
  runDir?: string;
  loading: boolean;
  error?: string;
  selectedSHA?: string;
  onSelectCommit: (node: GitGraphNode) => void;
  onOpenAttemptDiff?: (attempt: number) => void;
  onOpenCommitInDiff?: (detail: CommitDetail) => void;
  onOpenRepoFile?: (path: string) => void;
}

const LANE_COLORS = ["#2563EB", "#16A34A", "#D97706", "#9333EA", "#DC2626", "#0891B2"];

interface EdgeSeg {
  fromLane: number;
  toLane: number;
  color: string;
  kind: "in" | "pass" | "out";
}

interface PositionedRow {
  node: GitGraphNode;
  lane: number;
  color: string;
  edges: EdgeSeg[];
}

/**
 * VS Code Git Graph 风格轨道布局：
 * 为每一行完整计算上半格入线(in)、贯穿其它活跃分支的竖线/贝塞尔移行线(pass)、
 * 以及连向父提交的分叉/合入曲线(out)，确保多分支与 merge 提交不断裂、不跳列。
 */
function computeGraphLayout(nodes: GitGraphNode[]): { rows: PositionedRow[]; maxLanes: number } {
  let active: string[] = [];
  const rows: PositionedRow[] = [];
  let maxLanes = 1;

  for (const node of nodes) {
    const before = active.slice();
    let lane = before.indexOf(node.sha);
    const hasIncoming = lane !== -1;
    if (!hasIncoming) {
      lane = before.length;
      before.push(node.sha);
    }

    const parents = node.parents ?? [];
    const nextRaw = before.slice();
    if (parents.length === 0) {
      nextRaw.splice(lane, 1);
    } else {
      nextRaw[lane] = parents[0];
      for (let p = 1; p < parents.length; p++) {
        if (!nextRaw.includes(parents[p])) {
          nextRaw.splice(lane + p, 0, parents[p]);
        }
      }
    }

    // 压缩重复指向同一父提交的列，保留最左侧列。
    const after: string[] = [];
    for (const sha of nextRaw) {
      if (!after.includes(sha)) after.push(sha);
    }

    const edges: EdgeSeg[] = [];
    const nodeColor =
      node.is_delivered || node.verify_outcome === "accepted"
        ? "#16A34A"
        : node.verify_outcome === "rejected"
          ? "#DC2626"
          : LANE_COLORS[lane % LANE_COLORS.length];

    // 1. 上半格入线
    if (hasIncoming) {
      edges.push({ fromLane: lane, toLane: lane, color: LANE_COLORS[lane % LANE_COLORS.length], kind: "in" });
    }

    // 2. 其它活跃分支贯穿线（从 y=0 连至 y=rowH）
    for (let i = 0; i < before.length; i++) {
      if (i === lane) continue;
      const sha = before[i];
      const j = after.indexOf(sha);
      if (j !== -1) {
        edges.push({ fromLane: i, toLane: j, color: LANE_COLORS[i % LANE_COLORS.length], kind: "pass" });
      }
    }

    // 3. 当前节点到所有父提交的出线（从 y=cy 连至 y=rowH）
    for (let p = 0; p < parents.length; p++) {
      const toLane = after.indexOf(parents[p]);
      if (toLane !== -1) {
        const edgeColor = p === 0 ? nodeColor : LANE_COLORS[toLane % LANE_COLORS.length];
        edges.push({ fromLane: lane, toLane, color: edgeColor, kind: "out" });
      }
    }

    maxLanes = Math.max(maxLanes, before.length, after.length);
    active = after;
    rows.push({ node, lane, color: nodeColor, edges });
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

function classifyDiffLine(line: string): string {
  if (line.startsWith("+++") || line.startsWith("---") || line.startsWith("diff --git") || line.startsWith("index ")) {
    return "meta";
  }
  if (line.startsWith("@@")) return "hunk";
  if (line.startsWith("+")) return "add";
  if (line.startsWith("-")) return "del";
  return "";
}

function filterPatchByFile(patch: string, filePath: string): string {
  if (!patch || !filePath) return patch;
  const sections = patch.split(/(?=^diff --git )/m);
  const hit = sections.find((s) => s.includes(` b/${filePath}`) || s.includes(` a/${filePath}`));
  return hit || patch;
}

export const GitGraphTab: React.FC<GitGraphTabProps> = ({
  graph,
  repo,
  runDir,
  loading,
  error,
  selectedSHA,
  onSelectCommit,
  onOpenAttemptDiff,
  onOpenCommitInDiff,
  onOpenRepoFile
}) => {
  const { rows, maxLanes } = useMemo(
    () => computeGraphLayout(graph?.nodes ?? []),
    [graph?.nodes]
  );

  const [detailCache, setDetailCache] = useState<Record<string, CommitDetail>>({});
  const [detailOpen, setDetailOpen] = useState(false);
  const [detailLoading, setDetailLoading] = useState(false);
  const [detailError, setDetailError] = useState("");
  const [activeSHA, setActiveSHA] = useState("");
  const [selectedFile, setSelectedFile] = useState("");
  const [copied, setCopied] = useState(false);

  const effectiveSHA = activeSHA || selectedSHA || "";
  const activeDetail = effectiveSHA ? detailCache[effectiveSHA] : undefined;
  const activeNode = rows.find((r) => r.node.sha === effectiveSHA)?.node;

  useEffect(() => {
    setDetailOpen(false);
    setActiveSHA("");
    setSelectedFile("");
    setDetailError("");
  }, [graph?.repo, runDir]);

  const handleRowClick = async (node: GitGraphNode) => {
    setActiveSHA(node.sha);
    setSelectedFile("");
    setDetailOpen(true);
    setDetailError("");
    onSelectCommit(node);

    if (detailCache[node.sha]) return;
    const targetRepo = repo || graph?.repo || "";
    if (!targetRepo && !runDir) return;

    setDetailLoading(true);
    try {
      const res = await workbenchApi.readCommitDetail(targetRepo, runDir || "", node.sha);
      if (res.error) {
        setDetailError(res.error.message);
        return;
      }
      if (res.detail) {
        setDetailCache((prev) => ({ ...prev, [node.sha]: res.detail! }));
      }
    } finally {
      setDetailLoading(false);
    }
  };

  if (loading && !graph) {
    return <div className="empty-state">正在读取仓库 Git 提交图…</div>;
  }
  if (error) {
    return <div className="empty-state error-text">{error}</div>;
  }
  if (!graph || rows.length === 0) {
    return <div className="empty-state">当前仓库暂无可展示的提交记录。</div>;
  }

  const laneStep = 15;
  const padX = 11;
  const graphWidth = Math.max(38, maxLanes * laneStep + padX + 8);
  const rowH = 34;
  const cy = rowH / 2;

  return (
    <div className="graph-container">
      <div className="graph-meta-bar">
        <span className="graph-branch">
          <GitBranch size={13} />
          <span>{graph.branch || "DETACHED"}</span>
        </span>
        <span className="muted-sm">
          {rows.length} 条提交{graph.truncated ? "（已截断）" : ""} · 点击任意提交查看正文与 Diff
        </span>
      </div>

      <div className={`graph-list-scroll${detailOpen ? " has-detail" : ""}`}>
        {rows.map(({ node, lane, color, edges }) => {
          const cx = padX + lane * laneStep;
          const isSelected = effectiveSHA === node.sha && detailOpen;
          const isHead = node.refs?.some((r) => r.startsWith("HEAD"));

          return (
            <button
              key={node.sha}
              type="button"
              className={`vsg-row${isSelected ? " active" : ""}${node.is_current_candidate ? " candidate" : ""}`}
              onClick={() => void handleRowClick(node)}
              title={`${node.sha}\n${node.subject}`}
            >
              <svg
                className="vsg-svg"
                width={graphWidth}
                height={rowH}
                viewBox={`0 0 ${graphWidth} ${rowH}`}
                aria-hidden="true"
              >
                {edges.map((e, idx) => {
                  const x1 = padX + e.fromLane * laneStep;
                  const x2 = padX + e.toLane * laneStep;
                  if (e.kind === "in") {
                    return <line key={idx} x1={x1} y1={0} x2={x1} y2={cy} stroke={e.color} strokeWidth={1.8} />;
                  }
                  if (e.kind === "pass") {
                    if (x1 === x2) {
                      return <line key={idx} x1={x1} y1={0} x2={x2} y2={rowH} stroke={e.color} strokeWidth={1.8} />;
                    }
                    const d = `M ${x1} 0 C ${x1} ${cy}, ${x2} ${cy}, ${x2} ${rowH}`;
                    return <path key={idx} d={d} fill="none" stroke={e.color} strokeWidth={1.8} />;
                  }
                  if (x1 === x2) {
                    return <line key={idx} x1={x1} y1={cy} x2={x2} y2={rowH} stroke={e.color} strokeWidth={1.8} />;
                  }
                  const d = `M ${x1} ${cy} C ${x1} ${rowH}, ${x2} ${cy}, ${x2} ${rowH}`;
                  return <path key={idx} d={d} fill="none" stroke={e.color} strokeWidth={1.8} />;
                })}
                <circle
                  cx={cx}
                  cy={cy}
                  r={isHead ? 4.8 : 3.8}
                  fill={isHead ? color : "var(--bg-panel)"}
                  stroke={color}
                  strokeWidth={2}
                />
              </svg>

              <div className="vsg-main">
                <div className="vsg-line1">
                  {(node.refs ?? []).slice(0, 3).map((ref) => (
                    <span key={ref} className={`vsg-ref${ref.startsWith("HEAD") ? " head" : ""}`}>
                      {ref}
                    </span>
                  ))}
                  {node.is_base && <span className="vsg-ref">BASE</span>}
                  {node.attempt ? <span className="vsg-ref head">R{node.attempt}</span> : null}
                  {node.verify_outcome === "accepted" && <span className="vsg-ref ok">通过</span>}
                  {node.verify_outcome === "rejected" && <span className="vsg-ref fail">失败</span>}
                  <span className="vsg-subject truncate">{node.subject}</span>
                </div>
                <div className="vsg-line2">
                  <span className="vsg-sha mono">
                    <GitCommitHorizontal size={11} />
                    {node.short_sha}
                  </span>
                  <span className="truncate">{node.author}</span>
                  <span>{formatCommitTime(node.committed_at)}</span>
                </div>
              </div>
            </button>
          );
        })}
      </div>

      {detailOpen && (
        <div className="commit-drawer">
          <div className="commit-drawer-head">
            <div className="commit-drawer-title truncate">
              <span className="mono vsg-sha-lg">{effectiveSHA.slice(0, 8)}</span>
              <span>{activeDetail?.subject || activeNode?.subject || "提交详情"}</span>
            </div>
            <div className="head-tools">
              {activeDetail && onOpenCommitInDiff && (
                <button
                  className="btn sm"
                  type="button"
                  onClick={() => onOpenCommitInDiff(activeDetail)}
                  title="在「改动 Diff」标签页中完整查看此提交"
                >
                  <FileDiff size={12} />
                  <span>在改动 Diff 中查看</span>
                </button>
              )}
              {activeNode?.attempt && onOpenAttemptDiff && (
                <button
                  className="btn sm"
                  type="button"
                  onClick={() => onOpenAttemptDiff(activeNode.attempt!)}
                >
                  候选 Diff
                </button>
              )}
              <button
                className="icon-btn"
                type="button"
                title="复制完整 SHA"
                onClick={() => {
                  void navigator.clipboard?.writeText(effectiveSHA);
                  setCopied(true);
                  window.setTimeout(() => setCopied(false), 1200);
                }}
              >
                <Copy size={13} />
              </button>
              <button
                className="icon-btn"
                type="button"
                title="关闭详情"
                onClick={() => setDetailOpen(false)}
              >
                <X size={14} />
              </button>
            </div>
          </div>

          <div className="commit-drawer-body">
            {activeNode && (
              <div className="commit-meta-grid">
                <span><strong>作者：</strong>{activeDetail?.author || activeNode.author}{activeDetail?.author_email ? ` <${activeDetail.author_email}>` : ""}</span>
                <span><strong>时间：</strong>{formatCommitTime(activeDetail?.committed_at || activeNode.committed_at)}{copied ? " · 已复制 SHA" : ""}</span>
              </div>
            )}
            {detailLoading && !activeDetail && <div className="muted-sm">正在加载改动文件与 Diff…</div>}
            {detailError && <div className="error-text">{detailError}</div>}
            {activeDetail && (
              <>
                {activeDetail.body && (
                  <pre className="commit-body-text">{activeDetail.body}</pre>
                )}
                <div className="commit-files-head">
                  变更文件（{activeDetail.files.length}）{selectedFile ? ` · 当前筛选：${selectedFile}` : ""}{activeDetail.truncated ? " · Patch 已截断" : ""}
                </div>
                <div className="commit-file-list">
                  {activeDetail.files.map((f) => (
                    <div
                      className={`commit-file-row mono${selectedFile === f.path ? " active" : ""}`}
                      key={f.path}
                    >
                      <button
                        type="button"
                        className="commit-file-btn truncate"
                        onClick={() => setSelectedFile((cur) => (cur === f.path ? "" : f.path))}
                        title="点击筛选此文件的 Diff"
                      >
                        {f.path}
                      </button>
                      <span className="commit-file-right">
                        <span className="commit-stat">
                          {f.binary ? "binary" : (
                            <>
                              <span className="stat-add">+{f.additions}</span>{" "}
                              <span className="stat-del">-{f.deletions}</span>
                            </>
                          )}
                        </span>
                        {onOpenRepoFile && (
                          <button
                            type="button"
                            className="mini-icon-btn"
                            title="在「文件与摘要」中打开此文件"
                            onClick={() => onOpenRepoFile(f.path)}
                          >
                            <ExternalLink size={11} />
                          </button>
                        )}
                      </span>
                    </div>
                  ))}
                </div>
                {activeDetail.patch && (
                  <pre className="commit-patch mono">
                    {filterPatchByFile(activeDetail.patch, selectedFile).split("\n").map((line, idx) => (
                      <div key={idx} className={`patch-line ${classifyDiffLine(line)}`}>
                        {line || " "}
                      </div>
                    ))}
                  </pre>
                )}
              </>
            )}
          </div>
        </div>
      )}
    </div>
  );
};
