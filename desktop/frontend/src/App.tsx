import React, { useCallback, useEffect, useMemo, useState } from "react";
import { onProgressEvent, onUpdatedEvent, workbenchApi } from "./api";
import { DecisionCard } from "./DecisionCard";
import { EvidencePanel, type LogStream, type PanelTab } from "./EvidencePanel";
import { NewRunModal } from "./NewRunModal";
import type {
  AgentAvailability,
  AppError,
  AttemptView,
  Gate,
  LogChunk,
  ProgressEvent,
  Role,
  RunView,
  Stage,
  SuggestedAction
} from "./types";

const STAGES: { id: Stage; label: string }[] = [
  { id: "intake", label: "需求接入" },
  { id: "plan", label: "架构规划" },
  { id: "build", label: "实现" },
  { id: "verify", label: "独立验收" },
  { id: "review", label: "独立审查" },
  { id: "complete", label: "交付证据" }
];

const GATE_LABELS: Record<Gate, string> = {
  "": "无等待闸门",
  confirm_plan: "待确认方案",
  review_delivery: "待确认交付",
  review_rejection: "待复核退回 / 修复"
};

const STOP_LABELS: Record<string, string> = {
  user_returned: "人工退回并停止",
  cancelled: "已由用户中止",
  attempt_limit: "已达最大轮次",
  timeout: "执行超时",
  idle_timeout: "空闲超时",
  ceiling_timeout: "绝对上限超时",
  process: "进程异常退出",
  build_error: "构建失败",
  incomplete: "测试事件流不完整",
  evidence: "证据读写或完整性异常",
  drift: "工作树漂移或被修改",
  input: "输入校验失败",
  git: "Git 状态或提交校验失败",
  executor: "执行器调用失败",
  protocol: "协议输出解析失败",
  scope_violation: "越界修改（超出 scope）"
};

const ACTION_HINTS: Record<SuggestedAction, string> = {
  none: "",
  refresh: "建议：刷新磁盘状态后再操作",
  run_plan: "建议：触发 Planner 生成或修订方案",
  confirm_plan: "建议：审阅方案后确认放行或打回",
  confirm_task: "建议：核对任务摘要后确认",
  execute_step: "建议：执行或换手触发下一轮构建",
  review_gate: "建议：核对验收与审查报告后决策",
  inspect_diff: "建议：在右侧「候选 Diff」查看代码变更",
  inspect_logs: "建议：在右侧「验收与日志」查看 stderr / diagnostic 日志",
  unlock_stale: "建议：点击锁横幅中的「清理残留锁（Unlock）」",
  fix_input: "建议：检查并修正输入参数或路径"
};

function shortSHA(sha?: string): string {
  if (!sha) return "—";
  return sha.length > 12 ? sha.slice(0, 12) : sha;
}

function formatAgentOption(item: AgentAvailability): string {
  const proto = item.profile.protocol.toUpperCase();
  return `${item.profile.label} [${proto}]${item.available ? "" : " · 不可用"}`;
}

export default function App() {
  const [view, setView] = useState<RunView | null>(null);
  const [openInput, setOpenInput] = useState("");
  const [bannerError, setBannerError] = useState<AppError | null>(null);
  const [toast, setToast] = useState<string>("");

  const [agents, setAgents] = useState<AgentAvailability[]>([]);
  const [overridePlanner, setOverridePlanner] = useState("");
  const [overrideBuilder, setOverrideBuilder] = useState("");
  const [overrideReviewer, setOverrideReviewer] = useState("");
  const [skipReviewer, setSkipReviewer] = useState(false);
  const [planNote, setPlanNote] = useState("");

  const [showNewModal, setShowNewModal] = useState(false);
  const [returnModal, setReturnModal] = useState<{
    kind: "plan" | "candidate";
    allowContinue: boolean;
  } | null>(null);
  const [returnReason, setReturnReason] = useState("");
  const [returnStopAfter, setReturnStopAfter] = useState(false);

  const [stepRunning, setStepRunning] = useState(false);
  const [runningLabel, setRunningLabel] = useState("受控执行进行中…");
  const [liveProgress, setLiveProgress] = useState<ProgressEvent | null>(null);
  const [busyAction, setBusyAction] = useState(false);

  const [panelTab, setPanelTab] = useState<PanelTab>("evidence");
  const [selectedAttempt, setSelectedAttempt] = useState<number>(1);
  const [selectedPlanRevision, setSelectedPlanRevision] = useState<number>(1);
  const [logStream, setLogStream] = useState<LogStream>("stdout");
  const [logContent, setLogContent] = useState("");
  const [logMeta, setLogMeta] = useState<LogChunk | null>(null);
  const [logFilter, setLogFilter] = useState("");
  const [logLoading, setLogLoading] = useState(false);

  const syncSelections = useCallback((next: RunView) => {
    const attemptCount = next.attempts?.length ?? 0;
    if (attemptCount > 0) {
      setSelectedAttempt(next.attempts![attemptCount - 1].attempt);
    }
    const planCount = next.plan_revisions?.length ?? 0;
    if (planCount > 0) {
      setSelectedPlanRevision(next.plan_revisions![planCount - 1].revision);
    }
    setOverridePlanner(next.roles?.planner ?? "");
    setOverrideBuilder(next.roles?.builder ?? "");
    setOverrideReviewer(next.roles?.reviewer ?? "");
    setSkipReviewer(false);
  }, []);

  const loadRun = useCallback(
    async (path: string) => {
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
          syncSelections(res.view);
          if (res.view.gate === "confirm_plan") {
            setPanelTab("plan");
          } else if (res.view.stage === "review" && res.view.attempts?.some((a) => a.review)) {
            setPanelTab("review");
          }
        }
      } finally {
        setBusyAction(false);
      }
    },
    [syncSelections]
  );

  const loadLogChunk = useCallback(
    async (runDir: string, attempt: number, stream: LogStream, offset: number, append: boolean) => {
      setLogLoading(true);
      try {
        const res = await workbenchApi.readLog({
          run_dir: runDir,
          attempt,
          stream,
          offset,
          limit: 64 * 1024
        });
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
    void workbenchApi.probeAgents().then((res) => {
      if (!res.error && res.agents) {
        setAgents(res.agents);
      }
    });
  }, []);

  useEffect(() => {
    const offProgress = onProgressEvent((ev) => {
      setLiveProgress(ev);
    });
    const offUpdated = onUpdatedEvent((updated) => {
      setView((curr) => {
        if (!curr || curr.run_dir === updated.run_dir) {
          const ac = updated.attempts?.length ?? 0;
          if (ac > 0) setSelectedAttempt(updated.attempts![ac - 1].attempt);
          const pc = updated.plan_revisions?.length ?? 0;
          if (pc > 0) setSelectedPlanRevision(updated.plan_revisions![pc - 1].revision);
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

  const latestAttempt: AttemptView | undefined = useMemo(() => {
    if (!view?.attempts || view.attempts.length === 0) return undefined;
    return view.attempts[view.attempts.length - 1];
  }, [view]);

  const latestPlan = useMemo(() => {
    if (!view?.plan_revisions || view.plan_revisions.length === 0) return undefined;
    return view.plan_revisions[view.plan_revisions.length - 1];
  }, [view]);

  const profilesForRole = useCallback(
    (role: Role) => agents.filter((a) => a.profile.roles.includes(role)),
    [agents]
  );

  useEffect(() => {
    if (!view || !currentAttempt) {
      setLogContent("");
      setLogMeta(null);
      return;
    }
    if (logStream === "diagnostic" && !currentAttempt.diagnostic_log) {
      setLogContent("");
      setLogMeta(null);
      return;
    }
    if (logStream !== "diagnostic" && !currentAttempt.report) {
      setLogContent("");
      setLogMeta(null);
      return;
    }
    void loadLogChunk(view.run_dir, currentAttempt.attempt, logStream, 0, false);
  }, [
    view?.run_dir,
    view?.updated_at,
    currentAttempt?.attempt,
    currentAttempt?.report?.evidence,
    currentAttempt?.diagnostic_log,
    logStream,
    loadLogChunk
  ]);

  const filteredLog = useMemo(() => {
    if (!logFilter.trim()) return logContent;
    const needle = logFilter.trim().toLowerCase();
    return logContent
      .split("\n")
      .filter((line) => line.toLowerCase().includes(needle))
      .join("\n");
  }, [logContent, logFilter]);

  const handlePanelError = useCallback((err: AppError) => {
    setBannerError(err);
  }, []);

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

  const handleRunPlan = async () => {
    if (!view) return;
    const targetPlanner =
      overridePlanner && overridePlanner !== view.roles.planner ? overridePlanner : undefined;
    setBannerError(null);
    setRunningLabel("只读 Planner 规划中…");
    setLiveProgress({
      run_dir: view.run_dir,
      kind: "plan_started",
      message: `正在调用 Planner（${overridePlanner || view.roles.planner}）生成方案…`,
      timestamp: new Date().toISOString()
    });
    setStepRunning(true);
    try {
      const res = await workbenchApi.runPlan({
        run_dir: view.run_dir,
        override_planner: targetPlanner
      });
      if (res.view) {
        setView(res.view);
        syncSelections(res.view);
      }
      if (res.error) {
        setBannerError(res.error);
      } else {
        setPanelTab("plan");
        setToast("方案已生成，请在右侧审阅正文后决定确认或打回。");
      }
    } finally {
      setStepRunning(false);
      setLiveProgress(null);
    }
  };

  const handleConfirmPlan = async () => {
    if (!view) return;
    setBannerError(null);
    setBusyAction(true);
    try {
      const res = await workbenchApi.confirmPlan({
        run_dir: view.run_dir,
        note: planNote.trim() || undefined
      });
      if (res.error) {
        setBannerError(res.error);
        return;
      }
      if (res.view) {
        setView(res.view);
        syncSelections(res.view);
        setPlanNote("");
        setToast("已确认方案并进入 build 阶段，可选择 Builder / Reviewer 执行本轮。");
      }
    } finally {
      setBusyAction(false);
    }
  };

  const handleExecuteStep = async () => {
    if (!view) return;
    const nextBuilder =
      overrideBuilder && overrideBuilder !== view.roles.builder ? overrideBuilder : undefined;
    const nextReviewer =
      !skipReviewer && overrideReviewer && overrideReviewer !== (view.roles.reviewer ?? "")
        ? overrideReviewer
        : undefined;
    setBannerError(null);
    setRunningLabel("受控单轮执行中…");
    setLiveProgress({
      run_dir: view.run_dir,
      kind: "starting",
      message: `正在启动第 ${view.progress.attempt_count + 1} 轮（builder=${overrideBuilder || view.roles.builder}）…`,
      timestamp: new Date().toISOString()
    });
    setStepRunning(true);
    try {
      const res = await workbenchApi.executeStep({
        run_dir: view.run_dir,
        override_builder: nextBuilder,
        override_reviewer: nextReviewer,
        skip_reviewer: skipReviewer || undefined
      });
      if (res.view) {
        setView(res.view);
        syncSelections(res.view);
      }
      if (res.error) {
        setBannerError(res.error);
      } else {
        setPanelTab(res.view?.attempts?.at(-1)?.review ? "review" : "evidence");
        setToast("本轮执行完成，请核对独立验收证据、Diff 与审查报告。");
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
      setToast("已发送中止信号，正在等待进程树回收、状态落盘并释放锁…");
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

  const handleUnlockStale = async () => {
    if (!view) return;
    setBannerError(null);
    setBusyAction(true);
    try {
      const res = await workbenchApi.unlock({ run_dir: view.run_dir });
      if (res.error) {
        setBannerError(res.error);
        return;
      }
      if (res.unlock?.view) {
        setView(res.unlock.view);
        syncSelections(res.unlock.view);
        setToast("已清理残留锁并刷新运行状态。");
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
        returnModal.kind === "plan"
          ? await workbenchApi.returnPlan({
              run_dir: view.run_dir,
              reason: returnReason
            })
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
        syncSelections(res.view);
        setReturnModal(null);
        setReturnReason("");
        setReturnStopAfter(false);
        setToast(returnModal.kind === "plan" ? "已打回方案，可重新规划。" : "已记录退回决定。");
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
  const actionHint = activeError?.suggested_action ? ACTION_HINTS[activeError.suggested_action] : "";

  return (
    <div className="app-shell">
      <header className="topbar">
        <div className="topbar-brand">
          <h1 className="topbar-title">dfs-flow 工作台</h1>
          {view && (
            <>
              <span className={`pill ${view.read_only ? "warn" : "primary"}`}>
                {view.mode} v{view.schema_version}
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
              const isDone = view.stage === "complete" ? true : idx < view.progress.stage_index;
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
              方案 <strong>v{view.progress.plan_revision}</strong> · 轮次{" "}
              <strong>{view.progress.attempt_count}</strong> / {view.progress.attempt_limit}
            </span>
            <span className="pill mono">P: {view.roles.planner}</span>
            <span className="pill mono">B: {view.roles.builder}</span>
            <span className="pill mono">R: {view.roles.reviewer || "跳过"}</span>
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
              <span>{liveProgress?.message ?? runningLabel}</span>
            </div>
            <div className="banner-detail">
              同一运行目录已加排他锁，可随时在终端用 dfs-flow wb inspect 观察当前状态。
            </div>
          </div>
          <button type="button" className="btn danger" onClick={handleCancelStep}>
            中止当前步骤
          </button>
        </div>
      )}

      {view?.lock.held && !stepRunning && (
        <div className={`banner ${view.lock.status === "stale" ? "danger" : "warn"}`}>
          <div className="banner-body">
            <div className="banner-title">
              {view.lock.status === "stale"
                ? "检测到残留运行锁（持有进程已不存在，可安全清理）"
                : "当前运行目录正被另一进程占用（只读观察模式）"}
            </div>
            <div className="banner-detail">
              状态={view.lock.status} | PID={view.lock.pid ?? "未知"} | 主机=
              {view.lock.host ?? "未知"} | 来源={view.lock.source ?? "未知"} | 操作=
              {view.lock.operation ?? "未知"}
              {view.lock.started_at ? ` | 开始=${view.lock.started_at}` : ""}
            </div>
          </div>
          <div className="btn-row" style={{ marginTop: 0 }}>
            {view.actions.can_unlock_stale && (
              <button
                type="button"
                className="btn danger"
                disabled={busyAction}
                onClick={handleUnlockStale}
              >
                清理残留锁（Unlock）
              </button>
            )}
            <button type="button" className="btn" onClick={() => loadRun(view.run_dir)}>
              重新检查
            </button>
          </div>
        </div>
      )}

      {activeError && (
        <div className="banner danger">
          <div className="banner-body">
            <div className="banner-title">
              [{activeError.code}] {activeError.message}
              {activeError.retryable ? "（可刷新后重试）" : "（原地停机，不自动重试）"}
            </div>
            {actionHint && <div className="banner-detail">{actionHint}</div>}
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
            <h2>异构四角色多 Agent 编码工作台</h2>
            <p>
              桌面端与 <span className="mono">dfs-flow wb</span> 共用同一运行目录（<span className="mono">schema_version = 4</span>）与状态机：Planner 只读规划 → 人工拍板 → Builder 独立工作树编码（支持跨轮换手）→ 独立 Verifier 验收 → 可选 Reviewer 审查 → 人工确认交付。绝不自动合并代码，也不修改 Agent 全局配置。
            </p>
            <div className="input-inline" style={{ marginBottom: 14 }}>
              <input
                className="input mono"
                value={openInput}
                onChange={(e) => setOpenInput(e.target.value)}
                placeholder="输入已有 v4 工作台运行目录或 run.json 路径"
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
              <button type="button" className="btn primary" onClick={() => setShowNewModal(true)}>
                + 新建工作台运行（v4）
              </button>
            </div>
          </div>
        </main>
      ) : (
        <main className="workspace-grid">
          <div className="column">
            <DecisionCard
              view={view}
              stages={STAGES}
              gateLabels={GATE_LABELS}
              stopLabels={STOP_LABELS}
              latestPlan={latestPlan}
              latestAttempt={latestAttempt}
              profilesForRole={profilesForRole}
              formatAgentOption={formatAgentOption}
              overridePlanner={overridePlanner}
              onChangeOverridePlanner={setOverridePlanner}
              overrideBuilder={overrideBuilder}
              onChangeOverrideBuilder={setOverrideBuilder}
              overrideReviewer={overrideReviewer}
              onChangeOverrideReviewer={setOverrideReviewer}
              skipReviewer={skipReviewer}
              onChangeSkipReviewer={setSkipReviewer}
              planNote={planNote}
              onChangePlanNote={setPlanNote}
              busyAction={busyAction}
              stepRunning={stepRunning}
              onRunPlan={handleRunPlan}
              onConfirmPlan={handleConfirmPlan}
              onExecuteStep={handleExecuteStep}
              onConfirmDelivery={handleConfirmDelivery}
              onOpenPlanTab={() => setPanelTab("plan")}
              onOpenDiffTab={() => setPanelTab("diff")}
              onOpenReturnModal={(kind, allowContinue) => {
                setReturnReason("");
                setReturnStopAfter(kind === "candidate" ? !allowContinue : false);
                setReturnModal({ kind, allowContinue });
              }}
            />

            <section className="card">
              <div className="card-header">
                <h2 className="card-title">任务与角色契约（v{view.schema_version}）</h2>
                {view.run_id && <span className="pill mono">ID: {view.run_id.slice(0, 10)}</span>}
              </div>
              <div className="kv-grid">
                <div className="kv-label">需求简述</div>
                <div className="kv-value">{view.task?.brief ?? view.run_file}</div>
                <div className="kv-label">验收标准</div>
                <div className="kv-value">{view.task?.acceptance ?? "—"}</div>
                <div className="kv-label">默认角色</div>
                <div className="kv-value mono">
                  P: {view.roles.planner} · B: {view.roles.builder} · R:{" "}
                  {view.roles.reviewer || "跳过"}
                </div>
                <div className="kv-label">允许范围</div>
                <div className="kv-value mono">
                  {view.task?.scope && view.task.scope.length > 0
                    ? view.task.scope.join(", ")
                    : "未限制（全仓库）"}
                </div>
                {view.task && (
                  <>
                    <div className="kv-label">验收配置</div>
                    <div className="kv-value mono">
                      {view.task.verify.kind === "go-test"
                        ? `go-test: ${view.task.verify.package} · ${view.task.verify.test}`
                        : `command: ${(view.task.verify.command ?? []).join(" ")}`}
                    </div>
                  </>
                )}
                {view.repo && (
                  <>
                    <div className="kv-label">源仓库</div>
                    <div className="kv-value mono">{view.repo}</div>
                  </>
                )}
                <div className="kv-label">基准 SHA</div>
                <div className="kv-value mono">{view.base_sha || "—"}</div>
                {view.spec_sha256 && (
                  <>
                    <div className="kv-label">任务摘要</div>
                    <div className="kv-value mono">{shortSHA(view.spec_sha256)}</div>
                  </>
                )}
              </div>
            </section>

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
            activeTab={panelTab}
            onChangeTab={setPanelTab}
            currentAttempt={currentAttempt}
            selectedAttempt={selectedAttempt}
            onSelectAttempt={setSelectedAttempt}
            selectedPlanRevision={selectedPlanRevision}
            onSelectPlanRevision={setSelectedPlanRevision}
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
                void loadLogChunk(
                  view.run_dir,
                  currentAttempt.attempt,
                  logStream,
                  logMeta.next,
                  true
                );
              }
            }}
            onError={handlePanelError}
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
            syncSelections(created);
            setPanelTab("plan");
            setToast("已初始化新工作台运行（v4），可在左侧触发只读 Planner 生成方案。");
          }}
        />
      )}

      {returnModal && view && (
        <div className="modal-backdrop" role="dialog" aria-modal="true" aria-label="退回确认">
          <div className="modal-card compact">
            <div className="card-header">
              <h3 className="card-title">
                {returnModal.kind === "plan" ? "打回方案修订" : "退回候选提交"}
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
                <label className="form-label">
                  {returnModal.kind === "plan"
                    ? "打回意见（必填，将回传给下一次 Planner）"
                    : "退回原因（必填，将写入审计事件）"}
                </label>
                <textarea
                  className="textarea"
                  value={returnReason}
                  onChange={(e) => setReturnReason(e.target.value)}
                  placeholder={
                    returnModal.kind === "plan"
                      ? "请指出方案需调整的地方"
                      : "请简述退回原因（若继续下一轮修复，将限长传给 Builder）"
                  }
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
                  <span>退回后直接停止运行（不再进入下一轮修复）</span>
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
