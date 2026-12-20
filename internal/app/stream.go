package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

const (
	// MaxStreamDetailBytes 限制单条结构化执行事件的详情字段最大字节数（8 KiB）。
	MaxStreamDetailBytes = 8 * 1024
	// DefaultStreamEventsLimit 限制单次回放结构化事件的默认条数。
	DefaultStreamEventsLimit = 200
	// HardStreamEventsLimit 限制单次回放结构化事件的最大条数。
	HardStreamEventsLimit = 500
	// MaxStreamFileBytes 限制单个运行目录流事件日志文件的最大字节数（4 MiB）。
	MaxStreamFileBytes = 4 * 1024 * 1024

	streamFileName = "stream.local.jsonl"
)

// StreamEvent 与 StreamEventKind 重导出给入口层，避免 CLI/桌面端穿透引用 internal/executor。
type StreamEvent = executor.StreamEvent
type StreamEventKind = executor.StreamEventKind

// StreamSink 接收单次执行中的实时结构化事件，可为 nil。
type StreamSink func(StreamEvent)

// StreamEventsView 描述指定运行目录的分页结构化事件回放结果。
type StreamEventsView struct {
	RunDir     string        `json:"run_dir"`
	Events     []StreamEvent `json:"events"`
	NextOffset int64         `json:"next_offset"`
	Total      int64         `json:"total"`
	EOF        bool          `json:"eof"`
}

func truncateStreamDetail(s string) string {
	if len(s) <= MaxStreamDetailBytes {
		return s
	}
	return s[:MaxStreamDetailBytes] + "\n…（已截断）"
}

func (s *Service) makeStreamHandler(runDir string, role workflow.Role, profileID string, sink StreamSink) executor.StreamHandler {
	var mu sync.Mutex
	path := filepath.Join(runDir, streamFileName)
	return func(ev executor.StreamEvent) {
		if ev.Role == "" {
			ev.Role = role
		}
		if ev.ProfileID == "" {
			ev.ProfileID = profileID
		}
		if ev.Timestamp.IsZero() {
			ev.Timestamp = s.now()
		}
		ev.Detail = truncateStreamDetail(ev.Detail)
		ev.Summary = truncateStreamDetail(ev.Summary)

		mu.Lock()
		appendStreamJSONL(path, ev)
		mu.Unlock()

		if sink != nil {
			sink(ev)
		}
	}
}

func appendStreamJSONL(path string, ev StreamEvent) {
	if info, err := os.Lstat(path); err == nil {
		if !info.Mode().IsRegular() || info.Size() >= MaxStreamFileBytes {
			return
		}
	}
	line, err := json.Marshal(ev)
	if err != nil {
		return
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer func() { _ = f.Close() }()
	_, _ = f.Write(append(line, '\n'))
}

// ReadStreamEvents 按行偏移只读回放运行目录中的结构化执行事件（文件不存在时返回空列表）。
func (s *Service) ReadStreamEvents(runDir string, offset int64, limit int) (StreamEventsView, error) {
	resolvedDir, _, err := resolveRunPaths(runDir)
	if err != nil {
		return StreamEventsView{}, err
	}
	if offset < 0 {
		return StreamEventsView{}, appErr("input", "事件偏移量不能为负数", fmt.Sprintf("offset=%d", offset), "", false)
	}
	if limit <= 0 {
		limit = DefaultStreamEventsLimit
	}
	if limit > HardStreamEventsLimit {
		limit = HardStreamEventsLimit
	}
	path := filepath.Join(resolvedDir, streamFileName)
	data, err := readRegularFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return StreamEventsView{
				RunDir: resolvedDir,
				Events: []StreamEvent{},
				EOF:    true,
			}, nil
		}
		return StreamEventsView{}, appErr("evidence", "读取执行事件流失败", err.Error(), path, false)
	}
	rawLines := bytes.Split(data, []byte{'\n'})
	var all []StreamEvent
	for _, raw := range rawLines {
		trimmed := bytes.TrimSpace(raw)
		if len(trimmed) == 0 {
			continue
		}
		var ev StreamEvent
		if err := json.Unmarshal(trimmed, &ev); err != nil {
			continue
		}
		all = append(all, ev)
	}
	total := int64(len(all))
	if offset >= total {
		return StreamEventsView{
			RunDir:     resolvedDir,
			Events:     []StreamEvent{},
			NextOffset: total,
			Total:      total,
			EOF:        true,
		}, nil
	}
	end := offset + int64(limit)
	if end > total {
		end = total
	}
	slice := make([]StreamEvent, end-offset)
	copy(slice, all[offset:end])
	return StreamEventsView{
		RunDir:     resolvedDir,
		Events:     slice,
		NextOffset: end,
		Total:      total,
		EOF:        end >= total,
	}, nil
}

// 保持 time 包被隐式文档化或显式引用（若以后移除时间字段可清理）。
var _ = time.UTC
