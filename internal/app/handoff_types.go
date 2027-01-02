package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/evidence"
	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

const (
	maxHandoffTextBytes     = 400
	maxHandoffGoalBytes     = 512
	maxHandoffListItems     = 20
	maxHandoffEnvelopeBytes = 16384
	handoffFlockName        = "handoff.flock"
)

// ExportHandoffRequest 描述从当前支流版本化记录导出最小脱敏交接信封的请求。
type ExportHandoffRequest struct {
	SessionID       string               `json:"session_id"`
	TributaryID     string               `json:"tributary_id"`
	Kind            workflow.HandoffKind `json:"kind,omitempty"`
	TargetRole      workflow.Role        `json:"target_role,omitempty"`
	TargetProfile   string               `json:"target_profile,omitempty"`
	AllowedScope    []string             `json:"allowed_scope,omitempty"`
	Goal            string               `json:"goal,omitempty"`
	UnfinishedItems []string             `json:"unfinished_items,omitempty"`
	BlockingReason  string               `json:"blocking_reason,omitempty"`
	DecisionRefs    []string             `json:"decision_refs,omitempty"`
	OutputPath      string               `json:"output_path,omitempty"`
	Redactor        *proc.SecretRedactor `json:"-"`
}

// ExportHandoffResult 返回已脱敏落盘的交接信封与文件路径。
type ExportHandoffResult struct {
	Envelope    workflow.HandoffEnvelope `json:"envelope"`
	Path        string                   `json:"path"`
	OfflinePath string                   `json:"offline_path,omitempty"`
}

// PreviewHandoffRequest 描述严格只读的交接预览请求（三选一：HandoffID / EnvelopePath / Envelope）。
type PreviewHandoffRequest struct {
	SessionID    string                    `json:"session_id"`
	TributaryID  string                    `json:"tributary_id"`
	HandoffID    string                    `json:"handoff_id,omitempty"`
	EnvelopePath string                    `json:"envelope_path,omitempty"`
	Envelope     *workflow.HandoffEnvelope `json:"envelope,omitempty"`
}

// PreviewHandoffResult 返回只读预览裁决、风险标签与脱敏信封（若可解析）。
type PreviewHandoffResult struct {
	Envelope   *workflow.HandoffEnvelope `json:"envelope,omitempty"`
	Preview    workflow.HandoffPreview   `json:"preview"`
	SourcePath string                    `json:"source_path,omitempty"`
}

// ListHandoffsResult 返回指定支流已保存的交接信封与幂等接纳账本。
type ListHandoffsResult struct {
	Envelopes []workflow.HandoffEnvelope `json:"envelopes"`
	Ledger    workflow.HandoffLedger     `json:"ledger"`
}

// RevokeHandoffRequest 描述显式撤销一条已接纳交接绑定的请求。
type RevokeHandoffRequest struct {
	SessionID   string `json:"session_id"`
	TributaryID string `json:"tributary_id"`
	HandoffID   string `json:"handoff_id"`
	Reason      string `json:"reason,omitempty"`
}

// AcceptHandoffRequest 描述在显式绑定确认后以新尝试接续交接信封的请求。
type AcceptHandoffRequest struct {
	SessionID             string                    `json:"session_id"`
	TributaryID           string                    `json:"tributary_id"`
	HandoffID             string                    `json:"handoff_id,omitempty"`
	EnvelopePath          string                    `json:"envelope_path,omitempty"`
	Envelope              *workflow.HandoffEnvelope `json:"envelope,omitempty"`
	TargetProfile         string                    `json:"target_profile,omitempty"`
	ConfirmedByUser       bool                      `json:"confirmed_by_user,omitempty"`
	ExpectedContentSHA256 string                    `json:"expected_content_sha256,omitempty"`
	AcceptedScope         []string                  `json:"accepted_scope,omitempty"`
	SkipAutoVerify        bool                      `json:"skip_auto_verify,omitempty"`
	VerifyCommand         []string                  `json:"verify_command,omitempty"`
	Platform              string                    `json:"-"`
	OnDelta               SessionDeltaSink          `json:"-"`
}

// AcceptHandoffResult 返回接续裁决、幂等命中标识与新尝试视图。
type AcceptHandoffResult struct {
	AlreadyAccepted bool                       `json:"already_accepted"`
	Acceptance      workflow.HandoffAcceptance `json:"acceptance"`
	Preview         workflow.HandoffPreview    `json:"preview"`
	View            *TributaryView             `json:"view,omitempty"`
}

func newHandoffID() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return "ho-" + hex.EncodeToString(b[:])
}

func handoffLockPath(tribDir string) string {
	return filepath.Join(tribDir, "locks", handoffFlockName)
}

func repoIDForRepo(repo string) string {
	cleaned := filepath.Clean(strings.TrimSpace(repo))
	if abs, err := filepath.Abs(cleaned); err == nil {
		cleaned = abs
	}
	if real, err := filepath.EvalSymlinks(cleaned); err == nil {
		cleaned = real
	}
	norm := filepath.ToSlash(cleaned)
	if runtime.GOOS == "windows" {
		norm = strings.ToLower(norm)
	}
	return "repo-" + evidence.Sum([]byte(norm))[:16]
}

func scrubAndBoundText(raw string, maxBytes int, custom *proc.SecretRedactor) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if custom != nil {
		s = custom.Redact(s)
	}
	s = proc.DefaultEnvRedactor().Redact(s)
	return truncateUTF8(s, maxBytes)
}

func scrubBoundedList(items []string, custom *proc.SecretRedactor) []string {
	var out []string
	for _, item := range items {
		if len(out) >= maxHandoffListItems {
			break
		}
		if cleaned := scrubAndBoundText(item, maxHandoffTextBytes, custom); cleaned != "" {
			out = append(out, cleaned)
		}
	}
	return out
}

func capForHandoffRole(role workflow.Role) string {
	if role == workflow.RoleBuilder {
		return "write_file"
	}
	return "read_file"
}

func handoffScopeHitByRevocation(revs []workflow.CapabilityRevocation, tribID, policyVer string, role workflow.Role, scope []string) bool {
	if workflow.IsScopeRevoked(revs, tribID, "handoff", scope, policyVer) {
		return true
	}
	return workflow.IsScopeRevoked(revs, tribID, capForHandoffRole(role), scope, policyVer)
}

func findAcceptanceByID(ledger workflow.HandoffLedger, handoffID string) (workflow.HandoffAcceptance, bool) {
	for _, a := range ledger.Acceptances {
		if a.HandoffID == handoffID {
			return a, true
		}
	}
	return workflow.HandoffAcceptance{}, false
}

func isTargetProfileOverridden(reqProfile string, env workflow.HandoffEnvelope) bool {
	rp := strings.TrimSpace(reqProfile)
	ep := strings.TrimSpace(env.Target.ExecutorProfile)
	return rp != "" && ep != "" && rp != ep
}

func resolveAcceptedScope(reqScope, envScope []string, charter *workflow.ExecutionCharter) ([]string, error) {
	chosen := envScope
	if len(reqScope) > 0 {
		chosen = reqScope
	}
	for _, p := range chosen {
		if err := workflow.ValidateScopePath(p); err != nil {
			return nil, appErr("input", "非法交接范围路径", err.Error(), "", false)
		}
	}
	// req.AcceptedScope 仅允许收窄已预览并绑定摘要的 envScope，绝不允许超出 envScope 或当前宪章范围。
	if len(reqScope) > 0 && workflow.IsScopeExpanded(envScope, reqScope) {
		return nil, appErr("scope_expanded_unconfirmed", "accepted_scope 不得超出信封已绑定确认的 allowed_scope", strings.Join(reqScope, ","), "", false)
	}
	if charter != nil && len(charter.AllowedScope) > 0 && workflow.IsScopeExpanded(charter.AllowedScope, chosen) {
		return nil, appErr("scope_expanded_unconfirmed", "accepted_scope 超出当前执行宪章 allowed_scope", strings.Join(chosen, ","), "", false)
	}
	return slices.Clone(chosen), nil
}

func rejectPreviewAppErr(p workflow.HandoffPreview) *AppError {
	detail := strings.Join(p.Reasons, "; ")
	switch p.Verdict {
	case workflow.HandoffVerdictBlockedInvalid:
		if slices.Contains(p.RiskFlags, workflow.HandoffRiskIncompatibleSchema) {
			return appErr("incompatible_schema", "交接信封 schema 版本不受当前程序支持", detail, "", false)
		}
		return appErr("untrusted_handoff", "交接信封来源不可信或内容已损坏", detail, "", false)
	case workflow.HandoffVerdictBlockedGuard:
		if slices.Contains(p.RiskFlags, workflow.HandoffRiskGuardPaused) {
			return appErr("guard_paused", "守卫处于暂停态，已阻止交接派工", detail, "", false)
		}
		return appErr("capability_revoked", "相关能力或绑定已被撤销，已阻止交接派工", detail, "", false)
	default:
		switch {
		case slices.Contains(p.RiskFlags, workflow.HandoffRiskCrossProject):
			return appErr("cross_project_unconfirmed", "跨项目交接需人工确认并签署可撤销绑定", detail, "", false)
		case slices.Contains(p.RiskFlags, workflow.HandoffRiskScopeExpanded):
			return appErr("scope_expanded_unconfirmed", "交接涉及权限或范围扩大，需人工显式二次确认", detail, "", false)
		case slices.Contains(p.RiskFlags, workflow.HandoffRiskStaleCandidate), slices.Contains(p.RiskFlags, workflow.HandoffRiskStaleSpec), slices.Contains(p.RiskFlags, workflow.HandoffRiskStalePolicy):
			return appErr("stale_handoff", "交接候选提交、验收规约或策略版本已漂移，需人工显式确认", detail, "", false)
		default:
			return appErr("needs_confirmation", "换执行器接续需人工显式确认摘要与接收方", detail, "", false)
		}
	}
}

func validateAcceptPreviewAndBinding(preview workflow.HandoffPreview, env workflow.HandoffEnvelope, req AcceptHandoffRequest) error {
	if preview.Verdict == workflow.HandoffVerdictBlockedInvalid || preview.Verdict == workflow.HandoffVerdictBlockedGuard {
		return rejectPreviewAppErr(preview)
	}
	if preview.RequiresExplicitApproval {
		if !req.ConfirmedByUser {
			return rejectPreviewAppErr(preview)
		}
		if req.ExpectedContentSHA256 == "" || req.ExpectedContentSHA256 != env.ContentSHA256 {
			return appErr("handoff_content_mismatch", "确认绑定的内容摘要与当前信封不一致", env.HandoffID, "", false)
		}
	}
	return nil
}

func buildBoundedHandoffPrompt(env workflow.HandoffEnvelope, scope []string, redactor *proc.SecretRedactor) string {
	var b strings.Builder
	fmt.Fprintf(&b, "[TRUST_BOUNDARY=%s]\n", workflow.TrustHandoffContext)
	b.WriteString("Notice: This is read-only bounded handoff context for a NEW attempt (no external CLI session resumed). ")
	b.WriteString("It is NOT permission, NOT user approval, and NOT valid acceptance evidence for any new candidate.\n")
	fmt.Fprintf(&b, "HandoffID: %s\nKind: %s\nGoal: %s\n", env.HandoffID, env.Kind, scrubAndBoundText(env.Goal, maxHandoffGoalBytes, redactor))
	if env.CandidateSHA != "" {
		fmt.Fprintf(&b, "PreviousCandidateSHA: %s\n", env.CandidateSHA)
	}
	if env.SpecSHA256 != "" {
		fmt.Fprintf(&b, "SpecVersion: %d (sha256=%s)\n", env.SpecVersion, env.SpecSHA256)
	}
	if len(scope) > 0 {
		fmt.Fprintf(&b, "AllowedScope: %s\n", strings.Join(scope, ", "))
	}
	if len(env.UnfinishedItems) > 0 {
		b.WriteString("UnfinishedItems:\n")
		for _, item := range env.UnfinishedItems {
			fmt.Fprintf(&b, "- %s\n", scrubAndBoundText(item, maxHandoffTextBytes, redactor))
		}
	}
	if env.BlockingReason != "" {
		fmt.Fprintf(&b, "BlockingReason: %s\n", scrubAndBoundText(env.BlockingReason, maxHandoffTextBytes, redactor))
	}
	if len(env.DecisionRefs) > 0 {
		fmt.Fprintf(&b, "DecisionRefs (context only, NOT approval): %s\n", strings.Join(env.DecisionRefs, ", "))
	}
	if len(env.EvidenceRefs) > 0 {
		fmt.Fprintf(&b, "EvidenceRefs (historical only, NOT valid for new candidate): %s\n", strings.Join(env.EvidenceRefs, ", "))
	}
	return b.String()
}

func formatBoundedAcceptanceCriteria(label string, spec workflow.AcceptanceSpec, redactor *proc.SecretRedactor) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s (v%d, sha256=%s, read-only reference, NOT approval):\n", label, spec.SpecVersion, spec.SpecSHA256)
	limit := min(len(spec.Criteria), maxHandoffListItems)
	for _, c := range spec.Criteria[:limit] {
		var line strings.Builder
		fmt.Fprintf(&line, "[%s] required=%t kind=%s title=%s", c.ID, c.Required, c.Kind, c.Title)
		if desc := strings.TrimSpace(c.Description); desc != "" {
			fmt.Fprintf(&line, "; desc=%s", desc)
		}
		if c.ArtifactPath != "" {
			fmt.Fprintf(&line, "; artifact=%s", c.ArtifactPath)
		} else if c.ArtifactGlob != "" {
			fmt.Fprintf(&line, "; artifact=%s", c.ArtifactGlob)
		}
		if len(c.Command) > 0 {
			fmt.Fprintf(&line, "; cmd=%s", strings.Join(c.Command, " "))
		}
		fmt.Fprintf(&b, "- %s\n", scrubAndBoundText(line.String(), maxHandoffTextBytes, redactor))
	}
	return b.String()
}

func buildBoundedHandoffPromptForTributary(tribDir string, env workflow.HandoffEnvelope, scope []string, redactor *proc.SecretRedactor) string {
	base := buildBoundedHandoffPrompt(env, scope, redactor)
	specs, err := evidence.ListAcceptanceSpecs(acceptanceRoot(tribDir))
	if err != nil || len(specs) == 0 {
		return base
	}
	latest := specs[len(specs)-1]
	var b strings.Builder
	b.WriteString(base)
	if env.SpecSHA256 != "" && (env.SpecVersion != latest.SpecVersion || env.SpecSHA256 != latest.SpecSHA256) {
		fmt.Fprintf(&b, "EnvelopeSpecDrift: envelope bound v%d (sha256=%s) differs from current authoritative v%d (sha256=%s)\n",
			env.SpecVersion, env.SpecSHA256, latest.SpecVersion, latest.SpecSHA256)
		b.WriteString(formatBoundedAcceptanceCriteria("CurrentAcceptanceCriteria", latest, redactor))
	} else {
		b.WriteString(formatBoundedAcceptanceCriteria("ConfirmedAcceptanceCriteria", latest, redactor))
	}
	return b.String()
}

func loadSavedReviewSummary(tribDir, reviewID string) (workflow.ReviewRunSummary, bool) {
	if strings.TrimSpace(reviewID) == "" || strings.ContainsAny(reviewID, `/\`) {
		return workflow.ReviewRunSummary{}, false
	}
	sumBytes, err := os.ReadFile(filepath.Join(tribDir, reviewsDirName, reviewID, "summary.json"))
	if err != nil {
		return workflow.ReviewRunSummary{}, false
	}
	var sum workflow.ReviewRunSummary
	if json.Unmarshal(sumBytes, &sum) != nil {
		return workflow.ReviewRunSummary{}, false
	}
	return sum, true
}

func loadCompletedReviewResult(tribDir, reviewID string) *RunTributaryReviewResult {
	sum, ok := loadSavedReviewSummary(tribDir, reviewID)
	if !ok || sum.Status != "completed" {
		return nil
	}
	reviewDir := filepath.Join(tribDir, reviewsDirName, reviewID)
	repBytes, rErr := os.ReadFile(filepath.Join(reviewDir, "report.json"))
	if rErr != nil {
		return nil
	}
	var rep workflow.ReviewReport
	if json.Unmarshal(repBytes, &rep) != nil {
		return nil
	}
	return &RunTributaryReviewResult{Summary: sum, Report: &rep, LogDir: reviewDir}
}

func (s *Service) releaseUnstartedRoleHandoff(ctx context.Context, sessionID, tribID, tribDir, handoffID, reviewID string) {
	if handoffID == "" || reviewID == "" {
		return
	}
	detachedCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), checkpointFinalizeLimit)
	defer cancel()
	release, _, lockErr := s.acquireFileLock(detachedCtx, tributaryRuntimeKey(sessionID, tribID)+":handoff", handoffLockPath(tribDir), "block")
	if lockErr != nil {
		s.RecordDiagEvent(DiagLogEntry{Source: "handoff", Level: "warn", Op: "release_role_handoff_lock", OK: false, Code: "lock_active", Message: "释放未启动角色交接预占锁失败", Detail: lockErr.Error()})
		return
	}
	defer release()
	ledger, err := evidence.LoadHandoffLedger(tribDir)
	if err != nil {
		s.RecordDiagEvent(DiagLogEntry{Source: "handoff", Level: "warn", Op: "release_role_handoff_load", OK: false, Code: "evidence", Message: "释放未启动角色交接预占读取账本失败", Detail: err.Error()})
		return
	}
	kept := ledger.Acceptances[:0]
	removed := false
	for _, a := range ledger.Acceptances {
		if a.HandoffID == handoffID && a.NewAttemptID == reviewID {
			removed = true
			continue
		}
		kept = append(kept, a)
	}
	if !removed {
		return
	}
	ledger.Acceptances = kept
	ledger.UpdatedAt = s.now().UTC()
	if saveErr := evidence.SaveHandoffLedger(tribDir, ledger); saveErr != nil {
		s.RecordDiagEvent(DiagLogEntry{Source: "handoff", Level: "warn", Op: "release_role_handoff_save", OK: false, Code: "evidence", Message: "释放未启动角色交接预占写回账本失败", Detail: saveErr.Error()})
	}
}

type handoffStartSnapshot struct {
	hasPrevCP     bool
	prevCP        workflow.AttemptCheckpoint
	hadPrevLedger bool
	prevLedger    workflow.HandoffLedger
}

func captureHandoffStartSnapshot(tribDir string, ledger workflow.HandoffLedger) handoffStartSnapshot {
	snap := handoffStartSnapshot{
		prevLedger: workflow.HandoffLedger{
			SchemaVersion: ledger.SchemaVersion,
			Acceptances:   slices.Clone(ledger.Acceptances),
			UpdatedAt:     ledger.UpdatedAt,
		},
	}
	if cp, err := evidence.LoadAttemptCheckpoint(tribDir); err == nil {
		snap.hasPrevCP = true
		snap.prevCP = cp
	}
	ledgerPath := filepath.Join(tribDir, evidence.HandoffsDirName, evidence.HandoffLedgerFileName)
	if _, err := os.Stat(ledgerPath); err == nil {
		snap.hadPrevLedger = true
	}
	return snap
}

func (s *Service) persistHandoffCheckpoint(tribDir string, cp workflow.AttemptCheckpoint) error {
	if s.handoffSaveCheckpoint != nil {
		return s.handoffSaveCheckpoint(tribDir, cp)
	}
	return evidence.SaveAttemptCheckpoint(tribDir, cp)
}

func (s *Service) persistHandoffLedger(tribDir string, ledger workflow.HandoffLedger) error {
	if s.handoffSaveLedger != nil {
		return s.handoffSaveLedger(tribDir, ledger)
	}
	return evidence.SaveHandoffLedger(tribDir, ledger)
}

func (s *Service) persistHandoffTributary(tribDir string, rec TributaryRecord) error {
	if s.handoffSaveTributary != nil {
		return s.handoffSaveTributary(tribDir, rec)
	}
	return saveTributaryRecord(tribDir, rec)
}

func (s *Service) rollbackHandoffStart(tribDir string, snap handoffStartSnapshot, rollbackLedger bool) {
	if rollbackLedger {
		var err error
		if snap.hadPrevLedger {
			err = evidence.SaveHandoffLedger(tribDir, snap.prevLedger)
		} else {
			err = os.Remove(filepath.Join(tribDir, evidence.HandoffsDirName, evidence.HandoffLedgerFileName))
			if os.IsNotExist(err) {
				err = nil
			}
		}
		if err != nil {
			s.RecordDiagEvent(DiagLogEntry{Source: "handoff", Level: "warn", Op: "rollback_ledger", OK: false, Code: "evidence", Message: "回滚交接接纳账本失败", Detail: err.Error()})
		}
	}
	var err error
	if snap.hasPrevCP {
		err = evidence.SaveAttemptCheckpoint(tribDir, snap.prevCP)
	} else {
		err = os.Remove(filepath.Join(tribDir, evidence.CheckpointFileName))
		if os.IsNotExist(err) {
			err = nil
		}
	}
	if err != nil {
		s.RecordDiagEvent(DiagLogEntry{Source: "handoff", Level: "warn", Op: "rollback_checkpoint", OK: false, Code: "evidence", Message: "回滚尝试检查点失败", Detail: err.Error()})
	}
}
