import React, { useState } from "react";
import {
  ChevronDown,
  ChevronRight,
  FolderPlus,
  Layers,
  MessageSquare,
  PanelLeftClose,
  Plus,
  Puzzle,
  RefreshCw,
  Search,
  Settings,
  Trash2,
  Users,
  X
} from "lucide-react";
import type { ProjectGroup, SessionSummary } from "../types";

interface SidebarProps {
  projects: ProjectGroup[];
  sessions: SessionSummary[];
  activeSessionId: string;
  selectedRepo: string;
  activeView: "run" | "agents";
  availableAgentCount: number;
  totalAgentCount: number;
  loadingProjects: boolean;
  onCollapse: () => void;
  onAddProject: () => void;
  onSelectProject: (repo: string) => void;
  onRemoveProject: (repo: string) => void;
  onNewSessionInProject: (repo: string) => void;
  onSelectSession: (sessionId: string) => void;
  onDeleteSession: (sessionId: string) => void;
  onOpenCommandPalette: () => void;
  onOpenAgents: () => void;
  onRefreshProjects: () => void;
  onOpenSettings: () => void;
}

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

export const Sidebar: React.FC<SidebarProps> = ({
  projects,
  sessions,
  activeSessionId,
  selectedRepo,
  activeView,
  availableAgentCount,
  totalAgentCount,
  loadingProjects,
  onCollapse,
  onAddProject,
  onSelectProject,
  onRemoveProject,
  onNewSessionInProject,
  onSelectSession,
  onDeleteSession,
  onOpenCommandPalette,
  onOpenAgents,
  onRefreshProjects,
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
          <span className="brand-mark-ide">
            <Layers size={14} />
          </span>
          <span className="brand-name">dfs-flow</span>
        </div>
        <button className="icon-btn" type="button" onClick={onCollapse} title="收起左侧栏">
          <PanelLeftClose size={15} />
        </button>
      </div>

      <div className="sb-body">
        <div className="sb-actions">
          <button className="sb-nav-btn primary-soft" type="button" onClick={onAddProject}>
            <span className="sb-nav-left">
              <FolderPlus size={14} />
              <span>添加项目</span>
            </span>
          </button>
          <button className="sb-nav-btn" type="button" onClick={onOpenCommandPalette}>
            <span className="sb-nav-left">
              <Search size={14} />
              <span>命令面板</span>
            </span>
            <span className="sb-badge mono">Ctrl+K</span>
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
          <button
            className="sb-nav-btn"
            type="button"
            disabled
            title="插件扩展槽位已按 ADR-0009/0011 预留，后续开放"
          >
            <span className="sb-nav-left">
              <Puzzle size={14} />
              <span>插件</span>
            </span>
            <span className="sb-badge">预留</span>
          </button>
        </div>

        <div className="sb-divider" />

        <div className="sb-section">
          <div className="sb-section-label">
            <span>项目</span>
            <button
              className="mini-icon-btn"
              type="button"
              onClick={onRefreshProjects}
              title="刷新项目与对话列表"
              disabled={loadingProjects}
            >
              <RefreshCw size={12} className={loadingProjects ? "spin" : ""} />
            </button>
          </div>

          {projects.length === 0 ? (
            <div className="sb-empty">
              点击上方「添加项目」选择本地 Git 文件夹，直接开启协调者对话与并行支流。
            </div>
          ) : (
            projects.map((group) => {
              const isOpen = !closedGroups[group.repo];
              const isProjSelected =
                activeView === "run" &&
                !activeSessionId &&
                selectedRepo.toLowerCase() === group.repo.toLowerCase();
              const projSessions = sessions.filter(
                (s) => s.repo.toLowerCase() === group.repo.toLowerCase()
              );
              return (
                <div className="proj-group" key={group.repo}>
                  <div className={`proj-row-wrap${isProjSelected ? " active" : ""}`}>
                    <button
                      className="proj-row"
                      type="button"
                      onClick={() => {
                        onSelectProject(group.repo);
                        if (!isOpen) toggleGroup(group.repo);
                      }}
                      title={group.repo}
                    >
                      <span className="proj-left">
                        <span
                          className="proj-caret"
                          onClick={(e) => {
                            e.stopPropagation();
                            toggleGroup(group.repo);
                          }}
                        >
                          {isOpen ? <ChevronDown size={13} /> : <ChevronRight size={13} />}
                        </span>
                        <span className="truncate">{group.repo_name || group.repo}</span>
                      </span>
                    </button>
                    <div className="proj-row-actions">
                      <button
                        className="mini-icon-btn"
                        type="button"
                        onClick={(e) => {
                          e.stopPropagation();
                          onNewSessionInProject(group.repo);
                        }}
                        title="新建协调者对话"
                      >
                        <Plus size={12} />
                      </button>
                      {group.registered ? (
                        <button
                          className="mini-icon-btn proj-remove"
                          type="button"
                          onClick={(e) => {
                            e.stopPropagation();
                            onRemoveProject(group.repo);
                          }}
                          title="移出项目（不删除磁盘文件）"
                        >
                          <X size={11} />
                        </button>
                      ) : null}
                    </div>
                  </div>

                  {isOpen && (
                    <div className="run-list">
                      {projSessions.length === 0 ? (
                        <div className="proj-empty-hint">点击 + 开始新对话</div>
                      ) : (
                        projSessions.map((sess) => {
                          const isActive = activeView === "run" && activeSessionId === sess.id;
                          const ts = shortTime(sess.updated_at);
                          return (
                            <div
                              key={sess.id}
                              className={`run-row${isActive ? " active" : ""}`}
                            >
                              <button
                                className="run-row-main"
                                type="button"
                                onClick={() => onSelectSession(sess.id)}
                                title={sess.title}
                              >
                                <div className="run-title" style={{ display: "flex", alignItems: "center", gap: 5 }}>
                                  <MessageSquare size={11} style={{ flexShrink: 0, color: "var(--jade)" }} />
                                  <span className="truncate">{sess.title || "新对话"}</span>
                                </div>
                                <div className="run-meta">
                                  <span className="truncate">{sess.profile_id}</span>
                                  {ts && <span className="run-time">· {ts}</span>}
                                </div>
                              </button>
                              <button
                                className="run-forget"
                                type="button"
                                onClick={(e) => {
                                  e.stopPropagation();
                                  onDeleteSession(sess.id);
                                }}
                                title="删除对话"
                              >
                                <Trash2 size={12} />
                              </button>
                            </div>
                          );
                        })
                      )}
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
          <span>设置与诊断</span>
        </button>
      </div>
    </aside>
  );
};
