import React from "react";
import { X } from "lucide-react";

interface ReturnModalProps {
  kind: "plan" | "candidate";
  reason: string;
  stopAfter: boolean;
  busy: boolean;
  onChangeReason: (reason: string) => void;
  onChangeStopAfter: (stop: boolean) => void;
  onClose: () => void;
  onSubmit: () => void;
}

export const ReturnModal: React.FC<ReturnModalProps> = ({
  kind,
  reason,
  stopAfter,
  busy,
  onChangeReason,
  onChangeStopAfter,
  onClose,
  onSubmit
}) => (
  <div
    className="modal-mask"
    onMouseDown={(e) => {
      if (e.target === e.currentTarget) onClose();
    }}
  >
    <div className="modal" role="dialog" aria-modal="true">
      <div className="modal-head">
        <h3>{kind === "plan" ? "打回当前方案" : "退回当前候选"}</h3>
        <button className="icon-btn" type="button" onClick={onClose}>
          <X size={16} />
        </button>
      </div>
      <div className="field">
        <label>修改意见（将传递给下一轮执行角色）</label>
        <textarea
          className="modal-textarea"
          rows={4}
          value={reason}
          onChange={(e) => onChangeReason(e.target.value)}
          placeholder="请说明具体需要补充或修复的地方…"
        />
      </div>
      {kind === "candidate" && (
        <label className="inline-check" style={{ marginTop: 10 }}>
          <input
            type="checkbox"
            checked={stopAfter}
            onChange={(e) => onChangeStopAfter(e.target.checked)}
          />
          <span>退回后直接停止本轮运行</span>
        </label>
      )}
      <div className="modal-foot">
        <button className="btn" type="button" onClick={onClose}>
          取消
        </button>
        <button
          className="btn primary"
          type="button"
          disabled={!reason.trim() || busy}
          onClick={onSubmit}
        >
          确认提交
        </button>
      </div>
    </div>
  </div>
);
