package main

import (
	"sync/atomic"
	"time"
)

type closeGuard struct {
	allowClose        atomic.Bool
	closingDialogOpen atomic.Bool
	confirming        atomic.Bool

	hasActive      func() bool
	openConfirm    func()
	cancelAndClose func(timeout time.Duration) bool
	closeResources func()
	quit           func()
}

func (g *closeGuard) handleCloseRequest(preventDefault func()) bool {
	if g.allowClose.Load() || g.hasActive == nil || !g.hasActive() {
		return true
	}
	if preventDefault != nil {
		preventDefault()
	}
	if g.confirming.Load() {
		return false
	}
	if !g.closingDialogOpen.CompareAndSwap(false, true) {
		return false
	}
	if g.openConfirm != nil {
		g.openConfirm()
	}
	return false
}

func (g *closeGuard) cancelWait() {
	if g.confirming.Load() {
		return
	}
	g.closingDialogOpen.Store(false)
}

func (g *closeGuard) confirmAbortAndClose(timeout time.Duration) {
	if !g.confirming.CompareAndSwap(false, true) {
		return
	}
	if g.cancelAndClose != nil {
		g.cancelAndClose(timeout)
	}
	if g.closeResources != nil {
		g.closeResources()
	}
	g.allowClose.Store(true)
	g.closingDialogOpen.Store(false)
	if g.quit != nil {
		g.quit()
	}
}
