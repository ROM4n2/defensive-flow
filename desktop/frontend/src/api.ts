import { Call, Events } from "@wailsio/runtime";
import type {
  AbandonUnconfirmedAttemptRequest,
  AbsorbTributaryResponse,
  AcceptanceLogResponse,
  AcceptanceResponse,
  AgentProfile,
  AgentsCatalogResponse,
  AgentsResponse,
  CancelResponse,
  ClaimRecoveredCandidateRequest,
  CommitDetailResponse,
  ConfirmAcceptanceSpecRequest,
  ConfirmManualCriterionRequest,
  CreateSessionRequest,
  DiagLogAckResponse,
  DiagLogEntry,
  DiagLogExportResponse,
  DiagLogResponse,
  DiffResponse,
  DiscardWorkingTreeFileRequest,
  DismissBranchProposalRequest,
  ExtensionsResponse,
  FileContentResponse,
  GitGraphResponse,
  GuardStateResponse,
  ExportHandoffRequest,
  ExportHandoffResponse,
  PreviewHandoffRequest,
  PreviewHandoffResponse,
  AcceptHandoffRequest,
  AcceptHandoffResponse,
  ListHandoffsResponse,
  RevokeHandoffRequest,
  HandoffLedgerResponse,
  InspectAcceptanceRequest,
  LaunchBranchProposalRequest,
  OpenTerminalRequest,
  PathResponse,
  ProjectResponse,
  ProjectsResponse,
  ReadAcceptanceCriterionLogRequest,
  ReadFileRequest,
  ReconcileTributaryResponse,
  RepoDiffRequest,
  RepoResponse,
  ResolveGuardApprovalRequest,
  RevokeCapabilityRequest,
  RoleBindings,
  RunTributaryReviewRequest,
  RunTributaryReviewResponse,
  RunTributaryVerifyRequest,
  RunTributaryVerifyResponse,
  SendSessionMessageRequest,
  SendSessionMessageResponse,
  SendTributaryMessageRequest,
  SendTributaryMessageResponse,
  SessionDeltaEvent,
  SessionResponse,
  SessionsListResponse,
  SessionSnapshotResponse,
  SessionView,
  SettingsResponse,
  StartTributaryRequest,
  StartTributaryResponse,
  StateDeltaEvent,
  TerminalCapabilitiesResponse,
  TerminalLaunchResponse,
  TributaryResponse,
  TributaryView,
  UpdateSettingsRequest,
  VerifyTributaryAcceptanceRequest,
  WorkingTreeDiffRequest,
  WorkingTreeDiffResponse,
  WorkspaceFilesRequest,
  WorkspaceFilesResponse,
  WriteFileRequest
} from "./types";

const SERVICE = "github.com/ROM4n2/defensive-flow/desktop/bridge.WorkbenchService";

function isWailsRuntimeAvailable(): boolean {
  return (
    typeof window !== "undefined" &&
    Boolean((window as unknown as { wails?: unknown }).wails || (window as unknown as { _wails?: unknown })._wails)
  );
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
  listProjects: (repoFilter = "") => invoke<ProjectsResponse>("ListProjects", repoFilter),
  addProject: (repoPath: string) => invoke<ProjectResponse>("AddProject", repoPath),
  removeProject: (repoPath: string) => invoke<SettingsResponse>("RemoveProject", repoPath),
  inspectProject: (repoPath: string) => invoke<ProjectResponse>("InspectProject", repoPath),
  inspectRepo: (repo: string) => invoke<RepoResponse>("InspectRepo", repo),
  getSettings: () => invoke<SettingsResponse>("GetSettings"),
  updateSettings: (req: UpdateSettingsRequest) =>
    invoke<SettingsResponse>("UpdateSettings", req),
  listExtensions: () => invoke<ExtensionsResponse>("ListExtensions"),
  pickDirectory: (title: string) => invoke<PathResponse>("PickDirectory", title),
  pickFile: (title: string, filterName = "JSON 文件", filterPattern = "*.json") =>
    invoke<PathResponse>("PickFile", title, filterName, filterPattern),
  getTerminalCapabilities: () =>
    invoke<TerminalCapabilitiesResponse>("GetTerminalCapabilities"),
  openWorktreeTerminal: (req: OpenTerminalRequest) =>
    invoke<TerminalLaunchResponse>("OpenWorktreeTerminal", req),
  listWorkspaceFiles: (req: WorkspaceFilesRequest) =>
    invoke<WorkspaceFilesResponse>("ListWorkspaceFiles", req),
  readWorkspaceFile: (req: ReadFileRequest) =>
    invoke<FileContentResponse>("ReadWorkspaceFile", req),
  writeWorkspaceFile: (req: WriteFileRequest) =>
    invoke<FileContentResponse>("WriteWorkspaceFile", req),
  readRepoGitGraph: (repo: string, limit = 80) =>
    invoke<GitGraphResponse>("ReadRepoGitGraph", repo, limit),
  readCommitDetail: (repo: string, sha: string) =>
    invoke<CommitDetailResponse>("ReadCommitDetail", repo, sha),
  readWorkingTreeDiff: (req: WorkingTreeDiffRequest) =>
    invoke<WorkingTreeDiffResponse>("ReadWorkingTreeDiff", req),
  discardWorkingTreeFile: (req: DiscardWorkingTreeFileRequest) =>
    invoke<WorkingTreeDiffResponse>("DiscardWorkingTreeFile", req),
  readRepoDiff: (req: RepoDiffRequest) =>
    invoke<DiffResponse>("ReadRepoDiff", req),
  recordClientLog: (entry: DiagLogEntry) =>
    invoke<DiagLogAckResponse>("RecordClientLog", entry),
  readDiagLog: (limit = 100) => invoke<DiagLogResponse>("ReadDiagLog", limit),
  exportDiagLog: (destPath = "") => invoke<DiagLogExportResponse>("ExportDiagLog", destPath),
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
  inspectAcceptance: (req: InspectAcceptanceRequest) =>
    invoke<AcceptanceResponse>("InspectAcceptance", req),
  confirmAcceptanceSpec: (req: ConfirmAcceptanceSpecRequest) =>
    invoke<AcceptanceResponse>("ConfirmAcceptanceSpec", req),
  verifyTributaryAcceptance: (req: VerifyTributaryAcceptanceRequest) =>
    invoke<AcceptanceResponse>("VerifyTributaryAcceptance", req),
  confirmManualCriterion: (req: ConfirmManualCriterionRequest) =>
    invoke<AcceptanceResponse>("ConfirmManualCriterion", req),
  readAcceptanceCriterionLog: (req: ReadAcceptanceCriterionLogRequest) =>
    invoke<AcceptanceLogResponse>("ReadAcceptanceCriterionLog", req),
  absorbTributaryToMain: (sessionId: string, tribId: string) =>
    invoke<AbsorbTributaryResponse>("AbsorbTributaryToMain", sessionId, tribId),
  launchBranchProposal: (req: LaunchBranchProposalRequest) =>
    invoke<StartTributaryResponse>("LaunchBranchProposal", req),
  dismissBranchProposal: (req: DismissBranchProposalRequest) =>
    invoke<SessionResponse>("DismissBranchProposal", req),
  getSessionSnapshot: (sessionId: string) =>
    invoke<SessionSnapshotResponse>("GetSessionSnapshot", sessionId),
  reconcileTributary: (sessionId: string, tribId: string) =>
    invoke<ReconcileTributaryResponse>("ReconcileTributary", sessionId, tribId),
  claimRecoveredCandidate: (req: ClaimRecoveredCandidateRequest) =>
    invoke<ReconcileTributaryResponse>("ClaimRecoveredCandidate", req),
  abandonUnconfirmedAttempt: (req: AbandonUnconfirmedAttemptRequest) =>
    invoke<ReconcileTributaryResponse>("AbandonUnconfirmedAttempt", req),
  inspectGuardState: (sessionId: string, tribId: string) =>
    invoke<GuardStateResponse>("InspectGuardState", sessionId, tribId),
  resolveGuardApproval: (req: ResolveGuardApprovalRequest) =>
    invoke<GuardStateResponse>("ResolveGuardApproval", req),
  revokeCapability: (req: RevokeCapabilityRequest) =>
    invoke<GuardStateResponse>("RevokeCapability", req),
  runTributaryReview: (req: RunTributaryReviewRequest) =>
    invoke<RunTributaryReviewResponse>("RunTributaryReview", req),
  exportHandoff: (req: ExportHandoffRequest) =>
    invoke<ExportHandoffResponse>("ExportHandoff", req),
  previewHandoff: (req: PreviewHandoffRequest) =>
    invoke<PreviewHandoffResponse>("PreviewHandoff", req),
  acceptHandoff: (req: AcceptHandoffRequest) =>
    invoke<AcceptHandoffResponse>("AcceptHandoff", req),
  listHandoffs: (sessionId: string, tribId: string) =>
    invoke<ListHandoffsResponse>("ListHandoffs", sessionId, tribId),
  revokeHandoff: (req: RevokeHandoffRequest) =>
    invoke<HandoffLedgerResponse>("RevokeHandoff", req)
};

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

export function onStateDeltaEvent(handler: (ev: StateDeltaEvent) => void): () => void {
  if (!isWailsRuntimeAvailable()) return () => {};
  try {
    return Events.On("state:delta", (event) => {
      const payload = Array.isArray(event.data) ? event.data[0] : event.data;
      if (payload && typeof payload === "object") {
        handler(payload as StateDeltaEvent);
      }
    });
  } catch {
    return () => {};
  }
}
