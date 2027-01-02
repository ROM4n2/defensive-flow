package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/evidence"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// ConfirmAcceptanceSpec 校验并排他落盘新版本只读验收规约，旧版本保持可查且不可覆盖。
func (s *Service) ConfirmAcceptanceSpec(req ConfirmAcceptanceSpecRequest) (AcceptanceView, error) {
	if !validSessionID(strings.TrimSpace(req.SessionID)) || !validSessionID(strings.TrimSpace(req.TributaryID)) {
		return AcceptanceView{}, appErr("input", "无效的会话或支流标识", "", "", false)
	}
	tribDir, err := s.tributaryDirPath(req.SessionID, req.TributaryID)
	if err != nil {
		return AcceptanceView{}, err
	}
	root := acceptanceRoot(tribDir)
	var (
		view    AcceptanceView
		summary *AcceptanceSummary
	)
	tribMu := s.sessionFileMu(tributaryRuntimeKey(req.SessionID, req.TributaryID))
	tribMu.Lock()
	trib, loadErr := loadTributaryRecord(tribDir)
	if loadErr != nil {
		tribMu.Unlock()
		return AcceptanceView{}, loadErr
	}
	specs, listErr := evidence.ListAcceptanceSpecs(root)
	if listErr != nil {
		tribMu.Unlock()
		return AcceptanceView{}, appErr("evidence", "读取验收规约失败", listErr.Error(), root, false)
	}
	nextVersion := 1
	if len(specs) > 0 {
		nextVersion = specs[len(specs)-1].SpecVersion + 1
	}
	spec := workflow.AcceptanceSpec{
		SchemaVersion: workflow.AcceptanceSpecSchemaVersion,
		SpecVersion:   nextVersion,
		CreatedAt:     s.now(),
		Criteria:      req.Criteria,
	}
	digest, saveErr := evidence.SaveAcceptanceSpec(root, spec)
	if saveErr != nil {
		tribMu.Unlock()
		if errors.Is(saveErr, evidence.ErrUnsupportedSchemaVersion) {
			return AcceptanceView{}, appErr("evidence", "不支持的验收规约 schema 版本", saveErr.Error(), root, false)
		}
		return AcceptanceView{}, appErr("input", "验收规约不合法或保存失败", saveErr.Error(), root, false)
	}
	trib.AcceptanceConfirmedVersion = nextVersion
	trib.AcceptanceConfirmedSHA256 = digest
	view, err = buildAcceptanceView(tribDir, trib, nextVersion)
	if err != nil {
		tribMu.Unlock()
		return AcceptanceView{}, appErr("evidence", "读取验收规约失败", err.Error(), root, false)
	}
	l0 := acceptanceSummaryFromView(view)
	summary = &l0
	trib.Acceptance = summary
	trib.UpdatedAt = s.now()
	saveErr = saveTributaryRecord(tribDir, trib)
	tribMu.Unlock()
	if saveErr != nil {
		return AcceptanceView{}, saveErr
	}
	s.syncConfluenceAcceptance(req.SessionID, trib.ID, *summary)
	s.publishSessionDelta(req.SessionID, trib.ID, workflow.StateDeltaTributaryChanged)
	return view, nil
}

// ConfirmManualCriterion 在候选 SHA 与规约版本均为当前值时人工确认一条 manual 条件。
func (s *Service) ConfirmManualCriterion(req ConfirmManualCriterionRequest) (AcceptanceView, error) {
	if !validSessionID(strings.TrimSpace(req.SessionID)) || !validSessionID(strings.TrimSpace(req.TributaryID)) {
		return AcceptanceView{}, appErr("input", "无效的会话或支流标识", "", "", false)
	}
	if !workflow.ValidCriterionID(req.CriterionID) {
		return AcceptanceView{}, appErr("input", "无效的验收条件标识", req.CriterionID, "", false)
	}
	tribDir, err := s.tributaryDirPath(req.SessionID, req.TributaryID)
	if err != nil {
		return AcceptanceView{}, err
	}
	if gErr := s.precheckTributaryGuard(tribDir); gErr != nil {
		return AcceptanceView{}, gErr
	}
	root := acceptanceRoot(tribDir)
	release, _, lockErr := s.acquireAcceptanceVerifyLock(context.Background(), req.SessionID, req.TributaryID, tribDir, "block")
	if lockErr != nil {
		return AcceptanceView{}, lockErr
	}
	defer release()
	var (
		view    AcceptanceView
		summary *AcceptanceSummary
		tribID  string
	)
	tribMu := s.sessionFileMu(tributaryRuntimeKey(req.SessionID, req.TributaryID))
	tribMu.Lock()
	trib, loadErr := loadTributaryRecord(tribDir)
	if loadErr != nil {
		tribMu.Unlock()
		return AcceptanceView{}, loadErr
	}
	tribID = trib.ID
	if strings.TrimSpace(req.CandidateSHA) == "" || req.CandidateSHA != trib.LatestCommitSHA {
		tribMu.Unlock()
		return AcceptanceView{}, appErr("stale_candidate", "候选提交已变更，请重新验证后再确认人工项", req.CandidateSHA, "", false)
	}
	specs, listErr := evidence.ListAcceptanceSpecs(root)
	if listErr != nil {
		tribMu.Unlock()
		return AcceptanceView{}, appErr("evidence", "读取验收规约失败", listErr.Error(), root, false)
	}
	if len(specs) == 0 {
		tribMu.Unlock()
		return AcceptanceView{}, appErr("stale_gate", "尚未确认验收规约", "", "", false)
	}
	latest := specs[len(specs)-1]
	if req.SpecVersion != latest.SpecVersion {
		tribMu.Unlock()
		return AcceptanceView{}, appErr("stale_gate", "验收规约版本已变更，请按当前版本重新确认",
			fmt.Sprintf("got v%d latest v%d", req.SpecVersion, latest.SpecVersion), "", false)
	}
	table, tableErr := evidence.LoadAcceptanceTable(root, latest.SpecSHA256, req.CandidateSHA)
	if tableErr != nil {
		tribMu.Unlock()
		if errors.Is(tableErr, os.ErrNotExist) {
			return AcceptanceView{}, appErr("stale_gate", "当前候选尚未完成该规约版本的验收核验", "", root, false)
		}
		return AcceptanceView{}, appErr("evidence", "读取验收证据失败", tableErr.Error(), root, false)
	}
	found := false
	var confirmedAt time.Time
	for i := range table.Items {
		if table.Items[i].CriterionID != req.CriterionID {
			continue
		}
		if table.Items[i].Kind != workflow.CriterionKindManual {
			tribMu.Unlock()
			return AcceptanceView{}, appErr("input", "指定条件不是人工确认项", req.CriterionID, "", false)
		}
		// 取消、检出清理失败等生命周期阻断不能通过人工确认解除。
		switch table.Items[i].Status {
		case workflow.CriterionStatusPendingManual, workflow.CriterionStatusPassed:
		default:
			tribMu.Unlock()
			return AcceptanceView{}, appErr("stale_gate", "人工项尚未完成独立验收，请重新核验后再确认", string(table.Items[i].Status), root, false)
		}
		found = true
		checkedAt := s.now()
		confirmedAt = checkedAt
		summaryText := "manual confirmed"
		if note := strings.TrimSpace(req.Note); note != "" {
			summaryText = truncateUTF8(note, 200)
		}
		ref, saveErr := evidence.SaveCriterionEvidence(root, evidence.CriterionEvidenceRecord{
			Kind:         workflow.CriterionKindManual,
			CriterionID:  req.CriterionID,
			CandidateSHA: req.CandidateSHA,
			SpecVersion:  latest.SpecVersion,
			SpecSHA256:   latest.SpecSHA256,
			Status:       workflow.CriterionStatusPassed,
			Summary:      summaryText,
			CheckedAt:    checkedAt,
		})
		if saveErr != nil {
			tribMu.Unlock()
			return AcceptanceView{}, appErr("evidence", "保存人工确认证据失败", saveErr.Error(), root, false)
		}
		table.Items[i].Status = workflow.CriterionStatusPassed
		table.Items[i].Summary = summaryText
		table.Items[i].CheckedAt = checkedAt
		table.Items[i].EvidenceRef = ref
		break
	}
	if !found {
		tribMu.Unlock()
		return AcceptanceView{}, appErr("input", "未找到指定验收条件", req.CriterionID, "", false)
	}
	agg := workflow.AggregateAcceptanceStatus(latest, table.Items)
	table.AllRequiredPassed = agg.AllRequiredPassed
	table.Counts = agg.Counts
	if saveErr := evidence.SaveAcceptanceTable(root, table); saveErr != nil {
		tribMu.Unlock()
		return AcceptanceView{}, appErr("evidence", "保存验收证据表失败", saveErr.Error(), root, false)
	}
	s.recordCheckpointApprovalBinding(tribDir, trib, req.CriterionID, req.CandidateSHA, latest, req.Note, confirmedAt)
	view, err = buildAcceptanceView(tribDir, trib, latest.SpecVersion)
	if err != nil {
		tribMu.Unlock()
		return AcceptanceView{}, appErr("evidence", "读取验收结果失败", err.Error(), root, false)
	}
	l0 := acceptanceSummaryFromView(view)
	summary = &l0
	trib.Acceptance = summary
	trib.VerifyCommitSHA = req.CandidateSHA
	trib.VerifyRan = true
	trib.VerifyPassed = l0.AllRequiredPassed
	if l0.AllRequiredPassed {
		trib.VerifyExitCode = 0
	} else {
		trib.VerifyExitCode = 1
	}
	trib.UpdatedAt = s.now()
	saveErr := saveTributaryRecord(tribDir, trib)
	tribMu.Unlock()
	if saveErr != nil {
		return AcceptanceView{}, saveErr
	}
	s.syncConfluenceAcceptance(req.SessionID, tribID, *summary)
	s.publishSessionDelta(req.SessionID, tribID, workflow.StateDeltaTributaryChanged)
	return view, nil
}
