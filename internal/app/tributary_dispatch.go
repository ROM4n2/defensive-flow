package app

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

const (
	// ProposalStatusProposed 表示协调者已提出拟派并行支流，等待确认或自动启动。
	ProposalStatusProposed = "proposed"
	// ProposalStatusLaunched 表示该拟派项已启动为真实隔离支流。
	ProposalStatusLaunched = "launched"
	// ProposalStatusDismissed 表示用户已忽略该拟派项。
	ProposalStatusDismissed = "dismissed"

	branchFencePrefix = "```dfs-branch"
)

// BranchProposal 描述协调者在回复中产出的单条并行支流派发指令/建议。
type BranchProposal struct {
	ID            string `json:"id"`
	Title         string `json:"title"`
	WorkerProfile string `json:"worker_profile,omitempty"`
	Brief         string `json:"brief"`
	Status        string `json:"status"` // "proposed" | "launched" | "dismissed"
	TributaryID   string `json:"tributary_id,omitempty"`
}

type rawBranchProposal struct {
	Title         string `json:"title"`
	Worker        string `json:"worker"`
	WorkerProfile string `json:"worker_profile"`
	Brief         string `json:"brief"`
}

func newProposalID() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return "prop-" + hex.EncodeToString(b[:])
}

func parseProposalPayload(payload string) ([]BranchProposal, bool) {
	trimmed := strings.TrimSpace(payload)
	if trimmed == "" {
		return nil, false
	}
	var raws []rawBranchProposal
	if strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal([]byte(trimmed), &raws); err != nil {
			return nil, false
		}
	} else {
		var single rawBranchProposal
		if err := json.Unmarshal([]byte(trimmed), &single); err != nil {
			return nil, false
		}
		raws = []rawBranchProposal{single}
	}
	out := make([]BranchProposal, 0, len(raws))
	for _, r := range raws {
		brief := strings.TrimSpace(r.Brief)
		if brief == "" {
			continue
		}
		title := strings.TrimSpace(r.Title)
		if title == "" {
			title = clipTitleRunes(brief, 36)
		}
		worker := strings.TrimSpace(r.WorkerProfile)
		if worker == "" {
			worker = strings.TrimSpace(r.Worker)
		}
		out = append(out, BranchProposal{
			ID:            newProposalID(),
			Title:         clipTitleRunes(title, 48),
			WorkerProfile: worker,
			Brief:         brief,
			Status:        ProposalStatusProposed,
		})
	}
	if len(out) == 0 {
		return nil, false
	}
	return out, true
}

// ParseBranchProposals 从协调者 Markdown 回复中提取合法的 ```dfs-branch JSON 代码块，
// 返回剥离已解析代码块后的正文与结构化派工提案；畸形块原样保留避免丢失内容。
func ParseBranchProposals(raw string) (string, []BranchProposal) {
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	if !strings.Contains(normalized, branchFencePrefix) {
		return strings.TrimSpace(raw), nil
	}

	lines := strings.Split(normalized, "\n")
	var (
		kept      []string
		proposals []BranchProposal
	)
	for i := 0; i < len(lines); {
		trimmed := strings.TrimSpace(lines[i])
		if strings.HasPrefix(trimmed, branchFencePrefix) {
			end := -1
			for j := i + 1; j < len(lines); j++ {
				if strings.TrimSpace(lines[j]) == "```" {
					end = j
					break
				}
			}
			if end > i {
				payload := strings.Join(lines[i+1:end], "\n")
				if parsed, ok := parseProposalPayload(payload); ok {
					proposals = append(proposals, parsed...)
					i = end + 1
					continue
				}
				kept = append(kept, lines[i:end+1]...)
				i = end + 1
				continue
			}
		}
		kept = append(kept, lines[i])
		i++
	}
	if len(proposals) == 0 {
		return strings.TrimSpace(raw), nil
	}
	clean := strings.TrimSpace(strings.Join(kept, "\n"))
	for strings.Contains(clean, "\n\n\n") {
		clean = strings.ReplaceAll(clean, "\n\n\n", "\n\n")
	}
	return clean, proposals
}

// UpdateBranchProposalStatus 在持锁状态下更新指定消息内某个派工提案的状态与关联支流 ID。
func (s *Service) UpdateBranchProposalStatus(sessionID, messageID, proposalID, status, tribID string) (SessionView, error) {
	sessionDir, err := s.sessionDirPath(sessionID)
	if err != nil {
		return SessionView{}, err
	}
	if status != ProposalStatusProposed && status != ProposalStatusLaunched && status != ProposalStatusDismissed {
		return SessionView{}, appErr("input", "无效的支流提案状态", status, "", false)
	}

	mu := s.sessionFileMu(sessionID)
	mu.Lock()

	msgs, err := loadSessionMessages(sessionDir)
	if err != nil {
		mu.Unlock()
		return SessionView{}, err
	}
	found := false
	for i := range msgs {
		if msgs[i].ID != messageID {
			continue
		}
		for j := range msgs[i].BranchProposals {
			if msgs[i].BranchProposals[j].ID != proposalID {
				continue
			}
			msgs[i].BranchProposals[j].Status = status
			if tribID != "" {
				msgs[i].BranchProposals[j].TributaryID = tribID
			}
			found = true
			break
		}
		if found {
			break
		}
	}
	if !found {
		mu.Unlock()
		return SessionView{}, appErr("input", "未找到对应的并行支流提案", proposalID, "", false)
	}

	var buf bytes.Buffer
	for _, m := range msgs {
		data, mErr := json.Marshal(m)
		if mErr != nil {
			mu.Unlock()
			return SessionView{}, appErr("evidence", "序列化会话消息失败", mErr.Error(), "", false)
		}
		buf.Write(data)
		buf.WriteByte('\n')
	}
	msgPath := filepath.Join(sessionDir, sessionMessagesFileName)
	if err := os.WriteFile(msgPath, buf.Bytes(), 0o600); err != nil {
		mu.Unlock()
		return SessionView{}, appErr("evidence", "写回会话消息失败", err.Error(), msgPath, false)
	}
	rec, err := loadSessionRecord(sessionDir)
	if err != nil {
		mu.Unlock()
		return SessionView{}, err
	}
	rec.MessageCount = len(msgs)
	rec.UpdatedAt = s.now()
	if err := saveSessionRecord(sessionDir, rec); err != nil {
		mu.Unlock()
		return SessionView{}, err
	}
	mu.Unlock()
	s.publishSessionDelta(sessionID, "", workflow.StateDeltaPendingChanged)
	return SessionView{
		Session:       rec,
		Messages:      msgs,
		Tributaries:   s.listTributarySummaries(rec.ID),
		RuntimeStatus: s.sessions.Status(rec.ID),
	}, nil
}
