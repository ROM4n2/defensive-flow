import React, { useState } from "react";
import {
  ChevronDown,
  ChevronRight,
  FolderOpen,
  PanelLeftClose,
  Plus,
  RefreshCw,
  Settings,
  Trash2,
  Users
} from "lucide-react";
import type { ProjectGroup, RunSummary, StatusBucket } from "../types";

interface SidebarProps {
  projects: ProjectGroup[];
  activeRunDir: string;
  activeView: "run" | "agents";
  availableAgentCount: number;
  totalAgentCount: number;
  defaultRunsDir: string;
  loadingRuns: boolean;
  onCollapse: () => void;
  onNewRun: () => void;
  onOpenAgents: () => void;
  onOpenDirPicker: () => void;
  onSelectRun: (runDir: string) => void;
  onForgetRun: (runDir: string) => void;
  onRefreshRuns: () => void;
  onOpenSettings: () => void;
}

const BUCKET_META: Record<StatusBucket, { label: string; dot: string }> = {
  needs_attention: { label: "待处理", dot: "dot-amber" },
  running: { label: "执行中", dot: "dot-jade" },
  completed: { label: "已交付", dot: "dot-muted" },
  stopped: { label: "已停止", dot: "dot-red" },
  missing: { label: "目录缺失", dot: "dot-muted" }
};

function shortTime(raw?: string): string {
  if (!raw) return "";
  const d = new Date(raw);
  if (Number.isNaN(d.getTime())) return "";
  const diffMin = Math.floor((Date.now() - d.getTime()) / 60000);
  if (diffMin < 1) return "刚刚";
  if (diffMin < 60) return `${diffMin}m`;
  const diffH = Math.floor(diffMin / 60);
  if (diffH < 24) return `${diffH}h`;
  return `${Math.floor(diffH / 24)}d`;
}

function runSubtitle(run: RunSummary): string {
  if (run.missing) return "目录不可访问";
  if (run.gate === "confirm_plan") return "待确认方案";
  if (run.gate === "review_delivery") return "待确认交付";
  if (run.gate === "review_rejection") return `需复核/重做 · 失败 ${run.failed_attempts}`;
  if (run.stage === "complete") return "已交付证据";
  if (run.lock?.status === "active") return "执行中…";
  return BUCKET_META[run.status_bucket]?.label ?? run.stage;
}

export const Sidebar: React.FC<SidebarProps> = ({
  projects,
  activeRunDir,
  activeView,
  availableAgentCount,
  totalAgentCount,
  defaultRunsDir,
  loadingRuns,
  onCollapse,
  onNewRun,
  onOpenAgents,
  onOpenDirPicker,
  onSelectRun,
  onForgetRun,
  onRefreshRuns,
  onOpenSettings
}) => {
  const [closedGroups, setClosedGroups] = useState<Record<string, boolean>>({});

  const toggleGroup = (repo: string) => {
    setClosedGroups((prev) => ({ ...prev, [repo]: !prev[repo] }));
  };

  return (
    <aside className="col col-left">
      <div className="sb-head">
        <div className="brand">
          <span className="brand-mark">流</span>
          <span className="brand-name">dfs-flow</span>
        </div>
        <button className="icon-btn" type="button" onClick={onCollapse} title="收起左侧栏">
          <PanelLeftClose size={15} />
        </button>
      </div>

      <div className="sb-body">
        <div className="sb-actions">
          <button className="sb-nav-btn" type="button" onClick={onNewRun}>
            <span className="sb-nav-left">
              <Plus size={14} />
              <span>新建任务</span>
            </span>
          </button>
          <button
            className={`sb-nav-btn${activeView === "agents" ? " active" : ""}`}
            type="button"
            onClick={onOpenAgents}
          >
            <span className="sb-nav-left">
              <Users size={14} />
              <span>Agents 管理</span>
            </span>
            <span className="sb-badge">
              {availableAgentCount}/{totalAgentCount}
            </span>
          </button>
          <button className="sb-nav-btn" type="button" onClick={onOpenDirPicker}>
            <span className="sb-nav-left">
              <FolderOpen size={14} />
              <span>打开运行目录</span>
            </span>
          </button>
        </div>

        <div className="sb-divider" />

        <div className="sb-section">
          <div className="sb-section-label">
            <span>项目运行</span>
            <button
              className="mini-icon-btn"
              type="button"
              onClick={onRefreshRuns}
              title="刷新运行列表"
              disabled={loadingRuns}
            >
              <RefreshCw size={12} className={loadingRuns ? "spin" : ""} />
            </button>
          </div>

          {projects.length === 0 ? (
            <div className="sb-empty">
              暂无运行记录。点击上方「新建任务」或打开已有运行目录。
            </div>
          ) : (
            projects.map((group) => {
              const isOpen = !closedGroups[group.repo];
              return (
                <div className="proj-group" key={group.repo}>
                  <button
                    className="proj-row"
                    type="button"
                    onClick={() => toggleGroup(group.repo)}
                    title={group.repo}
                  >
                    <span className="proj-left">
                      {isOpen ? <ChevronDown size={13} /> : <ChevronRight size={13} />}
                      <span className="truncate">{group.repo_name || group.repo}</span>
                    </span>
                    <span className="proj-count">{group.runs.length}</span>
                  </button>

                  {isOpen && (
                    <div className="run-list">
                      {group.runs.map((run) => {
                        const isActive =
                          activeView === "run" &&
                          activeRunDir.toLowerCase() === run.run_dir.toLowerCase();
                        const meta = BUCKET_META[run.status_bucket] ?? BUCKET_META.stopped;
                        const ts = shortTime(run.updated_at || run.last_opened_at);
                        return (
                          <div
                            key={run.run_dir}
                            className={`run-row${isActive ? " active" : ""}`}
                          >
                            <button
                              className="run-row-main"
                              type="button"
                              onClick={() => onSelectRun(run.run_dir)}
                              title={run.run_dir}
                            >
                              <div className="run-title">
                                {run.brief || run.run_id || "未命名任务"}
                              </div>
                              <div className="run-meta">
                                <span className={`dot ${meta.dot}`} />
                                <span className="truncate">{runSubtitle(run)}</span>
                                {ts && <span className="run-time">· {ts}</span>}
                              </div>
                            </button>
                            <button
                              className="run-forget"
                              type="button"
                              onClick={(e) => {
                                e.stopPropagation();
                                onForgetRun(run.run_dir);
                              }}
                              title="从列表移出（不删除磁盘文件）"
                            >
                              <Trash2 size={12} />
                            </button>
                          </div>
                        );
                      })}
                    </div>
                  )}
                </div>
              );
            })
          )}
        </div>
      </div>

      <div className="sb-foot">
        <button className="sb-foot-btn" type="button" onClick={onOpenSettings}>
          <Settings size={13} />
          <span>设置</span>
        </button>
        <span className="mono sb-foot-path" title={defaultRunsDir}>
          {defaultRunsDir ? "runs/" : ""}
        </span>
      </div>
    </aside>
  );
};
