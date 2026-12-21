import React, { useState } from "react";
import {
  FolderGit2,
  GitBranch,
  PanelLeftOpen,
  PanelRightClose,
  PanelRightOpen,
  Send,
  Sparkles,
  Terminal
} from "lucide-react";
import type { ProjectGroup, ProjectInfo, RoleBindings, SessionSummary } from "../types";

interface ProjectHomeProps {
  repo: string;
  projectInfo: ProjectInfo | null;
  projectGroup: ProjectGroup | null;
  sessions?: SessionSummary[];
  defaultRoles: RoleBindings;
  leftCollapsed: boolean;
  rightCollapsed: boolean;
  busy: boolean;
  onExpandLeft: () => void;
  onToggleRight: () => void;
  onOpenTerminal: () => void;
  onStartDraftTask: (brief: string) => void;
  onSelectSession?: (sessionId: string) => void;
  onSelectRun: (runDir: string) => void;
}

export const ProjectHome: React.FC<ProjectHomeProps> = ({
  repo,
  projectInfo,
  projectGroup,
  sessions = [],
  defaultRoles,
  leftCollapsed,
  rightCollapsed,
  busy,
  onExpandLeft,
  onToggleRight,
  onOpenTerminal,
  onStartDraftTask,
  onSelectSession,
  onSelectRun
}) => {
  const [prompt, setPrompt] = useState("");
  const name = projectInfo?.name || projectGroup?.repo_name || repo.split(/[\\/]/).filter(Boolean).pop() || repo;
  const stack = projectInfo?.profile?.stack || projectGroup?.profile?.stack || "";
  const suggestedVerify =
    projectInfo?.profile?.suggested_verify?.join(" ") ||
    projectGroup?.profile?.suggested_verify?.join(" ") ||
    "";
  const runs = projectGroup?.runs ?? [];

  const handleSubmit = (e?: React.FormEvent) => {
    e?.preventDefault();
    if (busy) return;
    onStartDraftTask(prompt.trim());
    setPrompt("");
  };

  return (
    <main className="col col-center">
      <div className="pane-head">
        <div className="head-left">
          {leftCollapsed && (
            <button className="icon-btn" type="button" onClick={onExpandLeft} title="展开左侧栏">
              <PanelLeftOpen size={15} />
            </button>
          )}
          <FolderGit2 size={15} style={{ color: "var(--jade)", flexShrink: 0 }} />
          <span className="crumb-title">{name}</span>
          {projectInfo?.branch ? (
            <span className="pill jade">
              <GitBranch size={11} style={{ marginRight: 3 }} />
              {projectInfo.branch}
            </span>
          ) : null}
          {projectInfo ? (
            <span className={`pill${projectInfo.clean ? " jade" : " amber"}`}>
              {projectInfo.clean ? "工作树干净" : "有未提交改动"}
            </span>
          ) : null}
        </div>
        <div className="head-tools">
          <button className="btn sm" type="button" onClick={onOpenTerminal} title="在外部终端打开仓库">
            <Terminal size={13} />
            <span>终端</span>
          </button>
          <button className="icon-btn" type="button" onClick={onToggleRight} title="切换右侧检查器">
            {rightCollapsed ? <PanelRightOpen size={15} /> : <PanelRightClose size={15} />}
          </button>
        </div>
      </div>

      <div className="proj-home">
        <div className="proj-home-card">
          <div className="proj-home-head">
            <h2>{name}</h2>
            <div className="proj-home-path mono">{repo}</div>
            <div className="chip-inline-row" style={{ marginTop: 8 }}>
              {stack && stack !== "unknown" ? (
                <span className="pill jade">技术栈 · {stack.toUpperCase()}</span>
              ) : null}
              {suggestedVerify ? (
                <span className="pill mono">默认验证 · {suggestedVerify}</span>
              ) : null}
              <span className="pill mono">
                规划 {defaultRoles.planner} → 实现 {defaultRoles.builder}
              </span>
            </div>
          </div>

          <form className="proj-composer" onSubmit={handleSubmit}>
            <textarea
              rows={4}
              value={prompt}
              disabled={busy}
              onChange={(e) => setPrompt(e.target.value)}
              onKeyDown={(e) => {
                if ((e.ctrlKey || e.metaKey) && e.key === "Enter") {
                  e.preventDefault();
                  handleSubmit();
                }
              }}
              placeholder="先和架构规划师聊聊：了解项目现状、探讨设计思路，或描述你想解决的问题…（只读讨论，讨论清楚后再生成实现方案）"
            />
            <div className="proj-composer-foot">
              <span className="muted-sm">
                <Sparkles size={12} style={{ verticalAlign: "-2px", marginRight: 4 }} />
                Ctrl+Enter 发送给架构规划师只读讨论 · 留空点击也可先进入空白讨论
              </span>
              <button className="btn primary" type="submit" disabled={busy}>
                <Send size={13} />
                <span>{busy ? "创建中…" : prompt.trim() ? "开始讨论" : "新建空白讨论"}</span>
              </button>
            </div>
          </form>

          {sessions.length > 0 && onSelectSession && (
            <div className="proj-recent-runs">
              <div className="proj-recent-title">本项目最近对话（{sessions.length}）</div>
              <div className="proj-recent-list">
                {sessions.slice(0, 6).map((s) => (
                  <button
                    key={s.id}
                    type="button"
                    className="proj-recent-item"
                    onClick={() => onSelectSession(s.id)}
                  >
                    <span className="truncate">{s.title || "新对话"}</span>
                    <span className="pill">{s.profile_id}</span>
                  </button>
                ))}
              </div>
            </div>
          )}

          {runs.length > 0 && (
            <div className="proj-recent-runs">
              <div className="proj-recent-title">本项目最近任务（{runs.length}）</div>
              <div className="proj-recent-list">
                {runs.slice(0, 6).map((r) => (
                  <button
                    key={r.run_dir}
                    type="button"
                    className="proj-recent-item"
                    onClick={() => onSelectRun(r.run_dir)}
                  >
                    <span className="truncate">{r.brief || "新讨论草稿"}</span>
                    <span className="pill">{r.stage === "complete" ? "已交付" : r.gate ? "待处理" : r.stage}</span>
                  </button>
                ))}
              </div>
            </div>
          )}
        </div>
      </div>
    </main>
  );
};
