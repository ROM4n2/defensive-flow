package controller

import (
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/app"
)

func TestChatDayLabelsAndTurnOutline(t *testing.T) {
	now := time.Date(2026, 12, 31, 14, 0, 0, 0, time.Local)
	if got := FormatChatDayLabel(now.Add(-2*time.Hour), now); got != "今天" {
		t.Fatalf("expected 今天, got %q", got)
	}
	if got := FormatChatDayLabel(now.AddDate(0, 0, -1), now); got != "昨天" {
		t.Fatalf("expected 昨天, got %q", got)
	}
	if got := FormatChatDayLabel(now.AddDate(0, 0, -3), now); got != "2026-12-28" {
		t.Fatalf("expected 2026-12-28, got %q", got)
	}
	if got := ChatDayKey(time.Time{}); got != "" {
		t.Fatalf("expected empty key for zero time, got %q", got)
	}

	msgs := []app.SessionMessage{
		{ID: "u1", Sender: "user", Content: "first line\nsecond line", CreatedAt: now.Add(-time.Hour)},
		{ID: "a1", Sender: "assistant", Content: "reply", CreatedAt: now},
		{ID: "u2", Sender: "user", Content: "check outline jump", CreatedAt: now},
	}
	outline := BuildTurnOutline(msgs)
	if len(outline) != 2 || outline[0].MessageIndex != 0 || outline[0].Preview != "first line second line" || outline[1].MessageIndex != 2 {
		t.Fatalf("unexpected outline: %+v", outline)
	}
}
