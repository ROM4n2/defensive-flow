package main

import (
	"context"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/app"
)

func cloneExternalSessionCache(in map[string][]app.ExternalSessionItem) map[string][]app.ExternalSessionItem {
	out := make(map[string][]app.ExternalSessionItem, len(in)+1)
	for k, v := range in {
		out[k] = append([]app.ExternalSessionItem(nil), v...)
	}
	return out
}

func deleteExternalSessionCacheEntry(cache map[string][]app.ExternalSessionItem, repo string) {
	for k := range cache {
		if strings.EqualFold(k, repo) {
			delete(cache, k)
		}
	}
}

// storeSidebarExternalSessions 将一次外部会话扫描结果写入侧栏缓存（扫描失败或无结果时清空该仓库条目）。
func (w *runtimeWiring) storeSidebarExternalSessions(repo string, items []app.ExternalSessionItem, err error) {
	if w.st == nil || w.st.SidebarExternalSessions == nil {
		return
	}
	repo = strings.TrimSpace(repo)
	if repo == "" {
		return
	}
	next := cloneExternalSessionCache(w.st.SidebarExternalSessions.Peek())
	if err != nil || len(items) == 0 {
		deleteExternalSessionCacheEntry(next, repo)
	} else {
		key := repo
		for k := range next {
			if strings.EqualFold(k, repo) {
				key = k
				break
			}
		}
		next[key] = append([]app.ExternalSessionItem(nil), items...)
	}
	w.st.SidebarExternalSessions.Set(next)
}

// dropSidebarExternalSessions 在项目被移出时清理该仓库的侧栏外部会话缓存。
func (w *runtimeWiring) dropSidebarExternalSessions(repo string) {
	if w.st == nil || w.st.SidebarExternalSessions == nil {
		return
	}
	cur := w.st.SidebarExternalSessions.Peek()
	if len(cur) == 0 {
		return
	}
	next := cloneExternalSessionCache(cur)
	deleteExternalSessionCacheEntry(next, repo)
	if len(next) == len(cur) {
		return
	}
	w.st.SidebarExternalSessions.Set(next)
}

// hasProjectRepo 判断仓库是否仍处于活动项目列表中。
func (w *runtimeWiring) hasProjectRepo(repo string) bool {
	if w.st == nil {
		return false
	}
	for _, g := range w.st.Projects.Peek() {
		if strings.EqualFold(strings.TrimSpace(g.Repo), repo) {
			return true
		}
	}
	return false
}

// syncSidebarExternalSessions 根据设置开关同步侧栏外部会话缓存：开启则逐项目扫描，关闭则清空。
func (w *runtimeWiring) syncSidebarExternalSessions() {
	if w.st == nil || w.st.Admin == nil || w.st.Admin.SettingsSidebarExternal == nil || w.st.SidebarExternalSessions == nil {
		return
	}
	if !w.st.Admin.SettingsSidebarExternal.Peek() {
		if len(w.st.SidebarExternalSessions.Peek()) > 0 {
			w.st.SidebarExternalSessions.Set(map[string][]app.ExternalSessionItem{})
		}
		return
	}
	if w.ctrl == nil {
		return
	}
	for _, g := range w.st.Projects.Peek() {
		w.loadSidebarExternalSessionsAsync(g.Repo)
	}
}

// loadSidebarExternalSessionsAsync 只读扫描单个仓库的外部 CLI 会话并写入侧栏缓存。
func (w *runtimeWiring) loadSidebarExternalSessionsAsync(repo string) {
	repo = strings.TrimSpace(repo)
	if repo == "" || w.ctrl == nil || w.st == nil || w.st.Admin == nil || w.st.Admin.SettingsSidebarExternal == nil {
		return
	}
	if !w.st.Admin.SettingsSidebarExternal.Peek() {
		return
	}
	w.runAsync(func() {
		res, err := w.ctrl.ListExternalSessions(context.Background(), app.ListExternalSessionsRequest{Repo: repo})
		w.post(func() {
			if w.st == nil || w.st.Admin == nil || w.st.Admin.SettingsSidebarExternal == nil {
				return
			}
			if !w.st.Admin.SettingsSidebarExternal.Peek() || !w.hasProjectRepo(repo) {
				return
			}
			w.storeSidebarExternalSessions(repo, res.Sessions, err)
		})
	})
}
