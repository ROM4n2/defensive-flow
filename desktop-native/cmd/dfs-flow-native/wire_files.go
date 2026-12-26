package main

import (
	"maps"
	"strings"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/views"
	"github.com/ROM4n2/defensive-flow/internal/app"
)

func setLoadingDir(insp *views.InspectorState, dir string, loading bool) {
	prev := insp.LoadingDirs.Peek()
	next := make(map[string]bool, len(prev)+1)
	maps.Copy(next, prev)
	if loading {
		next[dir] = true
	} else {
		delete(next, dir)
	}
	insp.LoadingDirs.Set(next)
}

func (w *runtimeWiring) loadDirAsync(repo, dir string) {
	r := strings.TrimSpace(repo)
	if r == "" {
		return
	}
	insp := w.st.Inspector
	w.post(func() {
		if strings.EqualFold(w.activeRepo(), r) {
			setLoadingDir(insp, dir, true)
		}
	})
	w.runAsync(func() {
		defer w.post(func() { setLoadingDir(insp, dir, false) })
		res, err := w.ctrl.ListWorkspaceFiles(app.WorkspaceFilesRequest{Repo: r, Dir: dir, Shallow: true})
		w.post(func() {
			if !strings.EqualFold(w.activeRepo(), r) || err != nil {
				return
			}
			next := cloneDirMap(insp.DirCache.Peek())
			next[dir] = res.Entries
			insp.DirCache.Set(next)
		})
	})
}

func (w *runtimeWiring) searchFilesAsync(repo, query string) {
	r := strings.TrimSpace(repo)
	if r == "" || strings.TrimSpace(query) == "" {
		return
	}
	seq := w.searchSeq.Add(1)
	insp := w.st.Inspector
	w.post(func() {
		if w.searchSeq.Load() == seq {
			insp.SearchLoading.Set(true)
		}
	})
	w.runAsync(func() {
		defer w.post(func() {
			if w.searchSeq.Load() == seq {
				insp.SearchLoading.Set(false)
			}
		})
		res, err := w.ctrl.ListWorkspaceFiles(app.WorkspaceFilesRequest{Repo: r, Query: query})
		w.post(func() {
			if w.searchSeq.Load() != seq || !strings.EqualFold(w.activeRepo(), r) || err != nil {
				return
			}
			insp.SearchEntries.Set(res.Entries)
		})
	})
}

func (w *runtimeWiring) openFileAsync(repo, path string) {
	r := strings.TrimSpace(repo)
	if r == "" || strings.TrimSpace(path) == "" {
		return
	}
	insp := w.st.Inspector
	key := "repo:" + path
	w.post(func() {
		if insp.ActiveFileKey.Peek() == key {
			insp.FileError.Set("")
		}
	})
	w.runAsync(func() {
		f, err := w.ctrl.ReadWorkspaceFile(app.ReadFileRequest{Repo: r, Path: path})
		w.post(func() {
			if !strings.EqualFold(w.activeRepo(), r) {
				return
			}
			if err != nil {
				if insp.ActiveFileKey.Peek() == key {
					insp.FileError.Set(err.Error())
				}
				return
			}
			next := cloneFileMap(insp.FileCache.Peek())
			next[key] = f
			insp.FileCache.Set(next)
			if insp.ActiveFileKey.Peek() == key {
				insp.SyncMarkdownForKey(key)
			}
		})
	})
}

func (w *runtimeWiring) saveFileAsync(repo, path, content string) {
	r := strings.TrimSpace(repo)
	if r == "" || strings.TrimSpace(path) == "" {
		return
	}
	insp := w.st.Inspector
	w.post(func() { insp.SavingFile.Set(true) })
	w.runAsync(func() {
		defer w.post(func() { insp.SavingFile.Set(false) })
		f, err := w.ctrl.WriteWorkspaceFile(app.WriteFileRequest{Repo: r, Path: path, Content: content})
		w.post(func() {
			if !strings.EqualFold(w.activeRepo(), r) {
				return
			}
			if err != nil {
				return
			}
			key := f.Scope + ":" + f.Path
			next := cloneFileMap(insp.FileCache.Peek())
			next[key] = f
			insp.FileCache.Set(next)
			// 仅在保存期间用户未继续输入时清除脏标记，防止静默丢弃后续改动。
			if insp.ActiveFileKey.Peek() == key && insp.MdDraft.Peek() == f.Content {
				insp.MdDirty.Set(false)
			}
			w.st.StatusNotice.Set("已保存文件：" + path)
		})
	})
}

func (w *runtimeWiring) openRepoFileFromGraph(path string) {
	insp := w.st.Inspector
	repo := w.activeRepo()
	key := "repo:" + path
	if insp.MdDirty.Peek() && insp.ActiveFileKey.Peek() != key {
		insp.PendingCloseTab.Set("")
		insp.PendingFileSwitch.Set(key)
		insp.DirtyDialogOpen.Set(true)
		insp.SetTabID("files")
		insp.Collapsed.Set(false)
		return
	}
	tabs := insp.OpenTabs.Peek()
	exists := false
	for _, t := range tabs {
		if t.Scope+":"+t.Path == key {
			exists = true
			break
		}
	}
	if !exists {
		name := path
		if i := strings.LastIndexByte(path, '/'); i >= 0 && i+1 < len(path) {
			name = path[i+1:]
		}
		next := append(append([]views.OpenFileTab(nil), tabs...), views.OpenFileTab{Scope: "repo", Path: path, Name: name})
		insp.OpenTabs.Set(next)
	}
	insp.FileError.Set("")
	insp.ActiveFileKey.Set(key)
	insp.SyncMarkdownForKey(key)
	insp.SetTabID("files")
	insp.Collapsed.Set(false)
	if _, ok := insp.FileCache.Peek()[key]; !ok {
		w.openFileAsync(repo, path)
	}
}
