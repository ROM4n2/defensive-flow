package app

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

const maxSessionTitleRunes = 120

// UpdateSessionMetaRequest 描述对会话标题或置顶状态的轻量更新。
type UpdateSessionMetaRequest struct {
	SessionID string  `json:"session_id"`
	Title     *string `json:"title,omitempty"`
	Pinned    *bool   `json:"pinned,omitempty"`
}

// UpdateSessionMeta 原子更新会话标题与置顶标记，并返回最新 SessionView。
func (s *Service) UpdateSessionMeta(req UpdateSessionMetaRequest) (SessionView, error) {
	sessionDir, err := s.sessionDirPath(req.SessionID)
	if err != nil {
		return SessionView{}, err
	}
	if req.Title == nil && req.Pinned == nil {
		return s.InspectSession(req.SessionID)
	}
	mu := s.sessionFileMu(req.SessionID)
	mu.Lock()
	rec, err := loadSessionRecord(sessionDir)
	if err != nil {
		mu.Unlock()
		return SessionView{}, err
	}
	if req.Title != nil {
		title := strings.TrimSpace(*req.Title)
		if title == "" {
			mu.Unlock()
			return SessionView{}, appErr("input", "会话标题不能为空", "", "", false)
		}
		if utf8.RuneCountInString(title) > maxSessionTitleRunes {
			mu.Unlock()
			return SessionView{}, appErr("input", fmt.Sprintf("会话标题不能超过 %d 个字符", maxSessionTitleRunes), "", "", false)
		}
		rec.Title = title
	}
	if req.Pinned != nil {
		rec.Pinned = *req.Pinned
	}
	rec.UpdatedAt = s.now()
	if err := saveSessionRecord(sessionDir, rec); err != nil {
		mu.Unlock()
		return SessionView{}, err
	}
	mu.Unlock()
	return s.InspectSession(req.SessionID)
}
