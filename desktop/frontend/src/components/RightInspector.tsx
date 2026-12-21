import React from "react";
import { Maximize2, Minimize2, RefreshCw, X } from "lucide-react";
import type {
  CommitDetail,
  DiffView,
  FileContentView,
  GitGraphNode,
  GitGraphView,
  PanelContribution,
  TributarySummary,
  WorkingTreeDiffResult,
  WorkspaceFileEntry
} from "../types";
import { DiffViewerTab, type DiffSourceMode } from "./DiffViewerTab";
import { FilesSummaryTab } from "./FilesSummaryTab";
import { GitGraphTab } from "./GitGraphTab";

export type InspectorTab = "graph" | "diff" | "files";

interface RightInspectorProps {
  tab: InspectorTab;
  maximized: boolean;
  repo?: string;
  panels?: PanelContribution[];
  graph: GitGraphView | null;
  graphLoading: boolean;
  graphError?: string;
  selectedCommitSHA?: string;
  diff: DiffView | null;
  diffLoading: boolean;
  diffError?: string;
  diffSourceMode?: DiffSourceMode;
  onChangeDiffSourceMode?: (mode: DiffSourceMode) => void;
  wtDiff?: WorkingTreeDiffResult | null;
  wtLoading?: boolean;
  wtError?: string;
  wtScopeLabel?: string;
  lastRefreshedAt?: string;
  discardingPath?: string;
  tributaries?: TributarySummary[];
  onCompareCommits?: (fromSHA: string, toSHA: string) => void;
  onDiscardWorkingTreeFile?: (path: string) => void;
  openFileRequest?: { path: string; nonce: number } | null;
  demoEntries?: WorkspaceFileEntry[];
  demoFiles?: Record<string, FileContentView>;
  onChangeTab: (tab: InspectorTab) => void;
  onToggleMaximize: () => void;
  onClose: () => void;
  onRefresh: () => void;
  onSelectCommit: (node: GitGraphNode) => void;
  onOpenCommitInDiff?: (detail: CommitDetail) => void;
  onOpenRepoFile?: (path: string) => void;
}

const DEFAULT_PANELS: PanelContribution[] = [
  { id: "graph", title: "Git Graph", scope: "both", order: 10, built_in: true },
  { id: "diff", title: "改动 Diff", scope: "both", order: 20, built_in: true },
  { id: "files", title: "项目文件", scope: "both", order: 30, built_in: true }
];

export const RightInspector: React.FC<RightInspectorProps> = (props) => {
  const sourcePanels = props.panels && props.panels.length > 0 ? props.panels : DEFAULT_PANELS;
  const visibleTabs = sourcePanels.filter(
    (p) => p.id === "graph" || p.id === "diff" || p.id === "files"
  );
  const wtCount = props.wtDiff?.files.length ?? 0;
  const isRefreshing = Boolean(props.graphLoading || props.diffLoading || props.wtLoading);
  const activeTab: InspectorTab = visibleTabs.some((t) => t.id === props.tab)
    ? props.tab
    : ((visibleTabs[0]?.id as InspectorTab) ?? "graph");

  return (
    <aside className="col col-right">
      <div className="rt-head">
        <div className="rt-tabs">
          {visibleTabs.map((t) => (
            <button
              key={t.id}
              type="button"
              className={`rt-tab${activeTab === t.id ? " active" : ""}`}
              onClick={() => props.onChangeTab(t.id as InspectorTab)}
            >
              {t.title}
              {t.id === "diff" && wtCount > 0 && <span className="tab-badge">{wtCount}</span>}
            </button>
          ))}
        </div>
        <div className="head-tools">
          {(isRefreshing || props.lastRefreshedAt) && (
            <span className="sync-stamp mono">
              {isRefreshing ? "刷新中…" : `同步 ${props.lastRefreshedAt}`}
            </span>
          )}
          <button
            className="icon-btn"
            type="button"
            disabled={isRefreshing}
            onClick={props.onRefresh}
            title={isRefreshing ? "正在刷新…" : "刷新当前面板"}
          >
            <RefreshCw size={14} className={isRefreshing ? "spin" : undefined} />
          </button>
          <button
            className="icon-btn"
            type="button"
            onClick={props.onToggleMaximize}
            title={props.maximized ? "恢复分屏" : "放大右侧面板"}
          >
            {props.maximized ? <Minimize2 size={14} /> : <Maximize2 size={14} />}
          </button>
          <button className="icon-btn" type="button" onClick={props.onClose} title="收起右侧面板">
            <X size={15} />
          </button>
        </div>
      </div>

      <div className="rt-body">
        {activeTab === "graph" && (
          <GitGraphTab
            graph={props.graph}
            repo={props.repo}
            loading={props.graphLoading}
            error={props.graphError}
            selectedSHA={props.selectedCommitSHA}
            onSelectCommit={props.onSelectCommit}
            onOpenCommitInDiff={props.onOpenCommitInDiff}
            onOpenRepoFile={props.onOpenRepoFile}
          />
        )}
        {activeTab === "diff" && (
          <DiffViewerTab
            diff={props.diff}
            loading={props.diffLoading}
            error={props.diffError}
            sourceMode={props.diffSourceMode}
            onChangeSourceMode={props.onChangeDiffSourceMode}
            wtDiff={props.wtDiff}
            wtLoading={props.wtLoading}
            wtError={props.wtError}
            wtScopeLabel={props.wtScopeLabel}
            discardingPath={props.discardingPath}
            onDiscardFile={props.onDiscardWorkingTreeFile}
            graph={props.graph}
            tributaries={props.tributaries}
            onCompareCommits={props.onCompareCommits}
          />
        )}
        {activeTab === "files" && (
          <FilesSummaryTab
            repo={props.repo}
            openFileRequest={props.openFileRequest}
            demoEntries={props.demoEntries}
            demoFiles={props.demoFiles}
          />
        )}
      </div>
    </aside>
  );
};
