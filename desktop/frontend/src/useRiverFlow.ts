import { useCallback, useEffect, useState } from "react";
import { toast } from "sonner";
import { onTributaryUpdatedEvent, workbenchApi } from "./api";
import type { AppError, SessionView, TributarySummary, TributaryView } from "./types";

// RPC 和事件可能乱序到达；旧候选视图不能覆盖已接收的更新。
function acceptTributaryView(prev: Record<string, TributaryView>, view: TributaryView): Record<string, TributaryView> {
  const rec = view.tributary;
  const existing = prev[rec.id]?.tributary;
  if (existing && (
    rec.turn_count < existing.turn_count ||
    (rec.turn_count === existing.turn_count && rec.message_count < existing.message_count)
  )) return prev;
  return { ...prev, [rec.id]: view };
}

/**
 * 管理当前会话的并行支流状态（形态甲河道模型，ADR-0011）：
 * - 每条支流独立状态、独立消息历史与独立发送态，绝不阻塞主河道输入框。
 * - 实时监听 tributary:updated 事件，并在 L0/L2 汇流到达时给出轻量 sonner Toast。
 */
export function useRiverFlow(
  sessionId: string,
  onError: (err: AppError | null) => void,
  onMainViewUpdate: (view: SessionView) => void,
  onRefreshSessions: () => void
) {
  const [activeLane, setActiveLane] = useState<string>("main");
  const [tributaryViews, setTributaryViews] = useState<Record<string, TributaryView>>({});
  const [sendingByTrib, setSendingByTrib] = useState<Record<string, boolean>>({});
  const [optimisticByTrib, setOptimisticByTrib] = useState<Record<string, string>>({});

  useEffect(() => {
    setActiveLane("main");
    setTributaryViews({});
    setSendingByTrib({});
    setOptimisticByTrib({});
  }, [sessionId]);

  useEffect(() => {
    const offTrib = onTributaryUpdatedEvent((tv) => {
      if (!sessionId || !tv?.tributary?.id || tv.tributary.session_id !== sessionId) return;
      setTributaryViews((prev) => acceptTributaryView(prev, tv));
    });
    return () => {
      offTrib();
    };
  }, [sessionId]);

  const openTributary = useCallback(
    async (tribId: string): Promise<void> => {
      if (!sessionId) return;
      setActiveLane(tribId);
      const res = await workbenchApi.inspectTributary(sessionId, tribId);
      if (res.error) {
        onError(res.error);
        return;
      }
      if (res.tributary) {
        setTributaryViews((prev) => acceptTributaryView(prev, res.tributary!));
      }
    },
    [sessionId, onError]
  );

  const selectLane = useCallback(
    (laneId: string) => {
      if (laneId === "main") {
        setActiveLane("main");
        return;
      }
      void openTributary(laneId);
    },
    [openTributary]
  );

  const startTributary = useCallback(
    async (brief: string, title: string, workerProfile: string): Promise<boolean> => {
      if (!sessionId || !brief.trim()) return false;
      onError(null);
      const tid = toast.loading(`正在启动支流：${title || brief.slice(0, 24)}…`);
      // 非阻塞后台启动：不锁死主河道输入框，允许立即继续讨论或再开支流 B。
      const res = await workbenchApi.startTributary({
        session_id: sessionId,
        brief: brief.trim(),
        title: title.trim() || undefined,
        worker_profile: workerProfile || undefined
      });
      if (res.result?.view?.tributary?.id) {
        const tv = res.result.view;
        setTributaryViews((prev) => acceptTributaryView(prev, tv));
      }
      if (res.result?.main_view?.session?.id) {
        onMainViewUpdate(res.result.main_view);
      }
      if (res.error) {
        toast.error(res.error.message || "支流执行失败", { id: tid });
        onError(res.error);
        return false;
      }
      const trib = res.result?.view.tributary;
      if (trib?.confluence_tier === "L2") {
        toast.warning(`L2 汇流已上浮：${trib.title}`, {
          id: tid,
          description: trib.tier_reason || "需要回到主河道与协调者共议"
        });
      } else if (trib?.confluence_tier === "L1") {
        toast.info(`支流 L1 待修：${trib.title}`, {
          id: tid,
          description: trib.tier_reason || "潜入支流即可继续修复"
        });
      } else if (trib) {
        toast.success(`L0 支流汇流：${trib.title}`, { id: tid });
      } else {
        toast.dismiss(tid);
      }
      onRefreshSessions();
      return true;
    },
    [sessionId, onError, onMainViewUpdate, onRefreshSessions]
  );

  const sendTributaryMessage = useCallback(
    async (tribId: string, message: string): Promise<boolean> => {
      const trimmed = message.trim();
      if (!sessionId || !trimmed || sendingByTrib[tribId]) return false;
      onError(null);
      setSendingByTrib((prev) => ({ ...prev, [tribId]: true }));
      setOptimisticByTrib((prev) => ({ ...prev, [tribId]: trimmed }));
      try {
        const res = await workbenchApi.sendTributaryMessage({
          session_id: sessionId,
          tributary_id: tribId,
          message: trimmed
        });
        if (res.result?.view) {
          setTributaryViews((prev) => acceptTributaryView(prev, res.result!.view));
        }
        if (res.error) {
          onError(res.error);
          return false;
        }
        return true;
      } finally {
        setSendingByTrib((prev) => ({ ...prev, [tribId]: false }));
        setOptimisticByTrib((prev) => {
          const next = { ...prev };
          delete next[tribId];
          return next;
        });
      }
    },
    [sessionId, sendingByTrib, onError]
  );

  const cancelTributaryTurn = useCallback(
    async (tribId: string) => {
      if (!sessionId) return;
      await workbenchApi.cancelTributaryTurn(sessionId, tribId);
    },
    [sessionId]
  );

  const runTributaryVerify = useCallback(
    async (tribId: string): Promise<boolean> => {
      if (!sessionId) return false;
      const tid = toast.loading("正在支流隔离 Worktree 中运行验证…");
      const res = await workbenchApi.runTributaryVerify({
        session_id: sessionId,
        tributary_id: tribId
      });
      if (res.error) {
        toast.error(res.error.message || "验证失败", { id: tid });
        onError(res.error);
        return false;
      }
      if (res.result?.view) {
        setTributaryViews((prev) => acceptTributaryView(prev, res.result!.view));
      }
      if (res.result?.card.stale) {
        toast.info("验证结果已过期，仅保留为历史证据", { id: tid });
      } else if (res.result?.card.passed) {
        toast.success("支流验证通过", { id: tid });
      } else {
        toast.warning(`支流验证未通过（退出码 ${res.result?.card.exit_code ?? "?"}）`, { id: tid });
      }
      return true;
    },
    [sessionId, onError]
  );

  const absorbTributary = useCallback(
    async (tribId: string): Promise<boolean> => {
      if (!sessionId) return false;
      const res = await workbenchApi.absorbTributaryToMain(sessionId, tribId);
      if (res.error) {
        toast.error(res.error.message || "汇入主线失败");
        onError(res.error);
        return false;
      }
      if (res.result?.view) {
        setTributaryViews((prev) => acceptTributaryView(prev, res.result!.view));
      }
      if (res.result?.main_view) {
        onMainViewUpdate(res.result.main_view);
      }
      toast.success("已汇入主线，可在输入框用 @ 引用该支流结论");
      return true;
    },
    [sessionId, onError, onMainViewUpdate]
  );

  const mergeSummaries = (sessionTribs?: TributarySummary[]): TributarySummary[] => {
    const map = new Map<string, TributarySummary>();
    for (const s of sessionTribs ?? []) {
      map.set(s.id, s);
    }
    for (const tv of Object.values(tributaryViews)) {
      const r = tv.tributary;
      map.set(r.id, {
        id: r.id,
        session_id: r.session_id,
        title: r.title,
        worker_profile: r.worker_profile,
        status: r.status,
        confluence_tier: r.confluence_tier,
        tier_reason: r.tier_reason,
        systemic_suggestion: r.systemic_suggestion,
        summary: r.summary,
        worktree_path: r.worktree_path,
        worktree_branch: r.worktree_branch,
        latest_commit_sha: r.latest_commit_sha,
        changed_files_count: r.changed_files_count,
        no_edit: r.no_edit,
        verify_ran: r.verify_ran,
        verify_passed: r.verify_passed,
        absorbed: r.absorbed,
        acceptance: r.acceptance,
        updated_at: r.updated_at
      });
    }
    return Array.from(map.values()).sort((a, b) =>
      b.updated_at.localeCompare(a.updated_at)
    );
  };

  return {
    activeLane,
    tributaryViews,
    sendingByTrib,
    optimisticByTrib,
    selectLane,
    startTributary,
    openTributary,
    sendTributaryMessage,
    cancelTributaryTurn,
    runTributaryVerify,
    absorbTributary,
    mergeSummaries
  };
}
