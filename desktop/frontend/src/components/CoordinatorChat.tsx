import React, { useEffect, useRef, useState } from "react";
import {
  ChevronDown,
  ChevronRight,
  PanelLeftOpen,
  PanelRightClose,
  PanelRightOpen,
  Send,
  ShieldAlert,
  Square,
  Terminal,
  Wrench
} from "lucide-react";
import ReactMarkdown from "react-markdown";
import remarkGfm from "remark-gfm";
import type { AgentEntry, SessionMessage, SessionToolEvent, SessionView } from "../types";
import type { StreamingTurnState } from "../useCoordinatorSession";

interface CoordinatorChatProps {
  sessionView: SessionView;
  agents: AgentEntry[];
  streamingTurn: StreamingTurnState | null;
  optimisticUserText: string | null;
  sending: boolean;
  leftCollapsed: boolean;
  rightCollapsed: boolean;
  onExpandLeft: () => void;
  onToggleRight: () => void;
  onOpenTerminal: () => void;
  onSendMessage: (message: string, overrideProfile?: string) => Promise<boolean>;
  onCancelTurn: () => void;
}

const STARTER_PROMPTS = [
  "介绍一下这个项目的定位、目录结构和当前状态",
  "梳理当前仓库最近的改动与未完成任务",
  "帮我评估一个新需求的实现思路"
];

const ToolPillsRow: React.FC<{ tools: SessionToolEvent[] }> = ({ tools }) => {
  const [selectedIdx, setSelectedIdx] = useState<number | null>(null);
  if (!tools.length) return null;
  const visible = tools.slice(-16);
  const selected = selectedIdx !== null ? visible[selectedIdx] : null;
  const detailText = selected
    ? selected.detail ||
      [selected.path ? `路径: ${selected.path}` : "", selected.summary || "", selected.status ? `状态: ${selected.status}` : ""]
        .filter(Boolean)
        .join("\n")
    : "";

  return (
    <div className="chat-tools-wrap">
      <div className="chat-tools-row">
        {visible.map((t, idx) => {
          const isErr = t.kind === "permission_denied" || t.status === "failed" || t.status === "error";
          const isActive = selectedIdx === idx;
          const label = t.title || t.path || t.summary || t.kind;
          return (
            <button
              key={`${t.kind}-${idx}`}
              type="button"
              className={`chat-tool-pill${isErr ? " err" : ""}${isActive ? " active" : ""}`}
              title={isActive ? "收起详情" : "点击查看工具输入/输出"}
              onClick={() => setSelectedIdx(isActive ? null : idx)}
            >
              {isErr ? <ShieldAlert size={11} /> : <Wrench size={11} />}
              <span className="truncate">{label}</span>
              {isActive ? <ChevronDown size={10} /> : <ChevronRight size={10} />}
            </button>
          );
        })}
      </div>
      {selected && detailText && (
        <pre className="chat-tool-detail">{detailText}</pre>
      )}
    </div>
  );
};

const HistoryMessageItem = React.memo<{ m: SessionMessage; fallbackProfile: string }>(
  ({ m, fallbackProfile }) => (
    <div className={`chat-msg ${m.sender}`}>
      <div className="chat-msg-meta">
        <span>{m.sender === "user" ? "你" : m.profile_id || fallbackProfile}</span>
        {m.status === "cancelled" && <span className="pill">已取消</span>}
        {m.status === "error" && <span className="pill red">出错</span>}
      </div>
      {m.sender === "assistant" ? (
        <div className="chat-bubble assistant">
          <ThinkingCollapse thinking={m.thinking ?? ""} thinkingMs={m.thinking_ms} />
          <ToolPillsRow tools={m.tools ?? []} />
          {m.content ? (
            <div className="qa-body md-doc">
              <ReactMarkdown remarkPlugins={[remarkGfm]}>{m.content}</ReactMarkdown>
            </div>
          ) : m.error ? (
            <div className="chat-error-text">{m.error}</div>
          ) : (
            <div className="muted-sm">（无文本输出）</div>
          )}
        </div>
      ) : (
        <div className="chat-bubble user">{m.content}</div>
      )}
    </div>
  )
);

const ThinkingCollapse: React.FC<{
  thinking: string;
  thinkingMs?: number;
  live?: boolean;
  autoCollapse?: boolean;
}> = ({ thinking, thinkingMs, live = false, autoCollapse = false }) => {
  const [open, setOpen] = useState(live && !autoCollapse);

  useEffect(() => {
    if (live && autoCollapse) {
      setOpen(false);
    }
  }, [live, autoCollapse]);

  if (!thinking.trim()) return null;
  const secLabel = thinkingMs && thinkingMs > 0 ? `已思考 ${(thinkingMs / 1000).toFixed(1)}s` : live ? "思考中…" : "查看思考过程";

  return (
    <div className="chat-thinking">
      <button type="button" className="chat-thinking-head" onClick={() => setOpen((o) => !o)}>
        {open ? <ChevronDown size={12} /> : <ChevronRight size={12} />}
        {live && !autoCollapse && <span className="pulse-dot" />}
        <span>{secLabel}</span>
      </button>
      {open && <pre className="chat-thinking-body">{thinking}</pre>}
    </div>
  );
};

export const CoordinatorChat: React.FC<CoordinatorChatProps> = ({
  sessionView,
  agents,
  streamingTurn,
  optimisticUserText,
  sending,
  leftCollapsed,
  rightCollapsed,
  onExpandLeft,
  onToggleRight,
  onOpenTerminal,
  onSendMessage,
  onCancelTurn
}) => {
  const { session, messages, runtime_status: rt } = sessionView;
  const [draft, setDraft] = useState("");
  const [selectedProfile, setSelectedProfile] = useState(session.profile_id);
  const scrollRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    setSelectedProfile(session.profile_id);
  }, [session.id, session.profile_id]);

  useEffect(() => {
    const el = scrollRef.current;
    if (el) {
      el.scrollTop = el.scrollHeight;
    }
  }, [messages.length, streamingTurn?.text, streamingTurn?.thinking, streamingTurn?.tools.length, optimisticUserText]);

  const coordinatorOptions = agents.filter((a) => a.profile.roles.includes("planner"));
  const hasLiveTurn = Boolean(optimisticUserText || (streamingTurn && streamingTurn.sessionId === session.id));
  const activeStream = streamingTurn && streamingTurn.sessionId === session.id ? streamingTurn : null;

  const handleSend = async () => {
    const trimmed = draft.trim();
    if (!trimmed || sending) return;
    setDraft("");
    const override = selectedProfile !== session.profile_id ? selectedProfile : undefined;
    const ok = await onSendMessage(trimmed, override);
    if (!ok) {
      setDraft(trimmed);
    }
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

      <div className="chat-scroll" ref={scrollRef}>
        {messages.length === 0 && !hasLiveTurn ? (
          <div className="chat-empty">
            <h3>和协调者自然聊聊「{session.repo_name}」</h3>
            <p>
              长驻会话保持上下文连续；直接提问、探讨设计或让它整理方案，无需填表或走强制阶段流。
            </p>
            <div className="starter-chips">
              {STARTER_PROMPTS.map((p) => (
                <button key={p} type="button" className="starter-chip" onClick={() => setDraft(p)}>
                  {p}
                </button>
              ))}
            </div>
          </div>
        ) : (
          <div className="chat-timeline">
            {messages.map((m) => (
              <HistoryMessageItem key={m.id} m={m} fallbackProfile={session.profile_id} />
            ))}

            {optimisticUserText && (
              <div className="chat-msg user">
                <div className="chat-msg-meta">
                  <span>你</span>
                </div>
                <div className="chat-bubble user">{optimisticUserText}</div>
              </div>
            )}

            {activeStream && (
              <div className="chat-msg assistant">
                <div className="chat-msg-meta">
                  <span>{activeStream.profileId || selectedProfile}</span>
                  <span className="pill jade">回复中…</span>
                </div>
                <div className="chat-bubble assistant">
                  <ThinkingCollapse
                    thinking={activeStream.thinking}
                    live
                    autoCollapse={Boolean(activeStream.text)}
                  />
                  <ToolPillsRow tools={activeStream.tools} />
                  {activeStream.text ? (
                    <div className="qa-body md-doc">
                      <ReactMarkdown remarkPlugins={[remarkGfm]}>{activeStream.text}</ReactMarkdown>
                    </div>
                  ) : !activeStream.thinking && activeStream.tools.length === 0 ? (
                    <div className="pending-row">
                      <span className="pulse-dot" />
                      <span>正在思考并按需只读查看仓库…</span>
                    </div>
                  ) : null}
                </div>
              </div>
            )}
          </div>
        )}
      </div>

      <div className="chat-composer-bar">
        <div className="chat-composer-box">
          <textarea
            className="composer-input"
            rows={2}
            value={draft}
            onChange={(e) => setDraft(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter" && !e.shiftKey) {
                e.preventDefault();
                void handleSend();
              }
            }}
            placeholder={`向 ${selectedProfile} 发送消息…（Enter 发送，Shift+Enter 换行）`}
          />
          <div className="chat-composer-foot">
            <label className="chip-select" title="协调者模型（可随时切换，历史保留）">
              <span>协调者</span>
              <select
                value={selectedProfile}
                disabled={sending}
                onChange={(e) => setSelectedProfile(e.target.value)}
              >
                {coordinatorOptions.map((a) => (
                  <option key={a.profile.id} value={a.profile.id}>
                    {a.profile.id}
                  </option>
                ))}
                {!coordinatorOptions.some((a) => a.profile.id === selectedProfile) && (
                  <option value={selectedProfile}>{selectedProfile}</option>
                )}
              </select>
            </label>
            {sending ? (
              <button className="btn sm primary" type="button" onClick={onCancelTurn}>
                <Square size={11} />
                <span>中止</span>
              </button>
            ) : (
              <button
                className="btn sm jade"
                type="button"
                disabled={!draft.trim()}
                onClick={() => void handleSend()}
              >
                <Send size={12} />
                <span>发送</span>
              </button>
            )}
          </div>
        </div>
      </div>
    </main>
  );
};
