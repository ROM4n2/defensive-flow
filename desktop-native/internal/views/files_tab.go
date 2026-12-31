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
			s.Width(196), s.Height(s.Fill), s.NoShrink(true),
			s.Background(Semantic.SidebarBg),
			s.BorderWidth(0, 1, 0, 0), s.BorderColor(s.Palette.Border),
		).Children(func() {
			ui.Row().Style(
				s.Width(s.Fill), s.Padding(6), s.Gap(6), s.Align(s.Center),
				s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border),
			).Children(func() {
				ui.Icon(iconSearch).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
				ui.TextInput(insp.FileQuery).
					Placeholder("搜索文件名…").
					Label("搜索文件").
					OnChange(func() {
						q := strings.TrimSpace(insp.FileQuery.Peek())
						if q != "" && sh.actions.OnSearchFiles != nil {
							sh.actions.OnSearchFiles(activeInspectorRepo(sh.state), q)
						}
					}).Style(s.Grow(1))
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
				sh.renderFileTabsBar()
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
			chevron, folderSvg, folderColor := iconChevronRight, iconFolder, s.Palette.TextMuted
			if isOpen {
				chevron, folderSvg, folderColor = iconChevronDown, iconFolderOpen, Semantic.Accent
			}
			ui.ButtonBase().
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
				}).
				Style(s.Width(s.Fill), s.Padding(3, 6, 3, padLeft), s.Cursor(s.CursorPointer), styleRowHover).
				Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Gap(4), s.Align(s.Center)).Children(func() {
						ui.Icon(chevron).Style(s.Width(11), s.Height(11), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
						ui.Icon(folderSvg).Style(s.Width(13), s.Height(13), s.TextColor(folderColor), s.NoShrink(true))
						ui.Text(e.Name).Style(s.FontSize(11), s.MaxLines(1), s.TextColor(s.Palette.Text))
					})
				})
			if isOpen {
				sh.renderLazyDir(e.Path, depth+1)
			}
			continue
		}
		key := "repo:" + e.Path
		isActive := activeKey == key
		rowStyle := s.Of(s.Width(s.Fill), s.Padding(3, 6, 3, padLeft+12), s.Cursor(s.CursorPointer), styleRowHover)
		textColor := s.Palette.Text
		if isActive {
			rowStyle = s.Of(s.Width(s.Fill), s.Padding(3, 6, 3, padLeft+12), s.Radius(6), s.Cursor(s.CursorPointer), s.Background(Semantic.AccentSoft))
			textColor = Semantic.Accent
		}
		ui.ButtonBase().
			Label("文件:" + e.Path).
			OnClick(func() {
				if insp.MdDirty.Peek() && insp.ActiveFileKey.Peek() != key {
					insp.PendingCloseTab.Set("")
					insp.PendingFileSwitch.Set(key)
					insp.DirtyDialogOpen.Set(true)
					return
				}
				sh.openFileByPath(e.Path, e.Name)
			}).
			Style(rowStyle).
			Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(5), s.Align(s.Center)).Children(func() {
					ui.Icon(iconFile).Style(s.Width(12), s.Height(12), s.TextColor(textColor), s.NoShrink(true))
					ui.Text(e.Name).Style(s.FontSize(11), s.MaxLines(1), s.TextColor(textColor))
				})
			})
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
		ui.Row().Style(
			s.Width(s.Fill), s.Padding(4, 10), s.Gap(8), s.Align(s.Center),
			s.Background(Semantic.SubtleBg),
			s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border),
		).Children(func() {
			ui.Text(meta).Style(s.Grow(1), s.Font("monospace"), s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MaxLines(1))
			if !file.Binary && file.Kind != "image" && sh.actions.OnQuoteEvidence != nil {
				ui.Button("引用到对话").
					Label("引用文件:" + file.Path).
					OnClick(func() {
						if file.Kind == "markdown" {
							body := file.Content
							if insp.MdDraftKey.Peek() == activeKey {
								body = insp.MdDraft.Peek()
							}
							sh.actions.OnQuoteEvidence(extractFileEditorQuote(nil, file.Path, body))
							return
						}
						st := insp.CodeEditorFor(activeKey, file)
						sh.actions.OnQuoteEvidence(extractFileEditorQuote(st, file.Path, file.Content))
					}).Style(styleSoftAccentBtn, s.Padding(2, 8), s.FontSize(11), s.NoShrink(true))
			}
		})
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
