import React, { useMemo, useState } from "react";
import { ArrowLeftRight, ChevronDown, ChevronRight, RotateCcw } from "lucide-react";
import { DiffModeEnum, DiffView } from "@git-diff-view/react";
import "@git-diff-view/react/styles/diff-view-pure.css";
import type {
  AttemptView,
  DiffFileStat,
  DiffView as DiffViewData,
  GitGraphView,
  TributarySummary,
  WorkingTreeDiffResult,
  WorkingTreeFile
} from "../types";

export type DiffSourceMode = "working" | "compare";

interface DiffViewerTabProps {
  attempts: AttemptView[];
  selectedAttempt: number;
  against: "base" | "prev";
  diff: DiffViewData | null;
  loading: boolean;
  error?: string;
  sourceMode?: DiffSourceMode;
  onChangeSourceMode?: (mode: DiffSourceMode) => void;
  wtDiff?: WorkingTreeDiffResult | null;
  wtLoading?: boolean;
  wtError?: string;
  wtScopeLabel?: string;
  discardingPath?: string;
  onDiscardFile?: (path: string) => void;
  graph?: GitGraphView | null;
  tributaries?: TributarySummary[];
  onCompareCommits?: (fromSHA: string, toSHA: string) => void;
  onChangeAttempt: (attempt: number) => void;
  onChangeAgainst: (against: "base" | "prev") => void;
}

function guessLang(filePath: string): string {
  const lower = filePath.toLowerCase();
  if (lower.endsWith(".go")) return "go";
  if (lower.endsWith(".ts") || lower.endsWith(".tsx")) return "typescript";
  if (lower.endsWith(".js") || lower.endsWith(".jsx") || lower.endsWith(".mjs")) return "javascript";
  if (lower.endsWith(".json")) return "json";
  if (lower.endsWith(".css")) return "css";
  if (lower.endsWith(".html")) return "html";
  if (lower.endsWith(".md")) return "markdown";
  if (lower.endsWith(".yml") || lower.endsWith(".yaml")) return "yaml";
  if (lower.endsWith(".py")) return "python";
  if (lower.endsWith(".sh")) return "bash";
  return "plaintext";
}

/**
 * 将多文件 git diff 输出按 `diff --git ` 边界切分为单文件 patch 列表，
 * 具体 hunk 解析与高亮渲染全部交给 @git-diff-view/react 处理。
 */
function splitPatchByFile(patch: string): Map<string, string> {
  const map = new Map<string, string>();
  if (!patch) return map;
  const sections = patch.split(/(?=^diff --git )/m);
  for (const raw of sections) {
    const sec = raw.trimEnd();
    if (!sec.startsWith("diff --git ")) continue;
    const header = sec.split(/\r?\n/, 1)[0] ?? "";
    const match = header.match(/ b\/(.+)$/);
    const plusMatch = sec.match(/^\+\+\+ (?:"?b\/)?(.+?)"?$/m);
    const key = (plusMatch?.[1] ?? match?.[1] ?? "").replace(/^"|"$/g, "").trim();
    if (key) {
      map.set(key, sec);
    }
  }
  return map;
}

function statusBadgeLabel(file: DiffFileStat | WorkingTreeFile): string {
  const s = (file.status || "M").toUpperCase();
  if (s === "?" || ("untracked" in file && file.untracked)) return "?";
  if (s.startsWith("A")) return "A";
  if (s.startsWith("D")) return "D";
  if (s.startsWith("R")) return "R";
  return "M";
}

export const DiffViewerTab: React.FC<DiffViewerTabProps> = ({
  attempts,
  selectedAttempt,
  against,
  diff,
  loading,
  error,
  sourceMode = "compare",
  onChangeSourceMode,
  wtDiff,
  wtLoading,
  wtError,
  wtScopeLabel,
  discardingPath,
  onDiscardFile,
  graph,
  tributaries,
  onCompareCommits,
  onChangeAttempt,
  onChangeAgainst
}) => {
  const [closedFiles, setClosedFiles] = useState<Record<string, boolean>>({});
  const [viewMode, setViewMode] = useState<DiffModeEnum>(DiffModeEnum.Unified);

  const isWorking = sourceMode === "working";
  const activeFiles: Array<DiffFileStat | WorkingTreeFile> = isWorking
    ? (wtDiff?.files ?? [])
    : (diff?.files ?? []);
  const activePatch = isWorking ? (wtDiff?.patch ?? "") : (diff?.patch ?? "");
  const activeTruncated = isWorking ? Boolean(wtDiff?.truncated) : Boolean(diff?.truncated);
  const activeLoading = isWorking ? Boolean(wtLoading) : loading;
  const activeError = isWorking ? wtError : error;

  const patchMap = useMemo(() => splitPatchByFile(activePatch), [activePatch]);

  const totals = useMemo(() => {
    let add = 0;
    let del = 0;
    for (const f of activeFiles) {
      add += f.additions;
      del += f.deletions;
    }
    return { add, del };
  }, [activeFiles]);

  const wtCount = wtDiff?.files.length ?? 0;
  const fromSHA = diff?.from_sha || graph?.head_sha || "";
  const toSHA = diff?.to_sha || "";
  const tribOptions = useMemo(
    () => (tributaries ?? []).filter((t) => Boolean(t.latest_commit_sha)),
    [tributaries]
  );
  const graphOptions = useMemo(() => graph?.nodes ?? [], [graph?.nodes]);
  const knownSHAs = useMemo(() => {
    const s = new Set<string>();
    for (const t of tribOptions) {
      if (t.latest_commit_sha) s.add(t.latest_commit_sha);
    }
    for (const n of graphOptions) s.add(n.sha);
    return s;
  }, [tribOptions, graphOptions]);
  const renderCompareOptions = (selected: string) => (
    <>
      {!selected && <option value="">选择提交 / 支流…</option>}
      {selected && !knownSHAs.has(selected) && (
        <option value={selected}>{selected.slice(0, 7)}</option>
      )}
      {tribOptions.length > 0 && (
        <optgroup label="当前会话支流">
          {tribOptions.map((t) => (
            <option key={t.id} value={t.latest_commit_sha}>
              支流 · {t.title} ({t.latest_commit_sha!.slice(0, 7)})
            </option>
          ))}
        </optgroup>
      )}
      {graphOptions.length > 0 && (
        <optgroup label="分支与提交历史">
          {graphOptions.map((n) => {
            const refTag = n.refs && n.refs.length > 0 ? `[${n.refs[0]}] ` : "";
            const subj = n.subject.length > 28 ? `${n.subject.slice(0, 28)}…` : n.subject;
            return (
              <option key={n.sha} value={n.sha}>
                {refTag}{n.short_sha} · {subj}
              </option>
            );
          })}
        </optgroup>
      )}
    </>
  );

  return (
    <div className="tab-pane">
      <div className="sub-toolbar">
        <div className="seg-group">
          {onChangeSourceMode && (
            <>
              <button
                className={`seg-btn${isWorking ? " active" : ""}`}
                type="button"
                onClick={() => onChangeSourceMode("working")}
              >
                未提交改动{wtCount > 0 ? ` (${wtCount})` : ""}
              </button>
              <button
                className={`seg-btn${!isWorking ? " active" : ""}`}
                type="button"
                onClick={() => onChangeSourceMode("compare")}
              >
                支流 / 提交
              </button>
            </>
          )}
          {!isWorking && attempts.length > 0 && (
            <>
              <button
                className={`seg-btn${against === "base" ? " active" : ""}`}
                type="button"
                onClick={() => onChangeAgainst("base")}
              >
                base
              </button>
              <button
                className={`seg-btn${against === "prev" ? " active" : ""}`}
                type="button"
                onClick={() => onChangeAgainst("prev")}
              >
                prev
              </button>
            </>
          )}
        </div>

        <div className="sub-toolbar-right">
          <div className="seg-group">
            <button
              className={`seg-btn${viewMode === DiffModeEnum.Unified ? " active" : ""}`}
              type="button"
              onClick={() => setViewMode(DiffModeEnum.Unified)}
              title="统一视图"
            >
              统一
            </button>
            <button
              className={`seg-btn${viewMode === DiffModeEnum.Split ? " active" : ""}`}
              type="button"
              onClick={() => setViewMode(DiffModeEnum.Split)}
              title="并排分栏视图"
            >
              分栏
            </button>
          </div>
          {!isWorking && attempts.length > 0 && (
            <select
              className="compact-select"
              value={selectedAttempt}
              onChange={(e) => onChangeAttempt(Number(e.target.value))}
            >
              {attempts.map((a) => (
                <option key={a.attempt} value={a.attempt}>
                  第 {a.attempt} 轮 · {a.candidate.slice(0, 7)}
                </option>
              ))}
            </select>
          )}
          {activeFiles.length > 0 && (
            <span className="diff-summary">
              {activeFiles.length} 文件 · <span className="add-num">+{totals.add}</span>{" "}
              <span className="del-num">-{totals.del}</span>
            </span>
          )}
        </div>
      </div>

      {!isWorking && onCompareCommits && (tribOptions.length > 0 || graphOptions.length > 0) && (
        <div className="diff-compare-bar">
          <span className="diff-compare-label">基准</span>
          <select
            className="diff-compare-select mono"
            value={fromSHA}
            onChange={(e) => {
              const nextFrom = e.target.value;
              if (nextFrom && toSHA) onCompareCommits(nextFrom, toSHA);
            }}
          >
            {renderCompareOptions(fromSHA)}
          </select>
          <button
            className="icon-btn diff-swap-btn"
            type="button"
            disabled={!fromSHA || !toSHA}
            title="对调基准与目标提交"
            onClick={() => fromSHA && toSHA && onCompareCommits(toSHA, fromSHA)}
          >
            <ArrowLeftRight size={13} />
          </button>
          <span className="diff-compare-label">目标</span>
          <select
            className="diff-compare-select mono"
            value={toSHA}
            onChange={(e) => {
              const nextTo = e.target.value;
              if (fromSHA && nextTo) onCompareCommits(fromSHA, nextTo);
            }}
          >
            {renderCompareOptions(toSHA)}
          </select>
        </div>
      )}

      <div className="rt-scroll">
        {!isWorking && fromSHA && toSHA && fromSHA === toSHA && (
          <div className="notice-bar">基准与目标为同一提交（{fromSHA.slice(0, 7)}），无差异。</div>
        )}
        {isWorking && wtScopeLabel && (
          <div className="wt-scope-tag">
            <span>工作区：{wtScopeLabel}</span>
          </div>
        )}
        {activeLoading && activeFiles.length === 0 && (
          <div className="empty-state">{isWorking ? "正在读取工作区未提交改动…" : "正在读取提交差异…"}</div>
        )}
        {activeError && <div className="empty-state error-text">{activeError}</div>}
        {!activeLoading && !activeError && activeFiles.length === 0 && (
          <div className="empty-state">
            {isWorking
              ? "当前主工作区干净，暂无未提交改动。"
              : "暂未选中提交或支流差异；可在 Git Graph、汇流卡中打开对比。"}
          </div>
        )}
        {activeTruncated && (
          <div className="notice-bar">补丁超过单次上限，已按安全边界截断显示。</div>
        )}

        {activeFiles.map((file, idx) => {
          const isOpen = !(closedFiles[file.path] ?? idx > 1);
          const filePatch = patchMap.get(file.path);
          const lang = guessLang(file.path);
          const badge = statusBadgeLabel(file);
          const isDiscarding = discardingPath === file.path;
          return (
            <div className="diff-file" key={`${sourceMode}:${file.path}`}>
              <div className="diff-file-head">
                <button
                  className="diff-file-toggle"
                  type="button"
                  onClick={() => setClosedFiles((prev) => ({ ...prev, [file.path]: isOpen }))}
                >
                  <span className="diff-file-name mono">
                    {isOpen ? <ChevronDown size={13} /> : <ChevronRight size={13} />}
                    <span className={`diff-status-pill st-${badge === "?" ? "u" : badge.toLowerCase()}`}>
                      {badge}
                    </span>
                    <span>{file.path}</span>
                    {file.binary && <span className="pill">二进制</span>}
                  </span>
                  <span>
                    <span className="add-num">+{file.additions}</span>{" "}
                    <span className="del-num">-{file.deletions}</span>
                  </span>
                </button>
                {isWorking && onDiscardFile && (
                  <button
                    className="diff-discard-btn"
                    type="button"
                    disabled={Boolean(discardingPath)}
                    title={`放弃 ${file.path} 的未提交改动`}
                    onClick={() => onDiscardFile(file.path)}
                  >
                    <RotateCcw size={12} />
                    <span>{isDiscarding ? "回滚中" : "回滚"}</span>
                  </button>
                )}
              </div>

              {isOpen && filePatch && !file.binary && (
                <div className="diff-gdv-wrap">
                  <DiffView
                    data={{
                      oldFile: { fileName: file.path, fileLang: lang },
                      newFile: { fileName: file.path, fileLang: lang },
                      hunks: [filePatch]
                    }}
                    diffViewMode={viewMode}
                    diffViewTheme="light"
                    diffViewHighlight
                    diffViewFontSize={12}
                  />
                </div>
              )}
              {isOpen && (!filePatch || file.binary) && (
                <div className="muted-sm" style={{ padding: "8px 12px" }}>
                  {file.binary ? "二进制文件，不支持文本差异预览。" : "无文本补丁内容（可能超过截断上限）。"}
                </div>
              )}
            </div>
          );
        })}
      </div>
    </div>
  );
};
