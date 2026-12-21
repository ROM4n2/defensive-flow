import { useCallback, useEffect, useState } from "react";
import { Group, Panel, Separator } from "react-resizable-panels";
import { toast as sonnerToast } from "sonner";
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
import { AppOverlays } from "./components/AppOverlays";
import { CoordinatorChat } from "./components/CoordinatorChat";
import { ProjectHome } from "./components/ProjectHome";
import { RightInspector, type InspectorTab } from "./components/RightInspector";
import { RunWorkspace } from "./components/RunWorkspace";
import { Sidebar } from "./components/Sidebar";
import { TopBanners } from "./components/TopBanners";
import type { LogStream } from "./components/TestOutputTab";
import { commitDetailToDiffView, confluenceCardToDiffView, dispatchWorkbenchCommand, workerCardToDiffView } from "./commands";
import { appendCoalescedStreamEvent } from "./streamCoalesce";
import { useAgentsState } from "./useAgentsState";
import { useCoordinatorSession } from "./useCoordinatorSession";
import { useWorkingTreeDiff } from "./useWorkingTreeDiff";
import type { DiffSourceMode } from "./components/DiffViewerTab";
import type {
  AppError,
  CommitDetail,
  ConfirmPlanRequest,
  DialogueMessage,
  DiffView,
  ExtensionCatalog,
  GitGraphNode,
  GitGraphView,
  LogChunk,
  ProgressEvent,
  ProjectGroup,
  ProjectInfo,
  Role,
  RunArtifactsResult,
  RunView,
  StreamEvent,
  TerminalCapabilities,
  UpdateDraftRequest,
  UpdateSettingsRequest,
  WorkbenchSettings
} from "./types";

export default function App() {
  const [activeView, setActiveView] = useState<"run" | "agents">("run");
  const [openFileRequest, setOpenFileRequest] = useState<{ path: string; nonce: number } | null>(null);
  const [demoMode, setDemoMode] = useState(false);
  const [leftCollapsed, setLeftCollapsed] = useState(false);
  const [rightCollapsed, setRightCollapsed] = useState(false);
  const [rightMaximized, setRightMaximized] = useState(false);
  const [inspectorTab, setInspectorTab] = useState<InspectorTab>("graph");

  const [projects, setProjects] = useState<ProjectGroup[]>([]);
  const [selectedRepo, setSelectedRepo] = useState("");
  const [selectedProjectInfo, setSelectedProjectInfo] = useState<ProjectInfo | null>(null);
  const [extensions, setExtensions] = useState<ExtensionCatalog | null>(null);
  const [showCommandPalette, setShowCommandPalette] = useState(false);
  const [draftBusy, setDraftBusy] = useState(false);
  const [settings, setSettings] = useState<WorkbenchSettings | null>(null);
  const [loadingRuns, setLoadingRuns] = useState(false);

  const [bannerError, setBannerError] = useState<AppError | null>(null);
  const showToast = useCallback((msg: string) => {
    sonnerToast(msg);
  }, []);

  const {
    agents, setAgents, defaultRoles, agentConfigPath, agentsBusy,
    refreshAgents, handleSaveDefaultRoles, handleSaveCustomAgent, handleDeleteCustomAgent
  } = useAgentsState(setBannerError, showToast);

  const coord = useCoordinatorSession(setBannerError, showToast);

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
  const [diffSourceMode, setDiffSourceMode] = useState<DiffSourceMode>("working");
  const [wtRefreshNonce, setWtRefreshNonce] = useState(0);
  const [laneCtx, setLaneCtx] = useState<{ lane: string; workDir: string; label: string }>({ lane: "main", workDir: "", label: "主仓库" });
  const handleRepoMutation = useCallback(() => { if (!view && selectedRepo) void loadRepoGraph(selectedRepo); }, [view, selectedRepo]);
  const handleSyncTributaryDiff = useCallback((card: Parameters<typeof workerCardToDiffView>[0]) => { setDiff(workerCardToDiffView(card, coord.activeSession?.session.repo ?? "")); setDiffError(""); }, [coord.activeSession?.session.repo]);
  const handleCompareCommits = useCallback(async (fromSHA: string, toSHA: string) => {
    const targetRepo = view?.repo || selectedRepo; if (!targetRepo || !fromSHA || !toSHA) return;
    setDiffLoading(true); setDiffError("");
    try { const r = await workbenchApi.readRepoDiff({ repo: targetRepo, from_sha: fromSHA, to_sha: toSHA }); if (r.error) setDiffError(r.error.message || "对比提交失败"); else if (r.diff) setDiff(r.diff); } finally { setDiffLoading(false); }
  }, [view?.repo, selectedRepo]);
  const wt = useWorkingTreeDiff(laneCtx.workDir || view?.repo || selectedRepo, !demoMode, wtRefreshNonce + (coord.activeSession?.session.updated_at ? coord.activeSession.messages.length : 0), handleRepoMutation);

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
      if (next.repo) setSelectedRepo(next.repo);
      setActiveView("run");
      await loadRunSideData(next);
    },
    [loadRunSideData]
  );

  const loadRepoGraph = useCallback(async (repo: string) => {
    setGraphLoading(true);
    setGraphError("");
    try {
      const res = await workbenchApi.readRepoGitGraph(repo, 80);
      if (res.error) {
        setGraphError(res.error.message);
        return;
      }
      if (res.graph) setGraph(res.graph);
    } finally {
      setGraphLoading(false);
    }
  }, []);

  const selectProject = useCallback(
    async (repo: string) => {
      setBannerError(null);
      setView(null);
      coord.clearActiveSession();
      setSelectedRepo(repo);
      setActiveView("run");
      setDiff(null);
      setArtifacts(null);
      setLogContent("");
      setLogMeta(null);
      if (inspectorTab === "diff" || inspectorTab === "logs") {
        setInspectorTab("graph");
      }
      const [infoRes] = await Promise.all([
        workbenchApi.inspectProject(repo),
        loadRepoGraph(repo)
      ]);
      if (infoRes.project) {
        setSelectedProjectInfo(infoRes.project);
      } else if (infoRes.error) {
        setSelectedProjectInfo(null);
        setBannerError(infoRes.error);
      }
    },
    [inspectorTab, loadRepoGraph]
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
    setDemoMode(false); setView(null); setGraph(null); setDiff(null); setArtifacts(null);
    setStreamEvents([]); setDialogueMessages([]); setLogContent(""); setLogMeta(null); setPlanMarkdown("");
    void refreshRuns(); void refreshAgents();
  }, [refreshRuns, refreshAgents]);

  // 初始化加载（支持 ?preview= 仅用于本地预览截图检查）
  useEffect(() => {
    const preview = typeof window !== "undefined" ? new URLSearchParams(window.location.search).get("preview") : null;
    if (preview === "demo") return enterDemo("graph");
    if (preview === "demo-diff") return enterDemo("diff");
    if (preview === "demo-files") return enterDemo("files");
    if (preview === "new") { setAgents(DEMO_AGENTS); setShowNewModal(true); return; }
    if (preview === "agents") { setAgents(DEMO_AGENTS); setActiveView("agents"); return; }
    void refreshRuns();
    void refreshAgents();
    void coord.refreshSessions();
    void workbenchApi.getTerminalCapabilities().then((res) => {
      if (res.capabilities) setTerminalCaps(res.capabilities);
    });
    void workbenchApi.listExtensions().then((res) => {
      if (res.catalog) setExtensions(res.catalog);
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
      setStreamEvents((prev) => appendCoalescedStreamEvent(prev, ev, 240));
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

  const handleRefreshInspector = async () => {
    if (demoMode) { showToast("演示模式下已加载示例数据"); return; }
    const tid = sonnerToast.loading("正在刷新右侧面板…");
    try {
      const tasks: Array<Promise<unknown>> = [wt.refreshWorkingTree()];
      if (!view && selectedRepo) {
        tasks.push(loadRepoGraph(selectedRepo), workbenchApi.inspectProject(selectedRepo).then((r) => { if (r.project) setSelectedProjectInfo(r.project); }));
      } else if (view) {
        if (inspectorTab === "graph") tasks.push(loadGraph(view.run_dir));
        if (inspectorTab === "diff") tasks.push(loadDiff(view.run_dir, selectedAttempt, diffAgainst));
        if (inspectorTab === "files") tasks.push(loadArtifacts(view.run_dir));
        if (inspectorTab === "logs") tasks.push(loadLog(view.run_dir, selectedAttempt, logStream, false, 0));
      }
      await Promise.all(tasks);
      sonnerToast.success("右侧面板已刷新", { id: tid });
    } catch { sonnerToast.error("刷新失败，请稍后重试", { id: tid }); }
  };

  const handleAddProject = async () => {
    const picked = await workbenchApi.pickDirectory("选择本地 Git 项目文件夹");
    if (picked.error) {
      setBannerError(picked.error);
      return;
    }
    if (!picked.path) return;
    const res = await workbenchApi.addProject(picked.path);
    if (res.error) {
      setBannerError(res.error);
      return;
    }
    if (res.project) {
      await refreshRuns();
      await selectProject(res.project.repo);
      showToast(`已添加项目：${res.project.name}`);
    }
  };

  const handleRemoveProject = async (repo: string) => {
    const res = await workbenchApi.removeProject(repo);
    if (res.error) {
      setBannerError(res.error);
      return;
    }
    if (selectedRepo.toLowerCase() === repo.toLowerCase()) {
      setSelectedRepo("");
      setSelectedProjectInfo(null);
      if (view?.repo?.toLowerCase() === repo.toLowerCase()) setView(null);
    }
    showToast("已移出项目（磁盘文件未删除）");
    void refreshRuns();
  };

  const handleSaveDraft = async (req: UpdateDraftRequest) => {
    setBusyAction(true);
    try {
      const res = await workbenchApi.updateDraft(req);
      if (res.error) {
        setBannerError(res.error);
        return;
      }
      if (res.view) {
        await applyView(res.view);
        showToast("已暂存草稿");
      }
    } finally {
      setBusyAction(false);
    }
  };

  const handleExportDiag = async () => {
    const res = await workbenchApi.exportDiagLog("");
    if (res.error) {
      setBannerError(res.error);
      return;
    }
    if (res.export) {
      showToast(`已导出诊断日志：${res.export.export_path}`);
    }
  };

  const handleOpenSession = async (sessionId: string) => {
    setView(null); setActiveView("run"); setLaneCtx({ lane: "main", workDir: "", label: "主仓库" });
    const sess = await coord.openSession(sessionId);
    if (sess) { setSelectedRepo(sess.session.repo); void loadRepoGraph(sess.session.repo); }
  };

  const handleStartSession = async (repo: string, openingMsg = "") => {
    if (!repo) return;
    setDraftBusy(true); setView(null); setActiveView("run"); setSelectedRepo(repo); setLaneCtx({ lane: "main", workDir: "", label: "主仓库" });
    try {
      const created = await coord.startSessionInProject(repo, openingMsg, overridePlanner || undefined);
      if (created) void loadRepoGraph(repo);
    } finally { setDraftBusy(false); }
  };

  const handleCommand = (commandId: string) => {
    dispatchWorkbenchCommand(commandId, {
      addProject: () => void handleAddProject(),
      newDraftInSelectedProject: () => {
        if (selectedRepo) void handleStartSession(selectedRepo, "");
      },
      openAdvancedNewModal: () => setShowNewModal(true),
      pickRunDir: () => void handlePickRunDir(),
      openAgentsView: () => {
        setActiveView("agents");
        setRightMaximized(false);
      },
      openSettings: () => setShowSettings(true),
      exportDiag: () => void handleExportDiag(),
      openRepoTerminal: () => void handleOpenTerminal("repo"),
      openWorktreeTerminal: () => void handleOpenTerminal("worktree"),
      toggleLeft: () => setLeftCollapsed((c) => !c),
      toggleRight: () => {
        setRightCollapsed((c) => !c);
        setRightMaximized(false);
      }
    });
  };

  const handleSelectCommit = (node: GitGraphNode) => {
    setSelectedCommitSHA(node.sha);
  };

  const handlePickRunDir = async () => {
    const res = await workbenchApi.pickDirectory("打开已有运行目录");
    if (res.path) await openRunDir(res.path);
  };

  const handleForgetRun = async (runDir: string) => {
    const res = await workbenchApi.deleteRun(runDir, true);
    if (res.error) {
      setBannerError(res.error);
      return;
    }
    if (view?.run_dir.toLowerCase() === runDir.toLowerCase()) {
      setView(null);
    }
    showToast("已删除任务");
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

  const handleOpenTerminal = async (target: "worktree" | "repo") => {
    const res = view
      ? await workbenchApi.openWorktreeTerminal({ run_dir: view.run_dir, target })
      : selectedRepo
        ? await workbenchApi.openWorktreeTerminal({ repo: selectedRepo, target: "repo" })
        : {};
    if (res.error) {
      setBannerError(res.error);
      return;
    }
    if (res.launch) showToast(`已在外部终端打开：${res.launch.launcher ?? ""}`);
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

  const handleConfirmPlan = async (overrides?: Partial<ConfirmPlanRequest>) => {
    if (!view) return;
    setBusyAction(true);
    try {
      const res = await workbenchApi.confirmPlan({ run_dir: view.run_dir, ...overrides });
      if (res.error) {
        setBannerError(res.error);
        return;
      }
      if (res.view) {
        await applyView(res.view);
        showToast("契约已冻结，方案已交接给实现阶段");
        void refreshRuns();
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

  const showRight =
    activeView === "run" && !rightCollapsed && (!!view || !!coord.activeSession || !!selectedRepo);
  const availableCount = agents.filter((a) => a.available).length;
  const activeProjectGroup =
    projects.find((p) => p.repo.toLowerCase() === selectedRepo.toLowerCase()) ?? null;
  const selectedRepoSessions = coord.sessions.filter(
    (s) => s.repo.toLowerCase() === selectedRepo.toLowerCase()
  );

  return (
    <div className="app-root">
      <div className="backdrop" />

      <TopBanners
        demoMode={demoMode}
        bannerError={bannerError}
        onExitDemo={exitDemo}
        onDismissError={() => setBannerError(null)}
      />

      <div className="shell">
        <Group orientation="horizontal" className="shell-group">
          {!leftCollapsed && (
            <>
              <Panel id="left" defaultSize="18%" minSize="188px" maxSize="360px">
                <Sidebar
                  projects={projects}
                  sessions={coord.sessions}
                  activeSessionId={coord.activeSession?.session.id ?? ""}
                  selectedRepo={selectedRepo}
                  activeRunDir={view?.run_dir ?? ""}
                  activeView={activeView}
                  availableAgentCount={availableCount}
                  totalAgentCount={agents.length}
                  defaultRunsDir={settings?.effective_default_runs_dir ?? ""}
                  loadingRuns={loadingRuns}
                  onCollapse={() => setLeftCollapsed(true)}
                  onAddProject={() => void handleAddProject()}
                  onSelectProject={(repo) => void selectProject(repo)}
                  onRemoveProject={(repo) => void handleRemoveProject(repo)}
                  onNewSessionInProject={(repo) => void handleStartSession(repo, "")}
                  onSelectSession={(id) => void handleOpenSession(id)}
                  onDeleteSession={(id) => void coord.deleteSession(id)}
                  onOpenCommandPalette={() => setShowCommandPalette(true)}
                  onOpenAgents={() => {
                    setActiveView("agents");
                    setRightMaximized(false);
                  }}
                  onSelectRun={(dir) => {
                    coord.clearActiveSession();
                    void openRunDir(dir);
                  }}
                  onForgetRun={(dir) => void handleForgetRun(dir)}
                  onRefreshRuns={() => {
                    void refreshRuns();
                    void coord.refreshSessions();
                  }}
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
              ) : coord.activeSession ? (
                <CoordinatorChat
                  sessionView={coord.activeSession}
                  agents={agents}
                  streamingTurn={coord.streamingTurn}
                  streamingByLane={coord.streamingByLane}
                  optimisticUserText={coord.optimisticUserText}
                  sending={coord.sessionSending}
                  leftCollapsed={leftCollapsed}
                  rightCollapsed={rightCollapsed}
                  onExpandLeft={() => setLeftCollapsed(false)}
                  onToggleRight={() => { setRightCollapsed((c) => !c); setRightMaximized(false); }}
                  onOpenTerminal={() => void handleOpenTerminal("repo")}
                  onOpenWorktreeTerminal={async (dir) => {
                    const tid = sonnerToast.loading("正在打开隔离 Worktree 终端…");
                    const res = await workbenchApi.openWorktreeTerminal({ repo: dir, target: "repo" });
                    if (res.error) { sonnerToast.error(res.error.message || "打开终端失败", { id: tid }); return false; }
                    sonnerToast.success("已在系统终端打开 Worktree", { id: tid });
                    return true;
                  }}
                  onSendMessage={(msg, ov) => coord.sendMessage(coord.activeSession!.session.id, msg, ov)}
                  onRunVerify={() => coord.runSessionVerify(coord.activeSession!.session.id)}
                  onInspectWorkerDiff={(card) => { setDiff(workerCardToDiffView(card, coord.activeSession?.session.repo ?? "")); setDiffError(""); setDiffSourceMode("compare"); setInspectorTab("diff"); setRightCollapsed(false); }}
                  onInspectConfluenceDiff={(card) => { setDiff(confluenceCardToDiffView(card, coord.activeSession?.session.repo ?? "")); setDiffError(""); setDiffSourceMode("compare"); setInspectorTab("diff"); setRightCollapsed(false); }}
                  onSyncTributaryDiff={handleSyncTributaryDiff}
                  onLaneContextChange={setLaneCtx}
                  onOpenWorkingTreeDiff={() => { setWtRefreshNonce((n) => n + 1); setDiffSourceMode("working"); setInspectorTab("diff"); setRightCollapsed(false); }}
                  onCopyText={copyText}
                  onCancelTurn={() => void coord.cancelTurn()}
                  onMainViewUpdate={coord.setActiveSessionView}
                  onRefreshSessions={() => void coord.refreshSessions()}
                  onError={setBannerError}
                />
              ) : !view && selectedRepo ? (
                <ProjectHome
                  repo={selectedRepo}
                  projectInfo={selectedProjectInfo}
                  projectGroup={activeProjectGroup}
                  sessions={selectedRepoSessions}
                  defaultRoles={defaultRoles}
                  leftCollapsed={leftCollapsed}
                  rightCollapsed={rightCollapsed}
                  busy={draftBusy || stepRunning || coord.sessionSending}
                  onExpandLeft={() => setLeftCollapsed(false)}
                  onToggleRight={() => {
                    setRightCollapsed((c) => !c);
                    setRightMaximized(false);
                  }}
                  onOpenTerminal={() => void handleOpenTerminal("repo")}
                  onStartDraftTask={(brief) => void handleStartSession(selectedRepo, brief)}
                  onSelectSession={(id) => void handleOpenSession(id)}
                  onSelectRun={(dir) => {
                    coord.clearActiveSession();
                    void openRunDir(dir);
                  }}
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
                  onAddProject={() => void handleAddProject()}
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
                  onSaveDraft={handleSaveDraft}
                  onConfirmPlan={(ov) => void handleConfirmPlan(ov)}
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
                  runDir={view?.run_dir ?? ""}
                  repo={view?.repo || selectedRepo}
                  panels={extensions?.panels}
                  attempts={view?.attempts ?? []}
                  selectedAttempt={selectedAttempt}
                  graph={graph}
                  graphLoading={graphLoading}
                  graphError={graphError}
                  selectedCommitSHA={selectedCommitSHA}
                  diffAgainst={diffAgainst}
                  diff={diff} diffLoading={diffLoading} diffError={diffError}
                  diffSourceMode={diffSourceMode} onChangeDiffSourceMode={setDiffSourceMode}
                  wtDiff={wt.wtDiff} wtLoading={wt.wtLoading} wtError={wt.wtError} wtScopeLabel={laneCtx.label} lastRefreshedAt={wt.lastRefreshedAt}
                  discardingPath={wt.discardingPath} onDiscardWorkingTreeFile={(p) => void wt.discardFile(p)}
                  tributaries={coord.activeSession?.tributaries} onCompareCommits={(f, t) => void handleCompareCommits(f, t)}
                  artifacts={artifacts}
                  artifactsLoading={artifactsLoading}
                  openFileRequest={openFileRequest}
                  demoEntries={demoMode ? DEMO_FILE_ENTRIES : undefined}
                  demoFiles={demoMode ? DEMO_FILES : undefined}
                  logStream={logStream}
                  logContent={logContent}
                  logMeta={logMeta}
                  logFilter={logFilter}
                  logLoading={logLoading}
                  onChangeTab={(t) => { setInspectorTab(t); if (t === "diff") setWtRefreshNonce((n) => n + 1); if (t === "graph" && !view && selectedRepo) void loadRepoGraph(selectedRepo); }}
                  onToggleMaximize={() => setRightMaximized((m) => !m)}
                  onClose={() => { setRightCollapsed(true); setRightMaximized(false); }}
                  onRefresh={handleRefreshInspector}
                  onSelectCommit={handleSelectCommit}
                  onOpenCommitInDiff={(detail: CommitDetail) => {
                    setDiff(commitDetailToDiffView(detail, view?.run_dir ?? ""));
                    setDiffError(""); setDiffSourceMode("compare"); setInspectorTab("diff"); setRightCollapsed(false);
                  }}
                  onOpenRepoFile={(filePath: string) => {
                    setOpenFileRequest({ path: filePath, nonce: Date.now() });
                    setInspectorTab("files"); setRightCollapsed(false);
                  }}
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

      <AppOverlays
        showNewModal={showNewModal}
        onCloseNewModal={() => setShowNewModal(false)}
        agents={agents}
        onCreatedRun={(created) => {
          setShowNewModal(false);
          setDemoMode(false);
          void applyView(created);
          void refreshRuns();
        }}
        showSettings={showSettings}
        settings={settings}
        onCloseSettings={() => setShowSettings(false)}
        onSaveSettings={handleSaveSettings}
        returnModal={returnModal}
        returnReason={returnReason}
        returnStopAfter={returnStopAfter}
        busyAction={busyAction}
        onChangeReturnReason={setReturnReason}
        onChangeReturnStopAfter={setReturnStopAfter}
        onCloseReturnModal={() => setReturnModal(null)}
        onSubmitReturn={() => void handleSubmitReturn()}
        showCommandPalette={showCommandPalette}
        onChangeCommandPalette={setShowCommandPalette}
        extensions={extensions}
        projects={projects}
        hasProject={Boolean(selectedRepo || view?.repo)}
        hasRun={Boolean(view)}
        onRunCommand={handleCommand}
        onSelectProject={(repo) => void selectProject(repo)}
        toast=""
      />
    </div>
  );
}
