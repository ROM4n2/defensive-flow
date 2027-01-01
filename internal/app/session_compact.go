package app

import (
	"context"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// CompactSessionLaneRequest 描述显式触发主河道或指定支流原生 /compact 的请求。
type CompactSessionLaneRequest struct {
	SessionID       string `json:"session_id"`
	LaneID          string `json:"lane_id,omitempty"` // "" 或 "main" 表示主河道，否则为支流 ID
	Message         string `json:"message,omitempty"` // 默认 "/compact"
	OverrideProfile string `json:"override_profile,omitempty"`
}

// CompactSessionLaneResult 返回结构化的压缩终态与权威状态保持标志。
type CompactSessionLaneResult struct {
	Compaction workflow.CompactionResult `json:"compaction"`
	Message    *SessionMessage           `json:"message,omitempty"`
}

func isCompactCommand(msg string) bool {
	trimmed := strings.ToLower(strings.TrimSpace(msg))
	return trimmed == "/compact" || strings.HasPrefix(trimmed, "/compact ")
}

// CompactSessionLane 提供不新建 Attempt、不破坏权威状态的结构化 /compact 入口。
func (s *Service) CompactSessionLane(ctx context.Context, req CompactSessionLaneRequest) (CompactSessionLaneResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	msg := strings.TrimSpace(req.Message)
	if msg == "" {
		msg = "/compact"
	}
	if !isCompactCommand(msg) {
		return CompactSessionLaneResult{}, appErr("input", "压缩指令必须为 /compact", msg, "", false)
	}
	lane := normalizeLaneID(req.LaneID)
	if lane == "main" {
		res, err := s.SendSessionMessage(ctx, SendSessionMessageRequest{
			SessionID:       req.SessionID,
			Message:         msg,
			OverrideProfile: req.OverrideProfile,
		})
		out := CompactSessionLaneResult{
			Compaction: unsupportedCompactionResult("main", ""),
		}
		if res.Message.Compaction != nil {
			out.Compaction = *res.Message.Compaction
			cp := res.Message
			out.Message = &cp
		} else if err != nil {
			out.Compaction.Reason = err.Error()
		}
		return out, err
	}
	res, err := s.SendTributaryMessage(ctx, SendTributaryMessageRequest{
		SessionID:   req.SessionID,
		TributaryID: lane,
		Message:     msg,
	})
	out := CompactSessionLaneResult{
		Compaction: unsupportedCompactionResult(lane, ""),
	}
	if res.Message.Compaction != nil {
		out.Compaction = *res.Message.Compaction
		cp := res.Message
		out.Message = &cp
	} else if err != nil {
		out.Compaction.Reason = err.Error()
	}
	return out, err
}
