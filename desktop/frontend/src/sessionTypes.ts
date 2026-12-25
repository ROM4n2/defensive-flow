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
  stale?: boolean;
  exit_code: number;
  output?: string;
  duration_ms: number;
}

// ADR-0011 河道并行支流与 L0/L1/L2 分级汇流契约
export type ConfluenceTier = "L0" | "L1" | "L2" | string;

export interface AcceptanceCounts {
  passed: number;
  failed: number;
  unverified: number;
  pending_manual: number;
  blocked: number;
}

export interface AcceptanceSummary {
  has_spec: boolean;
  has_evidence: boolean;
  spec_version?: number;
  spec_sha256?: string;
  all_required_passed: boolean;
  counts: AcceptanceCounts;
  label: string;
  gate_eligible: boolean;
  gate_reason?: string;
}

export type CriterionKind = "command" | "artifact" | "manual" | "formal_proof" | string;
export type CriterionStatus = "passed" | "failed" | "unverified" | "pending_manual" | "blocked" | string;

export interface CriterionSpec {
  id: string;
  title: string;
  description?: string;
  required: boolean;
  kind: CriterionKind;
  command?: string[];
  artifact_path?: string;
  artifact_glob?: string;
  min_bytes?: number;
  expected_sha256?: string;
}

export interface CriterionEvidence {
  criterion_id: string;
  kind: CriterionKind;
  status: CriterionStatus;
  candidate_sha: string;
  spec_version: number;
  spec_sha256: string;
  evidence_ref?: string;
  reused_from?: string;
  summary?: string;
  checked_at?: string;
}

export interface AcceptanceEvidenceTable {
  schema_version: number;
  tributary_id: string;
  candidate_sha: string;
  spec_version: number;
  spec_sha256: string;
  items: CriterionEvidence[];
  all_required_passed: boolean;
  counts: AcceptanceCounts;
}

export interface AcceptanceSpec {
  schema_version: number;
  spec_version: number;
  spec_sha256?: string;
  created_at: string;
  criteria: CriterionSpec[];
}

export interface AcceptanceVersionSummary {
  spec_version: number;
  spec_sha256: string;
  has_table: boolean;
  all_required_passed: boolean;
  counts: AcceptanceCounts;
  summary?: string;
}

export interface AcceptanceView {
  tributary_id: string;
  candidate_sha?: string;
  is_current: boolean;
  has_spec: boolean;
  has_evidence: boolean;
  spec_version?: number;
  spec_sha256?: string;
  all_required_passed: boolean;
  gate_eligible: boolean;
  gate_reason?: string;
  counts: AcceptanceCounts;
  summary: string;
  spec?: AcceptanceSpec;
  table?: AcceptanceEvidenceTable;
  history?: AcceptanceVersionSummary[];
}

export interface AcceptanceCriterionLogView {
  tributary_id: string;
  criterion_id: string;
  kind: CriterionKind;
  status: CriterionStatus;
  candidate_sha: string;
  spec_version: number;
  spec_sha256: string;
  summary?: string;
  evidence_ref?: string;
  reused_from?: string;
  argv?: string[];
  exit_code?: number | null;
  stdout?: string;
  stderr?: string;
  truncated: boolean;
  checked_at?: string;
}

export interface InspectAcceptanceRequest {
  session_id: string;
  tributary_id: string;
  spec_version?: number;
}

export interface ConfirmAcceptanceSpecRequest {
  session_id: string;
  tributary_id: string;
  criteria: CriterionSpec[];
}

export interface VerifyTributaryAcceptanceRequest {
  session_id: string;
  tributary_id: string;
}

export interface ConfirmManualCriterionRequest {
  session_id: string;
  tributary_id: string;
  criterion_id: string;
  candidate_sha: string;
  spec_version: number;
  note?: string;
}

export interface ReadAcceptanceCriterionLogRequest {
  session_id: string;
  tributary_id: string;
  criterion_id: string;
  spec_version?: number;
  candidate_sha?: string;
}

export interface AcceptanceResponse {
  view?: AcceptanceView;
  error?: AppError;
}

export interface AcceptanceLogResponse {
  log?: AcceptanceCriterionLogView;
  error?: AppError;
}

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
  verify_commit_sha?: string;
  verify_ran?: boolean;
  verify_passed?: boolean;
  verify_exit_code?: number;
  verify_fail_count?: number;
  absorbed?: boolean;
  acceptance?: AcceptanceSummary;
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
  acceptance?: AcceptanceSummary;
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
  acceptance?: AcceptanceSummary;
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

// Wave 2A (FLOW-B1 #14 + FLOW-B3 #17) 权威快照、恢复检查点与归一化生命周期契约
export type RecoveryDisposition =
  | "none"
  | "recovered_candidate"
  | "interrupted_no_edit"
  | "needs_confirmation"
  | "incompatible_schema"
  | "corrupt_record"
  | string;

export interface RecoveryObservation {
  disposition: RecoveryDisposition;
  reason?: string;
  attempt_id?: string;
  worktree_path?: string;
  expected_branch?: string;
  actual_branch?: string;
  start_sha?: string;
  head_sha?: string;
  clean: boolean;
  dirty_paths?: string[];
  can_claim_candidate: boolean;
  disk_schema_version?: number;
  supported_min?: number;
  supported_max?: number;
}

export interface UsageSummary {
  input_tokens?: number | null;
  output_tokens?: number | null;
  total_tokens?: number | null;
  cost_usd?: number | null;
}

export type LifecyclePhase =
  | "idle"
  | "running"
  | "verifying"
  | "awaiting_manual"
  | "needs_confirmation"
  | "ready_to_absorb"
  | "absorbed"
  | "failed"
  | "cancelled"
  | "paused_guard_failure"
  | string;

export interface LifecycleEvent {
  seq: number;
  session_id?: string;
  tributary_id?: string;
  attempt_id?: string;
  profile_id?: string;
  kind: "started" | "tool_start" | "tool_end" | "exited" | "failed" | "cancelled" | string;
  phase?: LifecyclePhase;
  tool_name?: string;
  status?: string;
  detail?: string;
  elapsed_ms?: number | null;
  usage?: UsageSummary | null;
  timestamp: string;
}

export interface PendingAction {
  action_id: string;
  kind: "manual_criterion" | "confirm_recovery" | "absorb_tributary" | "branch_proposal" | "guard_approval" | string;
  tributary_id?: string;
  attempt_id?: string;
  candidate_sha?: string;
  spec_version?: number;
  criterion_id?: string;
  policy_version?: string;
  title: string;
  reason?: string;
}

export interface TributarySnapshot {
  tributary_id: string;
  title: string;
  worker_profile: string;
  phase: LifecyclePhase;
  attempt_id?: string;
  attempt_seq?: number;
  start_sha?: string;
  candidate_sha?: string;
  policy_version?: string;
  guard_state?: string;
  executor_exited: boolean;
  executor_outcome?: string;
  recovery?: RecoveryObservation;
  acceptance?: AcceptanceSummary;
  last_lifecycle?: LifecycleEvent;
  external_refs?: Record<string, string>;
  updated_at: string;
}

export interface SessionSnapshot {
  schema_version: number;
  session_id: string;
  state_version: number;
  generated_at: string;
  main_phase: LifecyclePhase;
  tributaries: TributarySnapshot[];
  pending_actions: PendingAction[];
}

export interface StateDeltaEvent {
  session_id: string;
  state_version: number;
  kind: "snapshot_replaced" | "tributary_changed" | "lifecycle" | "pending_changed" | string;
  tributary_id?: string;
  attempt_id?: string;
  candidate_sha?: string;
  lifecycle?: LifecycleEvent;
  tributary?: TributarySnapshot;
  pending_actions?: PendingAction[];
  timestamp: string;
}

export interface ClaimRecoveredCandidateRequest {
  session_id: string;
  tributary_id: string;
  attempt_id?: string;
  note?: string;
}

export interface AbandonUnconfirmedAttemptRequest {
  session_id: string;
  tributary_id: string;
  attempt_id?: string;
  reason?: string;
}

export interface SessionSnapshotResponse {
  snapshot?: SessionSnapshot;
  error?: AppError;
}

export interface ReconcileTributaryResult {
  view: TributaryView;
  observation: RecoveryObservation;
  mutated: boolean;
}

export interface ReconcileTributaryResponse {
  result?: ReconcileTributaryResult;
  error?: AppError;
}

export interface GuardStateView {
  schema_version: number;
  tributary_id: string;
  session_id: string;
  attempt_id?: string;
  policy_version: string;
  policy_seq: number;
  guard_mode: "standard" | "strict" | string;
  guard_state: string;
  pause_reason?: string;
  updated_at: string;
}

export interface GuardStateResponse {
  guard?: GuardStateView;
  error?: AppError;
}

export interface ResolveGuardApprovalRequest {
  session_id: string;
  tributary_id: string;
  action_id: string;
  attempt_id: string;
  policy_version: string;
  allow: boolean;
  reason?: string;
}

export interface RevokeCapabilityRequest {
  session_id: string;
  tributary_id: string;
  capability: string;
  target_prefix?: string;
  reason?: string;
}

export interface RunTributaryReviewRequest {
  session_id: string;
  tributary_id: string;
  reviewer_profile?: string;
  candidate_sha?: string;
  prompt?: string;
}

export interface RunTributaryReviewResponse {
  result?: {
    summary: {
      review_id: string;
      tributary_id: string;
      candidate_sha: string;
      reviewer_profile: string;
      guard_mode: string;
      verdict?: string;
      summary?: string;
      artifact_dir: string;
      clean_before: boolean;
      clean_after: boolean;
      denied_count: number;
      status: string;
      finished_at: string;
    };
    log_dir: string;
  };
  error?: AppError;
}

export type HandoffKind = "role_handoff" | "executor_handoff" | "cross_project_handoff";

export type HandoffPreviewVerdict =
  | "ready"
  | "needs_confirmation"
  | "blocked_duplicate"
  | "blocked_guard"
  | "blocked_invalid";

export type HandoffRiskFlag =
  | "stale_candidate"
  | "stale_spec"
  | "stale_policy"
  | "cross_project"
  | "scope_expanded"
  | "duplicate"
  | "guard_paused"
  | "capability_revoked"
  | "untrusted_origin"
  | "incompatible_schema";

export interface HandoffEnvelope {
  schema_version: number;
  handoff_id: string;
  kind: HandoffKind;
  created_at: string;
  source: {
    repo_id: string;
    session_id: string;
    tributary_id: string;
    attempt_id: string;
    role: string;
    executor_profile?: string;
    worktree_path?: string;
    branch_ref?: string;
  };
  target: {
    role: string;
    executor_profile?: string;
    allowed_scope?: string[];
  };
  goal: string;
  spec_version?: number;
  spec_sha256?: string;
  candidate_sha?: string;
  decision_refs?: string[];
  evidence_refs?: string[];
  unfinished_items?: string[];
  blocking_reason?: string;
  policy_version: string;
  guard_state: string;
  content_sha256: string;
  external_refs?: Record<string, string>;
}

export interface HandoffPreview {
  handoff_id: string;
  kind: HandoffKind;
  verdict: HandoffPreviewVerdict;
  trust_boundary: string;
  requires_explicit_approval: boolean;
  can_accept: boolean;
  content_sha256?: string;
  risk_flags?: HandoffRiskFlag[];
  reasons?: string[];
}

export interface HandoffAcceptance {
  handoff_id: string;
  content_sha256: string;
  kind: HandoffKind;
  recipient_profile?: string;
  recipient_role: string;
  target_repo_id: string;
  target_tributary_id: string;
  allowed_scope?: string[];
  policy_version: string;
  new_attempt_id?: string;
  confirmed_by_user: boolean;
  revoked?: boolean;
  accepted_at: string;
}

export interface HandoffLedger {
  schema_version: number;
  acceptances?: HandoffAcceptance[];
  updated_at: string;
}

export interface ExportHandoffRequest {
  session_id: string;
  tributary_id: string;
  kind?: HandoffKind;
  target_role?: string;
  target_profile?: string;
  allowed_scope?: string[];
  goal?: string;
  unfinished_items?: string[];
  blocking_reason?: string;
  decision_refs?: string[];
  output_path?: string;
}

export interface ExportHandoffResponse {
  result?: {
    envelope: HandoffEnvelope;
    path: string;
    offline_path?: string;
  };
  error?: AppError;
}

export interface PreviewHandoffRequest {
  session_id: string;
  tributary_id: string;
  handoff_id?: string;
  envelope_path?: string;
  envelope?: HandoffEnvelope;
}

export interface PreviewHandoffResponse {
  result?: {
    envelope?: HandoffEnvelope;
    preview: HandoffPreview;
    source_path?: string;
  };
  error?: AppError;
}

export interface AcceptHandoffRequest {
  session_id: string;
  tributary_id: string;
  handoff_id?: string;
  envelope_path?: string;
  envelope?: HandoffEnvelope;
  target_profile?: string;
  confirmed_by_user?: boolean;
  expected_content_sha256?: string;
  accepted_scope?: string[];
  skip_auto_verify?: boolean;
  verify_command?: string[];
}

export interface AcceptHandoffResponse {
  result?: {
    already_accepted: boolean;
    acceptance: HandoffAcceptance;
    preview: HandoffPreview;
    view?: TributaryView;
  };
  error?: AppError;
}

export interface ListHandoffsResponse {
  result?: {
    envelopes: HandoffEnvelope[];
    ledger: HandoffLedger;
  };
  error?: AppError;
}

export interface RevokeHandoffRequest {
  session_id: string;
  tributary_id: string;
  handoff_id: string;
  reason?: string;
}

export interface HandoffLedgerResponse {
  ledger?: HandoffLedger;
  error?: AppError;
}
