//go:build windows

package proc

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/charmbracelet/x/conpty"
	"golang.org/x/sys/windows"
)

const (
	defaultPTYCols = 100
	defaultPTYRows = 30
)

type windowsPTYProcess struct {
	cpty *conpty.ConPty
	mon  *Monitor
	pid  int

	termCh chan time.Duration
	done   chan struct{}

	writeMu sync.Mutex

	waitRes Result
	waitErr error
	termErr error
}

func (osPTYStarter) StartPTY(ctx context.Context, spec PTYSpec) (PTYProcess, error) {
	if spec.Path == "" {
		return nil, errors.New("proc: empty executable path")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return nil, context.Cause(ctx)
	}
	cols := spec.Cols
	if cols <= 0 {
		cols = defaultPTYCols
	}
	rows := spec.Rows
	if rows <= 0 {
		rows = defaultPTYRows
	}
	grace := spec.GracePeriod
	if grace <= 0 {
		grace = DefaultGracePeriod
	}

	cpty, err := conpty.New(cols, rows, 0)
	if err != nil {
		return nil, fmt.Errorf("proc: create conpty: %w", err)
	}
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		_ = cpty.Close()
		return nil, fmt.Errorf("proc: create job object: %w", err)
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(
		job,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
	); err != nil {
		_ = windows.CloseHandle(job)
		_ = cpty.Close()
		return nil, fmt.Errorf("proc: configure job object: %w", err)
	}

	env := spec.Env
	if len(env) == 0 {
		env = os.Environ()
	}
	attr := &syscall.ProcAttr{
		Dir: spec.Dir,
		Env: env,
		Sys: &syscall.SysProcAttr{
			CreationFlags: windows.CREATE_SUSPENDED,
		},
	}

	pid, procRaw, err := cpty.Spawn(spec.Path, append([]string{spec.Path}, spec.Args...), attr)
	if err != nil {
		_ = windows.CloseHandle(job)
		_ = cpty.Close()
		return nil, fmt.Errorf("proc: conpty spawn %s: %w", spec.Path, err)
	}
	procHandle := windows.Handle(procRaw)

	abandon := func(cause error) (PTYProcess, error) {
		_ = windows.TerminateJobObject(job, 1)
		_ = windows.TerminateProcess(procHandle, 1)
		_ = windows.CloseHandle(procHandle)
		_ = windows.CloseHandle(job)
		_ = cpty.Close()
		return nil, cause
	}

	if err := windows.AssignProcessToJobObject(job, procHandle); err != nil {
		return abandon(fmt.Errorf("proc: assign conpty pid %d to job object: %w", pid, err))
	}
	if resumeErr := resumeProcessByHandle(procHandle); resumeErr != nil {
		if err := resumeProcessThreads(uint32(pid)); err != nil {
			return abandon(fmt.Errorf("proc: resume conpty pid %d: %w (nt: %v)", pid, err, resumeErr))
		}
	}

	mon := newProcessMonitor(ctx, spec.IdleTimeout, spec.CeilingTimeout, nil)
	mon.startIdle()

	owned := &ownedProcess{job: job, leader: procHandle, pgid: pid}
	p := &windowsPTYProcess{
		cpty:   cpty,
		mon:    mon,
		pid:    pid,
		termCh: make(chan time.Duration, 1),
		done:   make(chan struct{}),
	}

	waitCh := make(chan ptyWaitOutcome, 1)
	go func() {
		ev, wErr := windows.WaitForSingleObject(procHandle, windows.INFINITE)
		if wErr != nil || ev != windows.WAIT_OBJECT_0 {
			if wErr == nil {
				wErr = fmt.Errorf("proc: wait conpty pid %d returned event %d", pid, ev)
			}
			waitCh <- ptyWaitOutcome{err: wErr}
			return
		}
		var code uint32
		if err := windows.GetExitCodeProcess(procHandle, &code); err != nil {
			waitCh <- ptyWaitOutcome{err: err}
			return
		}
		waitCh <- ptyWaitOutcome{exitCode: int(code), exited: true}
	}()

	go func() {
		defer mon.Stop()
		defer close(p.done)

		stopAndClose := func(reqGrace time.Duration, fault FaultKind, cause error) {
			if reqGrace <= 0 {
				reqGrace = grace
			}
			_ = windows.TerminateJobObject(job, 1)
			tErr := owned.waitTreeExit(confirmTimeout(reqGrace))
			reap := time.NewTimer(defaultReapGrace)
			var out ptyWaitOutcome
			reaped := false
			select {
			case out = <-waitCh:
				reaped = true
			case <-reap.C:
				if tErr == nil {
					tErr = fmt.Errorf("proc: conpty pid %d not reaped within %s", pid, defaultReapGrace)
				}
			}
			reap.Stop()
			// 严格顺序：子进程树退出后再关闭 ConPty 与 Job/Process 句柄，防僵尸 conhost.exe。
			_ = cpty.Close()
			_ = owned.closeHandles()
			if reaped && out.exited {
				p.waitRes = Result{ExitCode: out.exitCode, Exited: true, Fault: fault}
			} else {
				p.waitRes = Result{ExitCode: -1, Exited: false, Fault: fault}
			}
			p.termErr = tErr
			if cause != nil && tErr != nil {
				p.waitErr = errors.Join(cause, tErr)
			} else if cause != nil {
				p.waitErr = cause
			} else {
				p.waitErr = tErr
			}
		}

		select {
		case out := <-waitCh:
			// 短暂等待同 Job 内剩余孙进程退出，随后关闭 ConPty 让读协程自然 EOF。
			_ = owned.release(grace)
			_ = cpty.Close()
			if out.exited {
				p.waitRes = Result{ExitCode: out.exitCode, Exited: true, Fault: FaultNone}
			} else {
				p.waitRes = Result{ExitCode: -1, Exited: false, Fault: FaultProcess}
				p.waitErr = out.err
			}
		case <-mon.Context().Done():
			cause := context.Cause(mon.Context())
			stopAndClose(grace, classifyCause(cause), cause)
		case reqGrace := <-p.termCh:
			stopAndClose(reqGrace, FaultCancelled, context.Canceled)
		}
	}()

	return p, nil
}

type ptyWaitOutcome struct {
	exitCode int
	exited   bool
	err      error
}

func (p *windowsPTYProcess) PID() int { return p.pid }

func (p *windowsPTYProcess) Write(b []byte) (int, error) {
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	return p.cpty.Write(b)
}

func (p *windowsPTYProcess) Read(b []byte) (int, error) {
	n, err := p.cpty.Read(b)
	if n > 0 {
		p.mon.Touch()
	}
	if err != nil && errors.Is(err, os.ErrClosed) {
		return n, io.EOF
	}
	return n, err
}

func (p *windowsPTYProcess) Resize(cols, rows int) error {
	if cols <= 0 || rows <= 0 {
		return nil
	}
	return p.cpty.Resize(cols, rows)
}

func (p *windowsPTYProcess) PauseIdle()     { p.mon.PauseIdle() }
func (p *windowsPTYProcess) ResumeIdle()    { p.mon.ResumeIdle() }
func (p *windowsPTYProcess) TouchActivity() { p.mon.Touch() }

func (p *windowsPTYProcess) Wait() (Result, error) {
	<-p.done
	return p.waitRes, p.waitErr
}

func (p *windowsPTYProcess) Terminate(grace time.Duration) error {
	if grace <= 0 {
		grace = DefaultGracePeriod
	}
	select {
	case p.termCh <- grace:
	default:
	}
	<-p.done
	return p.termErr
}
