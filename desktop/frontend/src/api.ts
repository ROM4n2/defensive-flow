import { Call, Events } from "@wailsio/runtime";
import type {
  AbsorbTributaryResponse,
  AgentProfile,
  AgentsCatalogResponse,
  AgentsResponse,
  CancelResponse,
  CommitDetailResponse,
  ConfirmPlanRequest,
  CreateSessionRequest,
  DiagLogAckResponse,
  DiagLogEntry,
  DiagLogExportResponse,
  DiagLogResponse,
  DialogueResponse,
  DiffRequest,
  DiffResponse,
  DigestResponse,
  DiscardWorkingTreeFileRequest,
  DismissBranchProposalRequest,
  DispatchWorkerRequest,
  DispatchWorkerResponse,
  ExtensionsResponse,
  FileContentResponse,
  GitGraphResponse,
  InitDraftRequest,
  InitRequest,
  LaunchBranchProposalRequest,
  ListRunsRequest,
  LogRequest,
  LogResponse,
  OpenTerminalRequest,
  PathResponse,
  PlanRequest,
  ProgressEvent,
  ProjectResponse,
  ReadFileRequest,
  RepoDiffRequest,
  RepoResponse,
  ReturnPlanRequest,
  ReturnRequest,
  RoleBindings,
  RoleMessageRequest,
  RoleMessageResponse,
  RunArtifactsResponse,
  RunResponse,
  RunSessionVerifyRequest,
  RunSessionVerifyResponse,
  RunTributaryVerifyRequest,
  RunTributaryVerifyResponse,
  RunsResponse,
  RunView,
  SendSessionMessageRequest,
  SendSessionMessageResponse,
  SendTributaryMessageRequest,
  SendTributaryMessageResponse,
  SessionDeltaEvent,
  SessionResponse,
  SessionsListResponse,
  SessionView,
  SettingsResponse,
  SpecPreviewResponse,
  StartTributaryRequest,
  StartTributaryResponse,
  StepRequest,
  StreamEvent,
  StreamEventsResponse,
  SuggestRunDirRequest,
  SuggestRunDirResponse,
  Task,
  TerminalCapabilitiesResponse,
  TerminalLaunchResponse,
  TributaryResponse,
  TributaryView,
  UnlockRequest,
  UnlockResponse,
  UpdateDraftRequest,
  UpdateSettingsRequest,
  WorkingTreeDiffRequest,
  WorkingTreeDiffResponse,
  WorkspaceFilesRequest,
  WorkspaceFilesResponse,
  WriteFileRequest
} from "./types";

const SERVICE = "github.com/ROM4n2/defensive-flow/desktop/bridge.WorkbenchService";

function isWailsRuntimeAvailable(): boolean {
  return typeof window !== "undefined" && Boolean((window as unknown as { wails?: unknown }).wails || (window as unknown as { _wails?: unknown })._wails);
}

async function invoke<T>(method: string, ...args: unknown[]): Promise<T> {
  if (!isWailsRuntimeAvailable()) {
    return {} as T;
  }
  try {
    return (await Call.ByName(`${SERVICE}.${method}`, ...args)) as T;
  } catch (err) {
    if (method !== "RecordClientLog") {
      const msg = err instanceof Error ? err.message : String(err);
      void Call.ByName(`${SERVICE}.RecordClientLog`, {
        source: "frontend",
        level: "error",
        op: `invoke.${method}`,
        ok: false,
        code: "bridge_invoke",
        message: msg
      } satisfies DiagLogEntry).catch(() => {});
    }
    return {} as T;
  }
}

export const workbenchApi = {
  probeAgents: () => invoke<AgentsResponse>("ProbeAgents"),
  listAgents: () => invoke<AgentsCatalogResponse>("ListAgents"),
  saveCustomAgent: (prof: AgentProfile) =>
    invoke<AgentsCatalogResponse>("SaveCustomAgent", prof),
  deleteCustomAgent: (id: string) =>
    invoke<AgentsCatalogResponse>("DeleteCustomAgent", id),
  updateDefaultRoles: (roles: RoleBindings) =>
    invoke<AgentsCatalogResponse>("UpdateDefaultRoles", roles),
  readDialogue: (runDir: string) => invoke<DialogueResponse>("ReadDialogue", runDir),
  sendRoleMessage: (req: RoleMessageRequest) =>
    invoke<RoleMessageResponse>("SendRoleMessage", req),
  listWorkspaceFiles: (req: WorkspaceFilesRequest) =>
    invoke<WorkspaceFilesResponse>("ListWorkspaceFiles", req),
  readWorkspaceFile: (req: ReadFileRequest) =>
    invoke<FileContentResponse>("ReadWorkspaceFile", req),
  listRunArtifacts: (runDir: string) =>
    invoke<RunArtifactsResponse>("ListRunArtifacts", runDir),
  readStreamEvents: (runDir: string, offset = 0, limit = 200) =>
    invoke<StreamEventsResponse>("ReadStreamEvents", runDir, offset, limit),
  readGitGraph: (runDir: string, limit = 80) =>
    invoke<GitGraphResponse>("ReadGitGraph", runDir, limit),
  getTerminalCapabilities: () =>
    invoke<TerminalCapabilitiesResponse>("GetTerminalCapabilities"),
  openWorktreeTerminal: (req: OpenTerminalRequest) =>
    invoke<TerminalLaunchResponse>("OpenWorktreeTerminal", req),
  inspect: (runPath: string) => invoke<RunResponse>("Inspect", runPath),
  listRuns: (req: ListRunsRequest = {}) => invoke<RunsResponse>("ListRuns", req),
  forgetRun: (runDir: string) => invoke<SettingsResponse>("ForgetRun", runDir),
  getSettings: () => invoke<SettingsResponse>("GetSettings"),
  updateSettings: (req: UpdateSettingsRequest) =>
    invoke<SettingsResponse>("UpdateSettings", req),
  suggestRunDir: (req: SuggestRunDirRequest) =>
    invoke<SuggestRunDirResponse>("SuggestRunDir", req),
  inspectRepo: (repo: string) => invoke<RepoResponse>("InspectRepo", repo),
  previewSpecFile: (specPath: string) =>
    invoke<SpecPreviewResponse>("PreviewSpecFile", specPath),
  computeTaskDigest: (task: Task) =>
    invoke<DigestResponse>("ComputeTaskDigest", task),
  init: (req: InitRequest) => invoke<RunResponse>("Init", req),
  runPlan: (req: PlanRequest) => invoke<RunResponse>("RunPlan", req),
  confirmPlan: (req: ConfirmPlanRequest) => invoke<RunResponse>("ConfirmPlan", req),
  returnPlan: (req: ReturnPlanRequest) => invoke<RunResponse>("ReturnPlan", req),
  executeStep: (req: StepRequest) => invoke<RunResponse>("ExecuteStep", req),
  cancelStep: (runDir: string) => invoke<CancelResponse>("CancelStep", runDir),
  confirmDelivery: (runDir: string, candidateSHA: string) =>
    invoke<RunResponse>("ConfirmDelivery", runDir, candidateSHA),
  returnCandidate: (req: ReturnRequest) =>
    invoke<RunResponse>("ReturnCandidate", req),
  readLog: (req: LogRequest) => invoke<LogResponse>("ReadLog", req),
  readPlanArtifact: (runDir: string, revision: number) =>
    invoke<LogResponse>("ReadPlanArtifact", runDir, revision),
  readCandidateDiff: (req: DiffRequest) => invoke<DiffResponse>("ReadCandidateDiff", req),
  unlock: (req: UnlockRequest) => invoke<UnlockResponse>("Unlock", req),
  pickDirectory: (title: string) => invoke<PathResponse>("PickDirectory", title),
  pickSpecFile: (title: string) => invoke<PathResponse>("PickSpecFile", title),
  recordClientLog: (entry: DiagLogEntry) =>
    invoke<DiagLogAckResponse>("RecordClientLog", entry),
  readDiagLog: (limit = 100) => invoke<DiagLogResponse>("ReadDiagLog", limit),
  exportDiagLog: (destPath = "") => invoke<DiagLogExportResponse>("ExportDiagLog", destPath),
  addProject: (repoPath: string) => invoke<ProjectResponse>("AddProject", repoPath),
  removeProject: (repoPath: string) => invoke<SettingsResponse>("RemoveProject", repoPath),
  inspectProject: (repoPath: string) => invoke<ProjectResponse>("InspectProject", repoPath),
  initDraft: (req: InitDraftRequest) => invoke<RunResponse>("InitDraft", req),
  updateDraft: (req: UpdateDraftRequest) => invoke<RunResponse>("UpdateDraft", req),
  listExtensions: () => invoke<ExtensionsResponse>("ListExtensions"),
  readRepoGitGraph: (repo: string, limit = 80) =>
    invoke<GitGraphResponse>("ReadRepoGitGraph", repo, limit),
  readCommitDetail: (repo: string, runDir: string, sha: string) =>
    invoke<CommitDetailResponse>("ReadCommitDetail", repo, runDir, sha),
  deleteRun: (runDir: string, deleteDisk = true) =>
    invoke<SettingsResponse>("DeleteRun", runDir, deleteDisk),
  writeWorkspaceFile: (req: WriteFileRequest) =>
    invoke<FileContentResponse>("WriteWorkspaceFile", req),
  createSession: (req: CreateSessionRequest) =>
    invoke<SessionResponse>("CreateSession", req),
  listSessions: (repoFilter = "") =>
    invoke<SessionsListResponse>("ListSessions", repoFilter),
  inspectSession: (sessionId: string) =>
    invoke<SessionResponse>("InspectSession", sessionId),
  sendSessionMessage: (req: SendSessionMessageRequest) =>
    invoke<SendSessionMessageResponse>("SendSessionMessage", req),
  cancelSessionTurn: (sessionId: string) =>
    invoke<CancelResponse>("CancelSessionTurn", sessionId),
  deleteSession: (sessionId: string) =>
    invoke<CancelResponse>("DeleteSession", sessionId),
  dispatchWorker: (req: DispatchWorkerRequest) =>
    invoke<DispatchWorkerResponse>("DispatchWorker", req),
  runSessionVerify: (req: RunSessionVerifyRequest) =>
    invoke<RunSessionVerifyResponse>("RunSessionVerify", req),
  startTributary: (req: StartTributaryRequest) =>
    invoke<StartTributaryResponse>("StartTributary", req),
  inspectTributary: (sessionId: string, tribId: string) =>
    invoke<TributaryResponse>("InspectTributary", sessionId, tribId),
  sendTributaryMessage: (req: SendTributaryMessageRequest) =>
    invoke<SendTributaryMessageResponse>("SendTributaryMessage", req),
  cancelTributaryTurn: (sessionId: string, tribId: string) =>
    invoke<CancelResponse>("CancelTributaryTurn", sessionId, tribId),
  runTributaryVerify: (req: RunTributaryVerifyRequest) =>
    invoke<RunTributaryVerifyResponse>("RunTributaryVerify", req),
  absorbTributaryToMain: (sessionId: string, tribId: string) =>
    invoke<AbsorbTributaryResponse>("AbsorbTributaryToMain", sessionId, tribId),
  launchBranchProposal: (req: LaunchBranchProposalRequest) =>
    invoke<StartTributaryResponse>("LaunchBranchProposal", req),
  dismissBranchProposal: (req: DismissBranchProposalRequest) =>
    invoke<SessionResponse>("DismissBranchProposal", req),
  readWorkingTreeDiff: (req: WorkingTreeDiffRequest) =>
    invoke<WorkingTreeDiffResponse>("ReadWorkingTreeDiff", req),
  discardWorkingTreeFile: (req: DiscardWorkingTreeFileRequest) =>
    invoke<WorkingTreeDiffResponse>("DiscardWorkingTreeFile", req),
  readRepoDiff: (req: RepoDiffRequest) =>
    invoke<DiffResponse>("ReadRepoDiff", req)
};

export function onProgressEvent(handler: (ev: ProgressEvent) => void): () => void {
  if (!isWailsRuntimeAvailable()) return () => {};
  try {
    return Events.On("workbench:progress", (event) => {
      const payload = Array.isArray(event.data) ? event.data[0] : event.data;
      if (payload && typeof payload === "object") {
        handler(payload as ProgressEvent);
      }
    });
  } catch {
    return () => {};
  }
}

export function onUpdatedEvent(handler: (view: RunView) => void): () => void {
  if (!isWailsRuntimeAvailable()) return () => {};
  try {
    return Events.On("workbench:updated", (event) => {
      const payload = Array.isArray(event.data) ? event.data[0] : event.data;
      if (payload && typeof payload === "object") {
        handler(payload as RunView);
      }
    });
  } catch {
    return () => {};
  }
}

export function onStreamEvent(handler: (ev: StreamEvent) => void): () => void {
  if (!isWailsRuntimeAvailable()) return () => {};
  try {
    return Events.On("workbench:stream", (event) => {
      const payload = Array.isArray(event.data) ? event.data[0] : event.data;
      if (payload && typeof payload === "object") {
        handler(payload as StreamEvent);
      }
    });
  } catch {
    return () => {};
  }
}

export function onSessionDeltaEvent(handler: (ev: SessionDeltaEvent) => void): () => void {
  if (!isWailsRuntimeAvailable()) return () => {};
  try {
    return Events.On("session:delta", (event) => {
      const payload = Array.isArray(event.data) ? event.data[0] : event.data;
      if (payload && typeof payload === "object") {
        handler(payload as SessionDeltaEvent);
      }
    });
  } catch {
    return () => {};
  }
}

export function onSessionUpdatedEvent(handler: (view: SessionView) => void): () => void {
  if (!isWailsRuntimeAvailable()) return () => {};
  try {
    return Events.On("session:updated", (event) => {
      const payload = Array.isArray(event.data) ? event.data[0] : event.data;
      if (payload && typeof payload === "object") {
        handler(payload as SessionView);
      }
    });
  } catch {
    return () => {};
  }
}

export function onTributaryUpdatedEvent(handler: (view: TributaryView) => void): () => void {
  if (!isWailsRuntimeAvailable()) return () => {};
  try {
    return Events.On("tributary:updated", (event) => {
      const payload = Array.isArray(event.data) ? event.data[0] : event.data;
      if (payload && typeof payload === "object") {
        handler(payload as TributaryView);
      }
    });
  } catch {
    return () => {};
  }
}
