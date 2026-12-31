package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/evidence"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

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
