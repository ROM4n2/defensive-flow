import { useCallback, useEffect, useRef, useState } from "react";
import { toast } from "sonner";
import { workbenchApi } from "../api";
import type {
  AppError,
  HandoffEnvelope,
  HandoffLedger,
  HandoffPreview,
  TributaryView
} from "../types";

export interface HandoffPreviewState {
  envelope?: HandoffEnvelope;
  preview: HandoffPreview;
  handoffId?: string;
  envelopePath?: string;
}

/**
 * 支流交接信封 Hook（FLOW-B1 Phase 2 #14）：
 * - 统一管理列表拉取、导出并只读预览、离线 JSON 导入预览与显式确认接续；
 * - 任何切换支流或乱序响应都会通过 seqRef 丢弃过期结果。
 */
export function useTributaryHandoff(
  sessionId: string,
  tribId: string,
  onError: (err: AppError | null) => void,
  onAccepted: (view?: TributaryView) => Promise<void> | void
) {
  const [envelopes, setEnvelopes] = useState<HandoffEnvelope[]>([]);
  const [ledger, setLedger] = useState<HandoffLedger | null>(null);
  const [loadingList, setLoadingList] = useState(false);
  const [busy, setBusy] = useState(false);
  const [previewState, setPreviewState] = useState<HandoffPreviewState | null>(null);
  const seqRef = useRef(0);
  const keyRef = useRef(`${sessionId}:${tribId}`);
  keyRef.current = `${sessionId}:${tribId}`;

  useEffect(() => {
    seqRef.current += 1;
    setEnvelopes([]);
    setLedger(null);
    setLoadingList(false);
    setBusy(false);
    setPreviewState(null);
  }, [sessionId, tribId]);

  const loadList = useCallback(async () => {
    if (!sessionId || !tribId) return;
    const key = `${sessionId}:${tribId}`;
    const seq = ++seqRef.current;
    setLoadingList(true);
    try {
      const res = await workbenchApi.listHandoffs(sessionId, tribId);
      if (keyRef.current !== key || seqRef.current !== seq) return;
      if (res.error) {
        onError(res.error);
        return;
      }
      if (res.result) {
        setEnvelopes(res.result.envelopes ?? []);
        setLedger(res.result.ledger ?? null);
      }
    } finally {
      if (keyRef.current === key && seqRef.current === seq) {
        setLoadingList(false);
      }
    }
  }, [sessionId, tribId, onError]);

  const previewById = useCallback(
    async (handoffId: string) => {
      if (!sessionId || !tribId || !handoffId) return;
      const key = `${sessionId}:${tribId}`;
      setBusy(true);
      try {
        const res = await workbenchApi.previewHandoff({
          session_id: sessionId,
          tributary_id: tribId,
          handoff_id: handoffId
        });
        if (keyRef.current !== key) return;
        if (res.error) {
          onError(res.error);
          toast.error(res.error.message || "读取交接预览失败");
          return;
        }
        if (res.result) {
          setPreviewState({
            envelope: res.result.envelope,
            preview: res.result.preview,
            handoffId
          });
        }
      } finally {
        if (keyRef.current === key) setBusy(false);
      }
    },
    [sessionId, tribId, onError]
  );

  const exportAndPreview = useCallback(
    async (defaultTargetProfile?: string) => {
      if (!sessionId || !tribId) return;
      const key = `${sessionId}:${tribId}`;
      setBusy(true);
      try {
        const exp = await workbenchApi.exportHandoff({
          session_id: sessionId,
          tributary_id: tribId,
          kind: "executor_handoff",
          target_role: "builder",
          target_profile: defaultTargetProfile || undefined
        });
        if (keyRef.current !== key) return;
        if (exp.error || !exp.result) {
          if (exp.error) onError(exp.error);
          toast.error(exp.error?.message || "导出交接信封失败");
          return;
        }
        const handoffId = exp.result.envelope.handoff_id;
        const pre = await workbenchApi.previewHandoff({
          session_id: sessionId,
          tributary_id: tribId,
          handoff_id: handoffId
        });
        if (keyRef.current !== key) return;
        if (pre.error || !pre.result) {
          if (pre.error) onError(pre.error);
          toast.error(pre.error?.message || "读取交接预览失败");
          return;
        }
        setPreviewState({
          envelope: pre.result.envelope ?? exp.result.envelope,
          preview: pre.result.preview,
          handoffId
        });
        void loadList();
      } finally {
        if (keyRef.current === key) setBusy(false);
      }
    },
    [sessionId, tribId, onError, loadList]
  );

  const previewOfflineFile = useCallback(async () => {
    if (!sessionId || !tribId) return;
    const key = `${sessionId}:${tribId}`;
    const picked = await workbenchApi.pickFile("选择交接信封 JSON 文件", "JSON 文件", "*.json");
    if (keyRef.current !== key) return;
    if (picked.error) {
      onError(picked.error);
      toast.error(picked.error.message || "打开文件选择器失败");
      return;
    }
    if (!picked.path) return;
    setBusy(true);
    try {
      const pre = await workbenchApi.previewHandoff({
        session_id: sessionId,
        tributary_id: tribId,
        envelope_path: picked.path
      });
      if (keyRef.current !== key) return;
      if (pre.error || !pre.result) {
        if (pre.error) onError(pre.error);
        toast.error(pre.error?.message || "读取离线交接信封失败");
        return;
      }
      setPreviewState({
        envelope: pre.result.envelope,
        preview: pre.result.preview,
        envelopePath: picked.path
      });
    } finally {
      if (keyRef.current === key) setBusy(false);
    }
  }, [sessionId, tribId, onError]);

  const confirmAccept = useCallback(
    async (opts: { targetProfile?: string; confirmedByUser: boolean; expectedContentSHA256: string }) => {
      if (!previewState || !sessionId || !tribId) return;
      const key = `${sessionId}:${tribId}`;
      setBusy(true);
      try {
        const res = await workbenchApi.acceptHandoff({
          session_id: sessionId,
          tributary_id: tribId,
          handoff_id: previewState.handoffId,
          envelope_path: previewState.envelopePath,
          target_profile: opts.targetProfile,
          confirmed_by_user: opts.confirmedByUser,
          expected_content_sha256: opts.expectedContentSHA256
        });
        if (keyRef.current !== key) return;
        if (res.error) {
          onError(res.error);
          toast.error(res.error.message || "交接接续失败");
          if (res.result?.preview) {
            setPreviewState((prev) => (prev ? { ...prev, preview: res.result!.preview } : prev));
          }
          return;
        }
        setPreviewState(null);
        toast.success(
          res.result?.already_accepted
            ? "已存在相同交接记录（幂等跳过重复派工）"
            : "已按新尝试启动交接接续"
        );
        await onAccepted(res.result?.view);
        void loadList();
      } finally {
        if (keyRef.current === key) setBusy(false);
      }
    },
    [previewState, sessionId, tribId, onError, onAccepted, loadList]
  );

  const closePreview = useCallback(() => {
    setPreviewState(null);
  }, []);

  return {
    envelopes,
    ledger,
    loadingList,
    busy,
    previewState,
    loadList,
    previewById,
    exportAndPreview,
    previewOfflineFile,
    confirmAccept,
    closePreview
  };
}
