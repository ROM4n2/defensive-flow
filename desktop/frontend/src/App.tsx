import { useCallback, useEffect, useState } from "react";
import { Group, Panel, Separator } from "react-resizable-panels";
import { toast as sonnerToast } from "sonner";
import { workbenchApi } from "./api";
import { dispatchWorkbenchCommand } from "./commands";
import { AgentsView } from "./components/AgentsView";
import { AppOverlays } from "./components/AppOverlays";
import { CoordinatorChat } from "./components/CoordinatorChat";
import { ProjectHome } from "./components/ProjectHome";
import { RightInspector, type InspectorTab } from "./components/RightInspector";
import { Sidebar } from "./components/Sidebar";
import { TopBanners } from "./components/TopBanners";
import {
  DEMO_AGENTS,
  DEMO_DIFF,
  DEMO_FILE_ENTRIES,
  DEMO_FILES,
  DEMO_GRAPH,
  DEMO_PROJECTS
} from "./demoData";
import type {
  AppError,
  CommitDetail,
  ConfluenceCard,
  ExtensionCatalog,
  GitGraphNode,
  UpdateSettingsRequest,
  WorkerDispatchCard
} from "./types";
import { useAgentsState } from "./useAgentsState";
import { useCoordinatorSession } from "./useCoordinatorSession";
import { useProjectInspector } from "./useProjectInspector";
import { useWorkingTreeDiff } from "./useWorkingTreeDiff";

export default function App() {
  const [activeView, setActiveView] = useState<"run" | "agents">("run");
  const [openFileRequest, setOpenFileRequest] = useState<{ path: string; nonce: number } | null>(null);
  const [demoMode, setDemoMode] = useState(false);
  const [leftCollapsed, setLeftCollapsed] = useState(false);
  const [rightCollapsed, setRightCollapsed] = useState(false);
  const [rightMaximized, setRightMaximized] = useState(false);
  const [inspectorTab, setInspectorTab] = useState<InspectorTab>("graph");

  const [extensions, setExtensions] = useState<ExtensionCatalog | null>(null);
  const [showCommandPalette, setShowCommandPalette] = useState(false);
  const [showSettings, setShowSettings] = useState(false);
  const [draftBusy, setDraftBusy] = useState(false);
  const [bannerError, setBannerError] = useState<AppError | null>(null);
  const [wtRefreshNonce, setWtRefreshNonce] = useState(0);
  const [laneCtx, setLaneCtx] = useState<{ lane: string; workDir: string; label: string }>({
    lane: "main",
    workDir: "",
    label: "主仓库"
  });

  const showToast = useCallback((msg: string) => {
    sonnerToast(msg);
  }, []);

  const {
    agents,
    setAgents,
    defaultRoles,
    agentConfigPath,
    agentsBusy,
    refreshAgents,
    handleSaveDefaultRoles,
    handleSaveCustomAgent,
    handleDeleteCustomAgent
  } = useAgentsState(setBannerError, showToast);

  const coord = useCoordinatorSession(setBannerError, showToast);
  const insp = useProjectInspector(setBannerError, showToast);

  const handleRepoMutation = useCallback(() => {
    if (insp.selectedRepo) void insp.loadRepoGraph(insp.selectedRepo);
  }, [insp.loadRepoGraph, insp.selectedRepo]);

  const wtTargetDir = laneCtx.workDir || coord.activeSession?.session.repo || insp.selectedRepo;
  const sessionMsgCount = coord.activeSession?.messages.length ?? 0;
  const wt = useWorkingTreeDiff(wtTargetDir, !demoMode, wtRefreshNonce + sessionMsgCount, handleRepoMutation);

  const handleSyncTributaryDiff = useCallback(
    (card: WorkerDispatchCard) => {
      insp.handleSyncTributaryDiff(card, coord.activeSession?.session.repo ?? insp.selectedRepo);
    },
    [coord.activeSession?.session.repo, insp.handleSyncTributaryDiff, insp.selectedRepo]
  );

  const handleInspectWorkerDiff = useCallback(
    (card: WorkerDispatchCard) => {
      insp.handleSyncTributaryDiff(card, coord.activeSession?.session.repo ?? insp.selectedRepo);
      insp.setDiffSourceMode("compare");
      setInspectorTab("diff");
      setRightCollapsed(false);
    },
    [coord.activeSession?.session.repo, insp.handleSyncTributaryDiff, insp.selectedRepo, insp.setDiffSourceMode]
  );

  const handleInspectConfluenceDiff = useCallback(
    (card: ConfluenceCard) => {
      insp.handleInspectConfluenceDiff(card, coord.activeSession?.session.repo ?? insp.selectedRepo);
      setInspectorTab("diff");
      setRightCollapsed(false);
    },
    [coord.activeSession?.session.repo, insp.handleInspectConfluenceDiff, insp.selectedRepo]
  );

  const handleOpenCommitInDiff = useCallback(
    (detail: CommitDetail) => {
      insp.handleOpenCommitInDiff(detail);
      setInspectorTab("diff");
      setRightCollapsed(false);
    },
    [insp.handleOpenCommitInDiff]
  );

  // 初始化加载项目、会话、Agent 与扩展目录。
  useEffect(() => {
    void insp.refreshProjects();
    void refreshAgents();
    void coord.refreshSessions();
    void workbenchApi.listExtensions().then((r) => {
      if (r.catalog) setExtensions(r.catalog);
    });
  }, []);

  const selectProject = useCallback(
    async (repo: string) => {
      setBannerError(null);
      coord.clearActiveSession();
      insp.setSelectedRepo(repo);
      setActiveView("run");
      insp.setDiff(null);
      setLaneCtx({ lane: "main", workDir: "", label: "主仓库" });
      await insp.inspectProject(repo);
    },
    [coord.clearActiveSession, insp.inspectProject, insp.setDiff, insp.setSelectedRepo]
  );

  const handleAddProject = useCallback(async () => {
    const picked = await workbenchApi.pickDirectory("选择本地 Git 项目目录");
    if (!picked.path) return;
    const res = await workbenchApi.addProject(picked.path);
    if (res.error) {
      setBannerError(res.error);
      return;
    }
    if (res.project) {
      showToast(`已添加项目：${res.project.name}`);
      await insp.refreshProjects();
      await selectProject(res.project.repo);
    }
  }, [insp.refreshProjects, selectProject, showToast]);

  const handleStartSession = useCallback(
    async (repo: string, openingMessage = "") => {
      if (!repo || draftBusy) return;
      setDraftBusy(true);
      try {
        const created = await coord.startSessionInProject(repo, openingMessage);
        if (created) {
          insp.setSelectedRepo(repo);
          setActiveView("run");
          setLaneCtx({ lane: "main", workDir: "", label: "主仓库" });
          void insp.loadRepoGraph(repo);
          void insp.refreshProjects();
        }
      } finally {
        setDraftBusy(false);
      }
    },
    [coord.startSessionInProject, draftBusy, insp.loadRepoGraph, insp.refreshProjects, insp.setSelectedRepo]
  );

  const handleSelectSession = useCallback(
    async (sessionId: string) => {
      const sess = await coord.openSession(sessionId);
      if (sess) {
        setActiveView("run");
        insp.setSelectedRepo(sess.session.repo);
        setLaneCtx({ lane: "main", workDir: "", label: "主仓库" });
        void insp.loadRepoGraph(sess.session.repo);
        setWtRefreshNonce((n) => n + 1);
      }
    },
    [coord.openSession, insp.loadRepoGraph, insp.setSelectedRepo]
  );

  const handleOpenTerminal = useCallback(
    async (targetDir?: string) => {
      const dir = targetDir || insp.selectedRepo || coord.activeSession?.session.repo || "";
      if (!dir) return;
      const res = await workbenchApi.openWorktreeTerminal({ repo: dir });
      if (res.error) {
        setBannerError(res.error);
        return;
      }
      if (res.launch) {
        showToast(`已在 ${res.launch.launcher} 打开终端`);
      }
    },
    [coord.activeSession?.session.repo, insp.selectedRepo, showToast]
  );

  const handleSaveSettings = useCallback(
    async (req: UpdateSettingsRequest) => {
      const res = await workbenchApi.updateSettings(req);
      if (res.error) {
        setBannerError(res.error);
        return;
      }
      if (res.settings) {
        insp.setSettings(res.settings);
        showToast("设置已保存");
      }
    },
    [insp.setSettings, showToast]
  );

  const handleExportDiag = useCallback(async () => {
    const res = await workbenchApi.exportDiagLog("");
    if (res.error) {
      setBannerError(res.error);
      return;
    }
    if (res.export) {
      showToast(`已导出诊断快照（${res.export.entry_count} 条）`);
    }
  }, [showToast]);

  const handleRunCommand = useCallback(
    (commandId: string) => {
      dispatchWorkbenchCommand(commandId, {
        addProject: () => void handleAddProject(),
        newSessionInSelectedProject: () => void handleStartSession(insp.selectedRepo),
        openAgentsView: () => setActiveView("agents"),
        openSettings: () => setShowSettings(true),
        exportDiag: () => void handleExportDiag(),
        openRepoTerminal: () => void handleOpenTerminal(insp.selectedRepo),
        toggleLeft: () => setLeftCollapsed((v) => !v),
        toggleRight: () => setRightCollapsed((v) => !v)
      });
    },
    [handleAddProject, handleExportDiag, handleOpenTerminal, handleStartSession, insp.selectedRepo]
  );

  const handleRefreshInspector = useCallback(() => {
    const targetRepo = coord.activeSession?.session.repo || insp.selectedRepo;
    if (targetRepo) void insp.loadRepoGraph(targetRepo);
    setWtRefreshNonce((n) => n + 1);
  }, [coord.activeSession?.session.repo, insp.loadRepoGraph, insp.selectedRepo]);

  const handleOpenRepoFile = useCallback((path: string) => {
    setOpenFileRequest({ path, nonce: Date.now() });
    setInspectorTab("files");
    setRightCollapsed(false);
  }, []);

  const handleSelectCommit = useCallback(
    (node: GitGraphNode) => {
      insp.setSelectedCommitSHA(node.sha);
    },
    [insp.setSelectedCommitSHA]
  );

  const displayAgents = demoMode ? DEMO_AGENTS : agents;
  const displayProjects = demoMode ? DEMO_PROJECTS : insp.projects;
  const displayGraph = demoMode ? DEMO_GRAPH : insp.graph;
  const displayDiff = demoMode ? DEMO_DIFF : insp.diff;
  const availableAgentCount = displayAgents.filter((a) => a.available).length;
  const selectedGroup =
    displayProjects.find((p) => p.repo.toLowerCase() === insp.selectedRepo.toLowerCase()) ?? null;
  const activeRepo = coord.activeSession?.session.repo || insp.selectedRepo;
  const projectSessions = coord.sessions.filter(
    (s) => s.repo.toLowerCase() === insp.selectedRepo.toLowerCase()
  );

  const showWelcome = activeView === "run" && !coord.activeSession && !insp.selectedRepo && !demoMode;

  return (
    <div className="app-root">
      <div className="backdrop" />
      <TopBanners
        demoMode={demoMode}
        bannerError={bannerError}
        onExitDemo={() => {
          setDemoMode(false);
          setAgents([]);
        }}
        onDismissError={() => setBannerError(null)}
      />

      <div className="shell">
      <Group orientation="horizontal" className="shell-group" id="dfs-flow-layout">
        {!leftCollapsed && (
          <>
            <Panel id="left" defaultSize="20%" minSize="15%" maxSize="32%">
              <Sidebar
                projects={displayProjects}
                sessions={coord.sessions}
                activeSessionId={coord.activeSession?.session.id ?? ""}
                selectedRepo={insp.selectedRepo}
                activeView={activeView}
                availableAgentCount={availableAgentCount}
                totalAgentCount={displayAgents.length}
                loadingProjects={insp.loadingProjects}
                onCollapse={() => setLeftCollapsed(true)}
                onAddProject={() => void handleAddProject()}
                onSelectProject={(repo) => void selectProject(repo)}
                onRemoveProject={(repo) => void insp.handleRemoveProject(repo)}
                onNewSessionInProject={(repo) => void handleStartSession(repo)}
                onSelectSession={(sid) => void handleSelectSession(sid)}
                onDeleteSession={(sid) => void coord.deleteSession(sid)}
                onOpenCommandPalette={() => setShowCommandPalette(true)}
                onOpenAgents={() => setActiveView("agents")}
                onRefreshProjects={() => {
                  void insp.refreshProjects();
                  void coord.refreshSessions();
                }}
                onOpenSettings={() => setShowSettings(true)}
              />
            </Panel>
            <Separator className="panel-sep" />
          </>
        )}

        {!rightMaximized && (
          <Panel id="center" minSize="32%">
            {activeView === "agents" ? (
              <AgentsView
                agents={displayAgents}
                defaultRoles={defaultRoles}
                configPath={agentConfigPath}
                busy={agentsBusy}
                leftCollapsed={leftCollapsed}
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
                agents={displayAgents}
                streamingTurn={coord.streamingTurn}
                streamingByLane={coord.streamingByLane}
                optimisticUserText={coord.optimisticUserText}
                sending={coord.sessionSending}
                leftCollapsed={leftCollapsed}
                rightCollapsed={rightCollapsed}
                onExpandLeft={() => setLeftCollapsed(false)}
                onToggleRight={() => setRightCollapsed((v) => !v)}
                onOpenTerminal={() => void handleOpenTerminal(activeRepo)}
                onOpenWorktreeTerminal={async (dir) => {
                  await handleOpenTerminal(dir);
                  return true;
                }}
                onSendMessage={(msg, overrideProfile) =>
                  coord.sendMessage(coord.activeSession!.session.id, msg, overrideProfile)
                }
                onRunVerify={async () => false}
                onInspectWorkerDiff={handleInspectWorkerDiff}
                onInspectConfluenceDiff={handleInspectConfluenceDiff}
                onSyncTributaryDiff={handleSyncTributaryDiff}
                onLaneContextChange={setLaneCtx}
                onOpenWorkingTreeDiff={() => {
                  insp.setDiffSourceMode("working");
                  setInspectorTab("diff");
                  setRightCollapsed(false);
                }}
                onCopyText={(text, label) => {
                  void navigator.clipboard?.writeText(text);
                  showToast(`已复制${label}`);
                }}
                onCancelTurn={() => void coord.cancelTurn()}
                onMainViewUpdate={coord.setActiveSessionView}
                onRefreshSessions={() => void coord.refreshSessions()}
                onError={setBannerError}
              />
            ) : insp.selectedRepo || demoMode ? (
              <ProjectHome
                repo={demoMode ? DEMO_PROJECTS[0].repo : insp.selectedRepo}
                projectInfo={insp.selectedProjectInfo}
                projectGroup={selectedGroup}
                sessions={projectSessions}
                leftCollapsed={leftCollapsed}
                rightCollapsed={rightCollapsed}
                busy={draftBusy}
                onExpandLeft={() => setLeftCollapsed(false)}
                onToggleRight={() => setRightCollapsed((v) => !v)}
                onOpenTerminal={() => void handleOpenTerminal(insp.selectedRepo)}
                onStartSession={(opening) => void handleStartSession(insp.selectedRepo, opening)}
                onSelectSession={(sid) => void handleSelectSession(sid)}
              />
            ) : showWelcome ? (
              <main className="col col-center">
                <div className="welcome-empty">
                  <h2>欢迎使用 dfs-flow 河道工作台</h2>
                  <p className="muted-sm">
                    主河道只读规划保护仓库，改动通过隔离支流 Worktree 并行执行，右侧实时查看 Git Graph 与 Working-Tree / PR Diff。
                  </p>
                  <div className="welcome-actions">
                    <button className="btn primary" type="button" onClick={() => void handleAddProject()}>
                      添加本地 Git 项目
                    </button>
                    <button
                      className="btn"
                      type="button"
                      onClick={() => {
                        setDemoMode(true);
                        insp.setSelectedRepo(DEMO_PROJECTS[0].repo);
                        setRightCollapsed(false);
                      }}
                    >
                      查看交互演示
                    </button>
                  </div>
                </div>
              </main>
            ) : null}
          </Panel>
        )}

        {!rightCollapsed && (
          <>
            {!rightMaximized && <Separator className="panel-sep" />}
            <Panel id="right" defaultSize={rightMaximized ? "80%" : "36%"} minSize="22%">
              <RightInspector
                tab={inspectorTab}
                maximized={rightMaximized}
                repo={activeRepo}
                panels={extensions?.panels}
                graph={displayGraph}
                graphLoading={insp.graphLoading}
                graphError={insp.graphError}
                selectedCommitSHA={insp.selectedCommitSHA}
                diff={displayDiff}
                diffLoading={insp.diffLoading}
                diffError={insp.diffError}
                diffSourceMode={insp.diffSourceMode}
                onChangeDiffSourceMode={insp.setDiffSourceMode}
                wtDiff={wt.wtDiff}
                wtLoading={wt.wtLoading}
                wtError={wt.wtError}
                wtScopeLabel={laneCtx.label}
                lastRefreshedAt={wt.lastRefreshedAt}
                discardingPath={wt.discardingPath}
                tributaries={coord.activeSession?.tributaries}
                onCompareCommits={(fromSHA, toSHA) => void insp.handleCompareCommits(fromSHA, toSHA)}
                onDiscardWorkingTreeFile={(path) => void wt.discardFile(path)}
                openFileRequest={openFileRequest}
                demoEntries={demoMode ? DEMO_FILE_ENTRIES : undefined}
                demoFiles={demoMode ? DEMO_FILES : undefined}
                onChangeTab={(next) => {
                  setInspectorTab(next);
                  if (next === "diff") setWtRefreshNonce((n) => n + 1);
                }}
                onToggleMaximize={() => setRightMaximized((v) => !v)}
                onClose={() => {
                  setRightMaximized(false);
                  setRightCollapsed(true);
                }}
                onRefresh={handleRefreshInspector}
                onSelectCommit={handleSelectCommit}
                onOpenCommitInDiff={handleOpenCommitInDiff}
                onOpenRepoFile={handleOpenRepoFile}
              />
            </Panel>
          </>
        )}
      </Group>
      </div>

      <AppOverlays
        showSettings={showSettings}
        settings={insp.settings}
        onCloseSettings={() => setShowSettings(false)}
        onSaveSettings={handleSaveSettings}
        showCommandPalette={showCommandPalette}
        onChangeCommandPalette={setShowCommandPalette}
        extensions={extensions}
        projects={displayProjects}
        hasProject={Boolean(insp.selectedRepo)}
        hasSession={Boolean(coord.activeSession)}
        onRunCommand={handleRunCommand}
        onSelectProject={(repo) => void selectProject(repo)}
        toast=""
      />
    </div>
  );
}
