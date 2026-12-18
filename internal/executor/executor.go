package executor

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"

	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// Request 描述一次无状态编码执行器调用。
type Request struct {
	WorkDir       string
	Task          workflow.Task
	Feedback      string
	DiagnosticLog io.Writer
}

// Outcome 返回单次执行产生的只读元数据。
type Outcome struct {
	Version string
}

// Executor 抽象可插拔、无状态的编码执行器。
type Executor interface {
	Name() string
	Execute(ctx context.Context, req Request) (Outcome, error)
}

// Registry 管理已注册的执行器适配器。
type Registry struct {
	mu    sync.RWMutex
	items map[string]Executor
}

// NewRegistry 创建并预注册传入的执行器（忽略 nil，按名称覆盖检查由 Register 负责）。
func NewRegistry(execs ...Executor) *Registry {
	r := &Registry{items: make(map[string]Executor, len(execs))}
	for _, e := range execs {
		if e != nil && strings.TrimSpace(e.Name()) != "" {
			r.items[e.Name()] = e
		}
	}
	return r
}

// DefaultRegistry 返回注册了内置 Claude 与 Codex 适配器的默认注册表。
func DefaultRegistry(runner proc.Runner) *Registry {
	if runner == nil {
		runner = proc.NewOSRunner()
	}
	return NewRegistry(NewClaude(runner), NewCodex(runner))
}

// Register 注册一个新的执行器；空名称、nil 实例或重名注册均返回错误。
func (r *Registry) Register(e Executor) error {
	if e == nil {
		return fmt.Errorf("executor: nil executor")
	}
	name := strings.TrimSpace(e.Name())
	if name == "" || name != e.Name() {
		return fmt.Errorf("executor: invalid name %q", e.Name())
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.items[name]; exists {
		return fmt.Errorf("executor: %q already registered", name)
	}
	r.items[name] = e
	return nil
}

// Get 按名称查找已注册的执行器。
func (r *Registry) Get(name string) (Executor, error) {
	r.mu.RLock()
	e, ok := r.items[name]
	r.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("executor: unknown executor %q", name)
	}
	return e, nil
}

// Names 返回按字典序排列的已注册执行器名称列表。
func (r *Registry) Names() []string {
	r.mu.RLock()
	names := make([]string, 0, len(r.items))
	for k := range r.items {
		names = append(names, k)
	}
	r.mu.RUnlock()
	slices.Sort(names)
	return names
}

func fmtExecErr(label string, res proc.Result, err error) error {
	if err != nil {
		return fmt.Errorf("%s: %w", label, err)
	}
	return fmt.Errorf("%s: exit %d (fault=%q)", label, res.ExitCode, res.Fault)
}
