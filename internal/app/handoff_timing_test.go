package app

import (
	"strings"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/executor"
)

func TestHandoffTimingBoundaries(t *testing.T) {
	runParallel(t)
	start := time.Now()
	m := handoffTiming{started: start}
	m.observe(start, executor.StreamEvent{Kind: executor.StreamLifecycle, Title: "thread.started"})
	m.observe(start, executor.StreamEvent{Kind: executor.StreamTextDelta, Detail: " "})
	if !m.ready.IsZero() || !m.first.IsZero() {
		t.Fatal("元数据或空白被计为就绪或首输出")
	}
	m.observe(start.Add(time.Second), executor.StreamEvent{Kind: executor.StreamLifecycle, Title: "turn.started"})
	m.retryStart = start.Add(2 * time.Second)
	if m.retryDuration() != nil {
		t.Fatal("缺少结束信号时实际退避应未知")
	}
	m.retryEnd = start.Add(5 * time.Second)
	for _, d := range []time.Duration{7, 8} {
		m.observe(start.Add(d*time.Second), executor.StreamEvent{Kind: executor.StreamTextDelta, Detail: "ok"})
	}
	if m.first.Sub(m.ready) != 6*time.Second || m.retryDuration() == nil || *m.retryDuration() != 3*time.Second || m.responseWait() == nil || *m.responseWait() != 3*time.Second {
		t.Fatalf("首输出或退避重复计时 %+v", m)
	}
}

type handoffTiming struct {
	started, ready, first, retryStart, retryEnd time.Time
}

func (m *handoffTiming) observe(at time.Time, e executor.StreamEvent) {
	if e.Kind == executor.StreamLifecycle && e.Title == "turn.started" && m.ready.IsZero() {
		m.ready = at
	}
	if e.Kind == executor.StreamTextDelta && strings.TrimSpace(e.Detail) != "" && m.first.IsZero() {
		m.first = at
	}
}

func elapsedBetween(start, end time.Time) *time.Duration {
	if start.IsZero() || end.IsZero() || end.Before(start) {
		return nil
	}
	d := end.Sub(start)
	return &d
}

func timingText(d *time.Duration) string {
	if d == nil {
		return "未知"
	}
	return d.String()
}

func (m handoffTiming) retryDuration() *time.Duration {
	return elapsedBetween(m.retryStart, m.retryEnd)
}

// 退避信号不完整时，只能报告就绪至首输出的总等待。
func (m handoffTiming) responseWait() *time.Duration {
	total := elapsedBetween(m.ready, m.first)
	if total == nil || (m.retryStart.IsZero() && m.retryEnd.IsZero()) {
		return total
	}
	retry := m.retryDuration()
	if retry == nil || m.retryStart.Before(m.ready) || m.retryEnd.After(m.first) {
		return nil
	}
	wait := *total - *retry
	return &wait
}
