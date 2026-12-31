package executor

import (
	"strings"
	"time"
	"unicode/utf8"

	acp "github.com/coder/acp-go-sdk"

	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

const maxCompactionSummaryBytes = 16384

// turnCompactionTracker 按单个 ACP 回合追踪 compaction_update 与 compaction_summary_chunk。
// 调用方须在持有 acpClient.mu 时访问。
type turnCompactionTracker struct {
	seen         bool
	compactionID string
	status       string
	summary      strings.Builder
	errText      string
	observedAt   time.Time
	closedByHost bool
}

func (t *turnCompactionTracker) reset() {
	t.seen = false
	t.compactionID = ""
	t.status = ""
	t.summary.Reset()
	t.errText = ""
	t.observedAt = time.Time{}
	t.closedByHost = false
}

func (t *turnCompactionTracker) writeBoundedSummaryLocked(s string) {
	if s == "" || t.summary.Len() >= maxCompactionSummaryBytes {
		return
	}
	remaining := maxCompactionSummaryBytes - t.summary.Len()
	if len(s) <= remaining {
		t.summary.WriteString(s)
		return
	}
	cut := remaining
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	t.summary.WriteString(s[:cut])
}

func extractCompactionBlocksText(blocks []acp.ContentBlock) string {
	if len(blocks) == 0 {
		return ""
	}
	var b strings.Builder
	for _, blk := range blocks {
		if blk.Text != nil && blk.Text.Text != "" {
			b.WriteString(blk.Text.Text)
		}
	}
	return b.String()
}

func redactText(redactor *proc.SecretRedactor, s string) string {
	if redactor == nil || s == "" {
		return s
	}
	return redactor.Redact(s)
}

func (t *turnCompactionTracker) handleCompactionUpdate(u *acp.SessionCompactionUpdate, redactor *proc.SecretRedactor) {
	if u == nil {
		return
	}
	t.seen = true
	if id := strings.TrimSpace(string(u.CompactionId)); id != "" {
		if t.compactionID != "" && t.compactionID != id {
			// 新 compactionId 到来时开启新的实体记录，避免跨实体串写。
			t.summary.Reset()
			t.errText = ""
			t.closedByHost = false
		}
		t.compactionID = id
	}
	if st := strings.TrimSpace(string(u.Status)); st != "" {
		t.status = st
	} else if t.status == "" {
		t.status = workflow.CompactionStatusInProgress
	}

	// Patch[[]ContentBlock]: 未设置保持原状，null 或空切片清空，具体值覆盖。
	if u.Summary.IsNull() {
		t.summary.Reset()
	} else if blocks, ok := u.Summary.Value(); ok {
		t.summary.Reset()
		if len(blocks) > 0 {
			text := redactText(redactor, extractCompactionBlocksText(blocks))
			t.writeBoundedSummaryLocked(text)
		}
	}

	// Patch[string]: 未设置保持原状，null 清空，具体值覆盖。
	if u.Error.IsNull() {
		t.errText = ""
	} else if errMsg, ok := u.Error.Value(); ok {
		t.errText = redactText(redactor, errMsg)
	}
	t.observedAt = time.Now().UTC()
}

func (t *turnCompactionTracker) handleCompactionSummaryChunk(u *acp.SessionUpdateCompactionSummaryChunk, redactor *proc.SecretRedactor) {
	if u == nil {
		return
	}
	t.seen = true
	if id := strings.TrimSpace(string(u.CompactionId)); id != "" {
		if t.compactionID != "" && t.compactionID != id {
			t.summary.Reset()
			t.errText = ""
			t.closedByHost = false
			t.status = workflow.CompactionStatusInProgress
		}
		t.compactionID = id
	}
	if t.status == "" {
		t.status = workflow.CompactionStatusInProgress
	}
	if u.Content.Text != nil && u.Content.Text.Text != "" {
		t.writeBoundedSummaryLocked(redactText(redactor, u.Content.Text.Text))
	}
	t.observedAt = time.Now().UTC()
}

// finalize 在回合结束时生成不可变快照；借鉴 Alma PM-469/470，若仍处于 in_progress
// 则由宿主兜底标记 ClosedByHost，取消态显式归为 cancelled，其余保留 in_progress 供上层判为不可验证。
func (t *turnCompactionTracker) finalize(cancelled bool) *workflow.CompactionEvent {
	if !t.seen {
		return nil
	}
	status := t.status
	closedByHost := t.closedByHost
	if status == "" || status == workflow.CompactionStatusInProgress {
		closedByHost = true
		if cancelled {
			status = workflow.CompactionStatusCancelled
		} else if status == "" {
			status = workflow.CompactionStatusInProgress
		}
	}
	return &workflow.CompactionEvent{
		CompactionID: t.compactionID,
		Status:       status,
		Summary:      t.summary.String(),
		Error:        t.errText,
		ObservedAt:   t.observedAt,
		ClosedByHost: closedByHost,
	}
}

// isCompactionWriteOrExecBlocked 在单轮 DenyWrites（如 /compact）下仅放行纯只读/搜索/思考工具，
// 拦截任何编辑、删除、移动、命令执行、未知类型或 MCP 工具调用。
func isCompactionWriteOrExecBlocked(tc acp.ToolCallUpdate) (bool, string) {
	kind, hasKind := tc.Kind.Value()
	if !hasKind {
		return true, "compaction turn denies tool call without explicit read-only kind"
	}
	switch kind {
	case acp.ToolKindRead, acp.ToolKindSearch, acp.ToolKindThink:
		return false, ""
	default:
		return true, "compaction turn forbids tool kind " + string(kind)
	}
}
