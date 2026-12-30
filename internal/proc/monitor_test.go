package proc

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

func TestProcessMonitorStartupBudget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const idle = 200 * time.Millisecond
		m := newProcessMonitor(t.Context(), idle, 5*time.Second, nil)
		defer m.Stop()
		// 模拟启动超过一整个空闲窗口，启动完成后仍应享有完整窗口。
		time.Sleep(2 * idle)
		synctest.Wait()
		if err := context.Cause(m.Context()); err != nil {
			t.Fatalf("启动期提前取消: %v", err)
		}
		m.startIdle()
		time.Sleep(idle - time.Millisecond)
		if err := context.Cause(m.Context()); err != nil {
			t.Fatalf("启动后窗口被缩短: %v", err)
		}
		m.Touch()
		time.Sleep(idle - time.Millisecond)
		if err := context.Cause(m.Context()); err != nil {
			t.Fatalf("活动后提前取消: %v", err)
		}
		time.Sleep(time.Millisecond)
		synctest.Wait()
		if err := context.Cause(m.Context()); !errors.Is(err, ErrIdle) {
			t.Fatalf("静默满一个窗口应触发空闲超时: %v", err)
		}
	})
}

func TestProcessMonitorCeilingIncludesStartup(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := newProcessMonitor(t.Context(), 200*time.Millisecond, time.Second, nil)
		defer m.Stop()
		time.Sleep(time.Second)
		synctest.Wait()
		if err := context.Cause(m.Context()); !errors.Is(err, ErrCeiling) {
			t.Fatalf("启动期绝对上限未生效: %v", err)
		}
	})
}

func TestProcessMonitorPauseAndResumeIdle(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const idle = 200 * time.Millisecond
		m := newProcessMonitor(t.Context(), idle, 2*time.Second, nil)
		defer m.Stop()
		m.startIdle()

		time.Sleep(100 * time.Millisecond)
		m.PauseIdle()
		// 暂停期间静默超过 2 倍空闲窗口，不应触发 ErrIdle。
		time.Sleep(500 * time.Millisecond)
		synctest.Wait()
		if err := context.Cause(m.Context()); err != nil {
			t.Fatalf("暂停空闲检测期间误触发超时: %v", err)
		}
		m.ResumeIdle()
		// 恢复后应重新起算完整空闲窗口。
		time.Sleep(idle - time.Millisecond)
		synctest.Wait()
		if err := context.Cause(m.Context()); err != nil {
			t.Fatalf("恢复空闲检测后窗口被缩短: %v", err)
		}
		time.Sleep(time.Millisecond)
		synctest.Wait()
		if err := context.Cause(m.Context()); !errors.Is(err, ErrIdle) {
			t.Fatalf("恢复后静默满窗口应触发 ErrIdle，得到: %v", err)
		}
	})
}
