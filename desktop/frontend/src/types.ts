export type Stage = "intake" | "plan" | "build" | "verify" | "review" | "complete";
export type Gate = "" | "confirm_plan" | "review_delivery" | "review_rejection";
export type Role = "planner" | "builder" | "reviewer";
export type Protocol = "acp" | "cli";
export type LockStatus = "unlocked" | "active" | "stale" | "unknown";
export type VerifyKind = "command" | "go-test";

export type SuggestedAction =
  | "none"
  | "refresh"
  | "run_plan"
  | "confirm_plan"
  | "confirm_task"
  | "execute_step"
  | "review_gate"
  | "inspect_diff"
  | "inspect_logs"
  | "unlock_stale"
  | "fix_input";

export interface AppError {
  code: string;
  message: string;
  detail?: string;
  log_path?: string;
  retryable: boolean;
  suggested_action?: SuggestedAction;
}

export interface LockInfo {
  held: boolean;
  status: LockStatus;
  pid?: number;
  host?: string;
  lock_id?: string;
  source?: string;
  operation?: string;
  started_at?: string;
}

export interface ActionState {
  can_edit_draft: boolean;
  can_run_plan: boolean;
  can_confirm_plan: boolean;
  can_return_plan: boolean;
  can_execute_step: boolean;
  can_confirm_delivery: boolean;
  can_return_candidate: boolean;
  can_unlock_stale: boolean;
}

export interface ProgressState {
  stage_index: number;
  stage_total: number;
  plan_revision: number;
  attempt_count: number;
  attempt_limit: number;
}

export interface RoleBindings {
  planner: string;
  builder: string;
  reviewer?: string;
}

export interface VerifySpec {
  kind: VerifyKind;
  command?: string[];
  package?: string;
  test?: string;
}

export interface Task {
  schema_version: number;
  revision: string;
  brief: string;
  acceptance: string;
  base_sha: string;
  scope?: string[];
  verify: VerifySpec;
  roles: RoleBindings;
  max_attempts?: number;
}

export interface PlanRevision {
  revision: number;
  planner_profile: string;
  artifact: string;
  feedback?: string;
  confirmed?: boolean;
}

export interface ReviewIssue {
  severity?: string;
  file?: string;
  message: string;
}

export interface ReviewReport {
  attempt: number;
  candidate: string;
  reviewer_profile: string;
  verdict: "approve" | "reject" | string;
  summary: string;
  issues?: ReviewIssue[];
  artifact?: string;
}

export interface Key {
  run_id: string;
  spec_sha256: string;
  attempt: number;
  candidate: string;
}

export interface Report {
  key: Key;
  outcome: string;
  reason: string;
  evidence: string;
}

export interface EvidenceDetail {
  key: Key;
  kind: string;
  report: Report;
  package?: string;
  test?: string;
  argv?: string[];
  target_status?: string;
  failures?: string[];
  exit_code?: number | null;
  fault?: string;
  started_at: string;
  ended_at: string;
  stdout_path: string;
  stderr_path: string;
  stdout_sha256: string;
  stderr_sha256: string;
  stdout_bytes: number;
  stderr_bytes: number;
}

export interface AttemptView {
  attempt: number;
  builder_profile: string;
  candidate: string;
  key: Key;
  report?: Report;
  review?: ReviewReport;
  detail?: EvidenceDetail;
  diagnostic_log?: string;
  failure_reason?: string;
}

export interface EventRecord {
  role: string;
  decision: string;
  candidate?: string;
  evidence?: string;
}

export interface RunView {
  run_dir: string;
  run_file: string;
  repo?: string;
  read_only: boolean;
  schema_version: number;
  mode: string;
  stage: Stage;
  gate?: Gate;
  roles: RoleBindings;
  run_id?: string;
  spec_sha256?: string;
  base_sha?: string;
  candidate?: string;
  stop_reason?: string;
  contract_frozen: boolean;
  draft?: TaskDraft;
  task?: Task;
  plan_revisions?: PlanRevision[];
  attempts?: AttemptView[];
  events?: EventRecord[];
  result_sha256?: string[];
  last_error?: AppError;
  human_feedback?: string;
  updated_at?: string;
  lock: LockInfo;
  actions: ActionState;
  progress: ProgressState;
}

export interface RepoInfo {
  root: string;
  branch: string;
  head_sha: string;
  clean: boolean;
  edit_paths: string[];
  has_go_mod: boolean;
}

export interface AgentProfile {
  id: string;
  label: string;
  protocol: Protocol;
  driver: string;
  command: string;
  args?: string[];
  model?: string;
  roles: Role[];
  env?: Record<string, string>;
}

export interface AgentAvailability {
  profile: AgentProfile;
  available: boolean;
  resolved_path?: string;
  error?: string;
}

export interface InitRequest {
  repo: string;
  out_dir?: string;
  parent_dir?: string;
  source?: string;
  task?: Task;
  spec_path?: string;
}

export interface PlanRequest {
  run_dir: string;
  override_planner?: string;
  source?: string;
}

export interface ConfirmPlanRequest {
  run_dir: string;
  note?: string;
  brief?: string;
  acceptance?: string;
  scope?: string[];
  verify?: VerifySpec;
  roles?: RoleBindings;
  max_attempts?: number;
  source?: string;
}

export interface ReturnPlanRequest {
  run_dir: string;
  reason: string;
  source?: string;
}

export interface StepRequest {
  run_dir: string;
  override_builder?: string;
  override_reviewer?: string;
  skip_reviewer?: boolean;
  source?: string;
}

export interface ReturnRequest {
  run_dir: string;
  candidate?: string;
  reason: string;
  stop_after: boolean;
  source?: string;
}

export interface LogChunk {
  path: string;
  offset: number;
  next: number;
  total: number;
  eof: boolean;
  content: string;
}

export interface LogRequest {
  run_dir: string;
  attempt: number;
  stream: "stdout" | "stderr" | "diagnostic";
  offset?: number;
  tail?: number;
  limit?: number;
}

export interface DiffRequest {
  run_dir: string;
  attempt?: number;
  candidate?: string;
  against?: "base" | "prev";
  path?: string;
  stat_only?: boolean;
  max_bytes?: number;
}

export interface DiffFileStat {
  path: string;
  status: string;
  additions: number;
  deletions: number;
  binary?: boolean;
}

export interface WorkingTreeFile extends DiffFileStat {
  orig_path?: string;
  staged?: boolean;
  untracked?: boolean;
}

export interface WorkingTreeDiffResult {
  repo: string;
  branch: string;
  head_sha?: string;
  files: WorkingTreeFile[];
  patch?: string;
  truncated: boolean;
  total_bytes: number;
}

export interface WorkingTreeDiffRequest {
  repo: string;
  path?: string;
  stat_only?: boolean;
  max_bytes?: number;
}

export interface WorkingTreeDiffResponse {
  diff?: WorkingTreeDiffResult;
  error?: AppError;
}

export interface DiscardWorkingTreeFileRequest {
  repo: string;
  path: string;
}

export interface RepoDiffRequest {
  repo: string;
  from_sha: string;
  to_sha: string;
  path?: string;
  stat_only?: boolean;
  max_bytes?: number;
}

export interface DiffView {
  run_dir: string;
  attempt: number;
  against: "base" | "prev" | string;
  from_sha: string;
  to_sha: string;
  files: DiffFileStat[];
  patch?: string;
  truncated: boolean;
  total_bytes: number;
}

export interface UnlockRequest {
  run_dir: string;
  force?: boolean;
  reason?: string;
  source?: string;
}

export interface UnlockResult {
  run_dir: string;
  unlocked: boolean;
  forced: boolean;
  previous: LockInfo;
  audit_log?: string;
  view: RunView;
}

export interface ProgressEvent {
  run_dir: string;
  kind: string;
  message: string;
  stage?: Stage;
  gate?: Gate;
  attempt?: number;
  timestamp: string;
}

export interface RunResponse {
  view?: RunView;
  error?: AppError;
}

export interface RepoResponse {
  repo?: RepoInfo;
  error?: AppError;
}

export interface AgentsResponse {
  agents: AgentAvailability[];
  error?: AppError;
}

export interface SpecPreviewResponse {
  task?: Task;
  spec_sha256?: string;
  error?: AppError;
}

export interface DigestResponse {
  spec_sha256?: string;
  error?: AppError;
}

export interface LogResponse {
  chunk?: LogChunk;
  error?: AppError;
}

export interface DiffResponse {
  diff?: DiffView;
  error?: AppError;
}

export interface UnlockResponse {
  unlock?: UnlockResult;
  error?: AppError;
}

export interface PathResponse {
  path?: string;
  error?: AppError;
}

export interface CancelResponse {
  cancelled: boolean;
}

export type StatusBucket =
  | "needs_attention"
  | "running"
  | "completed"
  | "stopped"
  | "missing";

export type BranchDispatchMode = "auto" | "confirm";

export interface WorkbenchSettings {
  default_runs_dir: string;
  effective_default_runs_dir: string;
  scan_roots?: string[];
  branch_dispatch_mode?: BranchDispatchMode;
  index_path?: string;
}

export interface UpdateSettingsRequest {
  default_runs_dir?: string;
  scan_roots?: string[];
  branch_dispatch_mode?: BranchDispatchMode;
}

export interface RunSummary {
  run_dir: string;
  repo?: string;
  repo_name?: string;
  run_id?: string;
  brief?: string;
  stage?: Stage;
  gate?: Gate;
  stop_reason?: string;
  roles: RoleBindings;
  plan_revision: number;
  attempt_count: number;
  attempt_limit: number;
  failed_attempts: number;
  status_bucket: StatusBucket;
  lock: LockInfo;
  updated_at?: string;
  last_opened_at?: string;
  source: "recent" | "scan" | "both" | string;
  pinned?: boolean;
  missing?: boolean;
  error?: AppError;
}

export interface ProjectGroup {
  repo: string;
  repo_name: string;
  runs: RunSummary[];
  needs_attention: number;
  running: number;
  completed: number;
  registered?: boolean;
  profile?: RepoProfile;
  latest_activity?: string;
}

export interface ListRunsRequest {
  repo?: string;
  scan_dirs?: string[];
  include_missing?: boolean;
}

export interface ListRunsResult {
  runs: RunSummary[];
  projects: ProjectGroup[];
  settings: WorkbenchSettings;
}

export interface RunsResponse {
  result?: ListRunsResult;
  error?: AppError;
}

export interface SettingsResponse {
  settings?: WorkbenchSettings;
  error?: AppError;
}

export interface SuggestRunDirRequest {
  repo: string;
  parent_dir?: string;
}

export interface SuggestRunDirResult {
  run_dir: string;
  parent_dir: string;
  repo_root: string;
  repo_name: string;
}

export interface SuggestRunDirResponse {
  suggestion?: SuggestRunDirResult;
  error?: AppError;
}

export interface AgentEntry {
  profile: AgentProfile;
  builtin: boolean;
  available: boolean;
  resolved_path?: string;
  error?: string;
}

export interface AgentsCatalogResult {
  agents: AgentEntry[];
  default_roles: RoleBindings;
  config_path?: string;
}

export interface AgentsCatalogResponse {
  result?: AgentsCatalogResult;
  error?: AppError;
}

export interface DialogueMessage {
  id: string;
  sender: "user" | "agent" | string;
  role: Role;
  profile_id?: string;
  kind: "chat" | "plan_revision" | string;
  content: string;
  artifact?: string;
  plan_revision?: number;
  created_at: string;
}

export interface DialogueView {
  run_dir: string;
  messages: DialogueMessage[];
}

export interface DialogueResponse {
  dialogue?: DialogueView;
  error?: AppError;
}

export interface RoleMessageRequest {
  run_dir: string;
  role?: Role;
  message: string;
  override_profile?: string;
  revise_plan?: boolean;
  source?: string;
}

export interface RoleMessageResult {
  view: RunView;
  messages: DialogueMessage[];
  reply: DialogueMessage;
}

export interface RoleMessageResponse {
  result?: RoleMessageResult;
  error?: AppError;
}

export interface WorkspaceFilesRequest {
  run_dir?: string;
  repo?: string;
  dir?: string;
  query?: string;
  shallow?: boolean;
}

export interface WorkspaceFileEntry {
  path: string;
  name: string;
  is_dir: boolean;
  size: number;
  ext?: string;
  kind: string;
  modified_at?: string;
}

export interface WorkspaceFilesResult {
  root: string;
  dir?: string;
  entries: WorkspaceFileEntry[];
  truncated: boolean;
}

export interface WorkspaceFilesResponse {
  result?: WorkspaceFilesResult;
  error?: AppError;
}

export type FileScope = "repo" | "run";
export type FileKind = "code" | "markdown" | "json" | "image" | "text" | "binary";

export interface ReadFileRequest {
  scope: FileScope;
  run_dir?: string;
  repo?: string;
  path: string;
}

export interface FileContentView {
  scope: FileScope;
  path: string;
  name: string;
  kind: FileKind;
  language?: string;
  mime_type?: string;
  content?: string;
  data_base64?: string;
  total_bytes: number;
  truncated: boolean;
  binary: boolean;
}

export interface FileContentResponse {
  file?: FileContentView;
  error?: AppError;
}

export type ArtifactCategory = "plan" | "doc" | "image" | "review" | "contract" | "output";

export interface ArtifactItem {
  scope: FileScope;
  path: string;
  title: string;
  category: ArtifactCategory;
  kind: string;
  size: number;
  updated_at?: string;
}

export interface RunSummaryDigest {
  stage: Stage;
  gate?: Gate;
  brief: string;
  acceptance: string;
  plan_revision: number;
  attempt_count: number;
  candidate?: string;
  latest_verify_passed?: boolean;
  latest_review_verdict?: string;
  latest_review_summary?: string;
}

export interface RunArtifactsResult {
  run_dir: string;
  repo?: string;
  summary: RunSummaryDigest;
  artifacts: ArtifactItem[];
}

export interface RunArtifactsResponse {
  result?: RunArtifactsResult;
  error?: AppError;
}

export type StreamEventKind =
  | "lifecycle"
  | "thinking"
  | "text_delta"
  | "tool_call"
  | "tool_result"
  | "command_output"
  | "file_change"
  | "permission_denied"
  | "artifact"
  | "error";

export interface StreamEvent {
  seq: number;
  kind: StreamEventKind;
  role?: Role;
  profile_id?: string;
  title?: string;
  summary?: string;
  detail?: string;
  path?: string;
  status?: string;
  timestamp: string;
}

export interface StreamEventsView {
  run_dir: string;
  events: StreamEvent[];
  next_offset: number;
  total: number;
  eof: boolean;
}

export interface StreamEventsResponse {
  stream?: StreamEventsView;
  error?: AppError;
}

export interface GitGraphNode {
  sha: string;
  short_sha: string;
  parents?: string[];
  refs?: string[];
  author: string;
  subject: string;
  committed_at?: string;
  is_base?: boolean;
  is_current_candidate?: boolean;
  is_delivered?: boolean;
  attempt?: number;
  builder_profile?: string;
  verify_outcome?: string;
  review_verdict?: string;
}

export interface GitGraphView {
  run_dir: string;
  repo: string;
  head_sha: string;
  branch: string;
  base_sha?: string;
  current_candidate?: string;
  nodes: GitGraphNode[];
  truncated: boolean;
}

export interface GitGraphResponse {
  graph?: GitGraphView;
  error?: AppError;
}

export interface TerminalCapabilities {
  mode: "external" | "embedded" | string;
  supports_interactive_attach: boolean;
  available: boolean;
  label: string;
  plugin_id?: string;
}

export interface TerminalCapabilitiesResponse {
  capabilities?: TerminalCapabilities;
  error?: AppError;
}

export interface OpenTerminalRequest {
  run_dir?: string;
  repo?: string;
  target?: "worktree" | "repo";
}

export interface TerminalLaunchResult {
  mode: string;
  target_dir: string;
  launcher: string;
  args: string[];
}

export interface TerminalLaunchResponse {
  launch?: TerminalLaunchResult;
  error?: AppError;
}

export interface DiagLogEntry {
  timestamp?: string;
  level?: "info" | "warn" | "error" | string;
  source: string;
  op: string;
  duration_ms?: number;
  ok: boolean;
  code?: string;
  message?: string;
  detail?: string;
  meta?: Record<string, string>;
}

export interface DiagLogView {
  log_path: string;
  log_dir: string;
  total_bytes: number;
  error_count: number;
  entries: DiagLogEntry[];
  raw_tail: string;
}

export interface DiagLogExportResult {
  export_path: string;
  entry_count: number;
  total_bytes: number;
}

export interface DiagLogResponse {
  log?: DiagLogView;
  error?: AppError;
}

export interface DiagLogExportResponse {
  export?: DiagLogExportResult;
  error?: AppError;
}

export interface DiagLogAckResponse {
  recorded: boolean;
}

export interface RepoProfile {
  stack: string;
  package_manager?: string;
  suggested_verify?: string[];
  candidate_commands?: string[][];
  confidence: string;
  signals?: string[];
}

export interface ProjectInfo {
  repo: string;
  name: string;
  branch: string;
  head_sha: string;
  clean: boolean;
  profile: RepoProfile;
  run_count: number;
  registered: boolean;
}

export interface ProjectResponse {
  project?: ProjectInfo;
  error?: AppError;
}

export interface TaskDraft {
  brief?: string;
  acceptance?: string;
  base_sha: string;
  scope?: string[];
  verify: VerifySpec;
  roles: RoleBindings;
  max_attempts?: number;
  incomplete?: boolean;
  missing?: string[];
  updated_at?: string;
}

export interface InitDraftRequest {
  repo: string;
  brief?: string;
  roles?: RoleBindings;
  max_attempts?: number;
  parent_dir?: string;
}

export interface UpdateDraftRequest {
  run_dir: string;
  brief?: string;
  acceptance?: string;
  scope?: string[];
  verify?: VerifySpec;
  roles?: RoleBindings;
  max_attempts?: number;
}

export interface PanelContribution {
  id: string;
  title: string;
  icon?: string;
  scope: "project" | "run" | "both" | string;
  order: number;
  built_in?: boolean;
}

export interface CommandContribution {
  id: string;
  title: string;
  category: string;
  shortcut?: string;
  when?: "always" | "hasProject" | "hasRun" | string;
}

export interface ExtensionManifest {
  id: string;
  name: string;
  version: string;
  panels?: PanelContribution[];
  commands?: CommandContribution[];
}

export interface ExtensionCatalog {
  manifests: ExtensionManifest[];
  panels: PanelContribution[];
  commands: CommandContribution[];
}

export interface ExtensionsResponse {
  catalog?: ExtensionCatalog;
  error?: AppError;
}

export interface CommitDetail {
  sha: string;
  short_sha: string;
  parents?: string[];
  refs?: string[];
  author: string;
  author_email?: string;
  committed_at?: string;
  subject: string;
  body?: string;
  files: DiffFileStat[];
  patch?: string;
  truncated: boolean;
  total_bytes: number;
}

export interface CommitDetailResponse {
  detail?: CommitDetail;
  error?: AppError;
}

export interface WriteFileRequest {
  run_dir?: string;
  repo?: string;
  path: string;
  content: string;
}

export * from "./sessionTypes";
