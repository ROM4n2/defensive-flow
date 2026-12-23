import { useCallback, useEffect, useState } from "react";
import { toast } from "sonner";
import { workbenchApi } from "../api";
import type {
  AcceptanceCriterionLogView,
  AcceptanceView,
  AppError,
  CriterionSpec
} from "../types";

/**
 * 支流验收证据的渐进式披露数据源：
 * - L0 摘要随 InspectAcceptance 拉取，L1 逐条证据在抽屉中展示，L2 日志按需读取。
 * - 所有写操作（确认规约、独立检出核验、人工确认）都只经由 bridge 薄封装委托 internal/app。
 */
export function useAcceptanceEvidence(sessionId: string, tributaryId: string, enabled = true) {
  const [view, setView] = useState<AcceptanceView | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<AppError | null>(null);
  const [busy, setBusy] = useState("");
  const [log, setLog] = useState<AcceptanceCriterionLogView | null>(null);
  const [logLoadingId, setLogLoadingId] = useState("");

  const refresh = useCallback(
    async (specVersion = 0): Promise<boolean> => {
      if (!sessionId || !tributaryId) return false;
      setLoading(true);
      setError(null);
      const res = await workbenchApi.inspectAcceptance({
        session_id: sessionId,
        tributary_id: tributaryId,
        spec_version: specVersion > 0 ? specVersion : undefined
      });
      setLoading(false);
      if (res.error) {
        setError(res.error);
        return false;
      }
      if (res.view) {
        setView(res.view);
      }
      return true;
    },
    [sessionId, tributaryId]
  );

  useEffect(() => {
    setView(null);
    setError(null);
    setLog(null);
    setBusy("");
    setLogLoadingId("");
    if (enabled && sessionId && tributaryId) {
      void refresh();
    }
  }, [enabled, sessionId, tributaryId, refresh]);

  const confirmSpec = useCallback(
    async (criteria: CriterionSpec[]): Promise<boolean> => {
      if (!sessionId || !tributaryId) return false;
      setBusy("confirm-spec");
      setError(null);
      try {
        const res = await workbenchApi.confirmAcceptanceSpec({
          session_id: sessionId,
          tributary_id: tributaryId,
          criteria
        });
        if (res.error) {
          setError(res.error);
          toast.error(res.error.message || "确认验收规约失败");
          return false;
        }
        if (res.view) {
          setView(res.view);
          toast.success(`已确认验收规约 v${res.view.spec_version ?? "?"}`);
        }
        return true;
      } finally {
        setBusy("");
      }
    },
    [sessionId, tributaryId]
  );

  const verify = useCallback(async (): Promise<boolean> => {
    if (!sessionId || !tributaryId) return false;
    setBusy("verify");
    setError(null);
    const tid = toast.loading("正在指定候选 SHA 的独立检出上验收…");
    try {
      const res = await workbenchApi.verifyTributaryAcceptance({
        session_id: sessionId,
        tributary_id: tributaryId
      });
      if (res.error) {
        setError(res.error);
        toast.error(res.error.message || "验收失败", { id: tid });
        return false;
      }
      if (res.view) {
        setView(res.view);
        if (res.view.all_required_passed) {
          toast.success("验收必过项全部通过", { id: tid });
        } else {
          toast.warning(`验收未全部通过：${res.view.summary}`, { id: tid });
        }
      } else {
        toast.dismiss(tid);
      }
      return true;
    } finally {
      setBusy("");
    }
  }, [sessionId, tributaryId]);

  const confirmManual = useCallback(
    async (
      criterionId: string,
      candidateSha: string,
      specVersion: number,
      note?: string
    ): Promise<boolean> => {
      if (!sessionId || !tributaryId) return false;
      setBusy(`manual:${criterionId}`);
      setError(null);
      try {
        const res = await workbenchApi.confirmManualCriterion({
          session_id: sessionId,
          tributary_id: tributaryId,
          criterion_id: criterionId,
          candidate_sha: candidateSha,
          spec_version: specVersion,
          note
        });
        if (res.error) {
          setError(res.error);
          toast.error(res.error.message || "人工确认失败");
          return false;
        }
        if (res.view) {
          setView(res.view);
          toast.success(`已人工确认条件 ${criterionId}`);
        }
        return true;
      } finally {
        setBusy("");
      }
    },
    [sessionId, tributaryId]
  );

  const readLog = useCallback(
    async (criterionId: string): Promise<boolean> => {
      if (!sessionId || !tributaryId) return false;
      setLogLoadingId(criterionId);
      setError(null);
      try {
        const res = await workbenchApi.readAcceptanceCriterionLog({
          session_id: sessionId,
          tributary_id: tributaryId,
          criterion_id: criterionId,
          spec_version: view?.spec_version,
          candidate_sha: view?.candidate_sha
        });
        if (res.error) {
          setError(res.error);
          toast.error(res.error.message || "读取验收日志失败");
          return false;
        }
        setLog(res.log ?? null);
        return true;
      } finally {
        setLogLoadingId("");
      }
    },
    [sessionId, tributaryId, view?.spec_version, view?.candidate_sha]
  );

  const clearLog = useCallback(() => setLog(null), []);

  return {
    view,
    loading,
    error,
    busy,
    log,
    logLoadingId,
    refresh,
    confirmSpec,
    verify,
    confirmManual,
    readLog,
    clearLog
  };
}
