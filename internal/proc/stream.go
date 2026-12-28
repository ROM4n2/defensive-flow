package proc

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"sync"
	"time"
)

// Process 表示已启动的受控流式子进程，由 internal/proc 统一托管进程树与超时回收。
type Process interface {
	Stdin() io.WriteCloser
	Stdout() io.ReadCloser
	Stderr() io.ReadCloser
	TouchActivity()
	Wait() (Result, error)
	Terminate(grace time.Duration) error
}

// Starter 抽象双向流式受控子进程启动器插槽（供 ACP 等 stdio 协议复用）。
type Starter interface {
	Start(ctx context.Context, spec Spec) (Process, error)
}

type termRequest struct {
	grace time.Duration
}

type osProcess struct {
	mon     *Monitor
	stdinW  io.WriteCloser
	stdoutR io.ReadCloser
	stderrR io.ReadCloser

	termCh chan termRequest
	done   chan struct{}

	waitRes Result
	waitErr error
	termErr error
}

func (osRunner) Start(ctx context.Context, spec Spec) (Process, error) {
	if spec.Path == "" {
		return nil, errors.New("proc: empty executable path")
	}
	if spec.Stdin != nil || spec.Stdout != nil || spec.Stderr != nil {
		return nil, errors.New("proc: Start manages stdio pipes; Spec.Stdin/Stdout/Stderr must be nil")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return nil, context.Cause(ctx)
	}

	grace := spec.GracePeriod
	if grace <= 0 {
		grace = DefaultGracePeriod
	}

	stdinR, stdinW, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	stdoutR, stdoutW, err := os.Pipe()
	if err != nil {
		_ = stdinR.Close()
		_ = stdinW.Close()
		return nil, err
	}
	stderrR, stderrW, err := os.Pipe()
	if err != nil {
		_ = stdinR.Close()
		_ = stdinW.Close()
		_ = stdoutR.Close()
		_ = stdoutW.Close()
		return nil, err
	}
	closeAllPipes := func() {
		_ = stdinR.Close()
		_ = stdinW.Close()
		_ = stdoutR.Close()
		_ = stdoutW.Close()
		_ = stderrR.Close()
		_ = stderrW.Close()
	}

	mon := newProcessMonitor(ctx, spec.IdleTimeout, spec.CeilingTimeout, nil)
	cmd := exec.Command(spec.Path, spec.Args...)
	cmd.Dir = spec.Dir
	cmd.Env = spec.Env
	cmd.Stdin = stdinR
	cmd.Stdout = stdoutW
	cmd.Stderr = stderrW
	cmd.WaitDelay = grace

	owned, err := startOwned(cmd)
	if err != nil {
		mon.Stop()
		closeAllPipes()
		return nil, err
	}
	mon.startIdle()
	// 子进程已继承子端描述符；父端立即关闭以便子进程树退出后正确传播 EOF。
	_ = stdinR.Close()
	_ = stdoutW.Close()
	_ = stderrW.Close()

	waitCh := make(chan error, 1)
	go func() {
		waitCh <- cmd.Wait()
	}()

	stdinWrap := &onceWriteCloser{wc: stdinW}
	var stdoutRC io.ReadCloser = &onceReadCloser{rc: stdoutR}
	var stderrRC io.ReadCloser = &onceReadCloser{rc: stderrR}
	if spec.IdleTimeout > 0 {
		stdoutRC = &activityReadCloser{rc: stdoutRC, mon: mon}
		stderrRC = &activityReadCloser{rc: stderrRC, mon: mon}
	}

	p := &osProcess{
		mon:     mon,
		stdinW:  stdinWrap,
		stdoutR: stdoutRC,
		stderrR: stderrRC,
		termCh:  make(chan termRequest, 1),
		done:    make(chan struct{}),
	}

	go func() {
		defer mon.Stop()
		defer close(p.done)
		select {
		case waitErr := <-waitCh:
			_ = owned.release(grace)
			p.waitRes = exitResult(waitErr, FaultNone)
			p.waitErr = waitErr
			_ = stdinWrap.Close()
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
			p.waitRes = res
			p.termErr = termErr
			if termErr != nil {
				p.waitErr = errors.Join(cause, termErr)
			} else {
				p.waitErr = cause
			}
			_ = stdinWrap.Close()
		case req := <-p.termCh:
			g := req.grace
			if g <= 0 {
				g = grace
			}
			waitErr, reaped, termErr := owned.terminate(cmd, waitCh, g)
			var res Result
			if reaped {
				res = exitResult(waitErr, FaultCancelled)
			} else {
				res = Result{ExitCode: -1, Exited: false, Fault: FaultCancelled}
			}
			res.Fault = FaultCancelled
			p.waitRes = res
			p.termErr = termErr
			if termErr != nil {
				p.waitErr = errors.Join(context.Canceled, termErr)
			} else {
				p.waitErr = context.Canceled
			}
			_ = stdinWrap.Close()
		}
	}()

	return p, nil
}

func (p *osProcess) Stdin() io.WriteCloser  { return p.stdinW }
func (p *osProcess) Stdout() io.ReadCloser  { return p.stdoutR }
func (p *osProcess) Stderr() io.ReadCloser  { return p.stderrR }
func (p *osProcess) TouchActivity()         { p.mon.Touch() }

func (p *osProcess) Wait() (Result, error) {
	<-p.done
	return p.waitRes, p.waitErr
}

func (p *osProcess) Terminate(grace time.Duration) error {
	select {
	case <-p.done:
		return p.termErr
	default:
	}
	select {
	case p.termCh <- termRequest{grace: grace}:
	case <-p.done:
		return p.termErr
	default:
		// 已有终止请求在队列中，直接等待完成。
	}
	<-p.done
	return p.termErr
}

type activityReadCloser struct {
	rc  io.ReadCloser
	mon *Monitor
}

func (a *activityReadCloser) Read(p []byte) (int, error) {
	n, err := a.rc.Read(p)
	if n > 0 {
		a.mon.Touch()
	}
	return n, err
}

func (a *activityReadCloser) Close() error {
	return a.rc.Close()
}

type onceWriteCloser struct {
	wc   io.WriteCloser
	once sync.Once
	err  error
}

func (o *onceWriteCloser) Write(p []byte) (int, error) { return o.wc.Write(p) }
func (o *onceWriteCloser) Close() error {
	o.once.Do(func() { o.err = o.wc.Close() })
	return o.err
}

type onceReadCloser struct {
	rc   io.ReadCloser
	once sync.Once
	err  error
}

func (o *onceReadCloser) Read(p []byte) (int, error) { return o.rc.Read(p) }
func (o *onceReadCloser) Close() error {
	o.once.Do(func() { o.err = o.rc.Close() })
	return o.err
}
