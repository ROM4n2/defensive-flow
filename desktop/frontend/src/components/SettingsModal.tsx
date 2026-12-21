import React, { useCallback, useEffect, useState } from "react";
import { Copy, Download, FolderOpen, Plus, RefreshCw, Trash2, X } from "lucide-react";
import { workbenchApi } from "../api";
import type { BranchDispatchMode, DiagLogView, UpdateSettingsRequest, WorkbenchSettings } from "../types";

interface SettingsModalProps {
  settings: WorkbenchSettings | null;
  onClose: () => void;
  onSave: (req: UpdateSettingsRequest) => Promise<void>;
}

function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(2)} MB`;
}

export const SettingsModal: React.FC<SettingsModalProps> = ({
  settings,
  onClose,
  onSave
}) => {
  const [defaultRunsDir, setDefaultRunsDir] = useState(settings?.default_runs_dir ?? "");
  const [scanRoots, setScanRoots] = useState<string[]>(settings?.scan_roots ?? []);
  const [branchDispatchMode, setBranchDispatchMode] = useState<BranchDispatchMode>(
    settings?.branch_dispatch_mode === "confirm" ? "confirm" : "auto"
  );
  const [saving, setSaving] = useState(false);

  const [diagLog, setDiagLog] = useState<DiagLogView | null>(null);
  const [diagLoading, setDiagLoading] = useState(false);
  const [diagMsg, setDiagMsg] = useState("");
  const [diagErr, setDiagErr] = useState("");

  useEffect(() => {
    setDefaultRunsDir(settings?.default_runs_dir ?? "");
    setScanRoots(settings?.scan_roots ?? []);
    setBranchDispatchMode(settings?.branch_dispatch_mode === "confirm" ? "confirm" : "auto");
  }, [settings]);

  const loadDiagLog = useCallback(async () => {
    setDiagLoading(true);
    setDiagErr("");
    try {
      const res = await workbenchApi.readDiagLog(80);
      if (res.error) {
        setDiagErr(res.error.message);
        return;
      }
      if (res.log) setDiagLog(res.log);
    } finally {
      setDiagLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadDiagLog();
  }, [loadDiagLog]);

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

  const handleCopyDiag = async () => {
    setDiagMsg("");
    setDiagErr("");
    const text = diagLog?.raw_tail || "";
    if (!text) {
      setDiagMsg("当前暂无诊断日志可复制");
      return;
    }
    try {
      await navigator.clipboard.writeText(text);
      setDiagMsg(`已复制最近 ${diagLog?.entries.length ?? 0} 条日志`);
    } catch {
      setDiagErr("剪贴板写入失败，请点击「导出快照」");
    }
  };

  const handleExportDiag = async () => {
    setDiagMsg("");
    setDiagErr("");
    const res = await workbenchApi.exportDiagLog("");
    if (res.error) {
      setDiagErr(res.error.message);
      return;
    }
    if (res.export) {
      setDiagMsg(`已导出（${res.export.entry_count} 条）：${res.export.export_path}`);
    }
  };

  const handleSave = async () => {
    setSaving(true);
    try {
      await onSave({
        default_runs_dir: defaultRunsDir.trim(),
        scan_roots: scanRoots,
        branch_dispatch_mode: branchDispatchMode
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
      <div className="modal modal-lg" role="dialog" aria-modal="true" aria-label="工作台设置">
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

        <div className="field" style={{ marginTop: 14 }}>
          <label>协调者派发并行支流模式（branch_dispatch_mode）</label>
          <div className="settings-mode-grid">
            <button
              type="button"
              className={`settings-mode-card${branchDispatchMode === "auto" ? " active" : ""}`}
              onClick={() => setBranchDispatchMode("auto")}
            >
              <strong>全自动派发（推荐）</strong>
              <span>协调者输出并行派工方案后，后台立即自动拉起隔离支流并弹出活体水牌，零手动搬运。</span>
            </button>
            <button
              type="button"
              className={`settings-mode-card${branchDispatchMode === "confirm" ? " active" : ""}`}
              onClick={() => setBranchDispatchMode("confirm")}
            >
              <strong>半自动确认卡</strong>
              <span>在协调者回复下方展示拟派支流确认卡片（完整任务书与可选 Worker），点击后再启动。</span>
            </button>
          </div>
        </div>

        <div className="field" style={{ marginTop: 16 }}>
          <div className="field-label-row">
            <label>诊断日志（Debug）</label>
            <div className="diag-actions">
              <button className="btn sm" type="button" onClick={() => void loadDiagLog()} disabled={diagLoading}>
                <RefreshCw size={12} className={diagLoading ? "spin" : ""} />
                <span>刷新</span>
              </button>
              <button className="btn sm" type="button" onClick={() => void handleCopyDiag()}>
                <Copy size={12} />
                <span>复制最近日志</span>
              </button>
              <button className="btn sm" type="button" onClick={() => void handleExportDiag()}>
                <Download size={12} />
                <span>导出快照</span>
              </button>
            </div>
          </div>
          <div className="field-hint">
            文件路径：<code className="mono">{diagLog?.log_path || "—"}</code>
            {diagLog ? (
              <span>
                {" · "}大小 {formatBytes(diagLog.total_bytes)}
                {" · "}错误 {diagLog.error_count} 条
              </span>
            ) : null}
          </div>
          {diagErr ? <div className="banner-error" style={{ marginTop: 6 }}>{diagErr}</div> : null}
          {diagMsg ? <div className="field-hint diag-msg">{diagMsg}</div> : null}
          <div className="diag-list">
            {!diagLog || diagLog.entries.length === 0 ? (
              <div className="diag-empty">暂无诊断记录（桌面端运行后的调用与异常会自动写入此日志）。</div>
            ) : (
              [...diagLog.entries].reverse().map((entry, idx) => (
                <div
                  className={`diag-row${!entry.ok || entry.level === "error" ? " is-error" : ""}`}
                  key={`${entry.timestamp ?? "t"}-${entry.op}-${idx}`}
                >
                  <div className="diag-row-head mono">
                    <span className="diag-time">{entry.timestamp ? entry.timestamp.slice(11, 19) : "--:--:--"}</span>
                    <span className="diag-src">{entry.source}</span>
                    <span className="diag-op">{entry.op}</span>
                    {entry.code ? <span className="diag-code">[{entry.code}]</span> : null}
                    {entry.duration_ms !== undefined ? <span className="diag-dur">{entry.duration_ms}ms</span> : null}
                  </div>
                  {(entry.message || entry.detail) && (
                    <div className="diag-row-msg mono">
                      {entry.message}
                      {entry.detail ? ` — ${entry.detail}` : ""}
                    </div>
                  )}
                </div>
              ))
            )}
          </div>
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
