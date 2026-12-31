package app

import (
	"cmp"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	defaultSearchLimit = 50
	maxSearchLimit     = 100
	snippetRuneBudget  = 140
)

// SearchSessionsRequest 描述跨会话（含可选支流）全文检索请求。
type SearchSessionsRequest struct {
	Query              string `json:"query"`
	RepoFilter         string `json:"repo_filter,omitempty"`
	IncludeTributaries bool   `json:"include_tributaries,omitempty"`
	Limit              int    `json:"limit,omitempty"`
}

// SessionSearchHit 描述跨会话检索命中的一条会话或支流记录及脱敏摘要。
type SessionSearchHit struct {
	SessionID    string    `json:"session_id"`
	SessionTitle string    `json:"session_title"`
	Repo         string    `json:"repo"`
	RepoName     string    `json:"repo_name"`
	LaneID       string    `json:"lane_id"` // "main" 或支流 ID
	LaneTitle    string    `json:"lane_title,omitempty"`
	MessageID    string    `json:"message_id,omitempty"`
	Sender       string    `json:"sender,omitempty"`
	MatchField   string    `json:"match_field"`
	Snippet      string    `json:"snippet"`
	MatchCount   int       `json:"match_count"`
	CreatedAt    time.Time `json:"created_at,omitzero"`
	UpdatedAt    time.Time `json:"updated_at,omitzero"`
}

// SearchSessionsResult 返回排序与截断后的跨会话搜索结果。
type SearchSessionsResult struct {
	Query                string             `json:"query"`
	Hits                 []SessionSearchHit `json:"hits"`
	TotalSessionsScanned int                `json:"total_sessions_scanned"`
	TotalHits            int                `json:"total_hits"`
	Truncated            bool               `json:"truncated,omitempty"`
}

type scoredSearchHit struct {
	hit   SessionSearchHit
	score int
}

// SearchSessions 在本地会话与可选支流中执行可取消的有界多词全文检索（摘要统一脱敏）。
func (s *Service) SearchSessions(ctx context.Context, req SearchSessionsRequest) (SearchSessionsResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	rawQuery := strings.TrimSpace(req.Query)
	if rawQuery == "" {
		return SearchSessionsResult{Query: "", Hits: []SessionSearchHit{}}, nil
	}
	lowQuery := strings.ToLower(rawQuery)
	tokens := strings.Fields(lowQuery)
	if len(tokens) == 0 {
		return SearchSessionsResult{Query: rawQuery, Hits: []SessionSearchHit{}}, nil
	}
	limit := req.Limit
	if limit <= 0 {
		limit = defaultSearchLimit
	}
	if limit > maxSearchLimit {
		limit = maxSearchLimit
	}

	root := s.resolveSessionsDir()
	entries, err := os.ReadDir(root)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return SearchSessionsResult{Query: rawQuery, Hits: []SessionSearchHit{}}, nil
		}
		return SearchSessionsResult{}, appErr("evidence", "读取会话目录失败", err.Error(), root, false)
	}
	repoKey := ""
	if strings.TrimSpace(req.RepoFilter) != "" {
		repoKey = normalizeCatalogPath(req.RepoFilter)
	}

	var scored []scoredSearchHit
	scanned := 0
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return SearchSessionsResult{}, err
		}
		if !entry.IsDir() || !validSessionID(entry.Name()) {
			continue
		}
		sessionDir := filepath.Join(root, entry.Name())
		rec, rErr := loadSessionRecord(sessionDir)
		if rErr != nil {
			continue
		}
		if repoKey != "" && normalizeCatalogPath(rec.Repo) != repoKey {
			continue
		}
		scanned++
		msgs, _ := loadSessionMessages(sessionDir)
		scored = append(scored, matchLaneMessages(rec, "main", "主河道", rec.Title, rec.UpdatedAt, msgs, lowQuery, tokens)...)

		if req.IncludeTributaries {
			tribsRoot := filepath.Join(sessionDir, tributariesDirName)
			tEntries, _ := os.ReadDir(tribsRoot)
			for _, te := range tEntries {
				if err := ctx.Err(); err != nil {
					return SearchSessionsResult{}, err
				}
				if !te.IsDir() || !validSessionID(te.Name()) {
					continue
				}
				tribDir := filepath.Join(tribsRoot, te.Name())
				trib, tErr := loadTributaryRecord(tribDir)
				if tErr != nil {
					continue
				}
				tMsgs, _ := loadSessionMessages(tribDir)
				scored = append(scored, matchLaneMessages(rec, trib.ID, trib.Title, trib.Title, trib.UpdatedAt, tMsgs, lowQuery, tokens)...)
			}
		}
	}

	slices.SortFunc(scored, func(a, b scoredSearchHit) int {
		if c := cmp.Compare(b.score, a.score); c != 0 {
			return c
		}
		if !a.hit.UpdatedAt.Equal(b.hit.UpdatedAt) {
			if a.hit.UpdatedAt.After(b.hit.UpdatedAt) {
				return -1
			}
			return 1
		}
		return cmp.Compare(b.hit.MessageID, a.hit.MessageID)
	})

	total := len(scored)
	truncated := total > limit
	if truncated {
		scored = scored[:limit]
	}
	hits := make([]SessionSearchHit, len(scored))
	for i, sh := range scored {
		hits[i] = sh.hit
	}
	return SearchSessionsResult{
		Query:                rawQuery,
		Hits:                 hits,
		TotalSessionsScanned: scanned,
		TotalHits:            total,
		Truncated:            truncated,
	}, nil
}

func matchLaneMessages(
	rec SessionRecord,
	laneID, laneTitle, titleText string,
	laneUpdated time.Time,
	msgs []SessionMessage,
	lowQuery string,
	tokens []string,
) []scoredSearchHit {
	var hits []scoredSearchHit
	for _, m := range msgs {
		field, text, priority, ok := matchMessageFields(m, tokens)
		if !ok {
			continue
		}
		lowText := strings.ToLower(text)
		count := 0
		for _, tok := range tokens {
			count += strings.Count(lowText, tok)
		}
		score := priority * 10
		if strings.Contains(lowText, lowQuery) {
			score += 25
		}
		score += min(count, 10)
		hits = append(hits, scoredSearchHit{
			score: score,
			hit: SessionSearchHit{
				SessionID:    rec.ID,
				SessionTitle: rec.Title,
				Repo:         rec.Repo,
				RepoName:     rec.RepoName,
				LaneID:       laneID,
				LaneTitle:    laneTitle,
				MessageID:    m.ID,
				Sender:       m.Sender,
				MatchField:   field,
				Snippet:      buildCenteredSanitizedSnippet(text, tokens[0], snippetRuneBudget),
				MatchCount:   count,
				CreatedAt:    m.CreatedAt,
				UpdatedAt:    laneUpdated,
			},
		})
	}
	if len(hits) == 0 && strings.TrimSpace(titleText) != "" && allTokensMatch(strings.ToLower(titleText), tokens) {
		lowTitle := strings.ToLower(titleText)
		score := 40
		if strings.Contains(lowTitle, lowQuery) {
			score += 25
		}
		hits = append(hits, scoredSearchHit{
			score: score,
			hit: SessionSearchHit{
				SessionID:    rec.ID,
				SessionTitle: rec.Title,
				Repo:         rec.Repo,
				RepoName:     rec.RepoName,
				LaneID:       laneID,
				LaneTitle:    laneTitle,
				MatchField:   "title",
				Snippet:      buildCenteredSanitizedSnippet(titleText, tokens[0], snippetRuneBudget),
				MatchCount:   1,
				UpdatedAt:    laneUpdated,
			},
		})
	}
	return hits
}

func matchMessageFields(m SessionMessage, tokens []string) (field, text string, priority int, ok bool) {
	type candidate struct {
		name     string
		val      string
		priority int
	}
	var cands []candidate
	if m.Content != "" {
		cands = append(cands, candidate{"content", m.Content, 6})
	}
	if m.Compaction != nil {
		if m.Compaction.Summary != "" {
			cands = append(cands, candidate{"compaction", m.Compaction.Summary, 5})
		}
		if m.Compaction.Reason != "" {
			cands = append(cands, candidate{"compaction", m.Compaction.Reason, 5})
		}
	}
	if m.Error != "" {
		cands = append(cands, candidate{"error", m.Error, 4})
	}
	for _, t := range m.Tools {
		joined := strings.TrimSpace(t.Title + " " + t.Summary)
		if joined != "" {
			cands = append(cands, candidate{"tool", joined, 2})
		}
	}
	if m.Thinking != "" {
		cands = append(cands, candidate{"thinking", m.Thinking, 1})
	}

	var combined strings.Builder
	for _, c := range cands {
		combined.WriteString(strings.ToLower(c.val))
		combined.WriteByte('\n')
		if allTokensMatch(strings.ToLower(c.val), tokens) {
			return c.name, c.val, c.priority, true
		}
	}
	if len(cands) > 0 && allTokensMatch(combined.String(), tokens) {
		return cands[0].name, cands[0].val, cands[0].priority, true
	}
	return "", "", 0, false
}

func allTokensMatch(lowText string, tokens []string) bool {
	for _, tok := range tokens {
		if !strings.Contains(lowText, tok) {
			return false
		}
	}
	return true
}

func buildCenteredSanitizedSnippet(raw, firstToken string, maxRunes int) string {
	clean := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(sanitizeExportText(raw), "\r\n", " "), "\n", " "))
	if clean == "" {
		return ""
	}
	runes := []rune(clean)
	if len(runes) <= maxRunes {
		return clean
	}
	low := strings.ToLower(clean)
	idx := strings.Index(low, firstToken)
	start := 0
	if idx > 0 {
		runePos := utf8.RuneCountInString(low[:idx])
		start = max(0, runePos-maxRunes/3)
	}
	end := min(len(runes), start+maxRunes)
	if end == len(runes) {
		start = max(0, end-maxRunes)
	}
	snippet := string(runes[start:end])
	if start > 0 {
		snippet = "…" + snippet
	}
	if end < len(runes) {
		snippet += "…"
	}
	return snippet
}
