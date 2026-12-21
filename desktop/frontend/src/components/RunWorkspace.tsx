import React, { useMemo, useState } from "react";
import {
  AlertTriangle,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  Copy,
  FileCode2,
  Lock,
  PanelLeftOpen,
  PanelRightClose,
  PanelRightOpen,
  Play,
  Send,
  ShieldAlert,
  Square,
  Terminal,
  Wrench
} from "lucide-react";
import ReactMarkdown from "react-markdown";
import remarkGfm from "remark-gfm";
import type {
  AgentEntry,
  ConfirmPlanRequest,
  DialogueMessage,
  ProgressEvent,
  Role,
  RunView,
  Stage,
  StreamEvent,
  TerminalCapabilities,
  UpdateDraftRequest
} from "../types";
import { PlanContractCard } from "./PlanContractCard";
import { coalesceStreamEvents } from "../streamCoalesce";

interface RunWorkspaceProps {
  view: RunView | null;
  agents: AgentEntry[];
  leftCollapsed: boolean;
  rightCollapsed: boolean;
  terminalCaps: TerminalCapabilities | null;
  streamEvents: StreamEvent[];
  dialogueMessages: DialogueMessage[];
  planMarkdown: string;
  stepRunning: boolean;
  runningLabel: string;
  liveProgress: ProgressEvent | null;
  busyAction: boolean;
  overridePlanner: string;
  overrideBuilder: string;
  overrideReviewer: string;
  skipReviewer: boolean;
  onExpandLeft: () => void;
  onToggleRight: () => void;
  onAddProject: () => void;
  onEnterDemo: () => void;
  onOpenAgents: () => void;
  onOpenTerminal: (target: "worktree" | "repo") => void;
  onUnlock: () => void;
  onJumpTab: (tab: "graph" | "diff" | "files" | "logs") => void;
  onChangeOverridePlanner: (id: string) => void;
  onChangeOverrideBuilder: (id: string) => void;
  onChangeOverrideReviewer: (id: string) => void;
  onChangeSkipReviewer: (skip: boolean) => void;
  onRunPlan: () => void;
  onSaveDraft: (req: UpdateDraftRequest) => Promise<void>;
  onConfirmPlan: (overrides?: Partial<ConfirmPlanRequest>) => void;
  onOpenReturnModal: (kind: "plan" | "candidate") => void;
  onExecuteStep: () => void;
  onCancelStep: () => void;
  onConfirmDelivery: () => void;
  onSendDialogue: (role: Role, message: string) => Promise<boolean>;
  onCopyText: (text: string, label: string) => void;
}

const FLOW_STEPS: { id: Stage; label: string }[] = [
  { id: "plan", label: "架构规划" },
  { id: "build", label: "代码实现" },
  { id: "verify", label: "自动验收" },
  { id: "review", label: "代码审查" },
  { id: "complete", label: "确认交付" }
];

const STREAM_LABELS: Record<string, string> = {
  lifecycle: "状态",
  thinking: "分析",
  text_delta: "输出",
  tool_call: "工具调用",
  tool_result: "工具结果",
  command_output: "命令输出",
  file_change: "文件变更",
  permission_denied: "权限拒绝",
  artifact: "产物",
  error: "错误"
};

function stepIndex(stage: Stage): number {
  if (stage === "intake") return -1;
  return FLOW_STEPS.findIndex((s) => s.id === stage);
}

function repoBaseName(repo?: string): string {
  if (!repo) return "workspace";
  const parts = repo.split(/[\\/]/).filter(Boolean);
  return parts[parts.length - 1] || repo;
}

export const RunWorkspace: React.FC<RunWorkspaceProps> = (props) => {
  const { view, agents, streamEvents, dialogueMessages } = props;
  const [dialogueRole, setDialogueRole] = useState<Role>("planner");
  const [chatText, setChatText] = useState("");
  const [sendingChat, setSendingChat] = useState(false);
  const [pendingUserMsg, setPendingUserMsg] = useState<string | null>(null);
  const [expandedEvent, setExpandedEvent] = useState<number | null>(null);
  const mergedStream = useMemo(() => coalesceStreamEvents(streamEvents), [streamEvents]);

  if (!view) {
    return (
      <main className="col col-center">
        <div className="pane-head">
          <div className="head-left">
            {props.leftCollapsed && (
              <button className="icon-btn" type="button" onClick={props.onExpandLeft} title="展开左侧栏">
                <PanelLeftOpen size={15} />
              </button>
            )}
            <span className="crumb-title">dfs-flow 工作台</span>
          </div>
          <div className="head-tools">
            <button className="icon-btn" type="button" onClick={props.onToggleRight} title="切换右侧面板">
              {props.rightCollapsed ? <PanelRightOpen size={15} /> : <PanelRightClose size={15} />}
            </button>
          </div>
        </div>
        <div className="welcome-empty">
          <div className="onboarding-card">
            <h2>欢迎使用 dfs-flow 工作台</h2>
            <p className="onboarding-sub">
              以隔离 Git Worktree、结构化实时事件流与纯 Git Graph 完成可审计的多 Agent 编码交付。
            </p>
            <div className="onboarding-steps">
              <div className="onboarding-step">
                <span className="step-num">1</span>
                <div>
                  <div className="step-title">确认本机 Agent</div>
                  <div className="step-desc">自动识别 Claude Code、Codex、OpenCode 与 Antigravity</div>
                </div>
              </div>
              <div className="onboarding-step">
                <span className="step-num">2</span>
                <div>
                  <div className="step-title">新建任务与方案交接</div>
                  <div className="step-desc">先只读规划再进独立 Worktree 执行，绝不污染主分支</div>
                </div>
              </div>
              <div className="onboarding-step">
                <span className="step-num">3</span>
                <div>
                  <div className="step-title">审阅 Git Graph 与 Diff</div>
                  <div className="step-desc">基于指定 commit SHA 独立验收，人工确认后再交付</div>
                </div>
              </div>
            </div>
            <div className="onboarding-actions">
              <button className="btn primary" type="button" onClick={props.onAddProject}>
                添加项目文件夹
              </button>
              <button className="btn jade" type="button" onClick={props.onEnterDemo}>
                进入内置演示
              </button>
              <button className="btn" type="button" onClick={props.onOpenAgents}>
                管理 Agents
              </button>
            </div>
          </div>
        </div>
      </main>
    );
  }

  const curIdx = stepIndex(view.stage);
  const lastAttempt = view.attempts?.[view.attempts.length - 1];
  const latestPlan = view.plan_revisions?.[view.plan_revisions.length - 1];
  const activeRoleProfile =
    dialogueRole === "planner"
      ? props.overridePlanner || view.roles.planner
      : props.overrideReviewer || view.roles.reviewer || "未绑定";
  const roleLabel = dialogueRole === "planner" ? "架构规划" : "代码审查";

  const filteredDialogue = dialogueMessages.filter((m) => m.role === dialogueRole);

  const hasPlannerDiscussion = dialogueMessages.some((m) => m.role === "planner");
  const hasBrief = Boolean((view.task?.brief || view.draft?.brief || "").trim());
  const canTriggerPlan = Boolean(latestPlan || hasBrief || hasPlannerDiscussion);
  const isPrePlanDiscussion = !latestPlan && (view.stage === "intake" || view.stage === "plan");

  const STARTER_PROMPTS = [
    "介绍一下这个项目的定位、目录结构和当前状态",
    "梳理当前仓库最近的改动与未完成任务",
    "帮我评估一个新需求的实现思路"
  ];

  const handleSendChat = async () => {
    const trimmed = chatText.trim();
    if (!trimmed || sendingChat) return;
    setSendingChat(true);
    setPendingUserMsg(trimmed);
    setChatText("");
    try {
      const ok = await props.onSendDialogue(dialogueRole, trimmed);
      if (!ok) setChatText(trimmed);
    } finally {
      setPendingUserMsg(null);
      setSendingChat(false);
    }
  };

  const renderPrimaryButton = () => {
    if (props.stepRunning) {
      return (
        <button className="btn primary" type="button" onClick={props.onCancelStep}>
          <Square size={12} />
          <span>中止</span>
        </button>
      );
    }
    if (view.actions.can_confirm_delivery) {
      return (
        <button
          className="btn primary"
          type="button"
          disabled={props.busyAction}
          onClick={props.onConfirmDelivery}
        >
          确认交付
        </button>
      );
    }
    if (view.actions.can_confirm_plan) {
      return (
        <button
          className="btn primary"
          type="button"
          disabled={props.busyAction}
          onClick={() => props.onConfirmPlan()}
        >
          确认并交接给实现
        </button>
      );
    }
    if (view.actions.can_run_plan) {
      return (
        <button
          className="btn jade"
          type="button"
          disabled={props.busyAction || !canTriggerPlan}
          title={!canTriggerPlan ? "请先与架构规划师讨论项目现状与需求，再生成实现方案" : undefined}
          onClick={props.onRunPlan}
        >
          <Play size={12} />
          <span>{latestPlan ? "重新规划" : hasPlannerDiscussion ? "基于讨论生成方案" : "生成方案"}</span>
        </button>
      );
    }
    if (view.actions.can_execute_step) {
      return (
        <button
          className="btn primary"
          type="button"
          disabled={props.busyAction}
          onClick={props.onExecuteStep}
        >
          <Play size={12} />
          <span>{view.attempts?.length ? "执行下一轮" : "开始实现"}</span>
        </button>
      );
    }
    return null;
  };

  const plannerOptions = agents.filter((a) => a.profile.roles.includes("planner"));
  const builderOptions = agents.filter((a) => a.profile.roles.includes("builder"));
  const reviewerOptions = agents.filter((a) => a.profile.roles.includes("reviewer"));

  return (
    <main className="col col-center">
      <div className="pane-head">
        <div className="head-left">
          {props.leftCollapsed && (
            <button className="icon-btn" type="button" onClick={props.onExpandLeft} title="展开左侧栏">
              <PanelLeftOpen size={15} />
            </button>
          )}
            <div className="crumb">
              <span className="crumb-repo">{repoBaseName(view.repo)} /</span>
              <span className="crumb-title">{view.task?.brief || view.draft?.brief || "新讨论草稿"}</span>
            </div>
        </div>

        <div className="head-tools">
          <button
            className="btn sm ghost-btn"
            type="button"
            disabled={!props.terminalCaps?.available}
            title={props.terminalCaps?.label || "在系统终端中打开隔离工作树"}
            onClick={() => props.onOpenTerminal(view.attempts?.length ? "worktree" : "repo")}
          >
            <Terminal size={13} />
            <span>{view.attempts?.length ? "终端打开 Worktree" : "终端打开仓库"}</span>
          </button>
          <button
            className={`icon-btn${!props.rightCollapsed ? " active" : ""}`}
            type="button"
            onClick={props.onToggleRight}
            title={props.rightCollapsed ? "展开右侧面板" : "收起右侧面板"}
          >
            {props.rightCollapsed ? <PanelRightOpen size={15} /> : <PanelRightClose size={15} />}
          </button>
        </div>
      </div>

      {/* 紧凑交付阶段指示条 */}
      <div className="stage-strip">
        <div className="stage-steps">
          {FLOW_STEPS.map((step, i) => {
            const done = view.stage === "complete" || i < curIdx;
            const active = view.stage !== "complete" && i === curIdx;
            const failed = active && view.gate === "review_rejection";
            return (
              <div
                key={step.id}
                className={`stage-pill${done ? " done" : ""}${active ? " active" : ""}${failed ? " fail" : ""}`}
              >
                <span className="stage-pill-dot" />
                <span>{step.label}</span>
              </div>
            );
          })}
        </div>
        <span className="muted-sm mono">
          {view.progress.plan_revision > 0 ? `plan v${view.progress.plan_revision} · ` : ""}
          round {view.progress.attempt_count}/{view.progress.attempt_limit}
        </span>
      </div>

      <div className="workspace-scroll">
        {/* 写锁提示条 */}
        {view.lock.held && (
          <div className={`lock-banner${view.lock.status === "stale" ? " stale" : ""}`}>
            <span className="lock-banner-left">
              <Lock size={14} />
              <span>
                {view.lock.status === "stale"
                  ? `检测到残留锁（PID ${view.lock.pid ?? "?"}）`
                  : `当前运行目录正被占用（${view.lock.operation || view.lock.source || "unknown"}）`}
              </span>
            </span>
            {view.actions.can_unlock_stale && (
              <button className="btn sm" type="button" onClick={props.onUnlock}>
                清理残留锁
              </button>
            )}
          </div>
        )}

        {/* 实时执行状态条 */}
        {props.stepRunning && (
          <div className="running-banner">
            <span className="pulse-dot" />
            <span>{props.liveProgress?.message || props.runningLabel}</span>
          </div>
        )}

        {/* 可执行闸门交接卡片 */}
        {view.gate === "confirm_plan" && latestPlan && (
          <section className="handoff-card">
            <div className="handoff-head">
              <span className="handoff-title">
                <FileCode2 size={15} />
                <span>方案第 {latestPlan.revision} 版已就绪（{latestPlan.planner_profile}）</span>
              </span>
              <span className="pill jade">等待确认并交接</span>
            </div>
            <div className="md-doc handoff-md">
              <ReactMarkdown remarkPlugins={[remarkGfm]}>
                {props.planMarkdown || "点击右侧「文件与摘要」查看完整方案内容。"}
              </ReactMarkdown>
            </div>
            <PlanContractCard
              view={view}
              busy={props.busyAction}
              onSaveDraft={props.onSaveDraft}
              onConfirmPlan={props.onConfirmPlan}
              onReturnPlan={() => props.onOpenReturnModal("plan")}
            />
          </section>
        )}

        {view.gate === "review_delivery" && (
          <section className="handoff-card jade">
            <div className="handoff-head">
              <span className="handoff-title">
                <CheckCircle2 size={15} />
                <span>验收与审查就绪，等待确认交付</span>
              </span>
              <span className="mono muted-sm">{view.candidate?.slice(0, 8)}</span>
            </div>
            {lastAttempt?.review?.summary && (
              <p className="handoff-desc">{lastAttempt.review.summary}</p>
            )}
            <div className="handoff-foot">
              <div style={{ display: "flex", gap: 6 }}>
                <button className="btn sm" type="button" onClick={() => props.onJumpTab("graph")}>
                  查看 Git Graph
                </button>
                <button className="btn sm" type="button" onClick={() => props.onJumpTab("diff")}>
                  核对改动 Diff
                </button>
              </div>
              <div style={{ display: "flex", gap: 6 }}>
                <button
                  className="btn sm"
                  type="button"
                  onClick={() => props.onOpenReturnModal("candidate")}
                >
                  退回重做
                </button>
                <button
                  className="btn primary sm"
                  type="button"
                  disabled={props.busyAction}
                  onClick={props.onConfirmDelivery}
                >
                  确认交付
                </button>
              </div>
            </div>
          </section>
        )}

        {view.gate === "review_rejection" && (
          <section className="handoff-card red">
            <div className="handoff-head">
              <span className="handoff-title">
                <AlertTriangle size={15} />
                <span>本轮未通过，可切换模型后重做</span>
              </span>
              <button className="btn sm" type="button" onClick={() => props.onJumpTab("logs")}>
                查看测试输出
              </button>
            </div>
            <p className="handoff-desc">
              {lastAttempt?.failure_reason ||
                lastAttempt?.review?.summary ||
                "验收命令退出非零或审查提出阻断意见。"}
            </p>
          </section>
        )}

        {view.stage === "complete" && (
          <section className="handoff-card jade">
            <div className="handoff-head">
              <span className="handoff-title">
                <CheckCircle2 size={15} />
                <span>已交付本地证据（绝不自动合并）</span>
              </span>
              <span className="mono muted-sm">{view.candidate?.slice(0, 12)}</span>
            </div>
            <div className="merge-cmd-row">
              <code className="mono">git merge --ff-only {view.candidate}</code>
              <button
                className="btn sm"
                type="button"
                onClick={() =>
                  props.onCopyText(
                    `git merge --ff-only ${view.candidate ?? ""}`,
                    "已复制本地合并命令"
                  )
                }
              >
                <Copy size={12} />
                <span>复制</span>
              </button>
            </div>
          </section>
        )}

        {(() => {
          const streamSection = (
            <section className="stream-section">
              <div className="sec-title">
                <span>结构化执行流（{mergedStream.length}）</span>
                <button className="mini-link-btn" type="button" onClick={() => props.onJumpTab("logs")}>
                  查看原始输出
                </button>
              </div>
              {mergedStream.length === 0 ? (
                <div className="timeline-empty">
                  暂无执行事件。与架构规划师开始讨论或点击底部主操作按钮后，这里会实时呈现工具调用、命令执行与分析摘要。
                </div>
              ) : (
                <div className="stream-list">
                  {mergedStream.slice(-80).map((ev, idx) => {
                    const isOpen = expandedEvent === idx;
                    const isErr = ev.kind === "error" || ev.kind === "permission_denied";
                    return (
                      <div
                        key={`${ev.seq}-${idx}`}
                        className={`stream-item${isErr ? " err" : ""}`}
                      >
                        <button
                          className="stream-item-head"
                          type="button"
                          onClick={() => setExpandedEvent(isOpen ? null : idx)}
                        >
                          <span className="stream-left">
                            {ev.detail ? (
                              isOpen ? <ChevronDown size={12} /> : <ChevronRight size={12} />
                            ) : (
                              <span className="stream-icon-pad">
                                {isErr ? <ShieldAlert size={12} /> : <Wrench size={12} />}
                              </span>
                            )}
                            <span className={`pill${isErr ? " red" : ev.kind === "file_change" ? " jade" : ""}`}>
                              {STREAM_LABELS[ev.kind] || ev.kind}
                            </span>
                            <span className="stream-summary">
                              {ev.summary || ev.title || ev.path || "—"}
                            </span>
                          </span>
                          <span className="muted-sm mono">{ev.profile_id || ev.role || ""}</span>
                        </button>
                        {isOpen && ev.detail && (
                          <pre className="stream-detail">{ev.detail}</pre>
                        )}
                      </div>
                    );
                  })}
                </div>
              )}
            </section>
          );

          const dialogueSection = (
            <section className={`dialogue-section${isPrePlanDiscussion ? " discussion-first" : ""}`}>
              <div className="sec-title">
                <div className="role-tabs">
                  <button
                    type="button"
                    className={`role-tab${dialogueRole === "planner" ? " active" : ""}`}
                    onClick={() => setDialogueRole("planner")}
                  >
                    架构规划
                  </button>
                  <button
                    type="button"
                    className={`role-tab${dialogueRole === "reviewer" ? " active" : ""}`}
                    onClick={() => setDialogueRole("reviewer")}
                  >
                    代码审查
                  </button>
                </div>
                <span className="muted-sm">
                  {isPrePlanDiscussion ? "项目探索与需求讨论（只读）" : "只读追问"}
                </span>
              </div>

              {(filteredDialogue.length > 0 || pendingUserMsg) && (
                <div className="qa-list">
                  {filteredDialogue.map((m) => (
                    <div key={m.id} className={`qa-item ${m.sender}`}>
                      <div className="qa-meta">
                        {m.sender === "user" ? "你" : m.profile_id || roleLabel}
                      </div>
                      {m.sender === "agent" ? (
                        <div className="qa-body md-doc">
                          <ReactMarkdown remarkPlugins={[remarkGfm]}>{m.content}</ReactMarkdown>
                        </div>
                      ) : (
                        <div className="qa-body">{m.content}</div>
                      )}
                    </div>
                  ))}
                  {pendingUserMsg && (
                    <>
                      <div className="qa-item user">
                        <div className="qa-meta">你</div>
                        <div className="qa-body">{pendingUserMsg}</div>
                      </div>
                      <div className="qa-item agent pending">
                        <div className="qa-meta">{activeRoleProfile}</div>
                        <div className="qa-body pending-row">
                          <span className="pulse-dot" />
                          <span>{roleLabel} ({activeRoleProfile}) 正在只读阅读仓库并思考…</span>
                        </div>
                      </div>
                    </>
                  )}
                </div>
              )}

              {isPrePlanDiscussion && dialogueRole === "planner" && filteredDialogue.length === 0 && !pendingUserMsg && (
                <div className="starter-chips">
                  {STARTER_PROMPTS.map((starter) => (
                    <button
                      key={starter}
                      type="button"
                      className="starter-chip"
                      onClick={() => setChatText(starter)}
                    >
                      {starter}
                    </button>
                  ))}
                </div>
              )}

              <div className="qa-composer">
                <textarea
                  className="composer-input"
                  rows={2}
                  value={chatText}
                  onChange={(e) => setChatText(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === "Enter" && !e.shiftKey) {
                      e.preventDefault();
                      void handleSendChat();
                    }
                  }}
                  placeholder={`向 ${roleLabel} (${activeRoleProfile}) 发送…`}
                />
                <button
                  className="btn jade sm"
                  type="button"
                  disabled={!chatText.trim() || sendingChat || props.stepRunning}
                  onClick={() => void handleSendChat()}
                >
                  <Send size={12} />
                  <span>发送</span>
                </button>
              </div>
            </section>
          );

          return isPrePlanDiscussion ? (
            <>
              {dialogueSection}
              {streamSection}
            </>
          ) : (
            <>
              {streamSection}
              {dialogueSection}
            </>
          );
        })()}
      </div>

      {/* 底部阶段操作栏 */}
      <div className="stage-bar">
        <div className="swap-group">
          <label className="chip-select" title="规划角色">
            <span>规划</span>
            <select
              value={props.overridePlanner || view.roles.planner}
              onChange={(e) => props.onChangeOverridePlanner(e.target.value)}
            >
              {plannerOptions.map((a) => (
                <option key={a.profile.id} value={a.profile.id}>
                  {a.profile.id}
                </option>
              ))}
            </select>
          </label>
          <label className="chip-select" title="实现角色（可换手）">
            <span>实现</span>
            <select
              value={props.overrideBuilder || view.roles.builder}
              onChange={(e) => props.onChangeOverrideBuilder(e.target.value)}
            >
              {builderOptions.map((a) => (
                <option key={a.profile.id} value={a.profile.id}>
                  {a.profile.id}
                </option>
              ))}
            </select>
          </label>
          <label className="chip-select" title="审查角色（可选跳过）">
            <span>审查</span>
            <select
              value={props.skipReviewer ? "__skip__" : props.overrideReviewer || view.roles.reviewer || "__skip__"}
              onChange={(e) => {
                if (e.target.value === "__skip__") {
                  props.onChangeSkipReviewer(true);
                  props.onChangeOverrideReviewer("");
                } else {
                  props.onChangeSkipReviewer(false);
                  props.onChangeOverrideReviewer(e.target.value);
                }
              }}
            >
              <option value="__skip__">跳过</option>
              {reviewerOptions.map((a) => (
                <option key={a.profile.id} value={a.profile.id}>
                  {a.profile.id}
                </option>
              ))}
            </select>
          </label>
        </div>

        <div className="action-group">
          {view.actions.can_return_candidate && !props.stepRunning && (
            <button
              className="btn sm"
              type="button"
              onClick={() => props.onOpenReturnModal("candidate")}
            >
              退回重做
            </button>
          )}
          {renderPrimaryButton()}
        </div>
      </div>
    </main>
  );
};
