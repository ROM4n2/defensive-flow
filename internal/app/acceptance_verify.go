package app

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/evidence"
	"github.com/ROM4n2/defensive-flow/internal/verifier"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// VerifyTributaryAcceptanceRequest 描述在独立只读分离检出上按最新规约触发验收的请求。
type VerifyTributaryAcceptanceRequest struct {
	SessionID   string `json:"session_id"`
	TributaryID string `json:"tributary_id"`
}

func (s *Service) acceptanceEvaluator() *verifier.SuiteEvaluator {
	if s.acceptanceEval != nil {
		return s.acceptanceEval
	}
	return verifier.NewSuiteEvaluator(s.proc)
}

func recordBlockedAcceptance(root string, spec workflow.AcceptanceSpec, trib TributaryRecord, reason string) error {
	now := time.Now().UTC()
	items := make([]workflow.CriterionEvidence, 0, len(spec.Criteria))
	for _, criterion := range spec.Criteria {
		items = append(items, workflow.CriterionEvidence{
			CriterionID:  criterion.ID,
			Kind:         criterion.Kind,
			Status:       workflow.CriterionStatusBlocked,
			CandidateSHA: trib.LatestCommitSHA,
			SpecVersion:  spec.SpecVersion,
			SpecSHA256:   spec.SpecSHA256,
			Summary:      reason,
			CheckedAt:    now,
		})
	}
	summary := workflow.AggregateAcceptanceStatus(spec, items)
	table := workflow.AcceptanceEvidenceTable{
		SchemaVersion:     workflow.AcceptanceSpecSchemaVersion,
		TributaryID:       trib.ID,
		CandidateSHA:      trib.LatestCommitSHA,
		SpecVersion:       spec.SpecVersion,
		SpecSHA256:        spec.SpecSHA256,
		Items:             items,
		AllRequiredPassed: summary.AllRequiredPassed,
		Counts:            summary.Counts,
	}
	return evidence.SaveAcceptanceTable(root, table)
}

func acceptanceVerifyCard(view AcceptanceView, candidateSHA string, durationMs int64) *SessionVerifyCard {
	cmd := []string{"acceptance"}
	if view.HasSpec {
		cmd = []string{"acceptance", fmt.Sprintf("v%d", view.SpecVersion)}
	}
	exitCode := 1
	if view.AllRequiredPassed {
		exitCode = 0
	}
	return &SessionVerifyCard{
		Command:    cmd,
		CommitSHA:  candidateSHA,
		Passed:     view.AllRequiredPassed,
		ExitCode:   exitCode,
		Output:     view.Summary,
		DurationMs: durationMs,
	}
}

func (s *Service) verifyTributaryAcceptance(ctx context.Context, mainRec SessionRecord, trib *TributaryRecord, tribDir string) (view AcceptanceView, retErr error) {
	root := acceptanceRoot(tribDir)
	specs, err := evidence.ListAcceptanceSpecs(root)
	if err != nil {
		return AcceptanceView{}, appErr("evidence", "读取验收规约失败", err.Error(), root, false)
	}
	if len(specs) == 0 {
		return AcceptanceView{}, appErr("input", "当前支流尚未确认验收规约", "", "", false)
	}
	spec := specs[len(specs)-1]
	if strings.TrimSpace(trib.LatestCommitSHA) == "" {
		return AcceptanceView{}, appErr("input", "当前支流尚无候选提交，无法验收", "", "", false)
	}
	cand := trib.LatestCommitSHA
	blockedView := func(reason string) (AcceptanceView, error) {
		if recErr := recordBlockedAcceptance(root, spec, *trib, reason); recErr != nil {
			return AcceptanceView{}, appErr("evidence", "记录阻断验收失败", recErr.Error(), root, false)
		}
		blocked, viewErr := buildAcceptanceView(tribDir, *trib, spec.SpecVersion)
		if viewErr != nil {
			return AcceptanceView{}, appErr("evidence", "读取验收结果失败", viewErr.Error(), root, false)
		}
		refreshTributaryAcceptance(tribDir, trib)
		return blocked, nil
	}
	if ctx.Err() != nil {
		return blockedView("cancelled")
	}
	s.setTributaryVerifying(mainRec.ID, trib.ID, true)
	defer s.setTributaryVerifying(mainRec.ID, trib.ID, false)
	worktreesRoot := filepath.Join(root, "wt")
	tag := fmt.Sprintf("s%d-%s-%s", spec.SpecVersion, cand[:8], strconv.FormatInt(time.Now().UnixNano(), 36))
	co, err := s.workspaces.CheckoutDetached(ctx, mainRec.Repo, worktreesRoot, tag, cand)
	if err != nil {
		if ctx.Err() != nil {
			return blockedView("cancelled")
		}
		return AcceptanceView{}, appErr("git", "创建独立验收检出失败", err.Error(), mainRec.Repo, false)
	}
	cleaned := false
	cleanupCheckout := func() error {
		if cleaned {
			return nil
		}
		cleaned = true
		return co.Cleanup(ctx)
	}
	defer func() {
		if cleaned {
			return
		}
		if cleanupErr := cleanupCheckout(); cleanupErr != nil {
			blockErr := recordBlockedAcceptance(root, spec, *trib, "checkout cleanup failed: "+cleanupErr.Error())
			refreshTributaryAcceptance(tribDir, trib)
			if retErr == nil {
				if blockErr != nil {
					retErr = appErr("evidence", "清理独立验收检出失败且无法记录阻断证据", cleanupErr.Error()+"; "+blockErr.Error(), co.Dir, false)
				} else {
					retErr = appErr("git", "清理独立验收检出失败", cleanupErr.Error(), co.Dir, false)
				}
				view = AcceptanceView{}
				return
			}
			if blockErr != nil {
				retErr = appErr("evidence", "验收失败且清理独立检出/记录阻断均失败", retErr.Error()+"; cleanup: "+cleanupErr.Error()+"; block: "+blockErr.Error(), co.Dir, false)
			} else {
				retErr = appErr("evidence", "验收失败且清理独立检出失败", retErr.Error()+"; cleanup: "+cleanupErr.Error(), co.Dir, false)
			}
		}
	}()
	checkClean := func(cctx context.Context, dir, head string) error {
		if dir != co.Dir || head != cand {
			return fmt.Errorf("unexpected acceptance checkout")
		}
		return co.CheckClean(cctx)
	}
	table, evalErr := s.acceptanceEvaluator().Evaluate(ctx, verifier.SuiteRequest{
		Root:         root,
		TributaryID:  trib.ID,
		CandidateSHA: cand,
		Spec:         spec,
		WorktreeDir:  co.Dir,
		CheckClean:   checkClean,
	})
	if evalErr != nil {
		if ctx.Err() != nil || errors.Is(evalErr, context.Canceled) {
			return blockedView("cancelled")
		}
		return AcceptanceView{}, appErr("evidence", "验收执行失败", evalErr.Error(), root, false)
	}
	if cleanupErr := cleanupCheckout(); cleanupErr != nil {
		blockErr := recordBlockedAcceptance(root, spec, *trib, "checkout cleanup failed: "+cleanupErr.Error())
		refreshTributaryAcceptance(tribDir, trib)
		if blockErr != nil {
			return AcceptanceView{}, appErr("evidence", "清理独立验收检出失败且无法记录阻断证据", cleanupErr.Error()+"; "+blockErr.Error(), co.Dir, false)
		}
		return AcceptanceView{}, appErr("git", "清理独立验收检出失败", cleanupErr.Error(), co.Dir, false)
	}
	// 逐条检查完成不代表验收生命周期结束；成功清理后才发布权威表。
	if ctx.Err() != nil {
		return blockedView("cancelled")
	}
	applyValidCheckpointApprovals(root, tribDir, *trib, spec, &table)
	if saveErr := evidence.SaveAcceptanceTable(root, table); saveErr != nil {
		return AcceptanceView{}, appErr("evidence", "保存验收证据表失败", saveErr.Error(), root, false)
	}
	latestSpecs, listErr := evidence.ListAcceptanceSpecs(root)
	if listErr != nil {
		return AcceptanceView{}, appErr("evidence", "复核验收规约失败", listErr.Error(), root, false)
	}
	if len(latestSpecs) == 0 {
		return AcceptanceView{}, appErr("stale_gate", "验收期间规约版本已变更，请按当前规约重新验收", "latest spec missing", root, false)
	}
	latest := latestSpecs[len(latestSpecs)-1]
	if latest.SpecVersion != spec.SpecVersion || latest.SpecSHA256 != spec.SpecSHA256 {
		return AcceptanceView{}, appErr("stale_gate", "验收期间规约版本已变更，请按当前规约重新验收",
			fmt.Sprintf("verified v%d latest v%d", spec.SpecVersion, latest.SpecVersion), root, false)
	}
	view, err = buildAcceptanceView(tribDir, *trib, spec.SpecVersion)
	if err != nil {
		return AcceptanceView{}, appErr("evidence", "读取验收结果失败", err.Error(), root, false)
	}
	refreshTributaryAcceptance(tribDir, trib)
	return view, nil
}

func (s *Service) runAcceptanceTurnVerify(ctx context.Context, mainRec SessionRecord, trib *TributaryRecord, tribDir string) *SessionVerifyCard {
	start := time.Now()
	view, err := s.verifyTributaryAcceptance(ctx, mainRec, trib, tribDir)
	if err != nil || !view.HasSpec || !view.IsCurrent || ctx.Err() != nil {
		return nil
	}
	return acceptanceVerifyCard(view, trib.LatestCommitSHA, time.Since(start).Milliseconds())
}

func (s *Service) autoVerifyTributaryTurn(baseCtx context.Context, mainRec SessionRecord, trib *TributaryRecord, tribDir string, verifyCmd []string) *SessionVerifyCard {
	vCtx, cancel := context.WithTimeout(context.WithoutCancel(baseCtx), defaultVerifyTimeout)
	defer cancel()
	if acceptanceEverConfirmed(*trib) || hasAcceptanceSpec(tribDir) {
		release, acquired, err := s.acquireAcceptanceVerifyLock(vCtx, trib.SessionID, trib.ID, tribDir, "skip")
		if err != nil || !acquired {
			return nil
		}
		defer release()
		return s.runAcceptanceTurnVerify(vCtx, mainRec, trib, tribDir)
	}
	card, _ := s.runTributaryVerifyCommand(vCtx, mainRec.Repo, trib.LatestCommitSHA, verifyCmd)
	return card
}

// VerifyTributaryAcceptance 在独立只读分离检出上按最新规约逐条验收当前候选并记录证据表。
func (s *Service) VerifyTributaryAcceptance(ctx context.Context, req VerifyTributaryAcceptanceRequest) (AcceptanceView, error) {
	if !validSessionID(strings.TrimSpace(req.SessionID)) || !validSessionID(strings.TrimSpace(req.TributaryID)) {
		return AcceptanceView{}, appErr("input", "无效的会话或支流标识", "", "", false)
	}
	sessionDir, err := s.sessionDirPath(req.SessionID)
	if err != nil {
		return AcceptanceView{}, err
	}
	tribDir, err := s.tributaryDirPath(req.SessionID, req.TributaryID)
	if err != nil {
		return AcceptanceView{}, err
	}
	release, _, lockErr := s.acquireAcceptanceVerifyLock(ctx, req.SessionID, req.TributaryID, tribDir, "try")
	if lockErr != nil {
		return AcceptanceView{}, lockErr
	}
	defer release()

	mainMu := s.sessionFileMu(req.SessionID)
	mainMu.Lock()
	mainRec, recErr := loadSessionRecord(sessionDir)
	mainMu.Unlock()
	if recErr != nil {
		return AcceptanceView{}, recErr
	}
	tribMu := s.sessionFileMu(tributaryRuntimeKey(req.SessionID, req.TributaryID))
	tribMu.Lock()
	trib, tErr := loadTributaryRecord(tribDir)
	tribMu.Unlock()
	if tErr != nil {
		return AcceptanceView{}, tErr
	}
	if trib.Status == "running" {
		return AcceptanceView{}, appErr("input", "当前支流尚无可验证的已提交候选", "status=running", "", true)
	}
	if strings.TrimSpace(trib.LatestCommitSHA) == "" {
		return AcceptanceView{}, appErr("input", "当前支流尚无候选提交，无法验收", "", "", false)
	}
	baseTurn := trib.TurnCount
	baseStatus := trib.Status

	start := time.Now()
	view, verifyErr := s.verifyTributaryAcceptance(ctx, mainRec, &trib, tribDir)
	if verifyErr != nil {
		return AcceptanceView{}, verifyErr
	}
	card := acceptanceVerifyCard(view, view.CandidateSHA, time.Since(start).Milliseconds())
	root := acceptanceRoot(tribDir)

	tribMu.Lock()
	fresh, loadErr := loadTributaryRecord(tribDir)
	if loadErr != nil {
		tribMu.Unlock()
		return AcceptanceView{}, loadErr
	}
	if fresh.LatestCommitSHA != view.CandidateSHA {
		tribMu.Unlock()
		return AcceptanceView{}, appErr("stale_candidate", "验收期间候选提交已变更，请重新触发验收", view.CandidateSHA, "", false)
	}
	if fresh.TurnCount != baseTurn || fresh.Status != baseStatus || fresh.Status == "running" {
		if spec, specErr := evidence.LoadAcceptanceSpec(root, view.SpecVersion); specErr == nil && spec.SpecSHA256 == view.SpecSHA256 {
			_ = recordBlockedAcceptance(root, spec, fresh, "stale: tributary changed during verification")
		}
		tribMu.Unlock()
		return AcceptanceView{}, appErr("stale_gate", "验收期间支流状态已变更，结果已过期，请重新触发验收",
			fmt.Sprintf("turn %d->%d status %s->%s", baseTurn, fresh.TurnCount, baseStatus, fresh.Status), root, false)
	}
	latestSpecs, listErr := evidence.ListAcceptanceSpecs(root)
	if listErr != nil {
		tribMu.Unlock()
		return AcceptanceView{}, appErr("evidence", "复核验收规约失败", listErr.Error(), root, false)
	}
	if len(latestSpecs) == 0 {
		tribMu.Unlock()
		return AcceptanceView{}, appErr("stale_gate", "验收期间规约版本已变更，结果已过期", "latest spec missing", root, false)
	}
	latest := latestSpecs[len(latestSpecs)-1]
	if latest.SpecVersion != view.SpecVersion || latest.SpecSHA256 != view.SpecSHA256 {
		tribMu.Unlock()
		return AcceptanceView{}, appErr("stale_gate", "验收期间规约版本已变更，结果已过期，请按当前规约重新验收",
			fmt.Sprintf("verified v%d latest v%d", view.SpecVersion, latest.SpecVersion), root, false)
	}
	confirmedVersion, confirmedSHA := acceptanceConfirmedBinding(fresh)
	if confirmedVersion != 0 && (confirmedVersion != view.SpecVersion || (confirmedSHA != "" && confirmedSHA != view.SpecSHA256)) {
		tribMu.Unlock()
		return AcceptanceView{}, appErr("stale_gate", "验收期间规约确认状态已变更，结果已过期", "confirmed spec binding mismatch", root, false)
	}
	l0 := acceptanceSummaryFromView(view)
	fresh.Acceptance = &l0
	if ctx.Err() != nil {
		fresh.VerifyCommitSHA = view.CandidateSHA
		fresh.VerifyRan = true
		fresh.VerifyPassed = false
		fresh.VerifyExitCode = card.ExitCode
		fresh.Status = "cancelled"
		fresh.ConfluenceTier = TierL1
		fresh.TierReason = "验收已取消"
	} else {
		applyTributaryVerification(&fresh, card)
		tier, reason := classifyTributaryTier(fresh, card, "")
		fresh.ConfluenceTier = tier
		fresh.TierReason = reason
		if tier == TierL1 || tier == TierL2 {
			fresh.Status = "needs_attention"
		} else {
			fresh.Status = "completed"
		}
	}
	fresh.UpdatedAt = s.now()
	saveErr := saveTributaryRecord(tribDir, fresh)
	tribMu.Unlock()
	if saveErr != nil {
		return AcceptanceView{}, saveErr
	}
	s.syncConfluenceAcceptance(req.SessionID, fresh.ID, l0)
	s.publishSessionDelta(req.SessionID, fresh.ID, workflow.StateDeltaTributaryChanged)
	return view, nil
}
