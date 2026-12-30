package proc

import (
	"context"
	"errors"
	"time"
)

// ErrPTYUnsupported 表示当前平台暂不支持受控 ConPTY 交互终端。
var ErrPTYUnsupported = errors.New("proc: interactive PTY is unsupported on this platform")

// PTYSpec 描述一次受控交互式伪终端（Windows ConPTY）进程启动参数。
type PTYSpec struct {
	Path           string
	Args           []string
	Dir            string
	Env            []string
	Cols           int
	Rows           int
	IdleTimeout    time.Duration // 0 表示不启用空闲检测
	CeilingTimeout time.Duration // 0 表示仅遵循上层 ctx
	GracePeriod    time.Duration // 0 回退 DefaultGracePeriod
}

// PTYProcess 表示由 internal/proc 托管的交互式伪终端进程（含 Job Object 进程树回收）。
type PTYProcess interface {
	PID() int
	Write(p []byte) (int, error)
	Read(p []byte) (int, error)
	Resize(cols, rows int) error
	PauseIdle()
	ResumeIdle()
	TouchActivity()
	Wait() (Result, error)
	Terminate(grace time.Duration) error
}

// PTYStarter 抽象受控交互式伪终端启动器插槽。
type PTYStarter interface {
	StartPTY(ctx context.Context, spec PTYSpec) (PTYProcess, error)
}

type osPTYStarter struct{}

// NewOSPTYStarter 返回当前平台默认的受控 PTY 启动器。
func NewOSPTYStarter() PTYStarter {
	return osPTYStarter{}
}
