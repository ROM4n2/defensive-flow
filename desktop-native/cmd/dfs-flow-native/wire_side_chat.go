package main

import (
	"fmt"
	"hash/fnv"
	"strings"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/desktop-native/internal/views"
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/egoist/mygo/ui/markdown"
)

// SideChatWiringBundle 聚合独立 BTW 旁聊、产物预览状态、派生 ChatMDOptions 与动作回调，
// 供集成员在 wire.go / state.go / inspector_shell.go 中以最小改动挂接。
type SideChatWiringBundle struct {
	Controller    *controller.SideChatController
	SideState     *views.SideChatState
	ArtifactState *views.ArtifactPreviewState
	ChatMDOptions markdown.Options
	Actions       views.SideChatActions
}

// NewSideChatWiringBundle 初始化只读旁聊与产物预览接线包（不改动 runtimeWiring 结构体）。
func (w *runtimeWiring) NewSideChatWiringBundle(
	backend controller.SideChatBackend,
	onOpenSideTab func(),
	onOpenPreviewTab func(),
	openExternalURL func(safeURL string),
) *SideChatWiringBundle {
	sideSt := views.NewSideChatState()
	artSt := views.NewArtifactPreviewState()
	sideCtrl := controller.NewSideChatController(backend, w.post)

	copyFn := func(text string) {
		if w.copyTextFn != nil {
			w.copyTextFn(text)
		}
	}
	// 旁聊与产物预览均复用纯净 MDOptions（叠加安全外链校验，不含递归「预览/追问旁聊」）。
	pureOpts := buildMarkdownOptions(markdown.Options{}, ChatMarkdownHooks{
		ActiveRepo:       w.activeRepo,
		OpenRepoFile:     w.openRepoFileFromGraph,
		OpenRepoFileLine: w.openRepoFileAtLine,
		CopyText:         copyFn,
		SetNotice:        func(msg string) { w.st.StatusNotice.Set(msg) },
		OpenExternalURL:  openExternalURL,
	})
	sideSt.SideMDOptions = pureOpts
	artSt.PreviewMDOptions = pureOpts

	actions := views.SideChatActions{
		OnOpenSideTab: onOpenSideTab,
		OnCopySideText: func(text, label string) {
			if w.copyTextFn != nil {
				w.copyTextFn(text)
			}
			if label != "" {
				w.st.StatusNotice.Set(label)
			}
		},
		OnSendSide: func(sessionID, message string, quotes []controller.EvidenceQuote, overrideProfile string) {
			w.sendSideChatAsync(sideCtrl, sideSt, sessionID, message, quotes, overrideProfile)
		},
		OnCancelSide: func(sessionID string) {
			if sideCtrl != nil {
				sideCtrl.Cancel(sessionID)
			}
		},
		OnResetSide: func(sessionID string) {
			sideSt.ResetSession(sessionID)
			if sideCtrl == nil {
				return
			}
			w.runAsync(func() {
				_ = sideCtrl.Reset(nil, sessionID)
			})
		},
		OnBringBack: func(msg app.SideChatMessage) {
			next := controller.ApplyBringBackToMainDraft(w.st.DraftMain.Peek(), msg)
			w.st.DraftMain.Set(next)
			w.st.StatusNotice.Set("已追加旁聊回复至主输入框（未自动发送）")
		},
	}

	chatMD := BuildChatMDOptions(pureOpts, ChatMarkdownHooks{
		ActiveRepo:       w.activeRepo,
		OpenRepoFile:     w.openRepoFileFromGraph,
		OpenRepoFileLine: w.openRepoFileAtLine,
		CopyText:         copyFn,
		SetNotice:        func(msg string) { w.st.StatusNotice.Set(msg) },
		OpenExternalURL:  openExternalURL,
		OnAskSideChat: func(selection string) {
			sid := w.activeSessionID()
			if sid == "" {
				w.st.StatusNotice.Set("请先选择或创建会话")
				return
			}
			snippet, truncated := controller.TruncateQuoteSnippet(selection)
			h := fnv.New64a()
			_, _ = h.Write([]byte(selection))
			sideSt.AddQuote(sid, controller.EvidenceQuote{
				ID:        fmt.Sprintf("sel:%x", h.Sum64()),
				Source:    controller.QuoteSourceSideChat,
				Label:     "划词引用",
				Snippet:   snippet,
				Truncated: truncated,
			})
			if onOpenSideTab != nil {
				onOpenSideTab()
			}
		},
		OnPreviewBlock: func(artifact controller.PreviewArtifact) {
			artSt.OpenArtifact(artifact)
			if onOpenPreviewTab != nil {
				onOpenPreviewTab()
			}
		},
	})

	return &SideChatWiringBundle{
		Controller:    sideCtrl,
		SideState:     sideSt,
		ArtifactState: artSt,
		ChatMDOptions: chatMD,
		Actions:       actions,
	}
}

func (w *runtimeWiring) openSideChatTab() {
	insp := w.st.Inspector
	insp.SetTabID(views.InspectorTabSideChat)
	insp.Collapsed.Set(false)
}

func (w *runtimeWiring) openPreviewTab() {
	insp := w.st.Inspector
	insp.TabsState().SetPreviewVisible(insp, true)
	insp.SetTabID(views.InspectorTabPreview)
	insp.Collapsed.Set(false)
}

// initSideChatWiring 初始化只读旁聊、产物预览状态与派生 ChatMDOptions，并保持 w.st.MDOptions 纯净。
func (w *runtimeWiring) initSideChatWiring(backend controller.SideChatBackend, openExternalURL func(safeURL string)) {
	bundle := w.NewSideChatWiringBundle(backend, w.openSideChatTab, w.openPreviewTab, openExternalURL)
	w.sideChat = bundle
	w.st.SideChat = bundle.SideState
	w.st.Artifacts = bundle.ArtifactState
	w.st.MDOptions = bundle.SideState.SideMDOptions
	w.st.ChatMDOptions = bundle.ChatMDOptions
}

func (w *runtimeWiring) sideChatActions() views.SideChatActions {
	if w.sideChat == nil {
		return views.SideChatActions{OnOpenSideTab: w.openSideChatTab}
	}
	return w.sideChat.Actions
}

func (w *runtimeWiring) askMessageToSideChat(m app.SessionMessage) {
	if w.st == nil || w.st.SideChat == nil || strings.TrimSpace(m.Content) == "" {
		return
	}
	sid := w.activeSessionID()
	if sid == "" {
		w.st.StatusNotice.Set("请先选择或创建会话")
		return
	}
	label := "消息引用"
	if m.Sender == "user" {
		label = "你的提问"
	} else if p := strings.TrimSpace(m.ProfileID); p != "" {
		label = p
	}
	snippet, truncated := controller.TruncateQuoteSnippet(m.Content)
	w.st.SideChat.AddQuote(sid, controller.EvidenceQuote{
		ID:        "msg:" + m.ID,
		Source:    controller.QuoteSourceSideChat,
		Label:     label,
		Snippet:   snippet,
		Truncated: truncated,
	})
	w.openSideChatTab()
}

func (w *runtimeWiring) activeSessionID() string {
	if sv := w.st.ActiveSession.Peek(); sv != nil {
		return sv.Session.ID
	}
	return ""
}

func (w *runtimeWiring) sendSideChatAsync(
	sideCtrl *controller.SideChatController,
	sideSt *views.SideChatState,
	sessionID, message string,
	quotes []controller.EvidenceQuote,
	overrideProfile string,
) {
	if sideCtrl == nil || sessionID == "" {
		return
	}
	sideSt.SetError(sessionID, "")
	sideSt.SetSending(sessionID, true)
	sideSt.SetOptimistic(sessionID, message)
	w.runAsync(func() {
		res, err := sideCtrl.Send(app.SendSideChatMessageRequest{
			SessionID:       sessionID,
			Message:         message,
			OverrideProfile: overrideProfile,
			Quotes:          controller.EvidenceQuotesToSideChat(quotes),
		}, func(ls controller.LaneStreamState) {
			sideSt.SetStream(sessionID, ls)
		})
		w.post(func() {
			sideSt.SetSending(sessionID, false)
			sideSt.SetOptimistic(sessionID, "")
			if res.User.ID != "" || res.Message.ID != "" {
				var toAppend []app.SideChatMessage
				if res.User.ID != "" {
					toAppend = append(toAppend, res.User)
				}
				if res.Message.ID != "" {
					toAppend = append(toAppend, res.Message)
				}
				sideSt.AppendMessages(sessionID, toAppend...)
			}
			if err != nil {
				sideSt.SetError(sessionID, views.RedactSensitiveText(err.Error()))
				// 失败时若旁聊草稿为空则恢复用户刚才输入，避免文本丢失。
				if strings.TrimSpace(sideSt.DraftSide.Peek()) == "" && strings.TrimSpace(message) != "" {
					sideSt.DraftSide.Set(message)
				}
			}
		})
	})
}
