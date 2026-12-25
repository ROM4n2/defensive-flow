import { useCallback, useEffect, useRef, useState } from "react";
import { toast } from "sonner";
import { onStateDeltaEvent, workbenchApi } from "../api";
import type { AppError, PendingAction, SessionSnapshot, StateDeltaEvent, TributarySnapshot } from "../types";
import { applyStateDelta } from "./snapshotReconciler";

/**
 * 权威会话快照 Hook（Wave 2A FLOW-B3 #17）：
 * - 打开或重连时先只读拉取 GetSessionSnapshot，再按单调 state_version 消费 state:delta；
 * - 检测缺口时单飞自动重拉只读快照，绝不触发重派、重跑或自动审批。
 */
export function useAuthoritativeSnapshot(
  sessionId: string,
  onError: (err: AppError | null) => void
) {
  const [snapshot, setSnapshot] = useState<SessionSnapshot | null>(null);
  const [busyKey, setBusyKey] = useState("");
  const activeSessionRef = useRef(sessionId);
  const fetchSeqRef = useRef(0);
  const resyncInFlightRef = useRef(false);
  const pendingResyncRef = useRef(false);
  const snapshotRef = useRef<SessionSnapshot | null>(null);
  activeSessionRef.current = sessionId;
  snapshotRef.current = snapshot;

  const resync = useCallback(async (): Promise<SessionSnapshot | null> => {
    const targetSessionId = sessionId;
    if (!targetSessionId) return null;
    if (resyncInFlightRef.current) {
      pendingResyncRef.current = true;
      return snapshotRef.current;
    }
    resyncInFlightRef.current = true;
    const seq = ++fetchSeqRef.current;
    try {
      const res = await workbenchApi.getSessionSnapshot(targetSessionId);
      if (activeSessionRef.current !== targetSessionId || fetchSeqRef.current !== seq) {
        return null;
      }
      if (res.error) {
        onError(res.error);
        return null;
      }
      if (res.snapshot) {
        setSnapshot(res.snapshot);
        return res.snapshot;
      }
      return null;
    } finally {
      if (fetchSeqRef.current === seq) {
        resyncInFlightRef.current = false;
        if (pendingResyncRef.current && activeSessionRef.current === targetSessionId) {
          pendingResyncRef.current = false;
          void resync();
        }
      }
    }
  }, [sessionId, onError]);

  useEffect(() => {
    fetchSeqRef.current += 1;
    resyncInFlightRef.current = false;
    pendingResyncRef.current = false;
    setSnapshot(null);
    setBusyKey("");
    if (!sessionId) return;
    void resync();
  }, [sessionId, resync]);

  useEffect(() => {
    if (!sessionId) return;
    const off = onStateDeltaEvent((ev: StateDeltaEvent) => {
      if (!ev || ev.session_id !== sessionId) return;
      const cur = snapshotRef.current;
      if (!cur) {
        void resync();
        return;
      }
      const outcome = applyStateDelta(cur, ev);
      if (outcome.needsResync) {
        void resync();
        return;
      }
      if (outcome.snapshot !== cur) {
        setSnapshot(outcome.snapshot);
      }
    });
    return () => {
      off();
    };
  }, [sessionId, resync]);

  const reconcile = useCallback(
    async (tribId: string): Promise<boolean> => {
      if (!sessionId || !tribId) return false;
      setBusyKey(`reconcile:${tribId}`);
      try {
        const res = await workbenchApi.reconcileTributary(sessionId, tribId);
        if (res.error) {
          onError(res.error);
          toast.error(res.error.message || "核对检查点失败");
          return false;
        }
        await resync();
        toast.success("已完成只读现场核对");
        return true;
      } finally {
        setBusyKey("");
      }
    },
    [sessionId, onError, resync]
  );

  const claimCandidate = useCallback(
    async (tribId: string, attemptId?: string): Promise<boolean> => {
      if (!sessionId || !tribId) return false;
      setBusyKey(`claim:${tribId}`);
      try {
        const res = await workbenchApi.claimRecoveredCandidate({
          session_id: sessionId,
          tributary_id: tribId,
          attempt_id: attemptId
        });
        if (res.error) {
          onError(res.error);
          toast.error(res.error.message || "认领候选失败");
          return false;
        }
        await resync();
        toast.success("已认领候选并提交独立验收");
        return true;
      } finally {
        setBusyKey("");
      }
    },
    [sessionId, onError, resync]
  );

  const abandonAttempt = useCallback(
    async (tribId: string, attemptId?: string): Promise<boolean> => {
      if (!sessionId || !tribId) return false;
      setBusyKey(`abandon:${tribId}`);
      try {
        const res = await workbenchApi.abandonUnconfirmedAttempt({
          session_id: sessionId,
          tributary_id: tribId,
          attempt_id: attemptId,
          reason: "用户在界面显式放弃旧尝试"
        });
        if (res.error) {
          onError(res.error);
          toast.error(res.error.message || "放弃旧尝试失败");
          return false;
        }
        await resync();
        toast.info("已放弃旧尝试，可发起新派工");
        return true;
      } finally {
        setBusyKey("");
      }
    },
    [sessionId, onError, resync]
  );

  const resolveGuardApproval = useCallback(
    async (
      tribId: string,
      action: PendingAction,
      allow: boolean
    ): Promise<boolean> => {
      if (!sessionId || !tribId) return false;
      setBusyKey(`guard:${action.action_id}`);
      try {
        const res = await workbenchApi.resolveGuardApproval({
          session_id: sessionId,
          tributary_id: tribId,
          action_id: action.action_id,
          attempt_id: action.attempt_id || "",
          policy_version: action.policy_version || "",
          allow,
          reason: allow ? "用户在界面允许一次" : "用户在界面拒绝"
        });
        if (res.error) {
          onError(res.error);
          toast.error(res.error.message || "处理守卫审批失败");
          return false;
        }
        await resync();
        toast.success(allow ? "已允许一次受控操作" : "已拒绝受控操作");
        return true;
      } finally {
        setBusyKey("");
      }
    },
    [sessionId, onError, resync]
  );

  const getTributarySnapshot = useCallback(
    (tribId: string): TributarySnapshot | undefined =>
      snapshot?.tributaries.find((t) => t.tributary_id === tribId),
    [snapshot]
  );

  const getPendingGuardApprovals = useCallback(
    (tribId: string): PendingAction[] =>
      (snapshot?.pending_actions || []).filter(
        (a) => a.kind === "guard_approval" && a.tributary_id === tribId
      ),
    [snapshot]
  );

  return {
    snapshot,
    busyKey,
    resync,
    reconcile,
    claimCandidate,
    abandonAttempt,
    resolveGuardApproval,
    getTributarySnapshot,
    getPendingGuardApprovals
  };
}
