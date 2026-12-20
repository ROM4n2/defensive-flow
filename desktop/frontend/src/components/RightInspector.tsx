import React from "react";
import { Maximize2, Minimize2, RefreshCw, X } from "lucide-react";
import type {
  AttemptView,
  DiffView,
  FileContentView,
  GitGraphNode,
  GitGraphView,
  LogChunk,
  RunArtifactsResult,
  WorkspaceFileEntry
} from "../types";
import { DiffViewerTab } from "./DiffViewerTab";
import { FilesSummaryTab } from "./FilesSummaryTab";
import { GitGraphTab } from "./GitGraphTab";
import { TestOutputTab, type LogStream } from "./TestOutputTab";

export type InspectorTab = "graph" | "diff" | "files" | "logs";

interface RightInspectorProps {
  tab: InspectorTab;
  maximized: boolean;
  runDir: string;
  attempts: AttemptView[];
  selectedAttempt: number;
  graph: GitGraphView | null;
  graphLoading: boolean;
  graphError?: string;
  selectedCommitSHA?: string;
  diffAgainst: "base" | "prev";
  diff: DiffView | null;
  diffLoading: boolean;
  diffError?: string;
  artifacts: RunArtifactsResult | null;
  artifactsLoading: boolean;
  demoEntries?: WorkspaceFileEntry[];
  demoFiles?: Record<string, FileContentView>;
  logStream: LogStream;
  logContent: string;
  logMeta: LogChunk | null;
  logFilter: string;
  logLoading: boolean;
  onChangeTab: (tab: InspectorTab) => void;
  onToggleMaximize: () => void;
  onClose: () => void;
  onRefresh: () => void;
  onSelectCommit: (node: GitGraphNode) => void;
  onChangeAttempt: (attempt: number) => void;
  onChangeDiffAgainst: (against: "base" | "prev") => void;
  onChangeLogStream: (stream: LogStream) => void;
  onChangeLogFilter: (filter: string) => void;
  onLoadMoreLog: () => void;
}

const TABS: { id: InspectorTab; label: string }[] = [
  { id: "graph", label: "Git Graph" },
  { id: "diff", label: "改动 Diff" },
  { id: "files", label: "文件与摘要" },
  { id: "logs", label: "测试输出" }
];

export const RightInspector: React.FC<RightInspectorProps> = (props) => {
  return (
    <aside className="col col-right">
      <div className="rt-head">
        <div className="rt-tabs">
          {TABS.map((t) => (
            <button
              key={t.id}
              type="button"
              className={`rt-tab${props.tab === t.id ? " active" : ""}`}
              onClick={() => props.onChangeTab(t.id)}
            >
              {t.label}
            </button>
          ))}
        </div>
        <div className="head-tools">
          <button className="icon-btn" type="button" onClick={props.onRefresh} title="刷新当前面板">
            <RefreshCw size={14} />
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
        {props.tab === "graph" && (
          <GitGraphTab
            graph={props.graph}
            loading={props.graphLoading}
            error={props.graphError}
            selectedSHA={props.selectedCommitSHA}
            onSelectCommit={props.onSelectCommit}
          />
        )}
        {props.tab === "diff" && (
          <DiffViewerTab
            attempts={props.attempts}
            selectedAttempt={props.selectedAttempt}
            against={props.diffAgainst}
            diff={props.diff}
            loading={props.diffLoading}
            error={props.diffError}
            onChangeAttempt={props.onChangeAttempt}
            onChangeAgainst={props.onChangeDiffAgainst}
          />
        )}
        {props.tab === "files" && (
          <FilesSummaryTab
            runDir={props.runDir}
            artifacts={props.artifacts}
            artifactsLoading={props.artifactsLoading}
            onRefreshArtifacts={props.onRefresh}
            demoEntries={props.demoEntries}
            demoFiles={props.demoFiles}
          />
        )}
        {props.tab === "logs" && (
          <TestOutputTab
            attempts={props.attempts}
            selectedAttempt={props.selectedAttempt}
            stream={props.logStream}
            content={props.logContent}
            meta={props.logMeta}
            filter={props.logFilter}
            loading={props.logLoading}
            onChangeAttempt={props.onChangeAttempt}
            onChangeStream={props.onChangeLogStream}
            onChangeFilter={props.onChangeLogFilter}
            onLoadMore={props.onLoadMoreLog}
          />
        )}
      </div>
    </aside>
  );
};
