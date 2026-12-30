package proc

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"
)

// DefaultGracePeriod 是优雅取消信号后的默认宽限期。
const DefaultGracePeriod = 3 * time.Second

// defaultReapGrace 限定强制终止后等待主进程被 Wait 回收的上限。
const defaultReapGrace = 3 * time.Second

// FaultKind 表示子进程受控运行时的故障分类。
type FaultKind string

const (
	// FaultNone 表示未发生运行时控制故障（含正常 0 退出与命令自身非零退出）。
	FaultNone FaultKind = ""
	// FaultCancelled 表示被调用方上下文取消。
	FaultCancelled FaultKind = "cancelled"
	// FaultIdleTimeout 表示命令在空闲窗口内没有任何输出。
	FaultIdleTimeout FaultKind = "idle_timeout"
	// FaultCeilingTimeout 表示命令触发绝对运行时上限。
	FaultCeilingTimeout FaultKind = "ceiling_timeout"
	// FaultHumanWaitTimeout 表示交互终端等待人工接管/操作超出有界窗口。
	FaultHumanWaitTimeout FaultKind = "human_wait_timeout"
	// FaultProcess 表示进程启动、归属绑定或回收阶段发生基础设施错误。
	FaultProcess FaultKind = "process"
)

// Spec 描述一次受控外部子进程调用。
type Spec struct {
	Path           string
	Args           []string
	Dir            string
	Env            []string
	Stdin          io.Reader
	Stdout         io.Writer
	Stderr         io.Writer
	IdleTimeout    time.Duration // 0 表示不启用空闲检测
	CeilingTimeout time.Duration // 0 表示仅遵循上层 ctx
	GracePeriod    time.Duration // 0 回退 DefaultGracePeriod
}

// Result 记录子进程退出与受控故障结果。
type Result struct {
	ExitCode int
	Exited   bool
	Fault    FaultKind
}

// Runner 抽象受控子进程执行器插槽。
type Runner interface {
	Run(ctx context.Context, spec Spec) (Result, error)
}

type osRunner struct{}

var (
	_ Runner  = osRunner{}
	_ Starter = osRunner{}
)

// NewOSRunner 返回基于当前操作系统进程组 / Job Object 的默认 Runner。
func NewOSRunner() Runner {
	return osRunner{}
}

// NewOSStarter 返回基于当前操作系统进程组 / Job Object 的默认流式 Starter。
func NewOSStarter() Starter {
	return osRunner{}
}

func (osRunner) Run(ctx context.Context, spec Spec) (Result, error) {
	if spec.Path == "" {
		return Result{Fault: FaultProcess}, errors.New("proc: empty executable path")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		cause := context.Cause(ctx)
		return Result{Fault: classifyCause(cause)}, cause
	}

	grace := spec.GracePeriod
	if grace <= 0 {
		grace = DefaultGracePeriod
	}

	mon := newProcessMonitor(ctx, spec.IdleTimeout, spec.CeilingTimeout, nil)
	defer mon.Stop()

	cmd := exec.Command(spec.Path, spec.Args...)
	cmd.Dir = spec.Dir
	cmd.Env = spec.Env
	cmd.Stdin = spec.Stdin
	cmd.Stdout = wrapOutput(mon, spec.Stdout, spec.IdleTimeout > 0)
	cmd.Stderr = wrapOutput(mon, spec.Stderr, spec.IdleTimeout > 0)
	cmd.WaitDelay = grace

	owned, err := startOwned(cmd)
	if err != nil {
		return Result{Fault: FaultProcess}, err
	}
	mon.startIdle()

	waitCh := make(chan error, 1)
	go func() {
		waitCh <- cmd.Wait()
	}()

	select {
	case waitErr := <-waitCh:
		_ = owned.release(grace)
		return exitResult(waitErr, FaultNone), waitErr
	case <-mon.Context().Done():
		cause := context.Cause(mon.Context())
		fault := classifyCause(cause)
		waitErr, reaped, termErr := owned.terminate(cmd, waitCh, grace)
		var res Result
		if reaped {
			res = exitResult(waitErr, fault)
		} else {
			res = Result{ExitCode: -1, Exited: false, Fault: fault}
		}
		res.Fault = fault
		if termErr != nil {
			return res, errors.Join(cause, termErr)
		}
		return res, cause
	}
}

func wrapOutput(mon *Monitor, w io.Writer, trackIdle bool) io.Writer {
	if w == nil && !trackIdle {
		return nil
	}
	if w == nil {
		w = io.Discard
	}
	return mon.Writer(w)
}

func classifyCause(cause error) FaultKind {
	switch {
	case errors.Is(cause, ErrIdle):
		return FaultIdleTimeout
	case errors.Is(cause, ErrCeiling):
		return FaultCeilingTimeout
	case errors.Is(cause, ErrHumanWaitTimeout):
		return FaultHumanWaitTimeout
	default:
		return FaultCancelled
	}
}

func exitResult(waitErr error, defaultFault FaultKind) Result {
	if waitErr == nil {
		return Result{ExitCode: 0, Exited: true, Fault: defaultFault}
	}
	var exitErr *exec.ExitError
	if errors.As(waitErr, &exitErr) {
		return Result{
			ExitCode: exitErr.ExitCode(),
			Exited:   exitErr.Exited(),
			Fault:    defaultFault,
		}
	}
	return Result{ExitCode: -1, Exited: false, Fault: FaultProcess}
}

type lookupEntry struct {
	pathEnv    string
	pathextEnv string
	resolved   string
}

var (
	lookupMu     sync.Mutex
	lookupCache  = map[string]lookupEntry{}
	lookPathFunc = exec.LookPath
)

// CachedLookPath 按当前 PATH/PATHEXT 缓存成功解析的绝对路径，
// 避免 Windows 下重复扫描 PATH 污染 go test 的 testlog。
func CachedLookPath(name string) (string, error) {
	pathEnv := os.Getenv("PATH")
	pathextEnv := os.Getenv("PATHEXT")
	lookupMu.Lock()
	if entry, ok := lookupCache[name]; ok && entry.pathEnv == pathEnv && entry.pathextEnv == pathextEnv {
		lookupMu.Unlock()
		return entry.resolved, nil
	}
	fn := lookPathFunc
	lookupMu.Unlock()

	resolved, err := fn(name)
	if err != nil || !filepath.IsAbs(resolved) {
		return resolved, err
	}
	lookupMu.Lock()
	lookupCache[name] = lookupEntry{
		pathEnv:    pathEnv,
		pathextEnv: pathextEnv,
		resolved:   resolved,
	}
	lookupMu.Unlock()
	return resolved, nil
}

func resetLookupCache() {
	lookupMu.Lock()
	lookupCache = map[string]lookupEntry{}
	lookupMu.Unlock()
}
