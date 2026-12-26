import React, { useEffect, useMemo, useRef, useState } from "react";
import { ArrowRightLeft, FileUp, Send } from "lucide-react";
import type { AppError, HandoffAcceptance, TributaryView } from "../types";
import { useTributaryHandoff } from "../hooks/useTributaryHandoff";
import { HandoffPreviewModal } from "./HandoffPreviewModal";

export interface TributaryHandoffActionProps {
  sessionId: string;
  tribId: string;
  currentWorkerProfile: string;
  builderProfiles: string[];
  disabled?: boolean;
  onError: (err: AppError | null) => void;
  onAccepted: (view?: TributaryView) => Promise<void> | void;
}

/**
 * 支流顶部「交接」菜单与只读预览弹窗挂载入口：
 * - 支持导出并预览换执行器交接、导入离线 JSON 信封预览、以及重看最近交接信封。
 */
export const TributaryHandoffAction: React.FC<TributaryHandoffActionProps> = ({
  sessionId,
  tribId,
  currentWorkerProfile,
  builderProfiles,
  disabled = false,
  onError,
  onAccepted
}) => {
  const [menuOpen, setMenuOpen] = useState(false);
  const wrapRef = useRef<HTMLDivElement | null>(null);
  const handoff = useTributaryHandoff(sessionId, tribId, onError, onAccepted);

  const defaultTargetProfile = useMemo(
    () => builderProfiles.find((id) => id && id !== currentWorkerProfile) ?? "",
    [builderProfiles, currentWorkerProfile]
  );

  const acceptanceById = useMemo(() => {
    const map = new Map<string, HandoffAcceptance>();
    for (const acc of handoff.ledger?.acceptances ?? []) {
      map.set(acc.handoff_id, acc);
    }
    return map;
  }, [handoff.ledger]);

  const recentEnvelopes = useMemo(
    () => [...handoff.envelopes].reverse().slice(0, 6),
    [handoff.envelopes]
  );

  useEffect(() => {
    setMenuOpen(false);
  }, [sessionId, tribId]);

  useEffect(() => {
    if (!menuOpen) return;
    const onPointerDown = (e: MouseEvent) => {
      if (wrapRef.current && !wrapRef.current.contains(e.target as Node)) {
        setMenuOpen(false);
      }
    };
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") setMenuOpen(false);
    };
    window.addEventListener("mousedown", onPointerDown);
    window.addEventListener("keydown", onKeyDown);
    return () => {
      window.removeEventListener("mousedown", onPointerDown);
      window.removeEventListener("keydown", onKeyDown);
    };
  }, [menuOpen]);

  const toggleMenu = () => {
    if (disabled || handoff.busy) return;
    const next = !menuOpen;
    setMenuOpen(next);
    if (next) void handoff.loadList();
  };

  return (
    <div className="handoff-menu-wrap" ref={wrapRef}>
      <button
        className="btn sm"
        type="button"
        disabled={disabled || handoff.busy}
        aria-expanded={menuOpen}
        aria-haspopup="menu"
        onClick={toggleMenu}
      >
        <ArrowRightLeft size={12} />
        <span>交接</span>
      </button>

      {menuOpen && (
        <div className="handoff-popover" role="menu" aria-label="交接信封操作">
          <button
            className="handoff-popover-item"
            type="button"
            role="menuitem"
            onClick={() => {
              setMenuOpen(false);
              void handoff.exportAndPreview(defaultTargetProfile);
            }}
          >
            <Send size={13} />
            <span>导出并预览换执行器交接</span>
          </button>
          <button
            className="handoff-popover-item"
            type="button"
            role="menuitem"
            onClick={() => {
              setMenuOpen(false);
              void handoff.previewOfflineFile();
            }}
          >
            <FileUp size={13} />
            <span>导入离线信封 JSON 预览…</span>
          </button>

          <div className="handoff-popover-head">最近交接信封</div>
          {handoff.loadingList ? (
            <div className="handoff-popover-empty">加载中…</div>
          ) : recentEnvelopes.length === 0 ? (
            <div className="handoff-popover-empty">暂无交接记录</div>
          ) : (
            <div className="handoff-popover-list">
              {recentEnvelopes.map((env) => {
                const acc = acceptanceById.get(env.handoff_id);
                const statusLabel = acc?.revoked ? "已撤销" : acc ? "已接纳" : "";
                return (
                  <button
                    key={env.handoff_id}
                    className="handoff-popover-item handoff-env-item"
                    type="button"
                    role="menuitem"
                    onClick={() => {
                      setMenuOpen(false);
                      void handoff.previewById(env.handoff_id);
                    }}
                  >
                    <div className="handoff-env-top">
                      <span className="mono">{env.handoff_id}</span>
                      <span className="pill">{env.kind}</span>
                      {statusLabel && (
                        <span className={`pill${acc?.revoked ? " red" : " jade"}`}>
                          {statusLabel}
                        </span>
                      )}
                    </div>
                    <div className="handoff-env-goal truncate">{env.goal}</div>
                  </button>
                );
              })}
            </div>
          )}
        </div>
      )}

      {handoff.previewState && (
        <HandoffPreviewModal
          envelope={handoff.previewState.envelope}
          preview={handoff.previewState.preview}
          availableProfiles={builderProfiles}
          busy={handoff.busy}
          onCancel={handoff.closePreview}
          onConfirm={handoff.confirmAccept}
        />
      )}
    </div>
  );
};
