package controller

import "testing"

func TestInputHistoryStepAndMultilineGuard(t *testing.T) {
	h := NewInputHistory()
	h.Add("s1:main", "第一条")
	h.Add("s1:main", "第二条\n第二行")
	h.Add("s1:main", "第二条\n第二行") // 连续重复去重

	// 非空且未处于浏览态时，↑ 不抢占光标移动。
	if _, ok := h.Step("s1:main", true, "正在输入", 2, 2); ok {
		t.Fatal("must not intercept Up when typing new draft")
	}
	// 选区非空时不拦截。
	if _, ok := h.Step("s1:main", true, "", 0, 1); ok {
		t.Fatal("must not intercept Up when selection is non-empty")
	}
	// 空输入框按 ↑ 召回最新。
	got, ok := h.Step("s1:main", true, "", 0, 0)
	if !ok || got != "第二条\n第二行" {
		t.Fatalf("expected newest entry, got %q ok=%v", got, ok)
	}
	// 多行历史中光标位于第二行时，↑ 留给编辑器上移一行。
	if _, ok := h.Step("s1:main", true, got, len([]rune(got)), len([]rune(got))); ok {
		t.Fatal("Up on second line must stay with editor")
	}
	// 光标在首行时，↑ 继续往更旧条目翻。
	got2, ok := h.Step("s1:main", true, got, 0, 0)
	if !ok || got2 != "第一条" {
		t.Fatalf("expected older entry, got %q ok=%v", got2, ok)
	}
	// ↓ 回到较新条目，再 ↓ 回到空草稿。
	got3, ok := h.Step("s1:main", false, got2, 0, 0)
	if !ok || got3 != "第二条\n第二行" {
		t.Fatalf("expected forward step, got %q ok=%v", got3, ok)
	}
	if _, ok := h.Step("s1:main", false, got3, 0, 0); ok {
		t.Fatal("Down on first line of multiline entry must stay with editor")
	}
	end := len([]rune(got3))
	got4, ok := h.Step("s1:main", false, got3, end, end)
	if !ok || got4 != "" {
		t.Fatalf("expected reset to empty draft, got %q ok=%v", got4, ok)
	}
}
