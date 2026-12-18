//go:build !windows

// 裁剪移植自 github.com/gastownhall/gascity/internal/processgroup/processgroup_unix.go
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
)

const defaultPollPeriod = 25 * time.Millisecond

type ownedProcess struct {
	pgid int
}

func startOwned(cmd *exec.Cmd) (*ownedProcess, error) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	pgid := cmd.Process.Pid
	if cmd.SysProcAttr.Pgid != 0 {
		pgid = cmd.SysProcAttr.Pgid
	}
	return &ownedProcess{pgid: pgid}, nil
}

func (o *ownedProcess) unsafeGroup() bool {
	return o.pgid <= 1 || o.pgid == syscall.Getpgrp()
}

func (o *ownedProcess) groupAlive() bool {
	if o.unsafeGroup() {
		return false
	}
	err := syscall.Kill(-o.pgid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

func (o *ownedProcess) release(grace time.Duration) error {
	if !o.groupAlive() {
		return nil
	}
	_ = syscall.Kill(-o.pgid, syscall.SIGKILL)
	deadline := time.Now().Add(confirmTimeout(grace))
	for time.Now().Before(deadline) {
		if !o.groupAlive() {
			return nil
		}
		time.Sleep(defaultPollPeriod)
	}
	return nil
}

func (o *ownedProcess) terminate(cmd *exec.Cmd, waitCh <-chan error, grace time.Duration) (error, bool, error) {
	var waitErr error
	reaped := false

	if !o.unsafeGroup() {
		if err := syscall.Kill(-o.pgid, syscall.SIGTERM); err != nil && !errors.Is(err, syscall.ESRCH) {
			_ = cmd.Process.Kill()
		}
	}

	timer := time.NewTimer(grace)
	defer timer.Stop()
	select {
	case waitErr = <-waitCh:
		reaped = true
		if o.waitGroupGone(timer.C) {
			return waitErr, true, nil
		}
	case <-timer.C:
	}

	var termErr error
	if !o.unsafeGroup() {
		if err := syscall.Kill(-o.pgid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
			termErr = fmt.Errorf("proc: kill process group %d: %w", o.pgid, err)
			if kerr := cmd.Process.Kill(); kerr != nil && !errors.Is(kerr, os.ErrProcessDone) {
				termErr = errors.Join(termErr, kerr)
			}
		}
	} else if err := cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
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
		reapErr := fmt.Errorf("proc: process group %d not reaped %s after SIGKILL", o.pgid, defaultReapGrace)
		return nil, false, errors.Join(termErr, reapErr)
	}
}

func (o *ownedProcess) waitGroupGone(expired <-chan time.Time) bool {
	ticker := time.NewTicker(defaultPollPeriod)
	defer ticker.Stop()
	for {
		if !o.groupAlive() {
			return true
		}
		select {
		case <-expired:
			return false
		case <-ticker.C:
		}
	}
}

func confirmTimeout(requested time.Duration) time.Duration {
	const minConfirm = 2 * time.Second
	if requested > minConfirm {
		return requested
	}
	return minConfirm
}
