package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/evidence"
	"github.com/ROM4n2/defensive-flow/internal/verifier"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// AcceptanceSummary 是支流胶囊与汇流卡展示的 L0 紧凑验收摘要。
type AcceptanceSummary struct {
	HasSpec           bool                      `json:"has_spec"`
	HasEvidence       bool                      `json:"has_evidence"`
	SpecVersion       int                       `json:"spec_version,omitempty"`
	SpecSHA256        string                    `json:"spec_sha256,omitempty"`
	AllRequiredPassed bool                      `json:"all_required_passed"`
	Counts            workflow.AcceptanceCounts `json:"counts"`
	Label             string                    `json:"label"`
	GateEligible      bool                      `json:"gate_eligible"`
	GateReason        string                    `json:"gate_reason,omitempty"`
}

// AcceptanceVersionSummary 是历史规约版本的只读摘要。
type AcceptanceVersionSummary struct {
	SpecVersion       int                       `json:"spec_version"`
	SpecSHA256        string                    `json:"spec_sha256"`
	HasTable          bool                      `json:"has_table"`
	AllRequiredPassed bool                      `json:"all_required_passed"`
	Counts            workflow.AcceptanceCounts `json:"counts"`
	Summary           string                    `json:"summary,omitempty"`
}

// AcceptanceView 是验收规约与证据表的渐进式披露视图（L0 汇总 + L1 逐条 + L2 证据引用）。
type AcceptanceView struct {
	TributaryID       string                            `json:"tributary_id"`
	CandidateSHA      string                            `json:"candidate_sha,omitempty"`
	IsCurrent         bool                              `json:"is_current"`
	HasSpec           bool                              `json:"has_spec"`
	HasEvidence       bool                              `json:"has_evidence"`
	SpecVersion       int                               `json:"spec_version,omitempty"`
	SpecSHA256        string                            `json:"spec_sha256,omitempty"`
	AllRequiredPassed bool                              `json:"all_required_passed"`
	GateEligible      bool                              `json:"gate_eligible"`
	GateReason        string                            `json:"gate_reason,omitempty"`
	Counts            workflow.AcceptanceCounts         `json:"counts"`
	Summary           string                            `json:"summary"`
	Spec              *workflow.AcceptanceSpec          `json:"spec,omitempty"`
	Table             *workflow.AcceptanceEvidenceTable `json:"table,omitempty"`
	History           []AcceptanceVersionSummary        `json:"history,omitempty"`
}

// ConfirmAcceptanceSpecRequest 描述确认并持久化新版本只读验收规约的请求。
type ConfirmAcceptanceSpecRequest struct {
	SessionID   string                   `json:"session_id"`
	TributaryID string                   `json:"tributary_id"`
	Criteria    []workflow.CriterionSpec `json:"criteria"`
}

// InspectAcceptanceRequest 描述读取支流验收视图的请求（SpecVersion=0 表示当前最新规约）。
type InspectAcceptanceRequest struct {
	SessionID   string `json:"session_id"`
	TributaryID string `json:"tributary_id"`
	SpecVersion int    `json:"spec_version,omitempty"`
}

// ConfirmManualCriterionRequest 描述对当前候选与规约版本人工确认一条 manual 条件的请求。
type ConfirmManualCriterionRequest struct {
	SessionID    string `json:"session_id"`
	TributaryID  string `json:"tributary_id"`
	CriterionID  string `json:"criterion_id"`
	CandidateSHA string `json:"candidate_sha"`
	SpecVersion  int    `json:"spec_version"`
	Note         string `json:"note,omitempty"`
}

// ReadAcceptanceCriterionLogRequest 描述按需深钻单条条件日志/证据详情的请求。
type ReadAcceptanceCriterionLogRequest struct {
	SessionID    string `json:"session_id"`
	TributaryID  string `json:"tributary_id"`
	CriterionID  string `json:"criterion_id"`
	SpecVersion  int    `json:"spec_version,omitempty"`
	CandidateSHA string `json:"candidate_sha,omitempty"`
}

// AcceptanceCriterionLogView 是单条条件的 L2 有界日志与证据详情。
type AcceptanceCriterionLogView struct {
	TributaryID  string                   `json:"tributary_id"`
	CriterionID  string                   `json:"criterion_id"`
	Kind         workflow.CriterionKind   `json:"kind"`
	Status       workflow.CriterionStatus `json:"status"`
	CandidateSHA string                   `json:"candidate_sha"`
	SpecVersion  int                      `json:"spec_version"`
	SpecSHA256   string                   `json:"spec_sha256"`
	Summary      string                   `json:"summary,omitempty"`
	EvidenceRef  string                   `json:"evidence_ref,omitempty"`
	ReusedFrom   string                   `json:"reused_from,omitempty"`
	Argv         []string                 `json:"argv,omitempty"`
	ExitCode     *int                     `json:"exit_code"`
	Stdout       string                   `json:"stdout,omitempty"`
	Stderr       string                   `json:"stderr,omitempty"`
	Truncated    bool                     `json:"truncated"`
	CheckedAt    time.Time                `json:"checked_at,omitempty"`
}

func acceptanceRoot(tribDir string) string {
	return filepath.Join(tribDir, "acceptance")
}

func acceptanceLabel(version int, hasEvidence, allRequiredPassed bool, counts workflow.AcceptanceCounts) string {
	if version == 0 {
		return "无验收规约 / 未验证"
	}
	if !hasEvidence {
		return fmt.Sprintf("规约 v%d · 未验证", version)
	}
	total := counts.Passed + counts.Failed + counts.Unverified + counts.PendingManual + counts.Blocked
	var b strings.Builder
	fmt.Fprintf(&b, "规约 v%d · %d/%d 通过", version, counts.Passed, total)
	if counts.PendingManual > 0 {
		fmt.Fprintf(&b, " · %d 待人工", counts.PendingManual)
	}
	if counts.Failed > 0 {
		fmt.Fprintf(&b, " · %d 失败", counts.Failed)
	}
	if counts.Blocked > 0 {
		fmt.Fprintf(&b, " · %d 阻断", counts.Blocked)
	}
	if counts.Unverified > 0 {
		fmt.Fprintf(&b, " · %d 未验证", counts.Unverified)
	}
	if allRequiredPassed {
		b.WriteString(" · 必过项通过")
	}
	return b.String()
}

func acceptanceSummaryFromView(view AcceptanceView) AcceptanceSummary {
	return AcceptanceSummary{
		HasSpec:           view.HasSpec,
		HasEvidence:       view.HasEvidence,
		SpecVersion:       view.SpecVersion,
		SpecSHA256:        view.SpecSHA256,
		AllRequiredPassed: view.AllRequiredPassed && view.IsCurrent,
		Counts:            view.Counts,
		Label:             view.Summary,
		GateEligible:      view.GateEligible,
		GateReason:        view.GateReason,
	}
}

func acceptanceConfirmedBinding(trib TributaryRecord) (int, string) {
	if trib.AcceptanceConfirmedVersion > 0 {
		return trib.AcceptanceConfirmedVersion, trib.AcceptanceConfirmedSHA256
	}
	if trib.Acceptance != nil && trib.Acceptance.HasSpec && trib.Acceptance.SpecVersion > 0 {
		return trib.Acceptance.SpecVersion, trib.Acceptance.SpecSHA256
	}
	return 0, ""
}

func acceptanceEverConfirmed(trib TributaryRecord) bool {
	version, _ := acceptanceConfirmedBinding(trib)
	return version > 0
}

func buildAcceptanceView(tribDir string, trib TributaryRecord, requestedVersion int) (AcceptanceView, error) {
	root := acceptanceRoot(tribDir)
	view := AcceptanceView{TributaryID: trib.ID, CandidateSHA: trib.LatestCommitSHA, IsCurrent: true}
	specs, err := evidence.ListAcceptanceSpecs(root)
	if err != nil {
		return view, err
	}
	confirmedVersion, confirmedSHA := acceptanceConfirmedBinding(trib)
	if requestedVersion == 0 && confirmedVersion > 0 {
		if len(specs) == 0 {
			return view, fmt.Errorf("confirmed acceptance spec v%d is missing", confirmedVersion)
		}
		latestConfirmed := specs[len(specs)-1]
		if latestConfirmed.SpecVersion != confirmedVersion || (confirmedSHA != "" && latestConfirmed.SpecSHA256 != confirmedSHA) {
			return view, fmt.Errorf("confirmed acceptance spec binding mismatch: confirmed v%d, latest v%d", confirmedVersion, latestConfirmed.SpecVersion)
		}
	}
	if len(specs) == 0 {
		if requestedVersion > 0 {
			return view, fmt.Errorf("%w: acceptance spec v%d", os.ErrNotExist, requestedVersion)
		}
		view.Summary = acceptanceLabel(0, false, false, workflow.AcceptanceCounts{})
		view.GateReason = "无验收规约"
		return view, nil
	}
	latest := specs[len(specs)-1]
	view.History = make([]AcceptanceVersionSummary, 0, len(specs))
	for _, spec := range specs {
		entry := AcceptanceVersionSummary{SpecVersion: spec.SpecVersion, SpecSHA256: spec.SpecSHA256}
		if trib.LatestCommitSHA != "" {
			table, loadErr := evidence.LoadAcceptanceTable(root, spec.SpecSHA256, trib.LatestCommitSHA)
			if loadErr == nil {
				entry.HasTable = true
				entry.AllRequiredPassed = table.AllRequiredPassed
				entry.Counts = table.Counts
			} else if !errors.Is(loadErr, os.ErrNotExist) {
				return view, loadErr
			}
		}
		entry.Summary = acceptanceLabel(spec.SpecVersion, entry.HasTable, entry.AllRequiredPassed, entry.Counts)
		view.History = append(view.History, entry)
	}
	target := latest
	if requestedVersion > 0 {
		found := false
		for _, spec := range specs {
			if spec.SpecVersion == requestedVersion {
				target = spec
				found = true
				break
			}
		}
		if !found {
			return view, fmt.Errorf("%w: acceptance spec v%d", os.ErrNotExist, requestedVersion)
		}
	}
	view.IsCurrent = target.SpecVersion == latest.SpecVersion
	view.HasSpec = true
	view.SpecVersion = target.SpecVersion
	view.SpecSHA256 = target.SpecSHA256
	specCopy := target
	view.Spec = &specCopy
	if trib.LatestCommitSHA != "" {
		table, loadErr := evidence.LoadAcceptanceTable(root, target.SpecSHA256, trib.LatestCommitSHA)
		if loadErr == nil {
			view.HasEvidence = true
			view.Table = &table
			view.Counts = table.Counts
			view.AllRequiredPassed = table.AllRequiredPassed
		} else if !errors.Is(loadErr, os.ErrNotExist) {
			return view, loadErr
		}
	}
	view.Summary = acceptanceLabel(target.SpecVersion, view.HasEvidence, view.AllRequiredPassed, view.Counts)
	switch {
	case view.IsCurrent && view.AllRequiredPassed:
		view.GateEligible = true
	case !view.IsCurrent:
		view.GateReason = "历史规约版本仅供参考"
	case !view.HasEvidence:
		view.GateReason = "尚未完成验收核验"
	default:
		view.GateReason = "存在未满足的必过验收条件"
	}
	return view, nil
}

func acceptanceSummaryFor(tribDir string, trib TributaryRecord) AcceptanceSummary {
	view, err := buildAcceptanceView(tribDir, trib, 0)
	if err != nil {
		return AcceptanceSummary{
			HasSpec:    acceptanceEverConfirmed(trib),
			Label:      "验收证据异常",
			GateReason: "验收证据读取失败",
		}
	}
	return acceptanceSummaryFromView(view)
}

func refreshTributaryAcceptance(tribDir string, trib *TributaryRecord) {
	summary := acceptanceSummaryFor(tribDir, *trib)
	trib.Acceptance = &summary
}

func hasAcceptanceSpec(tribDir string) bool {
	root := acceptanceRoot(tribDir)
	specs, err := evidence.ListAcceptanceSpecs(root)
	if err != nil {
		entries, readErr := os.ReadDir(filepath.Join(root, "specs"))
		return readErr == nil && len(entries) > 0
	}
	return len(specs) > 0
}

func enforceAbsorbAcceptanceGate(tribDir string, trib *TributaryRecord) error {
	if trib.Status == "running" {
		summary := acceptanceSummaryFor(tribDir, *trib)
		trib.Acceptance = &summary
		return appErr("stale_gate", "支流正在执行，暂不可汇入主线", trib.Status, "", true)
	}
	if cpErr := checkCheckpointAbsorbAllowed(tribDir); cpErr != nil {
		return cpErr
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

func (s *Service) syncConfluenceAcceptance(sessionID, tribID string, summary AcceptanceSummary) {
	sessionDir, err := s.sessionDirPath(sessionID)
	if err != nil {
		return
	}
	mainMu := s.sessionFileMu(sessionID)
	mainMu.Lock()
	defer mainMu.Unlock()
	msgs, err := loadSessionMessages(sessionDir)
	if err != nil {
		return
	}
	updated := false
	for i := range msgs {
		if msgs[i].Confluence == nil || msgs[i].Confluence.TributaryID != tribID {
			continue
		}
		card := *msgs[i].Confluence
		card.Acceptance = &summary
		msgs[i].Confluence = &card
		updated = true
	}
	if !updated {
		return
	}
	var buf strings.Builder
	for _, m := range msgs {
		data, mErr := json.Marshal(m)
		if mErr != nil {
			return
		}
		buf.Write(data)
		buf.WriteByte('\n')
	}
	_ = os.WriteFile(filepath.Join(sessionDir, sessionMessagesFileName), []byte(buf.String()), 0o600)
}
