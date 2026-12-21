import type { AppError, DiffFileStat } from "./types";

// ADR-0010 Project -> Session -> Workspace 协调者长会话契约
export interface SessionRecord {
  schema_version: number;
  id: string;
  repo: string;
  repo_name: string;
  title: string;
  profile_id: string;
  provider_session_id?: string;
  worktree_path?: string;
  worktree_branch?: string;
  base_sha?: string;
  latest_commit_sha?: string;
  dispatch_count?: number;
  message_count: number;
  created_at: string;
  updated_at: string;
}

export interface SessionToolEvent {
  kind: string;
  title?: string;
  summary?: string;
  detail?: string;
  path?: string;
  status?: string;
}

export interface SessionMessage {
  id: string;
  sender: "user" | "assistant" | string;
  kind?: string;
  profile_id?: string;
  content: string;
  thinking?: string;
  thinking_ms?: number;
  tools?: SessionToolEvent[];
  worker_result?: WorkerDispatchCard;
  verify_result?: SessionVerifyCard;
  confluence?: ConfluenceCard;
  branch_proposals?: BranchProposal[];
  unexpected_dirty_files?: string[];
  status?: "completed" | "cancelled" | "error" | string;
  error?: string;
  created_at: string;
}

export interface SessionDeltaEvent {
  session_id: string;
  lane_id?: string;
  message_id: string;
  kind: "thinking" | "text_delta" | "tool_call" | "tool_result" | "command_output" | "file_change" | "permission_denied" | "done" | "error" | string;
  delta?: string;
  title?: string;
  summary?: string;
  detail?: string;
  path?: string;
  status?: string;
  profile_id?: string;
  timestamp: string;
}

export interface SessionSummary {
  id: string;
  repo: string;
  repo_name: string;
  title: string;
  profile_id: string;
  worktree_branch?: string;
  message_count: number;
  updated_at: string;
}

export interface RuntimeContainmentInfo {
  mode?: string;
  sandbox?: string;
  resume_supported?: boolean;
  mcp_attached?: boolean;
  warnings?: string[];
}

export interface SessionRuntimeStatus {
  session_key: string;
  state: "idle" | "busy" | "closed" | string;
  profile_id?: string;
  session_id?: string;
  turns: number;
  version?: string;
  containment?: RuntimeContainmentInfo;
}

export interface SessionView {
  session: SessionRecord;
  messages: SessionMessage[];
  tributaries?: TributarySummary[];
  runtime_status: SessionRuntimeStatus;
}

export interface CreateSessionRequest {
  repo: string;
  title?: string;
  profile_id?: string;
}

export interface SendSessionMessageRequest {
  session_id: string;
  message: string;
  override_profile?: string;
}

export interface ListSessionsResult {
  sessions: SessionSummary[];
}

export interface SendSessionMessageResult {
  view: SessionView;
  user: SessionMessage;
  message: SessionMessage;
}

export interface SessionResponse {
  session?: SessionView;
  error?: AppError;
}

export interface SessionsListResponse {
  result?: ListSessionsResult;
  error?: AppError;
}

export interface SendSessionMessageResponse {
  result?: SendSessionMessageResult;
  error?: AppError;
}

export interface WorkerDispatchCard {
  profile_id: string;
  brief: string;
  worktree_dir?: string;
  base_sha?: string;
  commit_sha?: string;
  files?: DiffFileStat[];
  patch?: string;
  truncated?: boolean;
  no_edit?: boolean;
  duration_ms: number;
  error?: string;
}

export interface SessionVerifyCard {
  command: string[];
  worktree_dir: string;
  commit_sha?: string;
  passed: boolean;
  exit_code: number;
  output?: string;
  duration_ms: number;
}

export interface DispatchWorkerRequest {
  session_id: string;
  brief: string;
  worker_profile?: string;
}

export interface DispatchWorkerResult {
  view: SessionView;
  message: SessionMessage;
  card: WorkerDispatchCard;
}

export interface DispatchWorkerResponse {
  result?: DispatchWorkerResult;
  error?: AppError;
}

export interface RunSessionVerifyRequest {
  session_id: string;
  command?: string[];
}

export interface RunSessionVerifyResult {
  view: SessionView;
  message: SessionMessage;
  card: SessionVerifyCard;
}

export interface RunSessionVerifyResponse {
  result?: RunSessionVerifyResult;
  error?: AppError;
}

// ADR-0011 河道并行支流与 L0/L1/L2 分级汇流契约
export type ConfluenceTier = "L0" | "L1" | "L2" | string;

export interface TributaryRecord {
  schema_version: number;
  id: string;
  session_id: string;
  title: string;
  brief: string;
  worker_profile: string;
  status: "running" | "completed" | "needs_attention" | "cancelled" | "error" | string;
  confluence_tier?: ConfluenceTier;
  tier_reason?: string;
  systemic_suggestion?: string;
  summary?: string;
  worktree_path?: string;
  worktree_branch?: string;
  base_sha?: string;
  latest_commit_sha?: string;
  changed_files_count?: number;
  no_edit?: boolean;
  verify_ran?: boolean;
  verify_passed?: boolean;
  verify_exit_code?: number;
  verify_fail_count?: number;
  absorbed?: boolean;
  message_count: number;
  turn_count: number;
  created_at: string;
  updated_at: string;
}

export interface TributarySummary {
  id: string;
  session_id: string;
  title: string;
  worker_profile: string;
  status: "running" | "completed" | "needs_attention" | "cancelled" | "error" | string;
  confluence_tier?: ConfluenceTier;
  tier_reason?: string;
  systemic_suggestion?: string;
  summary?: string;
  worktree_path?: string;
  worktree_branch?: string;
  latest_commit_sha?: string;
  changed_files_count?: number;
  no_edit?: boolean;
  verify_ran?: boolean;
  verify_passed?: boolean;
  absorbed?: boolean;
  updated_at: string;
}

export interface TributaryView {
  tributary: TributaryRecord;
  messages: SessionMessage[];
  runtime_status: SessionRuntimeStatus;
}

export interface ConfluenceCard {
  tributary_id: string;
  title: string;
  worker_profile: string;
  tier: ConfluenceTier;
  reason?: string;
  summary?: string;
  systemic_suggestion?: string;
  worktree_dir?: string;
  worktree_branch?: string;
  base_sha?: string;
  commit_sha?: string;
  files?: DiffFileStat[];
  patch?: string;
  truncated?: boolean;
  no_edit?: boolean;
  verify_ran?: boolean;
  verify_passed?: boolean;
  verify_exit_code?: number;
  verify_output?: string;
  absorbed?: boolean;
  duration_ms: number;
}

export interface StartTributaryRequest {
  session_id: string;
  brief: string;
  title?: string;
  worker_profile?: string;
  verify_command?: string[];
  skip_auto_verify?: boolean;
}

export interface StartTributaryResult {
  view: TributaryView;
  main_view: SessionView;
  confluence_msg?: SessionMessage;
}

export interface SendTributaryMessageRequest {
  session_id: string;
  tributary_id: string;
  message: string;
  verify_command?: string[];
  skip_auto_verify?: boolean;
}

export interface SendTributaryMessageResult {
  view: TributaryView;
  user: SessionMessage;
  message: SessionMessage;
}

export interface RunTributaryVerifyRequest {
  session_id: string;
  tributary_id: string;
  command?: string[];
}

export interface RunTributaryVerifyResult {
  view: TributaryView;
  message: SessionMessage;
  card: SessionVerifyCard;
}

export interface AbsorbTributaryResult {
  main_view: SessionView;
  view: TributaryView;
  summary: string;
}

export interface TributaryResponse {
  tributary?: TributaryView;
  error?: AppError;
}

export interface StartTributaryResponse {
  result?: StartTributaryResult;
  error?: AppError;
}

export interface SendTributaryMessageResponse {
  result?: SendTributaryMessageResult;
  error?: AppError;
}

export interface RunTributaryVerifyResponse {
  result?: RunTributaryVerifyResult;
  error?: AppError;
}

export interface AbsorbTributaryResponse {
  result?: AbsorbTributaryResult;
  error?: AppError;
}

export interface BranchProposal {
  id: string;
  title: string;
  worker_profile?: string;
  brief: string;
  status: "proposed" | "launched" | "dismissed" | string;
  tributary_id?: string;
}

export interface LaunchBranchProposalRequest {
  session_id: string;
  message_id: string;
  proposal_id: string;
  worker_profile?: string;
}

export interface DismissBranchProposalRequest {
  session_id: string;
  message_id: string;
  proposal_id: string;
}
