package views

import (
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/app"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

func splitFrontmatter(raw string) (frontmatter, body string) {
	norm := strings.ReplaceAll(raw, "\r\n", "\n")
	if !strings.HasPrefix(norm, "---\n") {
		return "", raw
	}
	rest := norm[4:]
	idx := strings.Index(rest, "\n---\n")
	if idx < 0 {
		if strings.HasSuffix(rest, "\n---") {
			return strings.TrimSpace(rest[:len(rest)-4]), ""
		}
		return "", raw
	}
	return strings.TrimSpace(rest[:idx]), rest[idx+5:]
}

func (sh *WorkbenchShell) renderMarkdownEditor(fileKey string, file app.FileContentView) {
	insp := sh.state.Inspector
	readOnly := file.Scope != "repo" || file.Truncated

	// 严格只读：truncated 或非 repo 文件强制使用 preview，绝不暴露编辑模式或保存按钮。
	mode := 0
	if !readOnly {
		mode = insp.MdMode.Peek()
	}

	save := func() {
		if readOnly || insp.SavingFile.Peek() || !insp.MdDirty.Peek() || sh.actions.OnSaveFile == nil {
			return
		}
		sh.actions.OnSaveFile(activeInspectorRepo(sh.state), file.Path, insp.MdDraft.Peek())
	}

	onDraftChange := func() {
		insp.MdDraftKey.Set(fileKey)
		curContent := file.Content
		if cached, ok := insp.FileCache.Peek()[fileKey]; ok {
			curContent = cached.Content
		}
		insp.MdDirty.Set(insp.MdDraft.Peek() != curContent)
	}

	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill)).
		OnShortcut(ui.Cmd, ui.KeyS, save).
		Children(func() {
			ui.Row().Style(
				s.Width(s.Fill), s.Padding(5, 10), s.Justify(s.SpaceBetween), s.Align(s.Center),
				s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border),
			).Children(func() {
				if readOnly {
					ui.Badge("只读预览")
				} else {
					ui.Segmented(insp.MdMode, "预览", "分屏", "源码").Label("Markdown 模式")
					ui.Dynamic(func() {
						dirty := insp.MdDirty.Get()
						saving := insp.SavingFile.Get()
						if !dirty && mode == 0 {
							return
						}
						lbl := "已保存"
						bg := s.Palette.Background
						if saving {
							lbl = "保存中…"
						} else if dirty {
							lbl = "保存 (Ctrl+S)"
							bg = jadeBgSoft
						}
						ui.Button(lbl).
							Disabled(!dirty || saving).
							OnClick(save).
							Style(s.Padding(2, 8), s.FontSize(11), s.Background(bg))
					})
				}
			})

			switch mode {
			case 1:
				ui.Row().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
					ui.TextArea(insp.MdDraft).
						Label("Markdown 源码").
						OnChange(onDraftChange).
						Style(s.Grow(1), s.Height(s.Fill))
					ui.ScrollView().Style(s.Grow(1), s.Height(s.Fill), s.Padding(10)).Children(func() {
						// 仅预览区域订阅 MdDraft，输入时左侧 TextArea 绝不重建。
						ui.Dynamic(func() {
							sh.renderMarkdownPreviewBody(insp.MdDraft.Get())
						})
					})
				})
			case 2:
				ui.TextArea(insp.MdDraft).
					Label("Markdown 源码").
					OnChange(onDraftChange).
					Style(s.Grow(1), s.Width(s.Fill))
			default:
				ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.Padding(10)).Children(func() {
					ui.Dynamic(func() {
						text := file.Content
						if !readOnly && insp.MdDraftKey.Get() == fileKey {
							text = insp.MdDraft.Get()
						}
						sh.renderMarkdownPreviewBody(text)
					})
				})
			}
		})
}

func (sh *WorkbenchShell) renderMarkdownPreviewBody(raw string) {
	fm, body := splitFrontmatter(raw)
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		if fm != "" {
			ui.Collapsible("文档元信息（YAML Frontmatter）", sh.state.Inspector.MdFrontmatterOpen, func() {
				ui.Text(fm).Style(s.FontSize(11), s.Padding(6), s.Radius(4), s.Background(s.Palette.Background))
			})
		}
		markdown.View(body, &sh.state.MDOptions)
	})
}
