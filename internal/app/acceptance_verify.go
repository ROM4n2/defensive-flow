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

func (s *Service) verifyTributaryAcceptance(ctx context.Context, mainRec SessionRecord, trib *TributaryRecord, tribDir string) (AcceptanceView, error) {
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
	blockedView := func() (AcceptanceView, error) {
		if recErr := recordBlockedAcceptance(root, spec, *trib, "cancelled"); recErr != nil {
			return AcceptanceView{}, appErr("evidence", "记录取消验收失败", recErr.Error(), root, false)
		}
		view, viewErr := buildAcceptanceView(tribDir, *trib, spec.SpecVersion)
		if viewErr != nil {
			return AcceptanceView{}, appErr("evidence", "读取验收结果失败", viewErr.Error(), root, false)
		}
		refreshTributaryAcceptance(tribDir, trib)
		return view, nil
	}
	if ctx.Err() != nil {
		return blockedView()
	}
	worktreesRoot := filepath.Join(root, "wt")
	tag := fmt.Sprintf("s%d-%s-%s", spec.SpecVersion, cand[:8], strconv.FormatInt(time.Now().UnixNano(), 36))
	co, err := s.workspaces.CheckoutDetached(ctx, mainRec.Repo, worktreesRoot, tag, cand)
	if err != nil {
		if ctx.Err() != nil {
			return blockedView()
		}
		return AcceptanceView{}, appErr("git", "创建独立验收检出失败", err.Error(), mainRec.Repo, false)
	}
	defer func() { _ = co.Cleanup(ctx) }()
	checkClean := func(cctx context.Context, dir, head string) error {
		if dir != co.Dir || head != cand {
			return fmt.Errorf("unexpected acceptance checkout")
		}
		return co.CheckClean(cctx)
	}
	if _, evalErr := s.acceptanceEvaluator().Evaluate(ctx, verifier.SuiteRequest{
		Root:         root,
		TributaryID:  trib.ID,
		CandidateSHA: cand,
		Spec:         spec,
		WorktreeDir:  co.Dir,
		CheckClean:   checkClean,
	}); evalErr != nil {
		if ctx.Err() != nil || errors.Is(evalErr, context.Canceled) {
			return blockedView()
		}
		return AcceptanceView{}, appErr("evidence", "验收执行失败", evalErr.Error(), root, false)
	}
	view, err := buildAcceptanceView(tribDir, *trib, spec.SpecVersion)
	if err != nil {
		return AcceptanceView{}, appErr("evidence", "读取验收结果失败", err.Error(), root, false)
	}
	refreshTributaryAcceptance(tribDir, trib)
	return view, nil
}

func (s *Service) runAcceptanceTurnVerify(ctx context.Context, mainRec SessionRecord, trib *TributaryRecord, tribDir string) *SessionVerifyCard {
	start := time.Now()
	view, err := s.verifyTributaryAcceptance(ctx, mainRec, trib, tribDir)
	if err != nil || !view.HasSpec || ctx.Err() != nil {
		return nil
	}
	return acceptanceVerifyCard(view, trib.LatestCommitSHA, time.Since(start).Milliseconds())
}

func (s *Service) autoVerifyTributaryTurn(baseCtx context.Context, mainRec SessionRecord, trib *TributaryRecord, tribDir string, verifyCmd []string) *SessionVerifyCard {
	vCtx, cancel := context.WithTimeout(context.WithoutCancel(baseCtx), defaultVerifyTimeout)
	defer cancel()
	if hasAcceptanceSpec(tribDir) {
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

	start := time.Now()
	view, verifyErr := s.verifyTributaryAcceptance(ctx, mainRec, &trib, tribDir)
	if verifyErr != nil {
		return view, verifyErr
	}
	card := acceptanceVerifyCard(view, view.CandidateSHA, time.Since(start).Milliseconds())

	tribMu.Lock()
	fresh, loadErr := loadTributaryRecord(tribDir)
	if loadErr != nil {
		tribMu.Unlock()
		return view, loadErr
	}
	if fresh.LatestCommitSHA != view.CandidateSHA {
		tribMu.Unlock()
		return view, appErr("stale_candidate", "验收期间候选提交已变更，请重新触发验收", view.CandidateSHA, "", false)
	}
	l0 := acceptanceSummaryFromView(view)
	fresh.Acceptance = &l0
	fresh.VerifyRan = true
	fresh.VerifyPassed = l0.AllRequiredPassed
	fresh.VerifyExitCode = card.ExitCode
	if ctx.Err() != nil {
		fresh.Status = "cancelled"
		fresh.ConfluenceTier = TierL1
		fresh.TierReason = "验收已取消"
	} else {
		if card.Passed {
			fresh.VerifyFailCount = 0
		} else {
			fresh.VerifyFailCount++
		}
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
		return view, saveErr
	}
	s.syncConfluenceAcceptance(req.SessionID, fresh.ID, l0)
	return view, nil
}
