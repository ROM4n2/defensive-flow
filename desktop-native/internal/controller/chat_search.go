package controller

import (
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/app"
)

// ChatSearchMatches 返回当前泳道消息列表中命中关键词的消息下标（大小写不敏感）。
func ChatSearchMatches(messages []app.SessionMessage, query string) []int {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" || len(messages) == 0 {
		return nil
	}
	var out []int
	for i, m := range messages {
		if messageMatchesQuery(m, q) {
			out = append(out, i)
		}
	}
	return out
}

func messageMatchesQuery(m app.SessionMessage, lowQ string) bool {
	if strings.Contains(strings.ToLower(m.Content), lowQ) ||
		strings.Contains(strings.ToLower(m.Thinking), lowQ) ||
		strings.Contains(strings.ToLower(m.Error), lowQ) {
		return true
	}
	for _, t := range m.Tools {
		if strings.Contains(strings.ToLower(t.Title), lowQ) ||
			strings.Contains(strings.ToLower(t.Summary), lowQ) {
			return true
		}
	}
	return false
}

// NextSearchIndex 在 [0, total-1] 范围内循环计算上一个/下一个匹配项索引。
func NextSearchIndex(cur, total, delta int) int {
	if total <= 0 {
		return 0
	}
	next := (cur + delta) % total
	if next < 0 {
		next += total
	}
	return next
}
