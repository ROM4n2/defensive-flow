package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

const (
	reviewsDirName         = "reviews"
	reviewCheckoutsDirName = "review-checkouts"
	defaultReviewPrompt    = "You are a strict read-only Reviewer. Inspect the candidate commit and acceptance evidence, do NOT modify files, and respond with a single JSON object: {\"verdict\":\"approve|reject\",\"summary\":\"...\",\"issues\":[{\"severity\":\"...\",\"file\":\"...\",\"message\":\"...\"}]}."
)

// RunTributaryReviewRequest 描述一次强制只读的支流评审请求。
type RunTributaryReviewRequest struct {
	SessionID       string `json:"session_id"`
	TributaryID     string `json:"tributary_id"`
	ReviewerProfile string `json:"reviewer_profile,omitempty"`
	CandidateSHA    string `json:"candidate_sha,omitempty"`
	HandoffID       string `json:"handoff_id,omitempty"`
	Prompt          string `json:"prompt,omitempty"`
	Platform        string `json:"-"` // 仅供确定性测试注入
}

// RunTributaryReviewResult 返回强制只读 Reviewer 的摘要、结构化报告与独立日志目录。
type RunTributaryReviewResult struct {
	Summary workflow.ReviewRunSummary `json:"summary"`
	Report  *workflow.ReviewReport    `json:"report,omitempty"`
	LogDir  string                    `json:"log_dir"`
}

func guardErrToAppErr(err error) *AppError {
	if err == nil {
		return nil
	}
	var ae *AppError
	if errors.As(err, &ae) {
		return ae
	}
	msg := proc.DefaultEnvRedactor().Redact(err.Error())
	switch {
	case errors.Is(err, executor.ErrUnsupportedStrictGuard):
		return appErr("unsupported_strict_guard", "当前平台或执行器不支持严格模式守卫，已拒绝启动", msg, "", false)
	case errors.Is(err, executor.ErrGuardInitFailed):
		return appErr("guard_init_failed", "严格模式守卫初始化失败，已拒绝启动", msg, "", false)
	case errors.Is(err, executor.ErrCapabilityRevoked):
		return appErr("capability_revoked", "目标能力已被撤销", msg, "", false)
	case errors.Is(err, executor.ErrGuardPaused):
		return appErr("guard_paused", "运行中守卫已暂停，已阻断受保护操作", msg, "", false)
	case errors.Is(err, executor.ErrPermissionDenied):
		return appErr("permission_denied", "严格模式权限守卫已拒绝该操作", msg, "", false)
	default:
		return appErr("executor", "执行只读 Reviewer 失败", msg, "", false)
	}
}

func (s *Service) resolveReviewerProfile(id string) (executor.AgentProfile, error) {
	if strings.TrimSpace(id) != "" {
		p, err := s.profiles.Get(strings.TrimSpace(id))
		if err != nil {
			return executor.AgentProfile{}, appErr("input", "未找到指定的 Reviewer 执行器", id, "", false)
		}
		return p, nil
	}
	if p, err := s.profiles.Get("opencode-acp"); err == nil {
		return p, nil
	}
	for _, p := range s.profiles.List() {
		if p.Protocol == executor.ProtocolACP && p.SupportsRole(workflow.RoleReviewer) {
			return p, nil
		}
	}
	return executor.AgentProfile{}, appErr("unsupported_strict_guard", "未找到支持严格只读模式的 ACP Reviewer 执行器", "", "", false)
}

// RunTributaryReview 在独立干净 detached checkout 上执行强制只读 Reviewer，
// 并将诊断日志与报告隔离落盘于 <tributaryDir>/reviews/<review_id>/。
func (s *Service) RunTributaryReview(ctx context.Context, req RunTributaryReviewRequest) (RunTributaryReviewResult, error) {
	res, _, _, _, err := s.runTributaryReviewWithHandoff(ctx, req, nil, false, "")
	return res, err
}

func (s *Service) runTributaryReviewWithHandoff(
	ctx context.Context,
	req RunTributaryReviewRequest,
	preloadedEnv *workflow.HandoffEnvelope,
	confirmedByUser bool,
	expectedContentSHA string,
) (RunTributaryReviewResult, workflow.HandoffAcceptance, bool, workflow.HandoffPreview, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	sessionDir, err := s.sessionDirPath(req.SessionID)
	if err != nil {
		return RunTributaryReviewResult{}, workflow.HandoffAcceptance{}, false, workflow.HandoffPreview{}, err
	}
	if !validSessionID(req.TributaryID) {
		return RunTributaryReviewResult{}, workflow.HandoffAcceptance{}, false, workflow.HandoffPreview{}, appErr("input", "非法支流 ID", req.TributaryID, "", false)
	}
	mainRec, err := loadSessionRecord(sessionDir)
	if err != nil {
		return RunTributaryReviewResult{}, workflow.HandoffAcceptance{}, false, workflow.HandoffPreview{}, err
	}
	tribDir := filepath.Join(sessionDir, tributariesDirName, req.TributaryID)
	trib, err := loadTributaryRecord(tribDir)
	if err != nil {
		return RunTributaryReviewResult{}, workflow.HandoffAcceptance{}, false, workflow.HandoffPreview{}, err
	}
	candidateSHA := strings.TrimSpace(req.CandidateSHA)
	if candidateSHA == "" {
		candidateSHA = strings.TrimSpace(trib.LatestCommitSHA)
	}
	if len(candidateSHA) != 40 {
		return RunTributaryReviewResult{}, workflow.HandoffAcceptance{}, false, workflow.HandoffPreview{}, appErr("input", "缺少有效的候选提交 SHA", candidateSHA, "", false)
	}
	profile, err := s.resolveReviewerProfile(req.ReviewerProfile)
	if err != nil {
		return RunTributaryReviewResult{}, workflow.HandoffAcceptance{}, false, workflow.HandoffPreview{}, err
	}
	guardRec, err := s.loadOrInitGuardState(tribDir, req.SessionID, req.TributaryID)
	if err != nil {
		return RunTributaryReviewResult{}, workflow.HandoffAcceptance{}, false, workflow.HandoffPreview{}, err
	}
	if guardRec.GuardState == workflow.GuardStatePausedFailure {
		return RunTributaryReviewResult{}, workflow.HandoffAcceptance{}, false, workflow.HandoffPreview{}, appErr("guard_paused", "守卫处于暂停态，请先复核并重新授权后再评审", guardRec.PauseReason, "", false)
	}

	attemptID := trib.CurrentAttemptID
	if attemptID == "" {
		attemptID = "att-1"
	}
	attemptSeq := max(trib.CurrentAttemptSeq, 1)
	redactor := proc.DefaultEnvRedactor()
	charter := workflow.ExecutionCharter{
		TributaryID:    trib.ID,
		AttemptID:      attemptID,
		Role:           workflow.RoleReviewer,
		GuardMode:      workflow.GuardModeStrict,
		PolicyVersion:  guardRec.PolicyVersion,
		ActiveGuards:   []string{"windows-acp-preflight", "readonly-reviewer", "detached-checkout", "isolated-logs"},
		StopConditions: []string{"guard_health_failure", "capability_revoked", "worktree_dirty"},
		DeclaredAt:     s.now(),
	}
	guardCfg := s.NewStrictGuardConfig(ctx, req.SessionID, req.TributaryID, attemptID, guardRec.PolicyVersion, req.Platform, &charter, []string{acceptanceRoot(tribDir)}, redactor)

	// 严格模式启动前预检：任何不支持或守卫失效都在创建 checkout 与子进程前拒启。
	preflightReq := executor.InvokeRequest{
		Role:       workflow.RoleReviewer,
		Profile:    profile,
		Permission: executor.PermReadOnly,
		Guard:      guardCfg,
	}
	if err := executor.PreflightStrictGuard(preflightReq); err != nil {
		return RunTributaryReviewResult{}, workflow.HandoffAcceptance{}, false, workflow.HandoffPreview{}, guardErrToAppErr(err)
	}
	reviewID := fmt.Sprintf("rev-%d", s.now().UnixNano())
	// 同任务已授权角色交接（Builder -> Reviewer）：先于 EnsureGuardState 预检并幂等登记，避免被拒调用污染 guard/state.json。
	hoEnv, hoAcc, hoReplayed, hoPreview, replayed, freshGuard, hoErr := s.prepareAndReserveRoleHandoff(
		ctx, mainRec, tribDir, trib, guardRec, profile, reviewID, req.HandoffID,
		preloadedEnv, confirmedByUser, expectedContentSHA,
	)
	if hoErr != nil {
		return RunTributaryReviewResult{}, hoAcc, false, hoPreview, hoErr
	}
	if replayed != nil {
		return *replayed, hoAcc, hoReplayed, hoPreview, nil
	}
	if freshGuard.PolicyVersion != "" && freshGuard.PolicyVersion != charter.PolicyVersion {
		charter.PolicyVersion = freshGuard.PolicyVersion
		charter.DeclaredAt = s.now()
		guardCfg = s.NewStrictGuardConfig(ctx, req.SessionID, req.TributaryID, attemptID, freshGuard.PolicyVersion, req.Platform, &charter, []string{acceptanceRoot(tribDir)}, redactor)
		preflightReq.Guard = guardCfg
		if err := executor.PreflightStrictGuard(preflightReq); err != nil {
			s.releaseUnstartedRoleHandoff(ctx, req.SessionID, req.TributaryID, tribDir, hoEnv.HandoffID, reviewID)
			return RunTributaryReviewResult{}, hoAcc, false, hoPreview, guardErrToAppErr(err)
		}
	}
	// 在启动 Reviewer 前确保 guard/state.json 已持久化，使运行中文件缺失触发 Fail-Closed。
	if _, err := s.EnsureGuardState(req.SessionID, req.TributaryID, &charter); err != nil {
		s.releaseUnstartedRoleHandoff(ctx, req.SessionID, req.TributaryID, tribDir, hoEnv.HandoffID, reviewID)
		return RunTributaryReviewResult{}, hoAcc, false, hoPreview, guardErrToAppErr(err)
	}
	reviewDir := filepath.Join(tribDir, reviewsDirName, reviewID)
	if err := os.MkdirAll(reviewDir, 0o700); err != nil {
		s.releaseUnstartedRoleHandoff(ctx, req.SessionID, req.TributaryID, tribDir, hoEnv.HandoffID, reviewID)
		return RunTributaryReviewResult{}, hoAcc, false, hoPreview, err
	}
	summary := workflow.ReviewRunSummary{
		ReviewID:        reviewID,
		TributaryID:     trib.ID,
		CandidateSHA:    candidateSHA,
		ReviewerProfile: profile.ID,
		GuardMode:       workflow.GuardModeStrict,
		ArtifactDir:     reviewDir,
		Status:          "running",
	}

	co, err := s.workspaces.CheckoutDetached(ctx, mainRec.Repo, filepath.Join(tribDir, reviewCheckoutsDirName), reviewID, candidateSHA)
	if err != nil {
		s.releaseUnstartedRoleHandoff(ctx, req.SessionID, req.TributaryID, tribDir, hoEnv.HandoffID, reviewID)
		summary.Status = "failed"
		summary.Summary = redactor.Redact(err.Error())
		summary.FinishedAt = s.now()
		s.writeReviewSummary(reviewDir, summary)
		return RunTributaryReviewResult{Summary: summary, LogDir: reviewDir}, hoAcc, false, hoPreview, appErr("git", "创建 Reviewer 独立只读检出失败", err.Error(), reviewDir, true)
	}
	defer func() {
		if cleanErr := co.Cleanup(context.WithoutCancel(ctx)); cleanErr != nil {
			s.RecordDiagEvent(DiagLogEntry{
				Source:  "review",
				Level:   "warn",
				Op:      "cleanup_detached",
				OK:      false,
				Code:    "git",
				Message: "清理 Reviewer 独立检出目录失败",
				Detail:  cleanErr.Error(),
			})
		}
	}()

	if err := co.CheckClean(ctx); err != nil {
		summary.Status = "failed"
		summary.Summary = "candidate checkout dirty before review"
		summary.FinishedAt = s.now()
		s.writeReviewSummary(reviewDir, summary)
		return RunTributaryReviewResult{Summary: summary, LogDir: reviewDir}, hoAcc, false, hoPreview, appErr("drift", "评审前候选工作树不洁净", err.Error(), reviewDir, false)
	}
	summary.CleanBefore = true

	var diagBuf bytes.Buffer
	prompt := strings.TrimSpace(req.Prompt)
	if prompt == "" {
		prompt = defaultReviewPrompt
	}
	if handoffCtx := buildBoundedHandoffPromptForTributary(tribDir, hoEnv, nil, redactor); handoffCtx != "" {
		prompt += "\n\n" + handoffCtx
	}
	invRes, invErr := s.invoker.Invoke(ctx, executor.InvokeRequest{
		Role:          workflow.RoleReviewer,
		Profile:       profile,
		WorkDir:       co.Dir,
		Permission:    executor.PermReadOnly,
		Prompt:        prompt,
		DiagnosticLog: &diagBuf,
		CandidateSHA:  candidateSHA,
		Guard:         guardCfg,
	})
	if wErr := os.WriteFile(filepath.Join(reviewDir, "reviewer-diag.log"), redactor.RedactBytes(diagBuf.Bytes()), 0o600); wErr != nil {
		s.RecordDiagEvent(DiagLogEntry{
			Source:  "review",
			Level:   "warn",
			Op:      "write_diag_log",
			OK:      false,
			Code:    "evidence",
			Message: "写入 Reviewer 脱敏诊断日志失败",
			Detail:  wErr.Error(),
		})
	}
	summary.DeniedCount = invRes.DeniedRequests

	cleanAfterErr := co.CheckClean(context.WithoutCancel(ctx))
	summary.CleanAfter = cleanAfterErr == nil
	summary.FinishedAt = s.now()

	// 先检出工作树漂移，防止取消动作掩盖真实候选篡改。
	if cleanAfterErr != nil {
		summary.Status = "failed"
		summary.Summary = "candidate checkout mutated during review"
		s.writeReviewSummary(reviewDir, summary)
		return RunTributaryReviewResult{Summary: summary, LogDir: reviewDir}, hoAcc, false, hoPreview, appErr("drift", "评审后检测到候选工作树被修改", cleanAfterErr.Error(), reviewDir, false)
	}
	if ctx.Err() != nil {
		summary.Status = "cancelled"
		summary.Summary = "review cancelled"
		s.writeReviewSummary(reviewDir, summary)
		return RunTributaryReviewResult{Summary: summary, LogDir: reviewDir}, hoAcc, false, hoPreview, appErr("cancelled", "只读评审已取消", ctx.Err().Error(), reviewDir, false)
	}
	if invErr != nil {
		summary.Status = "failed"
		if invRes.GuardPaused {
			summary.Status = workflow.GuardStatePausedFailure
		}
		summary.Summary = redactor.Redact(invErr.Error())
		s.writeReviewSummary(reviewDir, summary)
		return RunTributaryReviewResult{Summary: summary, LogDir: reviewDir}, hoAcc, false, hoPreview, guardErrToAppErr(invErr)
	}

	report, parseErr := executor.ParseReviewOutput(invRes.Text, attemptSeq, candidateSHA, profile.ID)
	if parseErr != nil {
		summary.Status = "failed"
		summary.Summary = redactor.Redact(parseErr.Error())
		s.writeReviewSummary(reviewDir, summary)
		return RunTributaryReviewResult{Summary: summary, LogDir: reviewDir}, hoAcc, false, hoPreview, appErr("protocol", "Reviewer 输出不符合结构化评审 JSON 契约", parseErr.Error(), reviewDir, false)
	}
	report.Artifact = filepath.Join(reviewDir, "report.json")
	summary.Status = "completed"
	summary.Verdict = report.Verdict
	summary.Summary = redactor.Redact(report.Summary)
	if err := writeAtomicJSON(report.Artifact, report); err != nil {
		return RunTributaryReviewResult{}, hoAcc, false, hoPreview, err
	}
	if err := writeAtomicJSON(filepath.Join(reviewDir, "summary.json"), summary); err != nil {
		return RunTributaryReviewResult{}, hoAcc, false, hoPreview, err
	}
	return RunTributaryReviewResult{
		Summary: summary,
		Report:  &report,
		LogDir:  reviewDir,
	}, hoAcc, false, hoPreview, nil
}

func (s *Service) writeReviewSummary(reviewDir string, summary workflow.ReviewRunSummary) {
	if err := writeAtomicJSON(filepath.Join(reviewDir, "summary.json"), summary); err != nil {
		s.RecordDiagEvent(DiagLogEntry{
			Source:  "review",
			Level:   "warn",
			Op:      "write_summary",
			OK:      false,
			Code:    "evidence",
			Message: "写入评审摘要失败",
			Detail:  err.Error(),
		})
	}
}
