//go:build windows

// 裁剪移植自 github.com/gastownhall/gascity/internal/processgroup/processgroup_windows.go
// 上游许可：MIT License (Copyright (c) 2026 Gas City Contributors)
// 上游提交：a73abd94c5c9d4eb216453fd69f4f2484d45903e
// 完整许可证全文见本目录 NOTICE。

package proc

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	ctrlBreakEvent    = 1
	defaultPollPeriod = 25 * time.Millisecond
)

var procNtResumeProcess = windows.NewLazySystemDLL("ntdll.dll").NewProc("NtResumeProcess")

type jobBasicAccountingInformation struct {
	TotalUserTime             int64
	TotalKernelTime           int64
	ThisPeriodTotalUserTime   int64
	ThisPeriodTotalKernelTime int64
	TotalPageFaultCount       uint32
	TotalProcesses            uint32
	ActiveProcesses           uint32
	TotalTerminatedProcesses  uint32
}

type ownedProcess struct {
	job    windows.Handle
	leader windows.Handle
	pgid   int
	closed bool
}

// startOwned 将子进程以挂起态启动在独立控制台进程组中，在执行首条指令前加入
// Job Object（KillOnClose），然后恢复线程执行，杜绝派生的孙进程逃逸。
func startOwned(cmd *exec.Cmd) (*ownedProcess, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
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
		return nil, fmt.Errorf("proc: configure job object: %w", err)
	}

	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.HideWindow = true
	cmd.SysProcAttr.CreationFlags |= syscall.CREATE_NEW_PROCESS_GROUP | windows.CREATE_SUSPENDED | windows.CREATE_NO_WINDOW

	if err := cmd.Start(); err != nil {
		_ = windows.CloseHandle(job)
		return nil, err
	}

	var leader windows.Handle
	abandon := func(cause error) (*ownedProcess, error) {
		_ = windows.TerminateJobObject(job, 1)
		if killErr := cmd.Process.Kill(); killErr != nil && !errors.Is(killErr, os.ErrProcessDone) {
			cause = errors.Join(cause, killErr)
		}
		if leader != 0 {
			_ = windows.CloseHandle(leader)
		}
		_ = windows.CloseHandle(job)
		_ = cmd.Wait()
		return nil, cause
	}

	var assignErr, pinErr, resumeErr error
	var resumedByHandle bool
	if err := cmd.Process.WithHandle(func(handle uintptr) {
		assignErr = windows.AssignProcessToJobObject(job, windows.Handle(handle))
		if assignErr == nil {
			pinErr = windows.DuplicateHandle(
				windows.CurrentProcess(),
				windows.Handle(handle),
				windows.CurrentProcess(),
				&leader,
				windows.SYNCHRONIZE,
				false,
				0,
			)
		}
		if assignErr == nil && pinErr == nil {
			resumeErr = resumeProcessByHandle(windows.Handle(handle))
			resumedByHandle = resumeErr == nil
		}
	}); err != nil {
		return abandon(fmt.Errorf("proc: access process handle for pid %d: %w", cmd.Process.Pid, err))
	}
	if assignErr != nil {
		return abandon(fmt.Errorf("proc: assign pid %d to job object: %w", cmd.Process.Pid, assignErr))
	}
	if pinErr != nil {
		return abandon(fmt.Errorf("proc: hold pid %d: %w", cmd.Process.Pid, pinErr))
	}
	if !resumedByHandle {
		if err := resumeProcessThreads(uint32(cmd.Process.Pid)); err != nil {
			return abandon(fmt.Errorf("proc: resume pid %d: %w (nt: %v)", cmd.Process.Pid, err, resumeErr))
		}
	}
	return &ownedProcess{
		job:    job,
		leader: leader,
		pgid:   cmd.Process.Pid,
	}, nil
}

func (o *ownedProcess) activeProcesses() (uint32, error) {
	var info jobBasicAccountingInformation
	if err := windows.QueryInformationJobObject(
		o.job,
		windows.JobObjectBasicAccountingInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
		nil,
	); err != nil {
		return 0, err
	}
	return info.ActiveProcesses, nil
}

func (o *ownedProcess) waitTreeExit(timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		active, err := o.activeProcesses()
		if err != nil {
			return fmt.Errorf("proc: reading job object process count: %w", err)
		}
		if active == 0 {
			return nil
		}
		if !time.Now().Before(deadline) {
			return fmt.Errorf("proc: %d process(es) in owned tree did not exit within %s", active, timeout)
		}
		time.Sleep(defaultPollPeriod)
	}
}

func (o *ownedProcess) closeHandles() error {
	if o.closed {
		return nil
	}
	o.closed = true
	err := windows.CloseHandle(o.job)
	if o.leader != 0 {
		if lerr := windows.CloseHandle(o.leader); err == nil {
			err = lerr
		}
	}
	return err
}

func (o *ownedProcess) release(grace time.Duration) error {
	defer o.closeHandles()
	active, err := o.activeProcesses()
	if err == nil && active == 0 {
		return nil
	}
	_ = windows.TerminateJobObject(o.job, 1)
	return o.waitTreeExit(confirmTimeout(grace))
}

func (o *ownedProcess) terminate(cmd *exec.Cmd, waitCh <-chan error, grace time.Duration) (error, bool, error) {
	defer o.closeHandles()

	var waitErr error
	reaped := false

	// 尝试向子进程控制台组发送 CTRL_BREAK_EVENT；无控制台/无效句柄时立即降级到 TerminateJobObject，
	// 严禁向自身进程组发送控制事件。
	if err := requestConsoleStop(o.pgid); err == nil {
		timer := time.NewTimer(grace)
		defer timer.Stop()
		select {
		case waitErr = <-waitCh:
			reaped = true
			if active, aerr := o.activeProcesses(); aerr == nil && active == 0 {
				return waitErr, true, nil
			}
		case <-timer.C:
		}
	}

	var termErr error
	if err := windows.TerminateJobObject(o.job, 1); err != nil {
		termErr = fmt.Errorf("proc: terminate owned tree of pid %d: %w", cmd.Process.Pid, err)
	}
	if err := o.waitTreeExit(confirmTimeout(grace)); err != nil && termErr == nil {
		termErr = err
	}

	if reaped {
		return waitErr, true, termErr
	}
	reap := time.NewTimer(defaultReapGrace)
	defer reap.Stop()
	select {
	case waitErr = <-waitCh:
		return waitErr, true, termErr
	case <-reap.C:
		reapErr := fmt.Errorf("proc: leader pid %d not reaped %s after tree exit", cmd.Process.Pid, defaultReapGrace)
		return nil, false, errors.Join(termErr, reapErr)
	}
}

func requestConsoleStop(pgid int) error {
	if pgid <= 0 {
		return fmt.Errorf("proc: refusing to signal process group %d", pgid)
	}
	if pgid == os.Getpid() {
		return fmt.Errorf("proc: refusing to signal own process group %d", pgid)
	}
	return windows.GenerateConsoleCtrlEvent(ctrlBreakEvent, uint32(pgid))
}

func confirmTimeout(requested time.Duration) time.Duration {
	const minConfirm = 2 * time.Second
	if requested > minConfirm {
		return requested
	}
	return minConfirm
}

func resumeProcessByHandle(handle windows.Handle) error {
	if err := procNtResumeProcess.Find(); err != nil {
		return err
	}
	r1, _, _ := procNtResumeProcess.Call(uintptr(handle))
	if r1 != 0 {
		return fmt.Errorf("NtResumeProcess returned NTSTATUS 0x%x", r1)
	}
	return nil
}

func resumeProcessThreads(processID uint32) error {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(snapshot) //nolint:errcheck

	entry := windows.ThreadEntry32{Size: uint32(unsafe.Sizeof(windows.ThreadEntry32{}))}
	if err := windows.Thread32First(snapshot, &entry); err != nil {
		return err
	}
	resumed := 0
	for {
		if entry.OwnerProcessID == processID {
			thread, err := windows.OpenThread(windows.THREAD_SUSPEND_RESUME, false, entry.ThreadID)
			if err != nil {
				return err
			}
			_, resumeErr := windows.ResumeThread(thread)
			closeErr := windows.CloseHandle(thread)
			if resumeErr != nil {
				return resumeErr
			}
			if closeErr != nil {
				return closeErr
			}
			resumed++
		}
		entry.Size = uint32(unsafe.Sizeof(windows.ThreadEntry32{}))
		if err := windows.Thread32Next(snapshot, &entry); err != nil {
			if errors.Is(err, windows.ERROR_NO_MORE_FILES) {
				break
			}
			return err
		}
	}
	if resumed == 0 {
		return errors.New("proc: process has no resumable thread")
	}
	return nil
}
