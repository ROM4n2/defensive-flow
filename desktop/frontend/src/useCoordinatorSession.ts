import { useCallback, useEffect, useRef, useState } from "react";
import { onSessionDeltaEvent, onSessionUpdatedEvent, workbenchApi } from "./api";
import type {
  AppError,
  SessionDeltaEvent,
  SessionSummary,
  SessionToolEvent,
  SessionView
} from "./types";

export interface StreamingTurnState {
  sessionId: string;
  messageId: string;
  profileId: string;
  thinking: string;
  text: string;
  tools: SessionToolEvent[];
  startedAt: number;
}

export function useCoordinatorSession(
  onError: (err: AppError | null) => void,
  onToast: (msg: string) => void
) {
  const [sessions, setSessions] = useState<SessionSummary[]>([]);
  const [activeSession, setActiveSession] = useState<SessionView | null>(null);
  const [streamingByLane, setStreamingByLane] = useState<Record<string, StreamingTurnState>>({});
  const [optimisticUserText, setOptimisticUserText] = useState<string | null>(null);
  const [sessionSending, setSessionSending] = useState(false);

  const pendingDeltasRef = useRef<SessionDeltaEvent[]>([]);
  const rafRef = useRef<number | null>(null);

  const flushDeltas = useCallback(() => {
    rafRef.current = null;
    const batch = pendingDeltasRef.current;
    if (batch.length === 0) return;
    pendingDeltasRef.current = [];

    setStreamingByLane((curr) => {
      const next = { ...curr };
      for (const ev of batch) {
        const laneKey = `${ev.session_id}:${ev.lane_id || "main"}`;
        if (ev.kind === "done" || ev.kind === "error") {
          delete next[laneKey];
          if ((ev.lane_id || "main") === "main") {
            setOptimisticUserText(null);
          }
          continue;
        }
        const existing = next[laneKey];
        const base: StreamingTurnState =
          existing && existing.sessionId === ev.session_id && existing.messageId === ev.message_id
            ? existing
            : {
                sessionId: ev.session_id,
                messageId: ev.message_id,
                profileId: ev.profile_id ?? "",
                thinking: "",
                text: "",
                tools: [],
                startedAt: Date.now()
              };
        if (ev.kind === "thinking") {
          next[laneKey] = { ...base, thinking: base.thinking + (ev.delta ?? "") };
        } else if (ev.kind === "text_delta") {
          next[laneKey] = { ...base, text: base.text + (ev.delta ?? "") };
        } else {
          next[laneKey] = {
            ...base,
            tools: [
              ...base.tools,
              {
                kind: ev.kind,
                title: ev.title,
                summary: ev.summary,
                detail: ev.detail,
                path: ev.path,
                status: ev.status
              }
            ]
          };
        }
      }
      return next;
    });
  }, []);

  const refreshSessions = useCallback(async () => {
    const res = await workbenchApi.listSessions("");
    if (res.result) {
      setSessions(res.result.sessions ?? []);
    }
  }, []);

  useEffect(() => {
    const offDelta = onSessionDeltaEvent((ev) => {
      pendingDeltasRef.current.push(ev);
      if (ev.kind === "done" || ev.kind === "error") {
        if (rafRef.current !== null) {
          cancelAnimationFrame(rafRef.current);
          rafRef.current = null;
        }
        flushDeltas();
        return;
      }
      if (rafRef.current === null) {
        rafRef.current = requestAnimationFrame(flushDeltas);
      }
    });

    const offUpdated = onSessionUpdatedEvent((next) => {
      if (!next?.session?.id) return;
      setActiveSession((curr) =>
        curr && curr.session.id === next.session.id ? next : curr
      );
      void refreshSessions();
    });

    return () => {
      offDelta();
      offUpdated();
      if (rafRef.current !== null) {
        cancelAnimationFrame(rafRef.current);
        rafRef.current = null;
      }
    };
  }, [flushDeltas, refreshSessions]);

  const openSession = useCallback(
    async (sessionId: string): Promise<SessionView | null> => {
      onError(null);
      const res = await workbenchApi.inspectSession(sessionId);
      if (res.error) {
        onError(res.error);
        return null;
      }
      if (res.session) {
        setActiveSession(res.session);
        setOptimisticUserText(null);
        return res.session;
      }
      return null;
    },
    [onError]
  );

  const sendMessage = useCallback(
    async (sessionId: string, message: string, overrideProfile?: string): Promise<boolean> => {
      const trimmed = message.trim();
      if (!trimmed || sessionSending) return false;
      onError(null);
      setSessionSending(true);
      setOptimisticUserText(trimmed);
      setStreamingByLane((prev) => ({
        ...prev,
        [`${sessionId}:main`]: {
          sessionId,
          messageId: "pending",
          profileId: overrideProfile ?? "",
          thinking: "",
          text: "",
          tools: [],
          startedAt: Date.now()
        }
      }));
      try {
        const res = await workbenchApi.sendSessionMessage({
          session_id: sessionId,
          message: trimmed,
          override_profile: overrideProfile || undefined
        });
        if (res.result?.view?.session?.id) {
          setActiveSession(res.result.view);
        }
        if (res.error) {
          onError(res.error);
          return false;
        }
        void refreshSessions();
        return true;
      } finally {
        setStreamingByLane((prev) => {
          const next = { ...prev };
          delete next[`${sessionId}:main`];
          return next;
        });
        setOptimisticUserText(null);
        setSessionSending(false);
      }
    },
    [sessionSending, onError, refreshSessions]
  );

  const startSessionInProject = useCallback(
    async (repo: string, openingMessage = "", profileId?: string): Promise<SessionView | null> => {
      if (!repo) return null;
      onError(null);
      const res = await workbenchApi.createSession({
        repo,
        profile_id: profileId || undefined
      });
      if (res.error) {
        onError(res.error);
        return null;
      }
      if (!res.session) return null;
      const created = res.session;
      setActiveSession(created);
      void refreshSessions();
      if (openingMessage.trim()) {
        void sendMessage(created.session.id, openingMessage.trim(), profileId);
      }
      return created;
    },
    [onError, refreshSessions, sendMessage]
  );

  const cancelTurn = useCallback(async () => {
    if (!activeSession) return;
    await workbenchApi.cancelSessionTurn(activeSession.session.id);
  }, [activeSession]);

  const deleteSession = useCallback(
    async (sessionId: string) => {
      const res = await workbenchApi.deleteSession(sessionId);
      if (res.cancelled) {
        setActiveSession((curr) => (curr?.session.id === sessionId ? null : curr));
        onToast("已删除对话");
        void refreshSessions();
      }
    },
    [onToast, refreshSessions]
  );

  const clearActiveSession = useCallback(() => {
    setActiveSession(null);
    setOptimisticUserText(null);
  }, []);

  const dispatchWorker = useCallback(
    async (sessionId: string, brief: string, workerProfile?: string): Promise<boolean> => {
      const trimmed = brief.trim();
      if (!trimmed || sessionSending) return false;
      onError(null);
      setSessionSending(true);
      setStreamingByLane((prev) => ({
        ...prev,
        [`${sessionId}:main`]: {
          sessionId,
          messageId: "pending-worker",
          profileId: workerProfile ?? "",
          thinking: "",
          text: "",
          tools: [],
          startedAt: Date.now()
        }
      }));
      try {
        const res = await workbenchApi.dispatchWorker({
          session_id: sessionId,
          brief: trimmed,
          worker_profile: workerProfile || undefined
        });
        if (res.result?.view?.session?.id) {
          setActiveSession(res.result.view);
        }
        if (res.error) {
          onError(res.error);
          return false;
        }
        void refreshSessions();
        return true;
      } finally {
        setStreamingByLane((prev) => {
          const next = { ...prev };
          delete next[`${sessionId}:main`];
          return next;
        });
        setSessionSending(false);
      }
    },
    [sessionSending, onError, refreshSessions]
  );

  const runSessionVerify = useCallback(
    async (sessionId: string, command?: string[]): Promise<boolean> => {
      onError(null);
      const res = await workbenchApi.runSessionVerify({
        session_id: sessionId,
        command: command && command.length > 0 ? command : undefined
      });
      if (res.error) {
        onError(res.error);
        return false;
      }
      if (res.result?.view) {
        setActiveSession(res.result.view);
      }
      return true;
    },
    [onError]
  );

  const streamingTurn = activeSession
    ? (streamingByLane[`${activeSession.session.id}:main`] ?? null)
    : null;

  return {
    sessions,
    activeSession,
    setActiveSessionView: setActiveSession,
    streamingTurn,
    streamingByLane,
    optimisticUserText,
    sessionSending,
    refreshSessions,
    openSession,
    startSessionInProject,
    sendMessage,
    dispatchWorker,
    runSessionVerify,
    cancelTurn,
    deleteSession,
    clearActiveSession
  };
}
