package main

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/internal/app"
)

type sessionSearchRuntime struct {
	seq    atomic.Uint64
	mu     sync.Mutex
	cancel context.CancelFunc
}

func (w *runtimeWiring) cancelSessionSearch() {
	w.sessionSearchRT.seq.Add(1)
	w.sessionSearchRT.mu.Lock()
	cancel := w.sessionSearchRT.cancel
	w.sessionSearchRT.cancel = nil
	w.sessionSearchRT.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (w *runtimeWiring) openSessionSearch() {
	nav := w.st.Nav
	if nav == nil {
		return
	}
	nav.SessionSearchError.Set("")
	nav.SessionSearchSelected.Set(0)
	if q := strings.TrimSpace(nav.SessionSearchQuery.Peek()); q != "" {
		w.searchSessionsAsync(q, nav.SessionSearchRepoOnly.Peek())
	}
}

func (w *runtimeWiring) searchSessionsAsync(query string, repoOnly bool) {
	nav := w.st.Nav
	if nav == nil || w.ctrl == nil {
		return
	}
	trimmed := strings.TrimSpace(query)
	w.cancelSessionSearch()
	seq := w.sessionSearchRT.seq.Load()
	if trimmed == "" {
		w.post(func() {
			if w.sessionSearchRT.seq.Load() != seq {
				return
			}
			nav.SessionSearchBusy.Set(false)
			nav.SessionSearchError.Set("")
			nav.SessionSearchHits.Set(nil)
			nav.SessionSearchScanned.Set(0)
		})
		return
	}
	repoFilter := ""
	if repoOnly {
		repoFilter = w.activeRepo()
	}
	ctx, cancel := context.WithCancel(context.Background())
	w.sessionSearchRT.mu.Lock()
	w.sessionSearchRT.cancel = cancel
	w.sessionSearchRT.mu.Unlock()

	w.post(func() {
		if w.sessionSearchRT.seq.Load() != seq {
			return
		}
		nav.SessionSearchBusy.Set(true)
		nav.SessionSearchError.Set("")
	})
	w.runAsync(func() {
		defer cancel()
		res, err := w.ctrl.SearchSessions(ctx, app.SearchSessionsRequest{
			Query:              trimmed,
			RepoFilter:         repoFilter,
			IncludeTributaries: true,
			Limit:              50,
		})
		w.post(func() {
			if w.sessionSearchRT.seq.Load() != seq {
				return
			}
			nav.SessionSearchBusy.Set(false)
			if err != nil {
				if errors.Is(err, context.Canceled) {
					return
				}
				nav.SessionSearchError.Set(err.Error())
				return
			}
			nav.SessionSearchHits.Set(res.Hits)
			nav.SessionSearchScanned.Set(res.TotalSessionsScanned)
			nav.SessionSearchSelected.Set(0)
		})
	})
}

func (w *runtimeWiring) jumpToSearchHit(hit app.SessionSearchHit) {
	if hit.SessionID == "" {
		return
	}
	lane := hit.LaneID
	if lane == "" {
		lane = "main"
	}
	query := ""
	if w.st.Nav != nil {
		query = strings.TrimSpace(w.st.Nav.SessionSearchQuery.Peek())
		w.st.Nav.SessionSearchOpen.Set(false)
	}
	w.navigateToEntry(controller.NavEntry{SessionID: hit.SessionID, LaneID: lane})
	if query != "" && w.st.ChatFlow != nil {
		w.st.ChatFlow.ChatSearchQuery.Set(query)
		w.st.ChatFlow.ChatSearchMatchIdx.Set(0)
		w.st.ChatFlow.ChatSearchOpen.Set(true)
	}
}
