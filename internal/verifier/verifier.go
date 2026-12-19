package verifier

import (
	"context"
	"fmt"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// Request 描述一次独立验收执行请求。
type Request struct {
	OutDir      string
	WorktreeDir string
	Key         workflow.Key
	Task        workflow.Task
	CheckClean  func(ctx context.Context, treeDir, headSHA string) error
}

// Outcome 返回通过证据复读校验的验收报告与 result.json 哈希。
type Outcome struct {
	Report     workflow.Report
	ResultHash string
}

// Verifier 抽象可插拔的独立验收器插槽。
type Verifier interface {
	Name() string
	Verify(ctx context.Context, req Request) (Outcome, error)
}

type router struct {
	command *CommandVerifier
	goTest  *GoTestVerifier
}

// NewRouter 返回按 Task.Verify.Kind 自动分派 CommandVerifier 或 GoTestVerifier 的路由器。
func NewRouter(runner proc.Runner) Verifier {
	return NewRouterWithTimeouts(runner, DefaultIdleTimeout, DefaultCeilingTimeout)
}

// NewRouterWithTimeouts 创建带自定义空闲超时与绝对上限的验收路由器。
func NewRouterWithTimeouts(runner proc.Runner, idle, ceiling time.Duration) Verifier {
	return &router{
		command: NewCommandVerifierWithTimeouts(runner, idle, ceiling),
		goTest:  NewGoTestVerifierWithTimeouts(runner, idle, ceiling),
	}
}

func (*router) Name() string { return "router" }

func (r *router) Verify(ctx context.Context, req Request) (Outcome, error) {
	switch kind := req.Task.EffectiveVerifyKind(); kind {
	case workflow.VerifyKindCommand:
		return r.command.Verify(ctx, req)
	case workflow.VerifyKindGoTest:
		return r.goTest.Verify(ctx, req)
	default:
		return Outcome{}, fmt.Errorf("verifier: unsupported verify kind %q", kind)
	}
}
