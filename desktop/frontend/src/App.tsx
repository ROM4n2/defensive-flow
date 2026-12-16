import React, { useCallback, useEffect, useMemo, useState } from "react";
import { onProgressEvent, onUpdatedEvent, workbenchApi } from "./api";
import { EvidencePanel } from "./EvidencePanel";
import { NewRunModal } from "./NewRunModal";
import type {
  AppError,
  AttemptView,
  Gate,
  LogChunk,
  ProgressEvent,
  RunView,
  Stage
} from "./types";

const STAGES: { id: Stage; label: string }[] = [
  { id: "intake", label: "需求确认" },
  { id: "plan", label: "架构计划" },
  { id: "build", label: "实现" },
  { id: "verify", label: "独立验收" },
  { id: "complete", label: "交付证据" }
];

const GATE_LABELS: Record<Gate, string> = {
  "": "无等待闸门",
  confirm_task: "待确认任务",
  review_delivery: "待确认交付",
  review_rejection: "待复核退回 / 修复"
};

const STOP_LABELS: Record<string, string> = {
  user_returned: "人工退回并停止",
  cancelled: "已由用户中止",
  attempt_limit: "已达最大轮次（2 轮）",
  timeout: "执行超时",
  process: "进程异常退出",
  build_error: "构建失败",
  incomplete: "测试事件流不完整",
  evidence: "证据读写或完整性异常",
  drift: "工作树漂移或被修改",
  input: "输入校验失败",
  git: "Git 状态或提交校验失败",
  executor: "执行器调用失败"
};

const MODE_LABELS: Record<string, string> = {
  workbench: "工作台 v3",
  trial: "试点 v2 · 只读",
  simulation: "模拟 v1 · 只读"
};

function shortSHA(sha?: string): string {
  if (!sha) return "—";
  return sha.length > 12 ? sha.slice(0, 12) : sha;
}

export default function App() {
  const [view, setView] = useState<RunView | null>(null);
  const [openInput, setOpenInput] = useState("");
  const [bannerError, setBannerError] = useState<AppError | null>(null);
  const [toast, setToast] = useState<string>("");

  const [showNewModal, setShowNewModal] = useState(false);
  const [returnModal, setReturnModal] = useState<{
    kind: "task" | "candidate";
    allowContinue: boolean;
  } | null>(null);
  const [returnReason, setReturnReason] = useState("");
  const [returnStopAfter, setReturnStopAfter] = useState(false);

  const [stepRunning, setStepRunning] = useState(false);
  const [liveProgress, setLiveProgress] = useState<ProgressEvent | null>(null);
  const [busyAction, setBusyAction] = useState(false);

  const [selectedAttempt, setSelectedAttempt] = useState<number>(1);
  const [logStream, setLogStream] = useState<"stdout" | "stderr">("stdout");
  const [logContent, setLogContent] = useState("");
  const [logMeta, setLogMeta] = useState<LogChunk | null>(null);
  const [logFilter, setLogFilter] = useState("");
  const [logLoading, setLogLoading] = useState(false);

  const loadRun = useCallback(async (path: string) => {
    if (!path.trim()) return;
    setBannerError(null);
    setBusyAction(true);
    try {
      const res = await workbenchApi.inspect(path.trim());
      if (res.error) {
        setBannerError(res.error);
        return;
      }
      if (res.view) {
        setView(res.view);
        setOpenInput(res.view.run_dir);
        const count = res.view.attempts?.length ?? 0;
        if (count > 0) {
          setSelectedAttempt(count);
        }
      }
    } finally {
      setBusyAction(false);
    }
  }, []);

  const loadLogChunk = useCallback(
    async (runDir: string, attempt: number, stream: "stdout" | "stderr", offset: number, append: boolean) => {
      setLogLoading(true);
      try {
        const res = await workbenchApi.readEvidenceLog(runDir, attempt, stream, offset, 64 * 1024);
        if (res.error) {
          if (!append) {
            setLogContent("");
            setLogMeta(null);
          }
          setBannerError(res.error);
          return;
        }
        if (res.chunk) {
          setLogMeta(res.chunk);
          setLogContent((prev) => (append ? prev + res.chunk!.content : res.chunk!.content));
        }
      } finally {
        setLogLoading(false);
      }
    },
    []
  );

  useEffect(() => {
    const offProgress = onProgressEvent((ev) => {
      setLiveProgress(ev);
    });
    const offUpdated = onUpdatedEvent((updated) => {
      setView((curr) => {
        if (!curr || curr.run_dir === updated.run_dir) {
          const count = updated.attempts?.length ?? 0;
          if (count > 0) setSelectedAttempt(count);
          return updated;
        }
        return curr;
      });
    });
    return () => {
      offProgress();
      offUpdated();
    };
  }, []);

  const currentAttempt: AttemptView | undefined = useMemo(() => {
    if (!view?.attempts || view.attempts.length === 0) return undefined;
    return view.attempts.find((a) => a.attempt === selectedAttempt) ?? view.attempts[view.attempts.length - 1];
  }, [view, selectedAttempt]);

  useEffect(() => {
    if (!view || !currentAttempt?.report) {
      setLogContent("");
      setLogMeta(null);
      return;
    }
    void loadLogChunk(view.run_dir, currentAttempt.attempt, logStream, 0, false);
  }, [view?.run_dir, view?.updated_at, currentAttempt?.attempt, currentAttempt?.report?.evidence, logStream, loadLogChunk]);

  const filteredLog = useMemo(() => {
    if (!logFilter.trim()) return logContent;
    const needle = logFilter.trim().toLowerCase();
    return logContent
      .split("\n")
      .filter((line) => line.toLowerCase().includes(needle))
      .join("\n");
  }, [logContent, logFilter]);

  const handlePickRunDir = async () => {
    const res = await workbenchApi.pickDirectory("选择运行目录（含 run.json）");
    if (res.error) {
      setBannerError(res.error);
      return;
    }
    if (res.path) {
      setOpenInput(res.path);
      await loadRun(res.path);
    }
  };

  const handleConfirmTask = async (runAfter: boolean) => {
    if (!view || !view.spec_sha256) return;
    setBannerError(null);
    setBusyAction(true);
    try {
      const res = await workbenchApi.confirmTask(view.run_dir, view.spec_sha256);
      if (res.error) {
        setBannerError(res.error);
        return;
      }
      if (res.view) {
        setView(res.view);
      }
    } finally {
      setBusyAction(false);
    }
    if (runAfter) {
      await handleExecuteStep(view.run_dir);
    }
  };

  const handleExecuteStep = async (targetDir?: string) => {
    const runDir = targetDir ?? view?.run_dir;
    if (!runDir) return;
    setBannerError(null);
    setLiveProgress({
      run_dir: runDir,
      kind: "starting",
      message: "正在启动受控单轮执行…",
      timestamp: new Date().toISOString()
    });
    setStepRunning(true);
    try {
      const res = await workbenchApi.executeStep({ run_dir: runDir });
      if (res.view) {
        setView(res.view);
        const count = res.view.attempts?.length ?? 0;
        if (count > 0) setSelectedAttempt(count);
      }
      if (res.error) {
        setBannerError(res.error);
      } else {
        setToast("本轮执行完成，请核对独立验收证据。");
      }
    } finally {
      setStepRunning(false);
      setLiveProgress(null);
    }
  };

  const handleCancelStep = async () => {
    if (!view) return;
    const res = await workbenchApi.cancelStep(view.run_dir);
    if (res.cancelled) {
      setToast("已发送中止信号，正在等待安全写盘并释放目录锁…");
    }
  };

  const handleConfirmDelivery = async () => {
    if (!view || !view.candidate) return;
    setBannerError(null);
    setBusyAction(true);
    try {
      const res = await workbenchApi.confirmDelivery(view.run_dir, view.candidate);
      if (res.error) {
        setBannerError(res.error);
        return;
      }
      if (res.view) {
        setView(res.view);
        setToast("已确认交付当前候选证据（未自动合并）。");
      }
    } finally {
      setBusyAction(false);
    }
  };

  const handleReturnSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!view || !returnModal) return;
    setBannerError(null);
    setBusyAction(true);
    try {
      const res =
        returnModal.kind === "task"
          ? await workbenchApi.returnTask(view.run_dir, returnReason)
          : await workbenchApi.returnCandidate({
              run_dir: view.run_dir,
              candidate: view.candidate,
              reason: returnReason,
              stop_after: returnModal.allowContinue ? returnStopAfter : true
            });
      if (res.error) {
        setBannerError(res.error);
        return;
      }
      if (res.view) {
        setView(res.view);
        setReturnModal(null);
        setReturnReason("");
        setReturnStopAfter(false);
        setToast("已记录退回决定。");
      }
    } finally {
      setBusyAction(false);
    }
  };

  const copyText = async (value: string, label: string) => {
    try {
      await navigator.clipboard.writeText(value);
      setToast(`已复制${label}`);
    } catch {
      setToast(`${label}：${value}`);
    }
  };

  const activeError = bannerError ?? view?.last_error ?? null;

  return (
    <div className="app-shell">
      <header className="topbar">
        <div className="topbar-brand">
          <h1 className="topbar-title">dfs-flow 工作台</h1>
          {view && (
            <>
              <span className={`pill ${view.read_only ? "warn" : "primary"}`}>
                {MODE_LABELS[view.mode] ?? `${view.mode} v${view.schema_version}`}
              </span>
              <span className="topbar-path" title={view.run_dir}>
                {view.run_dir}
              </span>
            </>
          )}
        </div>

        <div className="topbar-actions">
          <button type="button" className="btn" onClick={handlePickRunDir} disabled={stepRunning}>
            打开运行目录
          </button>
          <button
            type="button"
            className="btn primary"
            onClick={() => setShowNewModal(true)}
            disabled={stepRunning}
          >
            新建运行
          </button>
          {view && (
            <button
              type="button"
              className="btn"
              onClick={() => loadRun(view.run_dir)}
              disabled={busyAction || stepRunning}
            >
              刷新磁盘状态
            </button>
          )}
        </div>
      </header>

      {view && (
        <section className="pipeline-bar" aria-label="流程阶段">
          <div className="pipeline-steps">
            {STAGES.map((st, idx) => {
              const isCurrent = view.stage === st.id;
              const isDone =
                view.stage === "complete"
                  ? true
                  : idx < view.progress.stage_index;
              const cls = isCurrent
                ? view.stop_reason
                  ? "stage-node stopped"
                  : "stage-node current"
                : isDone
                  ? "stage-node done"
                  : "stage-node";
              return (
                <React.Fragment key={st.id}>
                  <div className={cls}>
                    <span>{isDone && !isCurrent ? "✓" : idx + 1}</span>
                    <span>{st.label}</span>
                  </div>
                  {idx < STAGES.length - 1 && <span className="stage-arrow">→</span>}
                </React.Fragment>
              );
            })}
          </div>

          <div className="pipeline-meta">
            <span>
              轮次 <strong>{view.progress.attempt_count}</strong> / {view.progress.attempt_limit}
            </span>
            {view.builder && <span className="pill">执行器：{view.builder}</span>}
            {view.gate && <span className="pill primary">{GATE_LABELS[view.gate]}</span>}
            {view.stop_reason && (
              <span className="pill danger">
                已停止：{STOP_LABELS[view.stop_reason] ?? view.stop_reason}
              </span>
            )}
            {view.candidate && (
              <button
                type="button"
                className="pill mono"
                style={{ cursor: "pointer" }}
                onClick={() => copyText(view.candidate!, "候选 SHA")}
                title={view.candidate}
              >
                候选 {shortSHA(view.candidate)}
              </button>
            )}
          </div>
        </section>
      )}

      {toast && (
        <div className="banner info">
          <div className="banner-body">{toast}</div>
          <button type="button" className="btn" onClick={() => setToast("")}>
            知道了
          </button>
        </div>
      )}

      {stepRunning && (
        <div className="banner info">
          <div className="banner-body">
            <div className="banner-title" style={{ display: "flex", alignItems: "center", gap: 8 }}>
              <span className="pulse-dot" />
              <span>{liveProgress?.message ?? "受控单轮执行进行中…"}</span>
            </div>
            <div className="banner-detail">
              独立工作树执行中，同一目录已加排他锁，可随时在终端用 dfs-flow status 观察当前状态。
            </div>
          </div>
          <button type="button" className="btn danger" onClick={handleCancelStep}>
            中止当前步骤
          </button>
        </div>
      )}

      {view?.lock.held && !stepRunning && (
        <div className="banner warn">
          <div className="banner-body">
            <div className="banner-title">当前运行目录正被另一进程占用（只读观察模式）</div>
            <div className="banner-detail">
              PID={view.lock.pid ?? "未知"} | 来源={view.lock.source ?? "未知"} | 操作=
              {view.lock.operation ?? "未知"}
              {view.lock.started_at ? ` | 开始=${view.lock.started_at}` : ""}
            </div>
          </div>
          <button type="button" className="btn" onClick={() => loadRun(view.run_dir)}>
            重新检查
          </button>
        </div>
      )}

      {activeError && (
        <div className="banner danger">
          <div className="banner-body">
            <div className="banner-title">
              [{activeError.code}] {activeError.message}
              {activeError.retryable ? "（可刷新后重试）" : "（原地停机，不自动重试）"}
            </div>
            {activeError.detail && <div className="banner-detail">{activeError.detail}</div>}
            {activeError.log_path && (
              <div className="banner-detail">诊断 / 证据路径：{activeError.log_path}</div>
            )}
          </div>
          {bannerError && (
            <button type="button" className="btn" onClick={() => setBannerError(null)}>
              关闭提示
            </button>
          )}
        </div>
      )}

      {!view ? (
        <main style={{ padding: "0 20px" }}>
          <div className="empty-state">
            <h2>开始核对或发起一次受控编码流程</h2>
            <p>
              桌面工作台与 CLI 共用同一运行目录与核心状态机：先看清阶段与候选证据，再由你显式确认交付或退回修复；绝不自动合并代码，也不修改 Agent 全局配置。
            </p>
            <div className="input-inline" style={{ marginBottom: 14 }}>
              <input
                className="input mono"
                value={openInput}
                onChange={(e) => setOpenInput(e.target.value)}
                placeholder="输入已有运行目录或 run.json 路径（兼容 M1 v1/v2 与 M2 v3）"
              />
              <button type="button" className="btn" onClick={handlePickRunDir}>
                选择目录
              </button>
              <button
                type="button"
                className="btn primary"
                onClick={() => loadRun(openInput)}
                disabled={!openInput.trim() || busyAction}
              >
                打开
              </button>
            </div>
            <div className="btn-row">
              <button
                type="button"
                className="btn primary"
                onClick={() => setShowNewModal(true)}
              >
                + 新建工作台运行（v3）
              </button>
            </div>
          </div>
        </main>
      ) : (
        <main className="workspace-grid">
          <div className="column">
            {/* 人工决策闸门主卡 */}
            {view.read_only ? (
              <section className="card">
                <div className="card-header">
                  <h2 className="card-title">只读回放模式</h2>
                  <span className="pill warn">历史记录</span>
                </div>
                <p className="hint" style={{ margin: 0 }}>
                  当前打开的是 {MODE_LABELS[view.mode] ?? view.mode} 记录，已通过只读一致性校验，不能在桌面端修改或派发新轮次。
                </p>
              </section>
            ) : view.stage === "complete" ? (
              <section className="card complete">
                <div className="card-header">
                  <h2 className="card-title">已完成证据交付</h2>
                  <span className="pill success">已交付（未自动合并）</span>
                </div>
                <div className="kv-grid">
                  <div className="kv-label">通过候选 SHA</div>
                  <div className="kv-value mono">{view.candidate}</div>
                  <div className="kv-label">运行目录</div>
                  <div className="kv-value mono">{view.run_dir}</div>
                  <div className="kv-label">交付说明</div>
                  <div className="kv-value">
                    请人工核验工作树与提交内容后再自行决定是否合并或清理。
                  </div>
                </div>
              </section>
            ) : (
              <section className="card highlight">
                <div className="card-header">
                  <h2 className="card-title">
                    当前决策：{view.gate ? GATE_LABELS[view.gate] : view.stop_reason ? "运行已停止" : "等待执行"}
                  </h2>
                  <span className="pill primary">
                    阶段：{STAGES.find((s) => s.id === view.stage)?.label ?? view.stage}
                  </span>
                </div>

                {view.gate === "confirm_task" && (
                  <>
                    <p className="hint" style={{ marginTop: 0 }}>
                      请核对下方任务简述、基准 SHA、允许改动文件与验收用例，确认摘要无误后放行。
                    </p>
                    <div className="kv-grid">
                      <div className="kv-label">任务 SHA-256</div>
                      <div className="kv-value mono">{view.spec_sha256}</div>
                    </div>
                    <div className="btn-row">
                      <button
                        type="button"
                        className="btn primary"
                        disabled={!view.actions.can_confirm_task || busyAction || stepRunning}
                        onClick={() => handleConfirmTask(true)}
                      >
                        确认并开始第 1 轮
                      </button>
                      <button
                        type="button"
                        className="btn"
                        disabled={!view.actions.can_confirm_task || busyAction || stepRunning}
                        onClick={() => handleConfirmTask(false)}
                      >
                        仅确认任务
                      </button>
                      <button
                        type="button"
                        className="btn danger-outline"
                        disabled={!view.actions.can_return_task || busyAction || stepRunning}
                        onClick={() => {
                          setReturnReason("");
                          setReturnModal({ kind: "task", allowContinue: false });
                        }}
                      >
                        退回任务
                      </button>
                    </div>
                  </>
                )}

                {view.stage === "build" && view.gate === "" && !view.stop_reason && (
                  <>
                    <p className="hint" style={{ marginTop: 0 }}>
                      任务与计划已确认，可触发受控第 {view.progress.attempt_count + 1} 轮执行（独立工作树编辑、协调器提交并独立验收）。
                    </p>
                    <div className="btn-row">
                      <button
                        type="button"
                        className="btn primary"
                        disabled={!view.actions.can_execute_step || busyAction || stepRunning}
                        onClick={() => handleExecuteStep()}
                      >
                        执行第 {view.progress.attempt_count + 1} 轮
                      </button>
                    </div>
                  </>
                )}

                {view.gate === "review_delivery" && (
                  <>
                    <p className="hint" style={{ marginTop: 0 }}>
                      独立 Verifier 已对候选 <span className="mono">{shortSHA(view.candidate)}</span> 验收通过。请核对右侧测试结果与日志后决定是否确认交付（不自动合并），或填写原因退回。
                    </p>
                    <div className="btn-row">
                      <button
                        type="button"
                        className="btn success"
                        disabled={!view.actions.can_confirm_delivery || busyAction || stepRunning}
                        onClick={handleConfirmDelivery}
                      >
                        确认交付该候选
                      </button>
                      <button
                        type="button"
                        className="btn danger-outline"
                        disabled={!view.actions.can_return_candidate || busyAction || stepRunning}
                        onClick={() => {
                          setReturnReason("");
                          const canRetry = view.progress.attempt_count < view.progress.attempt_limit;
                          setReturnStopAfter(!canRetry);
                          setReturnModal({ kind: "candidate", allowContinue: canRetry });
                        }}
                      >
                        退回该候选
                      </button>
                    </div>
                  </>
                )}

                {view.gate === "review_rejection" && (
                  <>
                    <p className="hint" style={{ marginTop: 0 }}>
                      第 {view.progress.attempt_count} 轮未交付（测试未通过或人工退回）。核对右侧失败用例与日志后，可直接触发第 {view.progress.attempt_count + 1} 轮修复，或人工停止。
                    </p>
                    {view.human_feedback && (
                      <div className="kv-grid" style={{ marginBottom: 8 }}>
                        <div className="kv-label">上次人工意见</div>
                        <div className="kv-value">{view.human_feedback}</div>
                      </div>
                    )}
                    <div className="btn-row">
                      <button
                        type="button"
                        className="btn primary"
                        disabled={!view.actions.can_execute_step || busyAction || stepRunning}
                        onClick={() => handleExecuteStep()}
                      >
                        按反馈执行第 {view.progress.attempt_count + 1} 轮修复
                      </button>
                      <button
                        type="button"
                        className="btn danger-outline"
                        disabled={!view.actions.can_return_candidate || busyAction || stepRunning}
                        onClick={() => {
                          setReturnReason("");
                          setReturnStopAfter(true);
                          setReturnModal({ kind: "candidate", allowContinue: false });
                        }}
                      >
                        退回并停止
                      </button>
                    </div>
                  </>
                )}

                {view.stop_reason && (
                  <p className="hint" style={{ margin: 0 }}>
                    本次运行已停止（原因：{STOP_LABELS[view.stop_reason] ?? view.stop_reason}）。现场工作树与证据文件均已保留，不自动清理或重试。
                  </p>
                )}
              </section>
            )}

            {/* 任务与约束卡片 */}
            <section className="card">
              <div className="card-header">
                <h2 className="card-title">任务与约束</h2>
                {view.run_id && <span className="pill mono">ID: {view.run_id.slice(0, 10)}</span>}
              </div>
              <div className="kv-grid">
                <div className="kv-label">需求简述</div>
                <div className="kv-value">{view.task?.brief ?? view.run_file}</div>
                <div className="kv-label">验收标准</div>
                <div className="kv-value">{view.task?.acceptance ?? "—"}</div>
                <div className="kv-label">ADR 约束</div>
                <div className="kv-value">{view.task?.adr ?? "—"}</div>
                <div className="kv-label">实现计划</div>
                <div className="kv-value">{view.task?.plan ?? "—"}</div>
                {view.repo && (
                  <>
                    <div className="kv-label">源仓库</div>
                    <div className="kv-value mono">{view.repo}</div>
                  </>
                )}
                <div className="kv-label">基准 SHA</div>
                <div className="kv-value mono">{view.base_sha || "—"}</div>
                {view.task?.seed_sha && (
                  <>
                    <div className="kv-label">预置 A SHA</div>
                    <div className="kv-value mono">{view.task.seed_sha}</div>
                  </>
                )}
                {view.task && (
                  <>
                    <div className="kv-label">唯一可改文件</div>
                    <div className="kv-value mono">{view.task.edit_path}</div>
                    <div className="kv-label">目标包 / 用例</div>
                    <div className="kv-value mono">
                      {view.task.package} · {view.task.test}
                    </div>
                  </>
                )}
              </div>
            </section>

            {/* 交接事件流 */}
            <section className="card">
              <div className="card-header">
                <h2 className="card-title">交接与决策记录</h2>
                <span className="pill">{view.events?.length ?? 0} 条</span>
              </div>
              {!view.events || view.events.length === 0 ? (
                <p className="hint" style={{ margin: 0 }}>
                  尚无状态推进事件。
                </p>
              ) : (
                <ul className="event-list">
                  {view.events.map((ev, i) => (
                    <li key={`${ev.role}-${ev.decision}-${i}`} className="event-item">
                      <div className="event-head">
                        <span>
                          #{i + 1} · {ev.role} → {ev.decision}
                        </span>
                        {ev.candidate && <span className="mono">{shortSHA(ev.candidate)}</span>}
                      </div>
                      {ev.evidence && (
                        <div className="hint mono" style={{ marginTop: 3 }}>
                          {ev.evidence}
                        </div>
                      )}
                    </li>
                  ))}
                </ul>
              )}
            </section>
          </div>

          <EvidencePanel
            view={view}
            currentAttempt={currentAttempt}
            selectedAttempt={selectedAttempt}
            onSelectAttempt={setSelectedAttempt}
            logStream={logStream}
            onChangeLogStream={setLogStream}
            logFilter={logFilter}
            onChangeLogFilter={setLogFilter}
            logLoading={logLoading}
            logContent={logContent}
            filteredLog={filteredLog}
            logMeta={logMeta}
            onLoadMore={() => {
              if (currentAttempt && logMeta) {
                void loadLogChunk(view.run_dir, currentAttempt.attempt, logStream, logMeta.next, true);
              }
            }}
          />
        </main>
      )}

      {showNewModal && (
        <NewRunModal
          onClose={() => setShowNewModal(false)}
          onCreated={(created) => {
            setShowNewModal(false);
            setView(created);
            setOpenInput(created.run_dir);
            setToast("已初始化新工作台运行，请在左侧核对摘要后确认。");
          }}
        />
      )}

      {returnModal && view && (
        <div className="modal-backdrop" role="dialog" aria-modal="true" aria-label="退回确认">
          <div className="modal-card compact">
            <div className="card-header">
              <h3 className="card-title">
                {returnModal.kind === "task" ? "退回任务并停止" : "退回候选提交"}
              </h3>
              <button
                type="button"
                className="btn"
                onClick={() => setReturnModal(null)}
                disabled={busyAction}
              >
                取消
              </button>
            </div>
            <form onSubmit={handleReturnSubmit}>
              <div className="form-field">
                <label className="form-label">退回原因（必填，将写入审计事件）</label>
                <textarea
                  className="textarea"
                  value={returnReason}
                  onChange={(e) => setReturnReason(e.target.value)}
                  placeholder="请简述退回原因（若继续下一轮修复，将限长脱敏后传给 Builder）"
                  required
                />
              </div>
              {returnModal.kind === "candidate" && returnModal.allowContinue && (
                <label
                  style={{
                    display: "flex",
                    alignItems: "center",
                    gap: 8,
                    marginTop: 12,
                    fontSize: 13
                  }}
                >
                  <input
                    type="checkbox"
                    checked={returnStopAfter}
                    onChange={(e) => setReturnStopAfter(e.target.checked)}
                  />
                  <span>退回后直接停止运行（不进入第 2 轮修复）</span>
                </label>
              )}
              <div className="btn-row" style={{ justifyContent: "flex-end" }}>
                <button
                  type="button"
                  className="btn"
                  onClick={() => setReturnModal(null)}
                  disabled={busyAction}
                >
                  取消
                </button>
                <button
                  type="submit"
                  className="btn danger"
                  disabled={busyAction || !returnReason.trim()}
                >
                  {busyAction ? "提交中…" : "确认退回"}
                </button>
              </div>
            </form>
          </div>
        </div>
      )}
    </div>
  );
}
