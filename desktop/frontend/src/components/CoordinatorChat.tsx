import React, { useEffect, useMemo, useRef, useState } from "react";
import {
  ArrowLeft,
  ArrowDownLeft,
  GitBranch,
  Loader2,
  PanelLeftOpen,
  PanelRightClose,
  PanelRightOpen,
  Play,
  Terminal
} from "lucide-react";
import type {
  AgentEntry,
  AppError,
  ConfluenceCard,
  SessionMessage,
  SessionView,
  WorkerDispatchCard
} from "../types";
import type { StreamingTurnState } from "../useCoordinatorSession";
import { useRiverFlow } from "../useRiverFlow";
import { workbenchApi } from "../api";
import { BranchProposalCards } from "./BranchProposalCards";
import { ComposerWithCompletion } from "./ComposerWithCompletion";
import { ConfluenceCardView } from "./ConfluenceCardView";
import { ExecutionProcessBar } from "./ExecutionProcessBar";
import { LiveTributaryWaterCards, RiverStreamMap } from "./RiverStreamMap";
import { VerifyResultCardView, WorkerResultCardView } from "./SessionResultCards";
import { StreamingMarkdown } from "./StreamingMarkdown";

interface CoordinatorChatProps {
  sessionView: SessionView;
  agents: AgentEntry[];
  streamingTurn: StreamingTurnState | null;
  streamingByLane: Record<string, StreamingTurnState>;
  optimisticUserText: string | null;
  sending: boolean;
  leftCollapsed: boolean;
  rightCollapsed: boolean;
  onExpandLeft: () => void;
  onToggleRight: () => void;
  onOpenTerminal: () => void;
  onOpenWorktreeTerminal: (dir: string) => Promise<boolean>;
  onSendMessage: (message: string, overrideProfile?: string) => Promise<boolean>;
  onRunVerify: () => Promise<boolean>;
  onInspectWorkerDiff: (card: WorkerDispatchCard) => void;
  onInspectConfluenceDiff: (card: ConfluenceCard) => void;
  onCopyText: (text: string, label: string) => void;
  onCancelTurn: () => void;
  onMainViewUpdate: (view: SessionView) => void;
  onRefreshSessions: () => void;
  onError: (err: AppError | null) => void;
}

const STARTER_PROMPTS = [
  "介绍一下这个项目的定位、目录结构和当前状态",
  "梳理当前仓库最近的改动与未完成任务",
  "帮我评估一个新需求的实现思路"
];

const HistoryMessageItem = React.memo<{
  m: SessionMessage;
  fallbackProfile: string;
  builderOptions: AgentEntry[];
  defaultWorker: string;
  onLaunchProposal: (messageId: string, proposalId: string, workerProfile: string) => Promise<boolean>;
  onDismissProposal: (messageId: string, proposalId: string) => Promise<boolean>;
  onInspectWorkerDiff: (card: WorkerDispatchCard) => void;
  onInspectConfluenceDiff: (card: ConfluenceCard) => void;
  onDiveInTributary: (tribId: string) => void;
  onAbsorbTributary: (tribId: string) => Promise<boolean>;
  onRunTributaryVerify: (tribId: string) => Promise<boolean>;
  onRunVerify: () => Promise<boolean>;
  onOpenWorktreeTerminal: (dir: string) => Promise<boolean>;
  onCopyText: (text: string, label: string) => void;
}>(
  ({
    m,
    fallbackProfile,
    builderOptions,
    defaultWorker,
    onLaunchProposal,
    onDismissProposal,
    onInspectWorkerDiff,
    onInspectConfluenceDiff,
    onDiveInTributary,
    onAbsorbTributary,
    onRunTributaryVerify,
    onRunVerify,
    onOpenWorktreeTerminal,
    onCopyText
  }) => (
    <div className={`chat-msg ${m.sender}`}>
      <div className="chat-msg-meta">
        <span>{m.sender === "user" ? "你" : m.profile_id || fallbackProfile}</span>
        {m.kind === "worker_dispatch" && <span className="pill jade">Worker</span>}
        {m.kind === "verify_result" && <span className="pill">验证</span>}
        {m.kind === "confluence" && <span className="pill">汇流</span>}
        {m.status === "cancelled" && <span className="pill">已取消</span>}
        {m.status === "error" && <span className="pill red">出错</span>}
      </div>
      {m.sender === "assistant" ? (
        <div className="chat-bubble assistant">
          {m.confluence ? (
            <ConfluenceCardView
              card={m.confluence}
              onDiveIn={onDiveInTributary}
              onAbsorb={onAbsorbTributary}
              onInspectDiff={onInspectConfluenceDiff}
              onRunVerify={onRunTributaryVerify}
              onOpenWorktreeTerminal={onOpenWorktreeTerminal}
              onCopyText={onCopyText}
            />
          ) : (
            <>
              <ExecutionProcessBar
                key={m.id}
                messageId={m.id}
                thinking={m.thinking}
                thinkingMs={m.thinking_ms}
                tools={m.tools}
              />
              {m.content ? (
                <StreamingMarkdown content={m.content} streaming={false} />
              ) : m.error && !m.worker_result ? (
                <div className="chat-error-text">{m.error}</div>
              ) : !m.worker_result && !m.verify_result && !(m.branch_proposals?.length) ? (
                <div className="muted-sm">（无文本输出）</div>
              ) : null}
              {m.branch_proposals && m.branch_proposals.length > 0 && (
                <BranchProposalCards
                  messageId={m.id}
                  proposals={m.branch_proposals}
                  builderOptions={builderOptions}
                  defaultWorker={defaultWorker}
                  onLaunch={onLaunchProposal}
                  onDismiss={onDismissProposal}
                  onDiveIn={onDiveInTributary}
                />
              )}
              {m.worker_result && (
                <WorkerResultCardView
                  card={m.worker_result}
                  onInspectDiff={onInspectWorkerDiff}
                  onRunVerify={onRunVerify}
                  onOpenWorktreeTerminal={onOpenWorktreeTerminal}
                  onCopyText={onCopyText}
                />
              )}
              {m.verify_result && <VerifyResultCardView card={m.verify_result} />}
            </>
          )}
        </div>
      ) : (
        <div className="chat-bubble user">{m.content}</div>
      )}
    </div>
  )
);
HistoryMessageItem.displayName = "HistoryMessageItem";

export const CoordinatorChat: React.FC<CoordinatorChatProps> = ({
  sessionView,
  agents,
  streamingTurn,
  streamingByLane,
  optimisticUserText,
  sending,
  leftCollapsed,
  rightCollapsed,
  onExpandLeft,
  onToggleRight,
  onOpenTerminal,
  onOpenWorktreeTerminal,
  onSendMessage,
  onRunVerify,
  onInspectWorkerDiff,
  onInspectConfluenceDiff,
  onCopyText,
  onCancelTurn,
  onMainViewUpdate,
  onRefreshSessions,
  onError
}) => {
  const { session, runtime_status: rt } = sessionView;
  const messages = sessionView.messages ?? [];
  const [draftMain, setDraftMain] = useState("");
  const [draftByTrib, setDraftByTrib] = useState<Record<string, string>>({});
  const [selectedProfile, setSelectedProfile] = useState(session.profile_id);
  const [showBranchDrawer, setShowBranchDrawer] = useState(false);
  const [tribBusyKey, setTribBusyKey] = useState("");
  const builderOptions = agents.filter((a) => a.profile.roles.includes("builder"));
  const coordinatorOptions = agents.filter((a) => a.profile.roles.includes("planner"));
  const [workerProfile, setWorkerProfile] = useState(builderOptions[0]?.profile.id ?? "codex-cli");
  const scrollRef = useRef<HTMLDivElement | null>(null);

  const river = useRiverFlow(session.id, onError, onMainViewUpdate, onRefreshSessions);
  const mergedTributaries = useMemo(
    () => river.mergeSummaries(sessionView.tributaries),
    [river, sessionView.tributaries]
  );

  const isMainLane = river.activeLane === "main";
  const activeTribView = !isMainLane ? river.tributaryViews[river.activeLane] : undefined;
  const activeTribSummary = !isMainLane
    ? mergedTributaries.find((t) => t.id === river.activeLane)
    : undefined;
  const activeStream = isMainLane
    ? streamingTurn
    : (streamingByLane[`${session.id}:${river.activeLane}`] ?? null);
  const activeMessages = isMainLane ? messages : (activeTribView?.messages ?? []);
  const activeSending = isMainLane
    ? sending
    : Boolean(river.sendingByTrib[river.activeLane] || activeTribSummary?.status === "running");
  const activeOptimistic = isMainLane
    ? optimisticUserText
    : (river.optimisticByTrib[river.activeLane] ?? null);
  const activeDraft = isMainLane ? draftMain : (draftByTrib[river.activeLane] ?? "");

  const setActiveDraft = (val: string) => {
    if (isMainLane) {
      setDraftMain(val);
    } else {
      setDraftByTrib((prev) => ({ ...prev, [river.activeLane]: val }));
    }
  };

  useEffect(() => {
    setSelectedProfile(session.profile_id);
  }, [session.id, session.profile_id]);

  useEffect(() => {
    const el = scrollRef.current;
    if (el) {
      el.scrollTop = el.scrollHeight;
    }
  }, [
    river.activeLane,
    activeMessages.length,
    activeStream?.text,
    activeStream?.thinking,
    activeStream?.tools.length,
    activeOptimistic
  ]);

  const lastCoordinatorReply = useMemo(() => {
    const found = [...messages]
      .reverse()
      .find((m) => m.sender === "assistant" && m.kind !== "confluence" && m.content);
    return found?.content ?? "";
  }, [messages]);

  const handleSend = async () => {
    const trimmed = activeDraft.trim();
    if (!trimmed || activeSending) return;
    if (trimmed === "/branch" && isMainLane) {
      setActiveDraft("");
      setShowBranchDrawer(true);
      return;
    }
    if (trimmed === "/verify") {
      setActiveDraft("");
      if (!isMainLane) {
        await river.runTributaryVerify(river.activeLane);
      } else {
        await onRunVerify();
      }
      return;
    }
    if (trimmed === "/clear") {
      setActiveDraft("");
      return;
    }
    setActiveDraft("");
    if (isMainLane) {
      const override = selectedProfile !== session.profile_id ? selectedProfile : undefined;
      const ok = await onSendMessage(trimmed, override);
      if (!ok) setDraftMain(trimmed);
    } else {
      const tribId = river.activeLane;
      const ok = await river.sendTributaryMessage(tribId, trimmed);
      if (!ok) setDraftByTrib((prev) => ({ ...prev, [tribId]: trimmed }));
    }
  };

  const runBannerAction = async (key: string, fn: () => Promise<boolean>) => {
    if (tribBusyKey) return;
    setTribBusyKey(key);
    try {
      await fn();
    } finally {
      setTribBusyKey("");
    }
  };

  const hasLiveTurn = Boolean(activeOptimistic || activeStream);

  return (
    <main className="col col-center">
      <div className="pane-head">
        <div className="head-left">
          {leftCollapsed && (
            <button className="icon-btn" type="button" onClick={onExpandLeft} title="展开左侧栏">
              <PanelLeftOpen size={15} />
            </button>
          )}
          <div className="crumb">
            <span className="crumb-repo">{session.repo_name} /</span>
            <span className="crumb-title">{session.title || "新对话"}</span>
          </div>
          {rt.turns > 0 && (
            <span className="pill jade mono" title={rt.session_id ? `session: ${rt.session_id}` : undefined}>
              长会话 · 第 {rt.turns} 轮
            </span>
          )}
        </div>
        <div className="head-tools">
          <button className="btn sm ghost-btn" type="button" onClick={onOpenTerminal} title="在系统终端打开仓库">
            <Terminal size={13} />
            <span>终端打开仓库</span>
          </button>
          <button
            className={`icon-btn${!rightCollapsed ? " active" : ""}`}
            type="button"
            onClick={onToggleRight}
            title={rightCollapsed ? "展开右侧面板" : "收起右侧面板"}
          >
            {rightCollapsed ? <PanelRightOpen size={15} /> : <PanelRightClose size={15} />}
          </button>
        </div>
      </div>

      <RiverStreamMap
        tributaries={mergedTributaries}
        activeLane={river.activeLane}
        onSelectLane={river.selectLane}
        onOpenNewTributary={() => {
          river.selectLane("main");
          setShowBranchDrawer(true);
        }}
      />

      {!isMainLane && (
        <div className="trib-banner">
          <div className="trib-banner-left">
            <button className="btn sm" type="button" onClick={() => river.selectLane("main")}>
              <ArrowLeft size={12} />
              <span>返回主河道</span>
            </button>
            <strong className="truncate" style={{ maxWidth: 220, fontSize: 13 }}>
              {activeTribView?.tributary.title || activeTribSummary?.title || river.activeLane}
            </strong>
            {(activeTribView?.tributary.worktree_branch || activeTribSummary?.worktree_branch) && (
              <span className="pill mono">
                <GitBranch size={11} />{" "}
                {(activeTribView?.tributary.worktree_branch || activeTribSummary?.worktree_branch || "").replace(
                  /^dfs-flow\//,
                  ""
                )}
              </span>
            )}
          </div>
          <div className="trib-banner-actions">
            <button
              className="btn sm"
              type="button"
              disabled={tribBusyKey === "verify"}
              onClick={() =>
                void runBannerAction("verify", () => river.runTributaryVerify(river.activeLane))
              }
            >
              {tribBusyKey === "verify" ? <Loader2 size={12} className="spin" /> : <Play size={12} />}
              <span>{tribBusyKey === "verify" ? "运行中…" : "运行测试"}</span>
            </button>
            {(activeTribView?.tributary.worktree_path || activeTribSummary?.worktree_path) && (
              <button
                className="btn sm"
                type="button"
                disabled={tribBusyKey === "term"}
                onClick={() =>
                  void runBannerAction("term", () =>
                    onOpenWorktreeTerminal(
                      activeTribView?.tributary.worktree_path ||
                        activeTribSummary?.worktree_path ||
                        ""
                    )
                  )
                }
              >
                {tribBusyKey === "term" ? (
                  <Loader2 size={12} className="spin" />
                ) : (
                  <Terminal size={12} />
                )}
                <span>{tribBusyKey === "term" ? "打开中…" : "打开 Worktree"}</span>
              </button>
            )}
            <button
              className="btn sm jade"
              type="button"
              disabled={activeTribView?.tributary.absorbed || tribBusyKey === "absorb"}
              onClick={() =>
                void runBannerAction("absorb", () => river.absorbTributary(river.activeLane))
              }
            >
              <ArrowDownLeft size={12} />
              <span>{activeTribView?.tributary.absorbed ? "已汇入" : "汇入主线"}</span>
            </button>
          </div>
        </div>
      )}

      <div className="chat-scroll" ref={scrollRef}>
        {activeMessages.length === 0 && !hasLiveTurn ? (
          isMainLane ? (
            <div className="chat-empty">
              <h3>和协调者自然聊聊「{session.repo_name}」</h3>
              <p>主河道保持上下文连续；需要并行实施时随时点「新支流」或输入 /branch 分出隔离 Worktree。</p>
              <div className="starter-chips">
                {STARTER_PROMPTS.map((p) => (
                  <button key={p} type="button" className="starter-chip" onClick={() => setDraftMain(p)}>
                    {p}
                  </button>
                ))}
              </div>
            </div>
          ) : (
            <div className="chat-empty">
              <p>正在加载支流消息…</p>
            </div>
          )
        ) : (
          <div className="chat-timeline">
            {activeMessages.map((m) => (
              <HistoryMessageItem
                key={m.id}
                m={m}
                fallbackProfile={
                  isMainLane
                    ? session.profile_id
                    : activeTribView?.tributary.worker_profile || workerProfile
                }
                onInspectWorkerDiff={onInspectWorkerDiff}
                builderOptions={builderOptions}
                defaultWorker={workerProfile}
                onLaunchProposal={async (messageId, proposalId, wp) => {
                  const res = await workbenchApi.launchBranchProposal({
                    session_id: session.id,
                    message_id: messageId,
                    proposal_id: proposalId,
                    worker_profile: wp || undefined
                  });
                  if (res.result?.main_view?.session?.id) {
                    onMainViewUpdate(res.result.main_view);
                  }
                  if (res.error) {
                    onError(res.error);
                    return false;
                  }
                  onRefreshSessions();
                  return true;
                }}
                onDismissProposal={async (messageId, proposalId) => {
                  const res = await workbenchApi.dismissBranchProposal({
                    session_id: session.id,
                    message_id: messageId,
                    proposal_id: proposalId
                  });
                  if (res.error) {
                    onError(res.error);
                    return false;
                  }
                  if (res.session?.session?.id) {
                    onMainViewUpdate(res.session);
                  }
                  return true;
                }}
                onInspectConfluenceDiff={onInspectConfluenceDiff}
                onDiveInTributary={(id) => river.selectLane(id)}
                onAbsorbTributary={river.absorbTributary}
                onRunTributaryVerify={river.runTributaryVerify}
                onRunVerify={onRunVerify}
                onOpenWorktreeTerminal={onOpenWorktreeTerminal}
                onCopyText={onCopyText}
              />
            ))}

            {isMainLane && (
              <LiveTributaryWaterCards
                tributaries={mergedTributaries}
                onDiveIn={(id) => river.selectLane(id)}
              />
            )}

            {activeOptimistic && (
              <div className="chat-msg user">
                <div className="chat-msg-meta">
                  <span>你</span>
                </div>
                <div className="chat-bubble user">{activeOptimistic}</div>
              </div>
            )}

            {activeStream && (
              <div className="chat-msg assistant">
                <div className="chat-msg-meta">
                  <span>{activeStream.profileId || selectedProfile}</span>
                  <span className="pill jade">回复中…</span>
                </div>
                <div className="chat-bubble assistant">
                  <ExecutionProcessBar
                    key={activeStream.messageId}
                    messageId={activeStream.messageId}
                    thinking={activeStream.thinking}
                    tools={activeStream.tools}
                    live
                    hasBody={Boolean(activeStream.text)}
                  />
                  {activeStream.text ? (
                    <StreamingMarkdown content={activeStream.text} streaming />
                  ) : !activeStream.thinking && activeStream.tools.length === 0 ? (
                    <div className="pending-row">
                      <span className="pulse-dot" />
                      <span>正在思考…</span>
                    </div>
                  ) : null}
                </div>
              </div>
            )}
          </div>
        )}
      </div>

      <ComposerWithCompletion
        mode={isMainLane ? "main" : "tributary"}
        draft={activeDraft}
        onChangeDraft={setActiveDraft}
        sending={activeSending}
        selectedProfile={selectedProfile}
        coordinatorOptions={coordinatorOptions}
        onChangeProfile={setSelectedProfile}
        builderOptions={builderOptions}
        workerProfile={workerProfile}
        onChangeWorkerProfile={setWorkerProfile}
        tributaries={mergedTributaries}
        lastCoordinatorReply={lastCoordinatorReply}
        showBranchDrawer={showBranchDrawer}
        onChangeShowBranchDrawer={setShowBranchDrawer}
        onSend={() => void handleSend()}
        onCancel={() =>
          isMainLane ? onCancelTurn() : void river.cancelTributaryTurn(river.activeLane)
        }
        onStartTributary={(brief, title, profile) =>
          river.startTributary(brief, title, profile)
        }
        onTriggerVerify={() => {
          if (!isMainLane) {
            void river.runTributaryVerify(river.activeLane);
          } else {
            void onRunVerify();
          }
        }}
      />
    </main>
  );
};
