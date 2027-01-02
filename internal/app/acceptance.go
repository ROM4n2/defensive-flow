package app

import (
	"errors"
	"os"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/evidence"
	"github.com/ROM4n2/defensive-flow/internal/verifier"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func enforceAbsorbAcceptanceGate(tribDir string, trib *TributaryRecord) error {
	if trib.Status == "running" {
		summary := acceptanceSummaryFor(tribDir, *trib)
		trib.Acceptance = &summary
		return appErr("stale_gate", "支流正在执行，暂不可汇入主线", trib.Status, "", true)
	}
	if cpErr := checkCheckpointAbsorbAllowed(tribDir); cpErr != nil {
		return cpErr
	}
	if gRec, gErr := loadGuardState(tribDir); gErr != nil {
		if !errors.Is(gErr, os.ErrNotExist) {
			return gErr
		}
	} else if gRec.GuardState == workflow.GuardStatePausedFailure {
		return appErr("guard_paused", "守卫处于 paused_guard_failure 状态，暂不可汇入主线", gRec.PauseReason, guardStatePath(tribDir), false)
	}
	view, err := buildAcceptanceView(tribDir, *trib, 0)
	if err != nil {
		summary := AcceptanceSummary{
			HasSpec:    acceptanceEverConfirmed(*trib),
			Label:      "验收证据异常",
			GateReason: "验收证据读取失败",
		}
		trib.Acceptance = &summary
		return appErr("evidence", "验收证据读取失败，无法确认汇流资格", err.Error(), acceptanceRoot(tribDir), false)
	}
	summary := acceptanceSummaryFromView(view)
	trib.Acceptance = &summary
	if !view.HasSpec {
		if acceptanceEverConfirmed(*trib) {
			return appErr("evidence", "已确认的验收规约缺失，无法确认汇流资格", "confirmed spec missing", acceptanceRoot(tribDir), false)
		}
		return nil
	}
	if !view.IsCurrent || !view.AllRequiredPassed || !view.GateEligible {
		return appErr("stale_gate", "验收未全部通过，暂不可汇入主线", summary.Label, "", false)
	}
	return nil
}

func (s *Service) inspectTributaryForAcceptance(sessionID, tribID string) (string, TributaryRecord, error) {
	if !validSessionID(strings.TrimSpace(sessionID)) || !validSessionID(strings.TrimSpace(tribID)) {
		return "", TributaryRecord{}, appErr("input", "无效的会话或支流标识", "", "", false)
	}
	tribDir, err := s.tributaryDirPath(sessionID, tribID)
	if err != nil {
		return "", TributaryRecord{}, err
	}
	tribMu := s.sessionFileMu(tributaryRuntimeKey(sessionID, tribID))
	tribMu.Lock()
	trib, err := loadTributaryRecord(tribDir)
	tribMu.Unlock()
	if err != nil {
		return "", TributaryRecord{}, err
	}
	return tribDir, trib, nil
}

// InspectAcceptance 读取支流当前或指定历史规约版本的验收视图，所有计数与闸门资格实时由证据表派生。
func (s *Service) InspectAcceptance(req InspectAcceptanceRequest) (AcceptanceView, error) {
	tribDir, trib, err := s.inspectTributaryForAcceptance(req.SessionID, req.TributaryID)
	if err != nil {
		return AcceptanceView{}, err
	}
	view, err := buildAcceptanceView(tribDir, trib, req.SpecVersion)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return AcceptanceView{}, appErr("evidence", "未找到指定验收规约版本", err.Error(), acceptanceRoot(tribDir), false)
		}
		return AcceptanceView{}, appErr("evidence", "读取验收证据失败", err.Error(), acceptanceRoot(tribDir), false)
	}
	return view, nil
}

func boundedAcceptanceLog(data []byte) (string, bool) {
	if len(data) <= verifier.MaxCriterionLogBytes {
		return string(data), false
	}
	return truncateUTF8(string(data), verifier.MaxCriterionLogBytes), true
}

// ReadAcceptanceCriterionLog 按需返回单条条件的显式 argv、有界 stdout/stderr 与证据摘要。
func (s *Service) ReadAcceptanceCriterionLog(req ReadAcceptanceCriterionLogRequest) (AcceptanceCriterionLogView, error) {
	if !validSessionID(strings.TrimSpace(req.SessionID)) || !validSessionID(strings.TrimSpace(req.TributaryID)) {
		return AcceptanceCriterionLogView{}, appErr("input", "无效的会话或支流标识", "", "", false)
	}
	if !workflow.ValidCriterionID(req.CriterionID) {
		return AcceptanceCriterionLogView{}, appErr("input", "无效的验收条件标识", req.CriterionID, "", false)
	}
	tribDir, trib, err := s.inspectTributaryForAcceptance(req.SessionID, req.TributaryID)
	if err != nil {
		return AcceptanceCriterionLogView{}, err
	}
	view, err := buildAcceptanceView(tribDir, trib, req.SpecVersion)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return AcceptanceCriterionLogView{}, appErr("evidence", "未找到指定验收规约版本", err.Error(), acceptanceRoot(tribDir), false)
		}
		return AcceptanceCriterionLogView{}, appErr("evidence", "读取验收证据失败", err.Error(), acceptanceRoot(tribDir), false)
	}
	if !view.HasSpec {
		return AcceptanceCriterionLogView{}, appErr("evidence", "当前支流尚未确认验收规约", "", "", false)
	}
	if !view.HasEvidence || view.Table == nil {
		return AcceptanceCriterionLogView{}, appErr("evidence", "当前候选尚无验收证据", "", "", false)
	}
	if req.CandidateSHA != "" && req.CandidateSHA != view.CandidateSHA {
		return AcceptanceCriterionLogView{}, appErr("stale_candidate", "候选提交已变更，请重新验收", req.CandidateSHA, "", false)
	}
	var item *workflow.CriterionEvidence
	for i := range view.Table.Items {
		if view.Table.Items[i].CriterionID == req.CriterionID {
			item = &view.Table.Items[i]
			break
		}
	}
	if item == nil {
		return AcceptanceCriterionLogView{}, appErr("input", "未找到指定验收条件", req.CriterionID, "", false)
	}
	out := AcceptanceCriterionLogView{
		TributaryID:  trib.ID,
		CriterionID:  item.CriterionID,
		Kind:         item.Kind,
		Status:       item.Status,
		CandidateSHA: item.CandidateSHA,
		SpecVersion:  item.SpecVersion,
		SpecSHA256:   item.SpecSHA256,
		Summary:      item.Summary,
		EvidenceRef:  item.EvidenceRef,
		ReusedFrom:   item.ReusedFrom,
		CheckedAt:    item.CheckedAt,
	}
	if item.EvidenceRef == "" {
		return out, nil
	}
	switch item.Kind {
	case workflow.CriterionKindCommand:
		rec, stdout, stderr, loadErr := evidence.LoadCommandEvidence(acceptanceRoot(tribDir), item.EvidenceRef)
		if loadErr != nil {
			return AcceptanceCriterionLogView{}, appErr("evidence", "读取验收日志失败", loadErr.Error(), item.EvidenceRef, false)
		}
		out.Argv = rec.Argv
		out.ExitCode = rec.ExitCode
		out.CheckedAt = rec.CheckedAt
		out.Stdout, out.Truncated = boundedAcceptanceLog(stdout)
		stderrText, stderrTruncated := boundedAcceptanceLog(stderr)
		out.Stderr = stderrText
		out.Truncated = out.Truncated || stderrTruncated
		return out, nil
	case workflow.CriterionKindArtifact, workflow.CriterionKindManual:
		rec, loadErr := evidence.LoadCriterionEvidence(acceptanceRoot(tribDir), item.EvidenceRef, item.Kind)
		if loadErr != nil {
			return AcceptanceCriterionLogView{}, appErr("evidence", "读取验收证据失败", loadErr.Error(), item.EvidenceRef, false)
		}
		out.Summary = rec.Summary
		out.CheckedAt = rec.CheckedAt
		return out, nil
	default:
		return out, nil
	}
}
