package verifier

import (
	"context"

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
