// 裁剪移植自 github.com/gastownhall/gascity/internal/execgrace/execgrace.go
// 上游许可：MIT License (Copyright (c) 2026 Gas City Contributors)
// 上游提交：a73abd94c5c9d4eb216453fd69f4f2484d45903e
// 完整许可证全文见本目录 NOTICE。

package proc

import (
	"context"
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"time"
)

// ErrIdle 表示命令在空闲超时窗口内未产生任何输出。可通过 context.Cause 获取。
var ErrIdle = errors.New("command produced no output within the idle timeout")

// ErrCeiling 表示命令超出绝对运行时上限。可通过 context.Cause 获取。
var ErrCeiling = errors.New("command exceeded the maximum runtime ceiling")

// ErrHumanWaitTimeout 表示交互终端等待人工介入超出有界超时。可通过 context.Cause 获取。
var ErrHumanWaitTimeout = errors.New("interactive command exceeded human wait timeout")

// Clock 是 Monitor 读取时间的时钟接口；nil 默认使用真实时钟。
type Clock interface {
	Now() time.Time
	AfterFunc(d time.Duration, f func()) Timer
}

// Timer 抽象 time.Timer 的最小接口。
type Timer interface {
	Stop() bool
	Reset(d time.Duration) bool
}

type realClock struct{}

func (realClock) Now() time.Time                            { return time.Now() }
func (realClock) AfterFunc(d time.Duration, f func()) Timer { return time.AfterFunc(d, f) }

// Monitor 基于输出活跃度与绝对上限派生受监控的上下文。
type Monitor struct {
	ctx    context.Context
	cancel context.CancelCauseFunc

	clock Clock
	idle  time.Duration
	last       atomic.Int64 // 最近一次输出（或启动）的 UnixNano
	idlePaused atomic.Bool

	mu        sync.Mutex
	idleTimer Timer
	ceilTimer Timer
	stopped   bool
}

// NewMonitor 基于 parent 创建 Monitor。
// idle > 0 启用无输出空闲取消（ErrIdle）；ceiling > 0 启用绝对上限取消（ErrCeiling）。
func NewMonitor(parent context.Context, idle, ceiling time.Duration) *Monitor {
	return NewMonitorWithClock(parent, idle, ceiling, nil)
}

// NewMonitorWithClock 创建使用自定义时钟的 Monitor（clk == nil 使用真实时钟）。
func NewMonitorWithClock(parent context.Context, idle, ceiling time.Duration, clk Clock) *Monitor {
	m := newProcessMonitor(parent, idle, ceiling, clk)
	m.startIdle()
	return m
}

// 启动阶段只计算绝对上限。进程成功启动后才可能输出或接收活动通知。
func newProcessMonitor(parent context.Context, idle, ceiling time.Duration, clk Clock) *Monitor {
	if clk == nil {
		clk = realClock{}
	}
	m := &Monitor{clock: clk, idle: idle}
	if idle <= 0 && ceiling <= 0 {
		m.ctx = parent
		return m
	}
	m.ctx, m.cancel = context.WithCancelCause(parent)
	if ceiling > 0 {
		m.ceilTimer = clk.AfterFunc(ceiling, func() { m.cancel(ErrCeiling) })
	}
	return m
}

// startIdle 在监控器交付调用方前调用一次。
func (m *Monitor) startIdle() {
	if m.idle <= 0 {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Touch()
	m.idleTimer = m.clock.AfterFunc(m.idle, m.checkIdle)
}

// Context 返回受监控上下文；未启用任何维度时原样返回 parent。
func (m *Monitor) Context() context.Context { return m.ctx }

// Enabled 报告 Monitor 是否至少启用了一个超时维度。
func (m *Monitor) Enabled() bool { return m.cancel != nil }

// Touch 刷新空闲超时基准时间；未启用空闲检测或已暂停时为空操作。
func (m *Monitor) Touch() {
	if m.cancel == nil || m.idle <= 0 || m.idlePaused.Load() {
		return
	}
	m.last.Store(m.clock.Now().UnixNano())
}

// PauseIdle 在等待人工输入或人工接管期间暂停空闲卡死检测，避免将等待人工误判为无响应。
// 绝对运行上限（CeilingTimeout）与上层 ctx 取消仍保持生效。
func (m *Monitor) PauseIdle() {
	if m.cancel == nil || m.idle <= 0 {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.stopped || m.idlePaused.Load() {
		return
	}
	m.idlePaused.Store(true)
	if m.idleTimer != nil {
		m.idleTimer.Stop()
	}
}

// ResumeIdle 在人工明确交回控制权后恢复空闲卡死检测，并从当前时刻重新起算。
func (m *Monitor) ResumeIdle() {
	if m.cancel == nil || m.idle <= 0 {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.stopped || !m.idlePaused.Load() {
		return
	}
	m.idlePaused.Store(false)
	m.last.Store(m.clock.Now().UnixNano())
	if m.idleTimer != nil {
		m.idleTimer.Reset(m.idle)
	} else {
		m.idleTimer = m.clock.AfterFunc(m.idle, m.checkIdle)
	}
}

// Writer 包装 inner，每次写入都会刷新空闲计时器。
func (m *Monitor) Writer(inner io.Writer) io.Writer {
	if m.cancel == nil || m.idle <= 0 {
		return inner
	}
	return &activityWriter{m: m, inner: inner}
}

// Stop 释放 Monitor 持有的计时器；多次调用安全。
func (m *Monitor) Stop() {
	if m.cancel == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.stopped {
		return
	}
	m.stopped = true
	if m.idleTimer != nil {
		m.idleTimer.Stop()
	}
	if m.ceilTimer != nil {
		m.ceilTimer.Stop()
	}
	m.cancel(context.Canceled)
}

func (m *Monitor) checkIdle() {
	m.mu.Lock()
	if m.stopped || m.idlePaused.Load() || m.idleTimer == nil {
		m.mu.Unlock()
		return
	}
	m.mu.Unlock()
	since := m.clock.Now().Sub(time.Unix(0, m.last.Load()))
	if since >= m.idle {
		m.mu.Lock()
		paused := m.idlePaused.Load() || m.stopped
		m.mu.Unlock()
		if paused {
			return
		}
		m.cancel(ErrIdle)
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.stopped || m.idlePaused.Load() || m.idleTimer == nil {
		return
	}
	m.idleTimer.Reset(m.idle - since)
}

type activityWriter struct {
	m     *Monitor
	inner io.Writer
}

func (w *activityWriter) Write(p []byte) (int, error) {
	w.m.Touch()
	return w.inner.Write(p)
}
