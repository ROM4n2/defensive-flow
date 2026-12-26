package views

import (
	"encoding/base64"
	"fmt"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/app"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func (sh *WorkbenchShell) renderFilesTab() {
	insp := sh.state.Inspector

	ui.Row().Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		// 左侧文件树（懒加载目录 + 搜索过滤）。
		ui.Column().Style(
			s.Width(190), s.Height(s.Fill), s.NoShrink(true),
			s.BorderWidth(0, 1, 0, 0), s.BorderColor(s.Palette.Border),
		).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Padding(6)).Children(func() {
				ui.TextInput(insp.FileQuery).
					Placeholder("搜索文件名…").
					Label("搜索文件").
					OnChange(func() {
						q := strings.TrimSpace(insp.FileQuery.Peek())
						if q != "" && sh.actions.OnSearchFiles != nil {
							sh.actions.OnSearchFiles(activeInspectorRepo(sh.state), q)
						}
					}).Style(s.Width(s.Fill))
			})
			ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
				ui.Dynamic(func() {
					sh.renderFileTree()
				})
			})
		})

		// 右侧多标签预览/编辑区。
		ui.Column().Style(s.Grow(1), s.Height(s.Fill)).Children(func() {
			ui.Dynamic(func() {
				tabs := insp.OpenTabs.Get()
				if len(tabs) == 0 {
					return
				}
				activeKey := insp.ActiveFileKey.Get()
				ui.Row().Style(
					s.Width(s.Fill), s.Padding(4, 6), s.Gap(4), s.Overflow(s.ScrollX),
					s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border),
				).Children(func() {
					for _, t := range tabs {
						tab := t
						key := tab.Scope + ":" + tab.Path
						bg := s.Palette.Background
						if activeKey == key {
							bg = jadeBgSoft
						}
						ui.Row().Style(s.Gap(2), s.Padding(2, 6), s.Radius(4), s.Background(bg), s.Align(s.Center), s.NoShrink(true)).Children(func() {
							ui.Button(tab.Name).
								Label("标签:"+tab.Name).
								OnClick(func() { sh.requestSwitchFileTab(key) }).
								Style(s.Padding(1, 4), s.FontSize(11))
							ui.Button("×").
								Label("关闭文件:"+tab.Name).
								OnClick(func() { sh.requestCloseFileTab(key) }).
								Style(s.Padding(0, 4), s.FontSize(10))
						})
					}
				})
			})

			ui.DynamicOn(func() fileViewerKey {
				errMsg := insp.FileError.Get()
				if errMsg != "" {
					return fileViewerKey{errMsg: errMsg}
				}
				activeKey := insp.ActiveFileKey.Get()
				f, ok := insp.FileCache.Get()[activeKey]
				if !ok {
					return fileViewerKey{activeKey: activeKey}
				}
				ro := f.Scope != "repo" || f.Truncated
				mdMode := 0
				if f.Kind == "markdown" && !ro {
					mdMode = insp.MdMode.Get()
				}
				return fileViewerKey{
					activeKey: activeKey,
					loaded:    true,
					kind:      f.Kind,
					binary:    f.Binary,
					readOnly:  ro,
					mdMode:    mdMode,
					nonMdSize: nonMarkdownSig(f),
				}
			}, func(vk fileViewerKey) {
				sh.renderFileViewer(vk)
			})
		})
	})

	sh.renderDirtyFileDialog()
}

func (sh *WorkbenchShell) renderFileTree() {
	insp := sh.state.Inspector
	q := strings.TrimSpace(insp.FileQuery.Get())
	if q != "" {
		if insp.SearchLoading.Get() {
			ui.Text("搜索中…").Style(s.Padding(8), s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			return
		}
		entries := insp.SearchEntries.Get()
		if len(entries) == 0 {
			ui.Text("无匹配文件").Style(s.Padding(8), s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			return
		}
		sh.renderTreeEntries(entries, 0, true)
		return
	}
	sh.renderLazyDir("", 0)
}

func (sh *WorkbenchShell) renderLazyDir(dirPath string, depth int) {
	insp := sh.state.Inspector
	items := insp.DirCache.Get()[dirPath]
	if insp.LoadingDirs.Get()[dirPath] && len(items) == 0 {
		ui.Text("加载中…").Style(s.Padding(4, 8), s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		return
	}
	sh.renderTreeEntries(items, depth, false)
}

func (sh *WorkbenchShell) renderTreeEntries(entries []app.WorkspaceFileEntry, depth int, flat bool) {
	insp := sh.state.Inspector
	expanded := insp.ExpandedDirs.Get()
	activeKey := insp.ActiveFileKey.Get()
	for _, entry := range entries {
		e := entry
		padLeft := float32(6 + depth*10)
		if e.IsDir {
			if flat {
				continue
			}
			isOpen := expanded[e.Path]
			prefix := "▸ "
			if isOpen {
				prefix = "▾ "
			}
			ui.Button(prefix+e.Name).
				Label("目录:"+e.Path).
				OnClick(func() {
					next := cloneBoolMap(insp.ExpandedDirs.Peek())
					nextOpen := !next[e.Path]
					next[e.Path] = nextOpen
					insp.ExpandedDirs.Set(next)
					if nextOpen {
						if _, ok := insp.DirCache.Peek()[e.Path]; !ok && sh.actions.OnLoadDir != nil {
							sh.actions.OnLoadDir(activeInspectorRepo(sh.state), e.Path)
						}
					}
				}).Style(s.Width(s.Fill), s.Padding(2, 6, 2, padLeft), s.FontSize(11))
			if isOpen {
				sh.renderLazyDir(e.Path, depth+1)
			}
			continue
		}
		key := "repo:" + e.Path
		bg := s.Palette.Surface
		if activeKey == key {
			bg = jadeBgSoft
		}
		ui.Button(e.Name).
			Label("文件:"+e.Path).
			OnClick(func() {
				if insp.MdDirty.Peek() && insp.ActiveFileKey.Peek() != key {
					insp.PendingCloseTab.Set("")
					insp.PendingFileSwitch.Set(key)
					insp.DirtyDialogOpen.Set(true)
					return
				}
				sh.openFileByPath(e.Path, e.Name)
			}).Style(s.Width(s.Fill), s.Padding(2, 6, 2, padLeft+8), s.FontSize(11), s.Background(bg))
	}
}

func (sh *WorkbenchShell) renderFileViewer(vk fileViewerKey) {
	insp := sh.state.Inspector
	if vk.errMsg != "" {
		ui.Text(vk.errMsg).Style(s.Padding(12), s.FontSize(12), s.TextColor(s.Palette.Danger))
		return
	}
	if !vk.loaded {
		ui.Text("展开左侧目录并选择文件进行查看或编辑。").Style(s.Padding(12), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		return
	}
	activeKey := vk.activeKey
	file := insp.FileCache.Peek()[activeKey]

	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		meta := fmt.Sprintf("%s:%s · %d B", file.Scope, file.Path, file.TotalBytes)
		if file.Truncated {
			meta += " · 已截断（只读）"
		}
		ui.Text(meta).Style(
			s.Width(s.Fill), s.Padding(4, 10), s.FontSize(11), s.TextColor(s.Palette.TextMuted),
			s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border),
		)
		if file.Kind == "image" && file.DataBase64 != "" {
			raw, err := base64.StdEncoding.DecodeString(file.DataBase64)
			if err == nil {
				if img, ierr := ui.DecodeImage(raw); ierr == nil {
					ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
						ui.Image(func() ui.ImageSource { return img }).Style(s.Padding(12))
					})
					return
				}
			}
			ui.Text("图片解码失败，无法预览。").Style(s.Padding(12), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			return
		}
		if file.Kind == "markdown" {
			sh.renderMarkdownEditor(activeKey, file)
			return
		}
		if file.Binary {
			ui.Text("二进制文件（暂不支持文本预览）。").Style(s.Padding(12), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			return
		}
		st := insp.CodeEditorFor(activeKey, file)
		editor.View(st).Style(s.Grow(1), s.Width(s.Fill))
	})
}
