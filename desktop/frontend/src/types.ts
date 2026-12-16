export type Stage = "intake" | "plan" | "build" | "verify" | "complete";
export type Gate = "" | "confirm_task" | "review_delivery" | "review_rejection";

export interface AppError {
  code: string;
  message: string;
  detail?: string;
  log_path?: string;
  retryable: boolean;
}

export interface LockInfo {
  held: boolean;
  pid?: number;
  source?: string;
  operation?: string;
  started_at?: string;
}

export interface ActionState {
  can_confirm_task: boolean;
  can_return_task: boolean;
  can_execute_step: boolean;
  can_confirm_delivery: boolean;
  can_return_candidate: boolean;
}

export interface ProgressState {
  stage_index: number;
  stage_total: number;
  attempt_count: number;
  attempt_limit: number;
}

export interface Task {
  schema_version: number;
  revision: string;
  brief: string;
  acceptance: string;
  adr: string;
  plan: string;
  base_sha: string;
  seed_sha?: string;
  edit_path: string;
  package: string;
  test: string;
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
  report: Report;
  package: string;
  test: string;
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
  clean_before: boolean;
  clean_after: boolean;
  before_sha: string;
  after_sha: string;
}

export interface AttemptView {
  attempt: number;
  source: string;
  candidate: string;
  key: Key;
  report?: Report;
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
  builder?: string;
  run_id?: string;
  spec_sha256?: string;
  base_sha?: string;
  candidate?: string;
  stop_reason?: string;
  task?: Task;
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

export interface InitRequest {
  repo: string;
  out_dir: string;
  builder: string;
  source?: string;
  task?: Task;
  spec_path?: string;
}

export interface StepRequest {
  run_dir: string;
  builder?: string;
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

export interface PathResponse {
  path?: string;
  error?: AppError;
}

export interface CancelResponse {
  cancelled: boolean;
}
