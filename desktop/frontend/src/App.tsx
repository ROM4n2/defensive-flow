import { useCallback, useEffect, useState } from "react";
import { Group, Panel, Separator } from "react-resizable-panels";
import { AlertCircle, X } from "lucide-react";
import { onProgressEvent, onStreamEvent, onUpdatedEvent, workbenchApi } from "./api";
import {
  DEMO_AGENTS,
  DEMO_ARTIFACTS,
  DEMO_DIALOGUE,
  DEMO_DIFF,
  DEMO_FILE_ENTRIES,
  DEMO_FILES,
  DEMO_GRAPH,
  DEMO_LOG,
  DEMO_PLAN_MD,
  DEMO_PROJECTS,
  DEMO_STREAM,
  DEMO_VIEW
} from "./demoData";
import { AgentsView } from "./components/AgentsView";
import { RightInspector, type InspectorTab } from "./components/RightInspector";
import { RunWorkspace } from "./components/RunWorkspace";
import { SettingsModal } from "./components/SettingsModal";
import { Sidebar } from "./components/Sidebar";
import type { LogStream } from "./components/TestOutputTab";
import { NewRunModal } from "./NewRunModal";
import type {
  AgentEntry,
  AgentProfile,
  AppError,
  DialogueMessage,
  DiffView,
  GitGraphNode,
  GitGraphView,
  LogChunk,
  ProgressEvent,
  ProjectGroup,
  Role,
  RoleBindings,
  RunArtifactsResult,
  RunView,
  StreamEvent,
  TerminalCapabilities,
  UpdateSettingsRequest,
  WorkbenchSettings
} from "./types";

export default function App() {
  const [activeView, setActiveView] = useState<"run" | "agents">("run");
  const [demoMode, setDemoMode] = useState(false);
  const [leftCollapsed, setLeftCollapsed] = useState(false);
  const [rightCollapsed, setRightCollapsed] = useState(false);
  const [rightMaximized, setRightMaximized] = useState(false);
  const [inspectorTab, setInspectorTab] = useState<InspectorTab>("graph");

  const [projects, setProjects] = useState<ProjectGroup[]>([]);
  const [settings, setSettings] = useState<WorkbenchSettings | null>(null);
  const [loadingRuns, setLoadingRuns] = useState(false);

  const [agents, setAgents] = useState<AgentEntry[]>([]);
  const [defaultRoles, setDefaultRoles] = useState<RoleBindings>({
    planner: "claude-cli",
    builder: "codex-cli",
    reviewer: "claude-cli"
  });
  const [agentConfigPath, setAgentConfigPath] = useState<string>("");
  const [agentsBusy, setAgentsBusy] = useState(false);
  const [terminalCaps, setTerminalCaps] = useState<TerminalCapabilities | null>(null);

  const [view, setView] = useState<RunView | null>(null);
  const [overridePlanner, setOverridePlanner] = useState("");
  const [overrideBuilder, setOverrideBuilder] = useState("");
  const [overrideReviewer, setOverrideReviewer] = useState("");
  const [skipReviewer, setSkipReviewer] = useState(false);

  const [streamEvents, setStreamEvents] = useState<StreamEvent[]>([]);
  const [dialogueMessages, setDialogueMessages] = useState<DialogueMessage[]>([]);
  const [planMarkdown, setPlanMarkdown] = useState("");

  const [graph, setGraph] = useState<GitGraphView | null>(null);
  const [graphLoading, setGraphLoading] = useState(false);
  const [graphError, setGraphError] = useState("");
  const [selectedCommitSHA, setSelectedCommitSHA] = useState("");

  const [selectedAttempt, setSelectedAttempt] = useState(1);
  const [diffAgainst, setDiffAgainst] = useState<"base" | "prev">("base");
  const [diff, setDiff] = useState<DiffView | null>(null);
  const [diffLoading, setDiffLoading] = useState(false);
  const [diffError, setDiffError] = useState("");

  const [artifacts, setArtifacts] = useState<RunArtifactsResult | null>(null);
  const [artifactsLoading, setArtifactsLoading] = useState(false);

  const [logStream, setLogStream] = useState<LogStream>("stdout");
  const [logContent, setLogContent] = useState("");
  const [logMeta, setLogMeta] = useState<LogChunk | null>(null);
  const [logFilter, setLogFilter] = useState("");
  const [logLoading, setLogLoading] = useState(false);

  const [stepRunning, setStepRunning] = useState(false);
  const [runningLabel, setRunningLabel] = useState("受控执行进行中…");
  const [liveProgress, setLiveProgress] = useState<ProgressEvent | null>(null);
  const [busyAction, setBusyAction] = useState(false);

  const [showNewModal, setShowNewModal] = useState(false);
  const [showSettings, setShowSettings] = useState(false);
  const [returnModal, setReturnModal] = useState<"plan" | "candidate" | null>(null);
  const [returnReason, setReturnReason] = useState("");
  const [returnStopAfter, setReturnStopAfter] = useState(false);

  const [bannerError, setBannerError] = useState<AppError | null>(null);
  const [toast, setToast] = useState("");

  const showToast = useCallback((msg: string) => {
    setToast(msg);
    window.setTimeout(() => {
      setToast((curr) => (curr === msg ? "" : curr));
    }, 2200);
  }, []);

  const refreshRuns = useCallback(async () => {
    setLoadingRuns(true);
    try {
      const res = await workbenchApi.listRuns();
      if (res.result) {
        setProjects(res.result.projects ?? []);
        setSettings(res.result.settings);
      }
    } finally {
      setLoadingRuns(false);
    }
  }, []);

  const refreshAgents = useCallback(async () => {
    setAgentsBusy(true);
    try {
      const res = await workbenchApi.listAgents();
      if (res.error) {
        setBannerError(res.error);
        return;
      }
      if (res.result) {
        setAgents(res.result.agents ?? []);
        setDefaultRoles(res.result.default_roles);
        setAgentConfigPath(res.result.config_path ?? "");
      }
    } finally {
      setAgentsBusy(false);
    }
  }, []);

  const loadRunSideData = useCallback(async (next: RunView) => {
    const runDir = next.run_dir;
    const latestAtt = next.attempts?.[next.attempts.length - 1]?.attempt ?? 1;
    setSelectedAttempt(latestAtt);
    setSelectedCommitSHA(next.candidate ?? next.base_sha ?? "");

    const [evRes, dlgRes, planRes] = await Promise.all([
      workbenchApi.readStreamEvents(runDir, 0, 200),
      workbenchApi.readDialogue(runDir),
      next.plan_revisions?.length
        ? workbenchApi.readPlanArtifact(runDir, 0)
        : Promise.resolve({ chunk: undefined })
    ]);
    if (evRes.stream) setStreamEvents(evRes.stream.events ?? []);
    if (dlgRes.dialogue) setDialogueMessages(dlgRes.dialogue.messages ?? []);
    setPlanMarkdown(planRes.chunk?.content ?? "");
  }, []);

  const applyView = useCallback(
    async (next: RunView) => {
      setView(next);
      setActiveView("run");
      await loadRunSideData(next);
    },
    [loadRunSideData]
  );

  const openRunDir = useCallback(
    async (runDir: string) => {
      setBannerError(null);
      const res = await workbenchApi.inspect(runDir);
      if (res.error) {
        setBannerError(res.error);
        return;
      }
      if (res.view) {
        await applyView(res.view);
        void refreshRuns();
      }
    },
    [applyView, refreshRuns]
  );

  const loadGraph = useCallback(async (runDir: string) => {
    setGraphLoading(true);
    setGraphError("");
    try {
      const res = await workbenchApi.readGitGraph(runDir, 80);
      if (res.error) {
        setGraphError(res.error.message);
        return;
      }
      if (res.graph) setGraph(res.graph);
    } finally {
      setGraphLoading(false);
    }
  }, []);

  const loadDiff = useCallback(
    async (runDir: string, attempt: number, against: "base" | "prev") => {
      setDiffLoading(true);
      setDiffError("");
      try {
        const res = await workbenchApi.readCandidateDiff({
          run_dir: runDir,
          attempt,
          against
        });
        if (res.error) {
          setDiffError(res.error.message);
          setDiff(null);
          return;
        }
        setDiff(res.diff ?? null);
      } finally {
        setDiffLoading(false);
      }
    },
    []
  );

  const loadArtifacts = useCallback(async (runDir: string) => {
    setArtifactsLoading(true);
    try {
      const res = await workbenchApi.listRunArtifacts(runDir);
      if (res.result) setArtifacts(res.result);
    } finally {
      setArtifactsLoading(false);
    }
  }, []);

  const loadLog = useCallback(
    async (runDir: string, attempt: number, stream: LogStream, append = false, offset = 0) => {
      setLogLoading(true);
      try {
        const res = await workbenchApi.readLog({ run_dir: runDir, attempt, stream, offset });
        if (res.chunk) {
          setLogMeta(res.chunk);
          setLogContent((prev) => (append ? prev + res.chunk!.content : res.chunk!.content));
        } else if (!append) {
          setLogMeta(null);
          setLogContent("");
        }
      } finally {
        setLogLoading(false);
      }
    },
    []
  );

  const enterDemo = useCallback((initialTab: InspectorTab = "graph") => {
    setDemoMode(true);
    setActiveView("run");
    setBannerError(null);
    setProjects(DEMO_PROJECTS);
    setAgents(DEMO_AGENTS);
    setView(DEMO_VIEW);
    setPlanMarkdown(DEMO_PLAN_MD);
    setGraph(DEMO_GRAPH);
    setDiff(DEMO_DIFF);
    setArtifacts(DEMO_ARTIFACTS);
    setStreamEvents(DEMO_STREAM);
    setDialogueMessages(DEMO_DIALOGUE);
    setLogContent(DEMO_LOG);
    setLogMeta({ path: "demo", offset: 0, next: DEMO_LOG.length, total: DEMO_LOG.length, eof: true, content: DEMO_LOG });
    setSelectedAttempt(2);
    setSelectedCommitSHA(DEMO_VIEW.candidate ?? "");
    setInspectorTab(initialTab);
    setRightCollapsed(false);
    setRightMaximized(false);
    setTerminalCaps({ mode: "external", supports_interactive_attach: false, available: true, label: "演示：系统终端" });
  }, []);

  const exitDemo = useCallback(() => {
    setDemoMode(false);
    setView(null);
    setGraph(null);
    setDiff(null);
    setArtifacts(null);
    setStreamEvents([]);
    setDialogueMessages([]);
    setLogContent("");
    setLogMeta(null);
    setPlanMarkdown("");
    void refreshRuns();
    void refreshAgents();
  }, [refreshRuns, refreshAgents]);

  // 初始化加载（支持 ?preview= 仅用于本地预览截图检查）
  useEffect(() => {
    const preview = typeof window !== "undefined" ? new URLSearchParams(window.location.search).get("preview") : null;
    if (preview === "demo") {
      enterDemo("graph");
      return;
    }
    if (preview === "demo-diff") {
      enterDemo("diff");
      return;
    }
    if (preview === "demo-files") {
      enterDemo("files");
      return;
    }
    if (preview === "new") {
      setAgents(DEMO_AGENTS);
      setShowNewModal(true);
      return;
    }
    if (preview === "agents") {
      setAgents(DEMO_AGENTS);
      setActiveView("agents");
      return;
    }
    void refreshRuns();
    void refreshAgents();
    void workbenchApi.getTerminalCapabilities().then((res) => {
      if (res.capabilities) setTerminalCaps(res.capabilities);
    });
  }, [refreshRuns, refreshAgents, enterDemo]);

  // 事件订阅
  useEffect(() => {
    const offProg = onProgressEvent((ev) => setLiveProgress(ev));
    const offUpd = onUpdatedEvent((next) => {
      setView(next);
      void loadRunSideData(next);
      void refreshRuns();
    });
    const offStream = onStreamEvent((ev) => {
      setStreamEvents((prev) => [...prev.slice(-240), ev]);
    });
    return () => {
      offProg();
      offUpd();
      offStream();
    };
  }, [loadRunSideData, refreshRuns]);

  // 右侧按需刷新
  useEffect(() => {
    if (!view || demoMode) return;
    if (inspectorTab === "graph") void loadGraph(view.run_dir);
    if (inspectorTab === "files") void loadArtifacts(view.run_dir);
    if (inspectorTab === "diff" && (view.attempts?.length ?? 0) > 0) {
      void loadDiff(view.run_dir, selectedAttempt, diffAgainst);
    }
    if (inspectorTab === "logs" && (view.attempts?.length ?? 0) > 0) {
      void loadLog(view.run_dir, selectedAttempt, logStream, false, 0);
    }
  }, [demoMode, view?.run_dir, view?.updated_at, inspectorTab, selectedAttempt, diffAgainst, logStream, loadGraph, loadArtifacts, loadDiff, loadLog]);

  const handleRefreshInspector = () => {
    if (!view || demoMode) {
      showToast("演示模式下已加载示例数据");
      return;
    }
    if (inspectorTab === "graph") void loadGraph(view.run_dir);
    if (inspectorTab === "diff") void loadDiff(view.run_dir, selectedAttempt, diffAgainst);
    if (inspectorTab === "files") void loadArtifacts(view.run_dir);
    if (inspectorTab === "logs") void loadLog(view.run_dir, selectedAttempt, logStream, false, 0);
  };

  const handleSelectCommit = (node: GitGraphNode) => {
    setSelectedCommitSHA(node.sha);
    if (node.attempt) {
      setSelectedAttempt(node.attempt);
      setInspectorTab("diff");
    }
  };

  const handlePickRunDir = async () => {
    const res = await workbenchApi.pickDirectory("打开已有运行目录");
    if (res.path) await openRunDir(res.path);
  };

  const handleForgetRun = async (runDir: string) => {
    const res = await workbenchApi.forgetRun(runDir);
    if (res.error) {
      setBannerError(res.error);
      return;
    }
    showToast("已从列表移出（磁盘文件未删除）");
    void refreshRuns();
  };

  const handleSaveSettings = async (req: UpdateSettingsRequest) => {
    const res = await workbenchApi.updateSettings(req);
    if (res.error) {
      setBannerError(res.error);
      return;
    }
    if (res.settings) setSettings(res.settings);
    showToast("已保存工作台设置");
    void refreshRuns();
  };

  const handleSaveDefaultRoles = async (roles: RoleBindings) => {
    setAgentsBusy(true);
    try {
      const res = await workbenchApi.updateDefaultRoles(roles);
      if (res.error) {
        setBannerError(res.error);
        return;
      }
      if (res.result) {
        setAgents(res.result.agents ?? []);
        setDefaultRoles(res.result.default_roles);
        showToast("已保存默认角色绑定");
      }
    } finally {
      setAgentsBusy(false);
    }
  };

  const handleSaveCustomAgent = async (profile: AgentProfile): Promise<boolean> => {
    setAgentsBusy(true);
    try {
      const res = await workbenchApi.saveCustomAgent(profile);
      if (res.error) {
        setBannerError(res.error);
        return false;
      }
      if (res.result) {
        setAgents(res.result.agents ?? []);
        showToast(`已保存 Agent：${profile.id}`);
      }
      return true;
    } finally {
      setAgentsBusy(false);
    }
  };

  const handleDeleteCustomAgent = async (id: string) => {
    setAgentsBusy(true);
    try {
      const res = await workbenchApi.deleteCustomAgent(id);
      if (res.error) {
        setBannerError(res.error);
        return;
      }
      if (res.result) {
        setAgents(res.result.agents ?? []);
        showToast(`已删除 Agent：${id}`);
      }
    } finally {
      setAgentsBusy(false);
    }
  };

  const handleOpenTerminal = async (target: "worktree" | "repo") => {
    if (!view) return;
    const res = await workbenchApi.openWorktreeTerminal({ run_dir: view.run_dir, target });
    if (res.error) {
      setBannerError(res.error);
      return;
    }
    showToast(`已在外部终端打开：${res.launch?.launcher ?? ""}`);
  };

  const handleRunPlan = async () => {
    if (!view) return;
    setBannerError(null);
    setStepRunning(true);
    setRunningLabel("正在生成实现方案…");
    try {
      const res = await workbenchApi.runPlan({
        run_dir: view.run_dir,
        override_planner: overridePlanner || undefined
      });
      if (res.error) setBannerError(res.error);
      if (res.view) await applyView(res.view);
    } finally {
      setStepRunning(false);
      setLiveProgress(null);
    }
  };

  const handleConfirmPlan = async () => {
    if (!view) return;
    setBusyAction(true);
    try {
      const res = await workbenchApi.confirmPlan({ run_dir: view.run_dir });
      if (res.error) {
        setBannerError(res.error);
        return;
      }
      if (res.view) {
        await applyView(res.view);
        showToast("方案已确认并交接给实现阶段");
      }
    } finally {
      setBusyAction(false);
    }
  };

  const handleExecuteStep = async () => {
    if (!view) return;
    setBannerError(null);
    setStepRunning(true);
    setRunningLabel("正在隔离工作树执行实现与验收…");
    try {
      const res = await workbenchApi.executeStep({
        run_dir: view.run_dir,
        override_builder: overrideBuilder || undefined,
        override_reviewer: overrideReviewer || undefined,
        skip_reviewer: skipReviewer
      });
      if (res.error) setBannerError(res.error);
      if (res.view) await applyView(res.view);
    } finally {
      setStepRunning(false);
      setLiveProgress(null);
    }
  };

  const handleConfirmDelivery = async () => {
    if (!view?.candidate) return;
    setBusyAction(true);
    try {
      const res = await workbenchApi.confirmDelivery(view.run_dir, view.candidate);
      if (res.error) {
        setBannerError(res.error);
        return;
      }
      if (res.view) {
        await applyView(res.view);
        showToast("已确认交付本地证据（未自动合并）");
      }
    } finally {
      setBusyAction(false);
    }
  };

  const handleSubmitReturn = async () => {
    if (!view || !returnModal || !returnReason.trim()) return;
    setBusyAction(true);
    try {
      if (returnModal === "plan") {
        const res = await workbenchApi.returnPlan({
          run_dir: view.run_dir,
          reason: returnReason.trim()
        });
        if (res.error) {
          setBannerError(res.error);
          return;
        }
        if (res.view) await applyView(res.view);
      } else {
        const res = await workbenchApi.returnCandidate({
          run_dir: view.run_dir,
          candidate: view.candidate,
          reason: returnReason.trim(),
          stop_after: returnStopAfter
        });
        if (res.error) {
          setBannerError(res.error);
          return;
        }
        if (res.view) await applyView(res.view);
      }
      setReturnModal(null);
      setReturnReason("");
      setReturnStopAfter(false);
    } finally {
      setBusyAction(false);
    }
  };

  const handleUnlock = async () => {
    if (!view) return;
    const res = await workbenchApi.unlock({ run_dir: view.run_dir });
    if (res.error) {
      setBannerError(res.error);
      return;
    }
    if (res.unlock?.view) {
      await applyView(res.unlock.view);
      showToast("已清理残留写锁");
    }
  };

  const handleSendDialogue = async (role: Role, message: string): Promise<boolean> => {
    if (!view) return false;
    if (demoMode) {
      setDialogueMessages((prev) => [
        ...prev,
        { id: `u-${Date.now()}`, sender: "user", role, kind: "chat", content: message, created_at: new Date().toISOString() },
        { id: `a-${Date.now()}`, sender: "agent", role, profile_id: role === "planner" ? "claude-cli" : "codex-cli", kind: "chat", content: "（演示回复）当前方案已按逐级 Lstat 隔离符号链接风险，如需正式修改请接入真实运行目录。", created_at: new Date().toISOString() }
      ]);
      return true;
    }
    setBannerError(null);
    const res = await workbenchApi.sendRoleMessage({
      run_dir: view.run_dir,
      role,
      message,
      override_profile:
        role === "planner"
          ? overridePlanner || undefined
          : overrideReviewer || undefined
    });
    if (res.error) {
      setBannerError(res.error);
      return false;
    }
    if (res.result) {
      setDialogueMessages(res.result.messages ?? []);
    }
    return true;
  };

  const copyText = (text: string, label: string) => {
    void navigator.clipboard?.writeText(text);
    showToast(label);
  };

  const showRight = activeView === "run" && !rightCollapsed && !!view;
  const availableCount = agents.filter((a) => a.available).length;

  return (
    <div className="app-root">
      <div className="backdrop" />

      {demoMode && (
        <div className="demo-banner">
          <span>内置演示模式 · 仅预览完整交互与视觉效果，不会读写你的仓库</span>
          <button className="btn sm" type="button" onClick={exitDemo}>
            退出演示
          </button>
        </div>
      )}

      {bannerError && (
        <div className="error-banner">
          <span className="error-banner-left">
            <AlertCircle size={14} />
            <span>
              <strong>{bannerError.message}</strong>
              {bannerError.detail ? ` — ${bannerError.detail}` : ""}
            </span>
          </span>
          <button
            className="icon-btn"
            type="button"
            onClick={() => setBannerError(null)}
            title="关闭提示"
          >
            <X size={14} />
          </button>
        </div>
      )}

      <div className="shell">
        <Group orientation="horizontal" className="shell-group">
          {!leftCollapsed && (
            <>
              <Panel id="left" defaultSize="18%" minSize="188px" maxSize="360px">
                <Sidebar
                  projects={projects}
                  activeRunDir={view?.run_dir ?? ""}
                  activeView={activeView}
                  availableAgentCount={availableCount}
                  totalAgentCount={agents.length}
                  defaultRunsDir={settings?.effective_default_runs_dir ?? ""}
                  loadingRuns={loadingRuns}
                  onCollapse={() => setLeftCollapsed(true)}
                  onNewRun={() => setShowNewModal(true)}
                  onOpenAgents={() => {
                    setActiveView("agents");
                    setRightMaximized(false);
                  }}
                  onOpenDirPicker={() => void handlePickRunDir()}
                  onSelectRun={(dir) => void openRunDir(dir)}
                  onForgetRun={(dir) => void handleForgetRun(dir)}
                  onRefreshRuns={() => void refreshRuns()}
                  onOpenSettings={() => setShowSettings(true)}
                />
              </Panel>
              <Separator className="panel-sep" />
            </>
          )}

          {!(showRight && rightMaximized) && (
            <Panel id="center" minSize="340px">
              {activeView === "agents" ? (
                <AgentsView
                  agents={agents}
                  defaultRoles={defaultRoles}
                  configPath={agentConfigPath}
                  leftCollapsed={leftCollapsed}
                  busy={agentsBusy}
                  onExpandLeft={() => setLeftCollapsed(false)}
                  onBackToRun={() => setActiveView("run")}
                  onRefresh={() => void refreshAgents()}
                  onSaveRoles={handleSaveDefaultRoles}
                  onSaveCustomAgent={handleSaveCustomAgent}
                  onDeleteCustomAgent={handleDeleteCustomAgent}
                />
              ) : (
                <RunWorkspace
                  view={view}
                  agents={agents}
                  leftCollapsed={leftCollapsed}
                  rightCollapsed={rightCollapsed}
                  terminalCaps={terminalCaps}
                  streamEvents={streamEvents}
                  dialogueMessages={dialogueMessages}
                  planMarkdown={planMarkdown}
                  stepRunning={stepRunning}
                  runningLabel={runningLabel}
                  liveProgress={liveProgress}
                  busyAction={busyAction}
                  overridePlanner={overridePlanner}
                  overrideBuilder={overrideBuilder}
                  overrideReviewer={overrideReviewer}
                  skipReviewer={skipReviewer}
                  onExpandLeft={() => setLeftCollapsed(false)}
                  onToggleRight={() => {
                    setRightCollapsed((c) => !c);
                    setRightMaximized(false);
                  }}
                  onOpenNewRun={() => setShowNewModal(true)}
                  onEnterDemo={() => enterDemo("graph")}
                  onOpenAgents={() => setActiveView("agents")}
                  onOpenTerminal={(target) =>
                    demoMode
                      ? showToast(`演示：将在系统终端打开 ${target}`)
                      : void handleOpenTerminal(target)
                  }
                  onUnlock={() => void handleUnlock()}
                  onJumpTab={(t) => {
                    setInspectorTab(t);
                    setRightCollapsed(false);
                  }}
                  onChangeOverridePlanner={setOverridePlanner}
                  onChangeOverrideBuilder={setOverrideBuilder}
                  onChangeOverrideReviewer={setOverrideReviewer}
                  onChangeSkipReviewer={setSkipReviewer}
                  onRunPlan={() => void handleRunPlan()}
                  onConfirmPlan={() => void handleConfirmPlan()}
                  onOpenReturnModal={(kind) => setReturnModal(kind)}
                  onExecuteStep={() => void handleExecuteStep()}
                  onCancelStep={() => void (view && workbenchApi.cancelStep(view.run_dir))}
                  onConfirmDelivery={() => void handleConfirmDelivery()}
                  onSendDialogue={handleSendDialogue}
                  onCopyText={copyText}
                />
              )}
            </Panel>
          )}

          {showRight && (
            <>
              {!rightMaximized && <Separator className="panel-sep" />}
              <Panel id="right" defaultSize={rightMaximized ? "100%" : "36%"} minSize="300px">
                <RightInspector
                  tab={inspectorTab}
                  maximized={rightMaximized}
                  runDir={view.run_dir}
                  attempts={view.attempts ?? []}
                  selectedAttempt={selectedAttempt}
                  graph={graph}
                  graphLoading={graphLoading}
                  graphError={graphError}
                  selectedCommitSHA={selectedCommitSHA}
                  diffAgainst={diffAgainst}
                  diff={diff}
                  diffLoading={diffLoading}
                  diffError={diffError}
                  artifacts={artifacts}
                  artifactsLoading={artifactsLoading}
                  demoEntries={demoMode ? DEMO_FILE_ENTRIES : undefined}
                  demoFiles={demoMode ? DEMO_FILES : undefined}
                  logStream={logStream}
                  logContent={logContent}
                  logMeta={logMeta}
                  logFilter={logFilter}
                  logLoading={logLoading}
                  onChangeTab={setInspectorTab}
                  onToggleMaximize={() => setRightMaximized((m) => !m)}
                  onClose={() => {
                    setRightCollapsed(true);
                    setRightMaximized(false);
                  }}
                  onRefresh={handleRefreshInspector}
                  onSelectCommit={handleSelectCommit}
                  onChangeAttempt={setSelectedAttempt}
                  onChangeDiffAgainst={setDiffAgainst}
                  onChangeLogStream={setLogStream}
                  onChangeLogFilter={setLogFilter}
                  onLoadMoreLog={() =>
                    view &&
                    logMeta &&
                    void loadLog(view.run_dir, selectedAttempt, logStream, true, logMeta.next)
                  }
                />
              </Panel>
            </>
          )}
        </Group>
      </div>

      {showNewModal && (
        <NewRunModal
          onClose={() => setShowNewModal(false)}
          demoAgents={agents.length > 0 ? agents : DEMO_AGENTS}
          onCreated={(created) => {
            setShowNewModal(false);
            setDemoMode(false);
            void applyView(created);
            void refreshRuns();
          }}
        />
      )}

      {showSettings && (
        <SettingsModal
          settings={settings}
          onClose={() => setShowSettings(false)}
          onSave={handleSaveSettings}
        />
      )}

      {returnModal && (
        <div
          className="modal-mask"
          onMouseDown={(e) => {
            if (e.target === e.currentTarget) setReturnModal(null);
          }}
        >
          <div className="modal" role="dialog" aria-modal="true">
            <div className="modal-head">
              <h3>{returnModal === "plan" ? "打回当前方案" : "退回当前候选"}</h3>
              <button className="icon-btn" type="button" onClick={() => setReturnModal(null)}>
                <X size={16} />
              </button>
            </div>
            <div className="field">
              <label>修改意见（将传递给下一轮执行角色）</label>
              <textarea
                className="modal-textarea"
                rows={4}
                value={returnReason}
                onChange={(e) => setReturnReason(e.target.value)}
                placeholder="请说明具体需要补充或修复的地方…"
              />
            </div>
            {returnModal === "candidate" && (
              <label className="inline-check" style={{ marginTop: 10 }}>
                <input
                  type="checkbox"
                  checked={returnStopAfter}
                  onChange={(e) => setReturnStopAfter(e.target.checked)}
                />
                <span>退回后直接停止本轮运行</span>
              </label>
            )}
            <div className="modal-foot">
              <button className="btn" type="button" onClick={() => setReturnModal(null)}>
                取消
              </button>
              <button
                className="btn primary"
                type="button"
                disabled={!returnReason.trim() || busyAction}
                onClick={() => void handleSubmitReturn()}
              >
                确认提交
              </button>
            </div>
          </div>
        </div>
      )}

      {toast && <div className="toast">{toast}</div>}
    </div>
  );
}
