export type Role = "planner" | "builder" | "reviewer";
export type Protocol = "acp" | "cli";

export type SuggestedAction =
  | "none"
  | "refresh"
  | "inspect_diff"
  | "inspect_logs"
  | "fix_input";

export interface AppError {
  code: string;
  message: string;
  detail?: string;
  log_path?: string;
  retryable: boolean;
  suggested_action?: SuggestedAction;
}

export interface RoleBindings {
  planner: string;
  builder: string;
  reviewer?: string;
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

export interface AgentsResponse {
  agents: AgentAvailability[];
  error?: AppError;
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
  run_dir?: string;
  attempt?: number;
  against: "compare" | "commit" | "base" | string;
  from_sha: string;
  to_sha: string;
  files: DiffFileStat[];
  patch?: string;
  truncated: boolean;
  total_bytes: number;
}

export interface DiffResponse {
  diff?: DiffView;
  error?: AppError;
}

export interface RepoResponse {
  repo?: RepoInfo;
  error?: AppError;
}

export interface PathResponse {
  path?: string;
  error?: AppError;
}

export interface CancelResponse {
  cancelled: boolean;
}

export type BranchDispatchMode = "auto" | "confirm";

export interface WorkbenchSettings {
  branch_dispatch_mode: BranchDispatchMode;
  index_path?: string;
}

export interface UpdateSettingsRequest {
  branch_dispatch_mode?: BranchDispatchMode;
}

export interface SettingsResponse {
  settings?: WorkbenchSettings;
  error?: AppError;
}

export interface RepoProfile {
  stack: string;
  package_manager?: string;
  suggested_verify?: string[];
  candidate_commands?: string[][];
  confidence: string;
  signals?: string[];
}

export interface ProjectGroup {
  repo: string;
  repo_name: string;
  registered?: boolean;
  profile?: RepoProfile;
  latest_activity?: string;
}

export interface ListProjectsResult {
  projects: ProjectGroup[];
  settings: WorkbenchSettings;
}

export interface ProjectsResponse {
  result?: ListProjectsResult;
  error?: AppError;
}

export interface ProjectInfo {
  repo: string;
  name: string;
  branch: string;
  head_sha: string;
  clean: boolean;
  profile: RepoProfile;
  session_count: number;
  registered: boolean;
}

export interface ProjectResponse {
  project?: ProjectInfo;
  error?: AppError;
}

export interface WorkspaceFilesRequest {
  repo: string;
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

export type FileScope = "repo";
export type FileKind = "code" | "markdown" | "json" | "image" | "text" | "binary";

export interface ReadFileRequest {
  repo: string;
  path: string;
}

export interface WriteFileRequest {
  repo: string;
  path: string;
  content: string;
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

export interface GitGraphNode {
  sha: string;
  short_sha: string;
  parents?: string[];
  refs?: string[];
  author: string;
  subject: string;
  committed_at?: string;
}

export interface GitGraphView {
  repo: string;
  head_sha: string;
  branch: string;
  nodes: GitGraphNode[];
  truncated: boolean;
}

export interface GitGraphResponse {
  graph?: GitGraphView;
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
  repo: string;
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

export interface PanelContribution {
  id: string;
  title: string;
  icon?: string;
  scope: "project" | "both" | string;
  order: number;
  built_in?: boolean;
}

export interface CommandContribution {
  id: string;
  title: string;
  category: string;
  shortcut?: string;
  when?: "always" | "hasProject" | "hasSession" | string;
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

export * from "./sessionTypes";
