import React, { useEffect, useState } from "react";
import { FolderOpen, Plus, Trash2, X } from "lucide-react";
import { workbenchApi } from "../api";
import type { UpdateSettingsRequest, WorkbenchSettings } from "../types";

interface SettingsModalProps {
  settings: WorkbenchSettings | null;
  onClose: () => void;
  onSave: (req: UpdateSettingsRequest) => Promise<void>;
}

export const SettingsModal: React.FC<SettingsModalProps> = ({
  settings,
  onClose,
  onSave
}) => {
  const [defaultRunsDir, setDefaultRunsDir] = useState(settings?.default_runs_dir ?? "");
  const [scanRoots, setScanRoots] = useState<string[]>(settings?.scan_roots ?? []);
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    setDefaultRunsDir(settings?.default_runs_dir ?? "");
    setScanRoots(settings?.scan_roots ?? []);
  }, [settings]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onClose]);

  const pickDefaultRunsDir = async () => {
    const res = await workbenchApi.pickDirectory("选择默认运行输出根目录");
    if (res.path) setDefaultRunsDir(res.path);
  };

  const addScanRoot = async () => {
    const res = await workbenchApi.pickDirectory("添加额外扫描根目录");
    if (res.path && !scanRoots.includes(res.path)) {
      setScanRoots((prev) => [...prev, res.path!]);
    }
  };

  const handleSave = async () => {
    setSaving(true);
    try {
      await onSave({
        default_runs_dir: defaultRunsDir.trim(),
        scan_roots: scanRoots
      });
      onClose();
    } finally {
      setSaving(false);
    }
  };

  return (
    <div
      className="modal-mask"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <div className="modal" role="dialog" aria-modal="true" aria-label="工作台设置">
        <div className="modal-head">
          <h3>工作台设置</h3>
          <button className="icon-btn" type="button" onClick={onClose} title="关闭">
            <X size={16} />
          </button>
        </div>

        <div className="field">
          <label>默认运行输出目录（default_runs_dir）</label>
          <div className="input-row">
            <input
              value={defaultRunsDir}
              onChange={(e) => setDefaultRunsDir(e.target.value)}
              placeholder={settings?.effective_default_runs_dir || "留空使用系统本地默认目录"}
            />
            <button className="btn sm" type="button" onClick={pickDefaultRunsDir}>
              <FolderOpen size={13} />
              <span>浏览</span>
            </button>
          </div>
          <div className="field-hint">
            当前生效：<code className="mono">{settings?.effective_default_runs_dir || "—"}</code>
          </div>
        </div>

        <div className="field" style={{ marginTop: 14 }}>
          <div className="field-label-row">
            <label>额外扫描根目录（scan_roots）</label>
            <button className="btn sm" type="button" onClick={addScanRoot}>
              <Plus size={12} />
              <span>添加目录</span>
            </button>
          </div>
          {scanRoots.length === 0 ? (
            <div className="field-hint">未配置额外扫描目录，默认索引最近打开和默认输出目录。</div>
          ) : (
            <div className="stack-list">
              {scanRoots.map((root, idx) => (
                <div className="input-row" key={root}>
                  <input value={root} readOnly />
                  <button
                    className="btn sm"
                    type="button"
                    onClick={() => setScanRoots((prev) => prev.filter((_, i) => i !== idx))}
                    title="移除扫描目录"
                  >
                    <Trash2 size={12} />
                  </button>
                </div>
              ))}
            </div>
          )}
        </div>

        <div className="modal-foot">
          <button className="btn" type="button" onClick={onClose}>
            取消
          </button>
          <button className="btn primary" type="button" disabled={saving} onClick={handleSave}>
            {saving ? "保存中…" : "保存设置"}
          </button>
        </div>
      </div>
    </div>
  );
};
