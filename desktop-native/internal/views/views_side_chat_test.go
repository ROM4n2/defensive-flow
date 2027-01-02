package views

import (
	"strings"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/egoist/mygo/ui"
)

func TestSideChatTabIsolationBringBackAndSlashHelper(t *testing.T) {
	mainUI := NewUIState()
	mainUI.DraftMain.Set("主草稿不能被覆盖")
	sideSt := NewSideChatState()
	sideSt.AddQuote("s1", controller.EvidenceQuote{
		ID:      "q1",
		Source:  controller.QuoteSourceSideChat,
		Label:   "关键函数",
		Path:    "internal/app/side_chat.go",
		Snippet: "func buildSideChatPrompt() {}",
	})

	var (
		sentMsg    string
		openedTab  bool
		cancelled  bool
		broughtMsg app.SideChatMessage
	)
	actions := SideChatActions{
		OnOpenSideTab: func() { openedTab = true },
		OnSendSide: func(sessionID, message string, _ []controller.EvidenceQuote, _ string) {
			sentMsg = message
			sideSt.AppendMessages(sessionID,
				app.SideChatMessage{ID: "u1", Sender: "user", Content: message},
				app.SideChatMessage{ID: "a1", Sender: "assistant", ProfileID: "opencode-acp", Content: "旁聊结论：只读安全", Status: "completed"},
			)
		},
		OnCancelSide: func(string) { cancelled = true },
		OnBringBack: func(msg app.SideChatMessage) {
			broughtMsg = msg
			mainUI.DraftMain.Set(controller.ApplyBringBackToMainDraft(mainUI.DraftMain.Peek(), msg))
		},
		OnCopySideText: func(string, string) {},
	}

	// /btw 带参拦截助手：不污染 DraftMain / CompletionIdx。
	handled, next := sideSt.HandleSlashCommand("s1", "/btw 解释一下锁", actions)
	if !handled || next != "" || !openedTab || sentMsg != "解释一下锁" {
		t.Fatalf("HandleSlashCommand unexpected: handled=%v next=%q opened=%v sent=%q", handled, next, openedTab, sentMsg)
	}
	if mainUI.DraftMain.Peek() != "主草稿不能被覆盖" {
		t.Fatalf("DraftMain unexpectedly modified: %q", mainUI.DraftMain.Peek())
	}

	tt := ui.NewTester(func() {
		RenderSideChatTab("s1", sideSt, actions)
	}, 420, 720)
	defer tt.Close()
	tt.Advance(16 * time.Millisecond)
	tt.Frame()

	if !tt.HasText("旁聊结论：只读安全") {
		t.Fatalf("expected side chat reply rendered, got %v", tt.Texts())
	}
	if err := tt.Click("回填主输入框:a1"); err != nil {
		t.Fatalf("click bring back failed: %v", err)
	}
	if broughtMsg.ID != "a1" {
		t.Fatalf("expected a1 brought back, got %+v", broughtMsg)
	}
	if !strings.HasPrefix(mainUI.DraftMain.Peek(), "主草稿不能被覆盖\n\n> [引用 旁聊") {
		t.Fatalf("expected appended quote preserving main draft, got:\n%s", mainUI.DraftMain.Peek())
	}

	// 流式发送中应隐藏回填按钮并展示中止按钮。
	sideSt.SetSending("s1", true)
	tt.Frame()
	if err := tt.Click("中止旁聊"); err != nil {
		t.Fatalf("click cancel side chat failed: %v", err)
	}
	if !cancelled {
		t.Fatal("expected OnCancelSide called")
	}

	sideSt.SetSending("s1", false)
	sideSt.AddQuote("s1", controller.EvidenceQuote{ID: "q2", Label: "悬停预览引用", Snippet: "preview line"})
	tt.Frame()
	if err := tt.Click("预览旁聊引用:q2"); err != nil {
		t.Fatalf("open quote popover failed: %v", err)
	}
	tt.Frame()
	if !tt.HasText("preview line") {
		t.Fatalf("expected popover snippet visible, got %v", tt.Texts())
	}
	if err := tt.Click("移除旁聊引用:q2"); err != nil {
		t.Fatalf("remove quote failed: %v", err)
	}
}

func TestArtifactPreviewTabMermaidCodeAndMarkdown(t *testing.T) {
	artSt := NewArtifactPreviewState()
	mermaidArt, ok := controller.BuildPreviewArtifact("m1", "mermaid", "flowchart TD\nA-->B\nB-->C", 1, false)
	if !ok {
		t.Fatal("expected mermaid artifact built")
	}
	htmlArt, ok := controller.BuildPreviewArtifact("m1", "html", strings.Repeat("<div>safe</div>\n", 12), 10, false)
	if !ok {
		t.Fatal("expected html artifact built")
	}
	mdArt, ok := controller.BuildPreviewArtifact("m1", "markdown", strings.Repeat("- item\n", 8), 30, false)
	if !ok {
		t.Fatal("expected markdown artifact built")
	}

	var quoted controller.EvidenceQuote
	artSt.OpenArtifact(mermaidArt)
	tt := ui.NewTester(func() {
		RenderArtifactPreviewTab(artSt, func(string, string) {}, func(q controller.EvidenceQuote) { quoted = q })
	}, 420, 720)
	defer tt.Close()
	tt.Frame()

	if !tt.HasText("图类型 · flowchart") || !tt.HasText("图形") || !tt.HasText("源码") {
		t.Fatalf("expected mermaid graph preview controls, got %v", tt.Texts())
	}
	if err := tt.Click("源码"); err != nil {
		t.Fatalf("switch to source mode failed: %v", err)
	}
	if err := tt.Click("引用产物到旁聊"); err != nil {
		t.Fatalf("click quote artifact failed: %v", err)
	}
	if quoted.Source != controller.QuoteSourceSideChat {
		t.Fatalf("unexpected quoted source: %+v", quoted)
	}

	artSt.OpenArtifact(htmlArt)
	tt.Frame()
	if !tt.HasText("不执行 HTML/SVG/JS") {
		t.Fatalf("expected safe HTML source banner, got %v", tt.Texts())
	}

	artSt.OpenArtifact(mdArt)
	tt.Frame()
	if !tt.HasText("Markdown 片段") {
		t.Fatalf("expected markdown artifact title, got %v", tt.Texts())
	}
}
