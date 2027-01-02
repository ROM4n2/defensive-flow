package main

import (
	"strings"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/desktop-native/internal/views"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

// ChatMarkdownHooks 封装聊天区派生 ChatMDOptions 所需的回调（保留 MDOptions 纯净供右侧预览使用）。
type ChatMarkdownHooks struct {
	ActiveRepo       func() string
	OpenRepoFile     func(rel string)
	OpenRepoFileLine func(rel string, line int)
	CopyText         func(text string)
	SetNotice        func(msg string)
	OpenExternalURL  func(safeURL string)
	OnAskSideChat    func(selection string)
	OnPreviewBlock   func(artifact controller.PreviewArtifact)
}

func makeSafeMarkdownOnLink(activeRepo func() string, openRepoFile func(rel string), openRepoFileLine func(rel string, line int), openExternal func(safeURL string)) func(dest string) bool {
	open := func(rel string, line int) {
		if line > 0 && openRepoFileLine != nil {
			openRepoFileLine(rel, line)
			return
		}
		if openRepoFile != nil {
			openRepoFile(rel)
		}
	}
	return func(dest string) bool {
		if rel, line, ok := controller.DecodeDFSFileLink(dest); ok {
			open(rel, line)
			return true
		}
		if activeRepo != nil {
			if repo := activeRepo(); repo != "" {
				if rel, line, ok := controller.ResolveRepoFileLink(dest, repo, repo); ok {
					open(rel, line)
					return true
				}
			}
		}
		safeURL, ok := controller.ValidateSafeExternalURL(dest)
		if !ok {
			// 严禁回落至 MyGo 默认 ui.SafeToOpen，未通过严格白名单的链接一律拦截。
			return true
		}
		if openExternal != nil {
			openExternal(safeURL)
			return true
		}
		return false
	}
}

func buildMarkdownOptions(base markdown.Options, hooks ChatMarkdownHooks) markdown.Options {
	opts := base
	opts.Theme = views.BuildChatMarkdownTheme()
	opts.PreserveLineBreaks = true
	opts.CodeLink = func(code string) (string, bool) {
		if hooks.ActiveRepo == nil {
			return "", false
		}
		repo := hooks.ActiveRepo()
		if repo == "" {
			return "", false
		}
		rel, line, ok := controller.ResolveRepoFileLink(code, repo, repo)
		if !ok {
			return "", false
		}
		return controller.EncodeDFSFileLink(rel, line), true
	}
	opts.OnLink = makeSafeMarkdownOnLink(hooks.ActiveRepo, hooks.OpenRepoFile, hooks.OpenRepoFileLine, hooks.OpenExternalURL)
	opts.LinkMenu = func(m *ui.Menu, dest string) {
		rel, line, ok := controller.DecodeDFSFileLink(dest)
		if !ok {
			return
		}
		m.Item("在右侧打开文件").OnClick(func() {
			if line > 0 && hooks.OpenRepoFileLine != nil {
				hooks.OpenRepoFileLine(rel, line)
				return
			}
			if hooks.OpenRepoFile != nil {
				hooks.OpenRepoFile(rel)
			}
		})
		m.Item("复制相对路径").OnClick(func() {
			if hooks.CopyText != nil {
				hooks.CopyText(rel)
			}
			if hooks.SetNotice != nil {
				hooks.SetNotice("已复制路径：" + rel)
			}
		})
		m.Separator()
		m.EditItems()
	}
	opts.Code = map[string]func(b *markdown.CodeBlockView){
		"mermaid": func(b *markdown.CodeBlockView) {
			views.RenderInlineMermaidBlock(b, hooks.OnPreviewBlock)
		},
	}
	return opts
}

// BuildChatMDOptions 从纯净 MDOptions 派生聊天消息专用选项：挂载划词「在旁聊中追问」与代码块「预览」按钮。
func BuildChatMDOptions(base markdown.Options, hooks ChatMarkdownHooks) markdown.Options {
	opts := buildMarkdownOptions(base, hooks)
	if hooks.OnAskSideChat != nil {
		opts.Menu = func(m *ui.Menu, selection string) {
			trimmed := strings.TrimSpace(selection)
			if trimmed == "" {
				return
			}
			m.Separator()
			m.Item("在旁聊中追问").OnClick(func() {
				hooks.OnAskSideChat(trimmed)
			})
		}
	}
	if hooks.OnPreviewBlock != nil {
		opts.CodeBlock = func(b *markdown.CodeBlockView) {
			ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
				// CodeBlock 钩子仅执行一次：必须在 ui.Dynamic 内读取 b.Code()/b.Open() 才能跟随流式更新。
				ui.Dynamic(func() {
					code := b.Code()
					open := b.Open()
					if !controller.ShouldPreviewCodeBlock(b.Info, code, open) {
						return
					}
					ui.Row().Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() {
						ui.Button("预览").
							Label("预览代码块").
							OnClick(func() {
								if art, ok := controller.BuildPreviewArtifact("chat", b.Info, b.Code(), b.SourceLine(), b.Open()); ok {
									hooks.OnPreviewBlock(art)
								}
							}).
							Style(s.Padding(2, 8), s.FontSize(11), s.Radius(5), s.Cursor(s.CursorPointer), s.TextColor(s.Palette.TextMuted), s.Hover(s.Background(s.Palette.SurfaceHover)))
					})
				})
				markdown.DefaultCodeBlock(b)
			})
		}
	}
	return opts
}

// initMarkdownOptions 保持 w.st.MDOptions 纯净（供右侧预览与 markdown_editor.go 使用），
// 仅叠加严格外链白名单门禁与仓内文件跳转。
func (w *runtimeWiring) initMarkdownOptions() {
	if w.st == nil {
		return
	}
	w.st.MDOptions = buildMarkdownOptions(w.st.MDOptions, ChatMarkdownHooks{
		ActiveRepo:       w.activeRepo,
		OpenRepoFile:     w.openRepoFileFromGraph,
		OpenRepoFileLine: w.openRepoFileAtLine,
		CopyText:         w.copyTextFn,
		SetNotice:        func(msg string) { w.st.StatusNotice.Set(msg) },
	})
}
