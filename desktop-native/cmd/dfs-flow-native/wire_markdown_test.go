package main

import (
	"testing"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/egoist/mygo/ui/markdown"
)

func TestBuildMarkdownOptionsSafeExternalLinkGate(t *testing.T) {
	var opened []string
	opts := buildMarkdownOptions(markdown.Options{}, ChatMarkdownHooks{
		OpenExternalURL: func(u string) { opened = append(opened, u) },
	})

	for _, allowed := range []string{
		"https://example.com/docs",
		"http://localhost:3000/test",
		"http://127.0.0.1:8080/",
		"http://[::1]:5173/app",
	} {
		if !opts.OnLink(allowed) {
			t.Errorf("expected OnLink to handle allowed URL %q", allowed)
		}
	}
	if len(opened) != 4 {
		t.Fatalf("expected 4 allowed URLs forwarded to openExternalURL, got %v", opened)
	}

	for _, blocked := range []string{
		"http://example.com",
		"http://localhost.evil.com",
		"https://user:pass@example.com",
		"mailto:evil@example.com",
		"javascript:alert(1)",
		"file:///etc/passwd",
		"https://example.com\\bad",
		"https://example.com/\nnewline",
	} {
		if !opts.OnLink(blocked) {
			t.Errorf("blocked URL %q MUST return true to prevent falling into ui.SafeToOpen", blocked)
		}
	}
	if len(opened) != 4 {
		t.Fatalf("blocked URLs must never invoke openExternalURL, got %v", opened)
	}

	// 验证纯净 MDOptions 与派生 ChatMDOptions 互不递归污染。
	pure := buildMarkdownOptions(markdown.Options{}, ChatMarkdownHooks{})
	chat := BuildChatMDOptions(pure, ChatMarkdownHooks{
		OnAskSideChat:  func(string) {},
		OnPreviewBlock: func(controller.PreviewArtifact) {},
	})
	if pure.Menu != nil || pure.CodeBlock != nil {
		t.Fatal("pure MDOptions must remain clean without recursive Menu/CodeBlock hooks")
	}
	if chat.Menu == nil || chat.CodeBlock == nil {
		t.Fatal("derived ChatMDOptions must attach Menu and CodeBlock hooks")
	}
}
