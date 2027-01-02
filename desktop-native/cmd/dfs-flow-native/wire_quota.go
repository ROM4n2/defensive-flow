package main

import (
	"sync/atomic"
	"time"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/views"
	"github.com/ROM4n2/defensive-flow/internal/app"
)

const quotaFocusRefreshInterval = 60 * time.Second

// quotaRuntime 独立管理本地订阅额度的异步加载、防重入刷新与聚焦节流，
// 供 wire.go 以极少行数挂接，避免继续膨胀主接线文件。
type quotaRuntime struct {
	w           *runtimeWiring
	qs          *views.QuotaState
	seq         atomic.Uint64
	inFlight    atomic.Int32
	lastFocusNs atomic.Int64
}

func newQuotaRuntime(w *runtimeWiring, qs *views.QuotaState) *quotaRuntime {
	return &quotaRuntime{w: w, qs: qs}
}

// Actions 返回可挂接至侧栏胶囊与明细 Popover 的视图回调集合。
func (q *quotaRuntime) Actions() views.QuotaActions {
	return views.QuotaActions{
		OnRefreshQuotas: func(force bool) {
			q.RefreshAsync(force)
		},
		OnOpenQuotaSettings: func() {
			if q.w != nil {
				q.w.openSettingsAsync()
			}
		},
	}
}

// SyncSettings 同步设置项至 QuotaState，并在从隐藏切回显示或启用 CLI 探针时按需刷新。
func (q *quotaRuntime) SyncSettings(ws app.WorkbenchSettings) {
	if q == nil || q.qs == nil {
		return
	}
	wasHidden := q.qs.Hidden.Peek()
	wasCLI := q.qs.CLIProbeEnabled.Peek()
	q.qs.SyncSettings(ws)
	if !ws.HideSubscriptionQuotas && (wasHidden || ws.EnableCLIQuotaProbe != wasCLI) {
		q.RefreshAsync(ws.EnableCLIQuotaProbe && !wasCLI)
	}
}

// LoadInitialAsync 在应用启动后后台异步读取一次额度快照（默认不触发 agy CLI 探针）。
func (q *quotaRuntime) LoadInitialAsync() {
	if q == nil || q.qs == nil || q.qs.Hidden.Peek() {
		return
	}
	q.RefreshAsync(false)
}

// MaybeRefreshOnFocus 在窗口重新聚焦时按 60s 节流触发只读额度刷新。
func (q *quotaRuntime) MaybeRefreshOnFocus(now time.Time) {
	if q == nil || q.qs == nil || q.qs.Hidden.Peek() {
		return
	}
	ns := now.UnixNano()
	prev := q.lastFocusNs.Load()
	if prev > 0 && time.Duration(ns-prev) < quotaFocusRefreshInterval {
		return
	}
	if !q.lastFocusNs.CompareAndSwap(prev, ns) {
		return
	}
	q.RefreshAsync(false)
}

// RefreshAsync 防并发序号保护地异步读取本地订阅额度并投递回 UI 线程。
func (q *quotaRuntime) RefreshAsync(force bool) {
	if q == nil || q.w == nil || q.qs == nil || q.w.ctrl == nil || q.w.isClosed() {
		return
	}
	if q.qs.Hidden.Peek() {
		return
	}
	seq := q.seq.Add(1)
	includeCLI := q.qs.CLIProbeEnabled.Peek()
	q.inFlight.Add(1)
	q.w.post(func() {
		if q.inFlight.Load() > 0 {
			q.qs.Loading.Set(true)
			q.qs.Error.Set("")
		}
	})
	q.w.runAsync(func() {
		defer func() {
			if q.inFlight.Add(-1) <= 0 {
				q.w.post(func() {
					if q.inFlight.Load() <= 0 {
						q.qs.Loading.Set(false)
					}
				})
			}
		}()
		ov, err := q.w.ctrl.ReadLocalQuotas(app.ReadLocalQuotasRequest{
			ForceRefresh:    force,
			IncludeCLIProbe: includeCLI,
		})
		q.w.post(func() {
			if q.seq.Load() != seq {
				return
			}
			if err != nil {
				q.qs.Error.Set(err.Error())
				return
			}
			q.qs.Error.Set("")
			q.qs.Overview.Set(ov)
		})
	})
}
