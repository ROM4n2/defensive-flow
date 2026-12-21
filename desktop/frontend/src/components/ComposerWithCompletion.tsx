import React, { useMemo, useState } from "react";
import { Command } from "cmdk";
import { GitBranch, Quote, Send, Square, X } from "lucide-react";
import type { AgentEntry, TributarySummary } from "../types";

export interface ComposerWithCompletionProps {
  mode: "main" | "tributary";
  draft: string;
  onChangeDraft: (next: string) => void;
  sending: boolean;
  selectedProfile: string;
  coordinatorOptions: AgentEntry[];
  onChangeProfile: (profileId: string) => void;
  builderOptions: AgentEntry[];
  workerProfile: string;
  onChangeWorkerProfile: (profileId: string) => void;
  tributaries: TributarySummary[];
  lastCoordinatorReply: string;
  showBranchDrawer: boolean;
  onChangeShowBranchDrawer: (open: boolean) => void;
  onSend: () => void;
  onCancel: () => void;
  onStartTributary: (brief: string, title: string, workerProfile: string) => Promise<boolean>;
  onTriggerVerify: () => void;
}

interface SlashItem {
  id: string;
  cmd: string;
  label: string;
  desc: string;
}

const SLASH_COMMANDS: SlashItem[] = [
  { id: "branch", cmd: "/branch", label: "/branch", desc: "开启并行隔离支流（不阻塞主河道）" },
  { id: "verify", cmd: "/verify", label: "/verify", desc: "在当前支流运行验证命令" },
  { id: "clear", cmd: "/clear", label: "/clear", desc: "清空当前输入框" }
];

export const ComposerWithCompletion: React.FC<ComposerWithCompletionProps> = ({
  mode,
  draft,
  onChangeDraft,
  sending,
  selectedProfile,
  coordinatorOptions,
  onChangeProfile,
  builderOptions,
  workerProfile,
  onChangeWorkerProfile,
  tributaries,
  lastCoordinatorReply,
  showBranchDrawer,
  onChangeShowBranchDrawer,
  onSend,
  onCancel,
  onStartTributary,
  onTriggerVerify
}) => {
  const [branchBrief, setBranchBrief] = useState("");
  const [branchTitle, setBranchTitle] = useState("");
  const [branchLaunching, setBranchLaunching] = useState(false);
  const [activeIdx, setActiveIdx] = useState(0);
  const [dismissed, setDismissed] = useState(false);

  const completion = useMemo(() => {
    if (dismissed) return null;
    if (draft.startsWith("/") && !draft.includes(" ") && !draft.includes("\n")) {
      const q = draft.slice(1).toLowerCase();
      const items = SLASH_COMMANDS.filter(
        (c) => c.cmd.slice(1).startsWith(q) || c.desc.toLowerCase().includes(q)
      );
      if (items.length > 0) return { kind: "slash" as const, items };
    }
    const atMatch = /(?:^|\s)@([^\s]*)$/.exec(draft);
    if (mode === "main" && atMatch && tributaries.length > 0) {
      const q = (atMatch[1] ?? "").toLowerCase();
      const items = tributaries.filter(
        (t) => t.id.toLowerCase().includes(q) || t.title.toLowerCase().includes(q)
      );
      if (items.length > 0) return { kind: "mention" as const, items };
    }
    return null;
  }, [draft, mode, tributaries, dismissed]);

  const applySlash = (item: SlashItem) => {
    setDismissed(false);
    setActiveIdx(0);
    if (item.id === "branch") {
      onChangeDraft("");
      onChangeShowBranchDrawer(true);
      return;
    }
    if (item.id === "verify") {
      onChangeDraft("");
      onTriggerVerify();
      return;
    }
    if (item.id === "clear") {
      onChangeDraft("");
      return;
    }
  };

  const applyMention = (t: TributarySummary) => {
    setDismissed(false);
    setActiveIdx(0);
    const next = draft.replace(/@([^\s]*)$/, `@${t.id} `);
    onChangeDraft(next);
  };

  const handleKeyDown = (e: React.KeyboardEvent<HTMLTextAreaElement>) => {
    if (completion) {
      const len = completion.items.length;
      if (e.key === "ArrowDown") {
        e.preventDefault();
        setActiveIdx((i) => (i + 1) % len);
        return;
      }
      if (e.key === "ArrowUp") {
        e.preventDefault();
        setActiveIdx((i) => (i - 1 + len) % len);
        return;
      }
      if (e.key === "Escape") {
        e.preventDefault();
        setDismissed(true);
        return;
      }
      if (e.key === "Tab" || (e.key === "Enter" && !e.shiftKey)) {
        e.preventDefault();
        const picked = completion.items[activeIdx % len];
        if (completion.kind === "slash") {
          applySlash(picked as SlashItem);
        } else {
          applyMention(picked as TributarySummary);
        }
        return;
      }
    }
    if (e.key === "Enter" && !e.shiftKey) {
      e.preventDefault();
      onSend();
    }
  };

  const handleLaunchBranch = async () => {
    const trimmed = branchBrief.trim();
    if (!trimmed || branchLaunching) return;
    setBranchLaunching(true);
    onChangeShowBranchDrawer(false);
    setBranchBrief("");
    setBranchTitle("");
    try {
      const ok = await onStartTributary(trimmed, branchTitle.trim(), workerProfile);
      if (!ok) {
        setBranchBrief(trimmed);
        onChangeShowBranchDrawer(true);
      }
    } finally {
      setBranchLaunching(false);
    }
  };

  return (
    <div className="chat-composer-bar">
      {showBranchDrawer && mode === "main" && (
        <div className="dispatch-drawer">
          <div className="dispatch-drawer-head">
            <span className="worker-card-title">
              <GitBranch size={13} />
              <span>开启并行支流（独立 Worktree · 不阻塞主河道）</span>
            </span>
            <button
              className="mini-icon-btn"
              type="button"
              onClick={() => onChangeShowBranchDrawer(false)}
            >
              <X size={13} />
            </button>
          </div>
          <input
            className="branch-title-input"
            type="text"
            value={branchTitle}
            onChange={(e) => setBranchTitle(e.target.value)}
            placeholder="支流标题（可选，默认截取任务首句）"
          />
          <textarea
            className="dispatch-input"
            rows={3}
            value={branchBrief}
            onChange={(e) => setBranchBrief(e.target.value)}
            placeholder="描述这条支流要独立完成的任务（默认留空，不会被自动覆盖）…"
          />
          <div className="dispatch-drawer-foot">
            <div className="branch-foot-left">
              <label className="chip-select">
                <span>Worker</span>
                <select
                  value={workerProfile}
                  onChange={(e) => onChangeWorkerProfile(e.target.value)}
                >
                  {builderOptions.map((a) => (
                    <option key={a.profile.id} value={a.profile.id}>
                      {a.profile.id}
                    </option>
                  ))}
                </select>
              </label>
              <button
                className="btn sm ghost-btn"
                type="button"
                disabled={!lastCoordinatorReply}
                title={
                  lastCoordinatorReply
                    ? "显式将协调者最近一条回复填入任务框"
                    : "当前尚无协调者回复可引用"
                }
                onClick={() => setBranchBrief(lastCoordinatorReply.slice(0, 1200))}
              >
                <Quote size={12} />
                <span>引用协调者最近回复</span>
              </button>
            </div>
            <button
              className="btn sm primary"
              type="button"
              disabled={!branchBrief.trim() || branchLaunching}
              onClick={() => void handleLaunchBranch()}
            >
              <GitBranch size={12} />
              <span>启动并行支流</span>
            </button>
          </div>
        </div>
      )}

      <div className="composer-anchor">
        {completion && (
          <div className="completion-popover">
            <Command label="补全菜单" shouldFilter={false}>
              <Command.List>
                {completion.kind === "slash"
                  ? (completion.items as SlashItem[]).map((item, idx) => (
                      <Command.Item
                        key={item.id}
                        value={item.id}
                        data-selected={idx === activeIdx % completion.items.length}
                        className={`completion-item${idx === activeIdx % completion.items.length ? " active" : ""}`}
                        onSelect={() => applySlash(item)}
                      >
                        <span className="completion-key mono">{item.label}</span>
                        <span className="completion-desc">{item.desc}</span>
                      </Command.Item>
                    ))
                  : (completion.items as TributarySummary[]).map((t, idx) => (
                      <Command.Item
                        key={t.id}
                        value={t.id}
                        data-selected={idx === activeIdx % completion.items.length}
                        className={`completion-item${idx === activeIdx % completion.items.length ? " active" : ""}`}
                        onSelect={() => applyMention(t)}
                      >
                        <span className="completion-key mono">@{t.id}</span>
                        <span className="completion-desc truncate">{t.title}</span>
                      </Command.Item>
                    ))}
              </Command.List>
            </Command>
          </div>
        )}

        <div className="chat-composer-box">
          <textarea
            className="composer-input"
            rows={2}
            value={draft}
            onChange={(e) => {
              setDismissed(false);
              setActiveIdx(0);
              onChangeDraft(e.target.value);
            }}
            onKeyDown={handleKeyDown}
            placeholder={
              mode === "main"
                ? "输入消息，或输入 / 呼出指令、@ 引用支流…"
                : "直接向当前支流 Worker 追问或纠偏…"
            }
          />
          <div className="chat-composer-foot">
            <div style={{ display: "inline-flex", alignItems: "center", gap: 6, flexWrap: "wrap" }}>
              {mode === "main" && (
                <>
                  <label className="chip-select" title="协调者模型（可随时切换，历史保留）">
                    <span>协调者</span>
                    <select
                      value={selectedProfile}
                      disabled={sending}
                      onChange={(e) => onChangeProfile(e.target.value)}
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
                  <button
                    className="btn sm ghost-btn"
                    type="button"
                    title="开启并行隔离支流（不阻塞主河道）"
                    onClick={() => onChangeShowBranchDrawer(!showBranchDrawer)}
                  >
                    <GitBranch size={12} />
                    <span>开启新支流</span>
                  </button>
                </>
              )}
            </div>
            {sending ? (
              <button className="btn sm primary" type="button" onClick={onCancel}>
                <Square size={11} />
                <span>中止</span>
              </button>
            ) : (
              <button
                className="btn sm jade"
                type="button"
                disabled={!draft.trim()}
                onClick={onSend}
              >
                <Send size={12} />
                <span>发送</span>
              </button>
            )}
          </div>
        </div>
      </div>
    </div>
  );
};
