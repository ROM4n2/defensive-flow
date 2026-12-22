package verifier

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/evidence"
	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// SuiteRequest 描述在独立干净检出上按完整 AcceptanceSpec 逐条核验的请求。
type SuiteRequest struct {
	Root         string
	TributaryID  string
	CandidateSHA string
	Spec         workflow.AcceptanceSpec
	WorktreeDir  string
	CheckClean   func(ctx context.Context, treeDir, headSHA string) error
}

// SuiteEvaluator 按规约遍历检查器、复用同 (SHA, SpecVersion) 已验 command 日志并落盘证据表。
type SuiteEvaluator struct {
	registry *CheckerRegistry
	now      func() time.Time
}

// NewSuiteEvaluator 使用默认超时创建注册了 command/artifact 内置检查器的 SuiteEvaluator。
func NewSuiteEvaluator(runner proc.Runner) *SuiteEvaluator {
	return NewSuiteEvaluatorWithTimeouts(runner, DefaultIdleTimeout, DefaultCeilingTimeout)
}

// NewSuiteEvaluatorWithTimeouts 创建指定超时的 SuiteEvaluator。
func NewSuiteEvaluatorWithTimeouts(runner proc.Runner, idle, ceiling time.Duration) *SuiteEvaluator {
	registry := NewCheckerRegistry()
	_ = registry.Register(NewCommandCheckerWithTimeouts(runner, idle, ceiling))
	_ = registry.Register(NewArtifactChecker())
	return &SuiteEvaluator{registry: registry, now: func() time.Time { return time.Now().UTC() }}
}

// NewSuiteEvaluatorWithRegistry 允许注入自定义检查器注册表与时钟。
func NewSuiteEvaluatorWithRegistry(registry *CheckerRegistry, now func() time.Time) *SuiteEvaluator {
	if registry == nil {
		registry = NewCheckerRegistry()
	}
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	return &SuiteEvaluator{registry: registry, now: now}
}

func validHex40(s string) bool {
	if len(s) != 40 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func (e *SuiteEvaluator) baseEvidence(criterion workflow.CriterionSpec, req SuiteRequest, spec workflow.AcceptanceSpec) workflow.CriterionEvidence {
	return workflow.CriterionEvidence{
		CriterionID:  criterion.ID,
		Kind:         criterion.Kind,
		Status:       workflow.CriterionStatusUnverified,
		CandidateSHA: req.CandidateSHA,
		SpecVersion:  spec.SpecVersion,
		SpecSHA256:   spec.SpecSHA256,
		CheckedAt:    e.now().UTC(),
	}
}

func (e *SuiteEvaluator) manualEvidence(criterion workflow.CriterionSpec, req SuiteRequest, spec workflow.AcceptanceSpec, existing map[string]workflow.CriterionEvidence) workflow.CriterionEvidence {
	if prev, ok := existing[criterion.ID]; ok && prev.Kind == workflow.CriterionKindManual &&
		prev.Status == workflow.CriterionStatusPassed && prev.CandidateSHA == req.CandidateSHA &&
		prev.SpecVersion == spec.SpecVersion && prev.SpecSHA256 == spec.SpecSHA256 {
		return prev
	}
	ev := e.baseEvidence(criterion, req, spec)
	ev.Status = workflow.CriterionStatusPendingManual
	ev.Summary = "awaiting manual confirmation"
	return ev
}

func (e *SuiteEvaluator) evaluateWithRegistry(ctx context.Context, criterion workflow.CriterionSpec, req SuiteRequest, spec workflow.AcceptanceSpec) (workflow.CriterionEvidence, error) {
	checker, ok := e.registry.Checker(criterion.Kind)
	if !ok {
		return workflow.CriterionEvidence{}, fmt.Errorf("verifier: no criterion checker registered for kind %q", criterion.Kind)
	}
	ev, err := checker.Check(ctx, criterion, CriterionContext{
		Root:         req.Root,
		WorktreeDir:  req.WorktreeDir,
		CandidateSHA: req.CandidateSHA,
		SpecVersion:  spec.SpecVersion,
		SpecSHA256:   spec.SpecSHA256,
		CheckClean:   req.CheckClean,
		Now:          e.now,
	})
	if err != nil {
		return workflow.CriterionEvidence{}, err
	}
	ev.CriterionID = criterion.ID
	ev.Kind = criterion.Kind
	ev.CandidateSHA = req.CandidateSHA
	ev.SpecVersion = spec.SpecVersion
	ev.SpecSHA256 = spec.SpecSHA256
	if ev.CheckedAt.IsZero() {
		ev.CheckedAt = e.now().UTC()
	}
	return ev, nil
}

// Evaluate 在独立检出上按规约逐条评估并原子落盘 (CandidateSHA, SpecVersion) 证据表。
func (e *SuiteEvaluator) Evaluate(ctx context.Context, req SuiteRequest) (workflow.AcceptanceEvidenceTable, error) {
	var zero workflow.AcceptanceEvidenceTable
	if err := workflow.ValidateAcceptanceSpec(req.Spec); err != nil {
		return zero, err
	}
	if !validHex40(req.CandidateSHA) || req.Root == "" || req.WorktreeDir == "" {
		return zero, fmt.Errorf("verifier: invalid suite evaluation request")
	}
	stored, err := evidence.LoadAcceptanceSpec(req.Root, req.Spec.SpecVersion)
	if err != nil {
		return zero, err
	}
	if stored.SpecSHA256 != req.Spec.SpecSHA256 {
		return zero, fmt.Errorf("verifier: acceptance spec sha256 mismatch")
	}
	spec := stored
	existing := map[string]workflow.CriterionEvidence{}
	if table, loadErr := evidence.LoadAcceptanceTable(req.Root, spec.SpecSHA256, req.CandidateSHA); loadErr == nil {
		for _, item := range table.Items {
			existing[item.CriterionID] = item
		}
	} else if !errors.Is(loadErr, os.ErrNotExist) {
		return zero, loadErr
	}

	items := make([]workflow.CriterionEvidence, 0, len(spec.Criteria))
	for _, criterion := range spec.Criteria {
		if ctx.Err() != nil {
			blocked := e.baseEvidence(criterion, req, spec)
			blocked.Status = workflow.CriterionStatusBlocked
			blocked.Summary = "cancelled"
			items = append(items, blocked)
			continue
		}
		switch criterion.Kind {
		case workflow.CriterionKindManual:
			items = append(items, e.manualEvidence(criterion, req, spec, existing))
		case workflow.CriterionKindFormalProof:
			formal := e.baseEvidence(criterion, req, spec)
			formal.Status = workflow.CriterionStatusUnverified
			formal.Summary = "formal_proof is reserved and not evaluated in A1"
			items = append(items, formal)
		case workflow.CriterionKindCommand:
			reused, ok, reuseErr := evidence.FindReusableCommandEvidence(
				req.Root, spec.SpecSHA256, req.CandidateSHA, criterion.ID, evidence.ArgvHash(criterion.Command),
			)
			if reuseErr != nil {
				return zero, reuseErr
			}
			if ok {
				items = append(items, reused)
				continue
			}
			ev, evalErr := e.evaluateWithRegistry(ctx, criterion, req, spec)
			if evalErr != nil {
				return zero, evalErr
			}
			items = append(items, ev)
		default:
			ev, evalErr := e.evaluateWithRegistry(ctx, criterion, req, spec)
			if evalErr != nil {
				return zero, evalErr
			}
			items = append(items, ev)
		}
	}

	summary := workflow.AggregateAcceptanceStatus(spec, items)
	table := workflow.AcceptanceEvidenceTable{
		SchemaVersion:     workflow.AcceptanceSpecSchemaVersion,
		TributaryID:       req.TributaryID,
		CandidateSHA:      req.CandidateSHA,
		SpecVersion:       spec.SpecVersion,
		SpecSHA256:        spec.SpecSHA256,
		Items:             items,
		AllRequiredPassed: summary.AllRequiredPassed,
		Counts:            summary.Counts,
	}
	if err := evidence.SaveAcceptanceTable(req.Root, table); err != nil {
		return zero, err
	}
	return table, nil
}
