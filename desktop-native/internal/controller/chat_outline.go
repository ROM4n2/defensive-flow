package controller

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ROM4n2/defensive-flow/internal/app"
)

// TurnOutlineEntry 描述当前对话中单轮用户提问的大纲跳转项。
type TurnOutlineEntry struct {
	MessageIndex int
	MessageID    string
	Preview      string
	TimeLabel    string
}

// ChatDayKey 返回消息时间在本地时区下的自然日键（YYYY-MM-DD）；零值返回空串。
func ChatDayKey(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Local().Format("2006-01-02")
}

// FormatChatDayLabel 将消息时间格式化为本地自然日分隔标签（今天 / 昨天 / YYYY-MM-DD）。
func FormatChatDayLabel(t, now time.Time) string {
	if t.IsZero() {
		return ""
	}
	if now.IsZero() {
		now = time.Now()
	}
	lt := t.Local()
	ln := now.Local()
	tDay := time.Date(lt.Year(), lt.Month(), lt.Day(), 0, 0, 0, 0, lt.Location())
	nDay := time.Date(ln.Year(), ln.Month(), ln.Day(), 0, 0, 0, 0, ln.Location())
	switch {
	case tDay.Equal(nDay):
		return "今天"
	case tDay.Equal(nDay.AddDate(0, 0, -1)):
		return "昨天"
	default:
		return tDay.Format("2006-01-02")
	}
}

// BuildTurnOutline 从消息列表中提取全部用户轮次大纲项。
func BuildTurnOutline(messages []app.SessionMessage) []TurnOutlineEntry {
	var out []TurnOutlineEntry
	for i, m := range messages {
		if m.Sender != "user" {
			continue
		}
		preview := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(m.Content, "\r\n", " "), "\n", " "))
		if preview == "" {
			if len(m.Attachments) > 0 {
				preview = "（附件消息）"
			} else {
				continue
			}
		}
		if utf8.RuneCountInString(preview) > 42 {
			r := []rune(preview)
			preview = string(r[:42]) + "…"
		}
		ts := ""
		if !m.CreatedAt.IsZero() {
			ts = m.CreatedAt.Local().Format("15:04")
		}
		out = append(out, TurnOutlineEntry{
			MessageIndex: i,
			MessageID:    m.ID,
			Preview:      preview,
			TimeLabel:    ts,
		})
	}
	return out
}
