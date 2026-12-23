package verifier

import (
	"context"
	"fmt"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// CriterionContext 描述逐条验收执行所需的独立检出与证据存储上下文。
type CriterionContext struct {
	Root         string
	WorktreeDir  string
	CandidateSHA string
	SpecVersion  int
	SpecSHA256   string
	CheckClean   func(ctx context.Context, treeDir, headSHA string) error
	Now          func() time.Time
}

func (c CriterionContext) timestamp() time.Time {
	if c.Now != nil {
		return c.Now().UTC()
	}
	return time.Now().UTC()
}

func baseCriterionEvidence(criterion workflow.CriterionSpec, eval CriterionContext) workflow.CriterionEvidence {
	return workflow.CriterionEvidence{
		CriterionID:  criterion.ID,
		Kind:         criterion.Kind,
		Status:       workflow.CriterionStatusUnverified,
		CandidateSHA: eval.CandidateSHA,
		SpecVersion:  eval.SpecVersion,
		SpecSHA256:   eval.SpecSHA256,
		CheckedAt:    eval.timestamp(),
	}
}

// CriterionChecker 是可按 CriterionKind 注册的逐条验收检查器插槽。
type CriterionChecker interface {
	Kind() workflow.CriterionKind
	Check(ctx context.Context, criterion workflow.CriterionSpec, eval CriterionContext) (workflow.CriterionEvidence, error)
}

// CheckerRegistry 按 Kind 分派检查器，避免调度循环堆砌 switch 分支。
type CheckerRegistry struct {
	checkers map[workflow.CriterionKind]CriterionChecker
}

// NewCheckerRegistry 创建空检查器注册表。
func NewCheckerRegistry() *CheckerRegistry {
	return &CheckerRegistry{checkers: map[workflow.CriterionKind]CriterionChecker{}}
}

// Register 注册检查器；空检查器或重复 Kind 会被拒绝。
func (r *CheckerRegistry) Register(checker CriterionChecker) error {
	if checker == nil {
		return fmt.Errorf("verifier: nil criterion checker")
	}
	kind := checker.Kind()
	if kind == "" {
		return fmt.Errorf("verifier: criterion checker kind is empty")
	}
	if _, exists := r.checkers[kind]; exists {
		return fmt.Errorf("verifier: duplicate criterion checker for kind %q", kind)
	}
	r.checkers[kind] = checker
	return nil
}

// Checker 返回指定 Kind 的已注册检查器。
func (r *CheckerRegistry) Checker(kind workflow.CriterionKind) (CriterionChecker, bool) {
	checker, ok := r.checkers[kind]
	return checker, ok
}
