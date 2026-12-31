package controller

import (
	"cmp"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/sahilm/fuzzy"
)

// FuzzyMatchText 使用大小写不敏感多词 + sahilm/fuzzy 子序列统一匹配文本（仓内唯一模糊检索入口）。
// 空查询匹配全部；空格分隔的多个词必须全部命中目标字符串（子串或子序列）。
func FuzzyMatchText(query, target string) bool {
	tokens := strings.Fields(strings.ToLower(strings.TrimSpace(query)))
	if len(tokens) == 0 {
		return true
	}
	lowTarget := strings.ToLower(target)
	single := []string{lowTarget}
	for _, tok := range tokens {
		if strings.Contains(lowTarget, tok) {
			continue
		}
		if len(fuzzy.Find(tok, single)) == 0 {
			return false
		}
	}
	return true
}

// FuzzyRankIndices 对候选文本执行统一模糊匹配与相关性排序，返回原始索引列表。
// 空查询保持原序；单查询词直接调用 fuzzy.Find；多查询词按所有词命中后的得分之和降序排列。
func FuzzyRankIndices(query string, targets []string) []int {
	if len(targets) == 0 {
		return nil
	}
	tokens := strings.Fields(strings.TrimSpace(query))
	if len(tokens) == 0 {
		out := make([]int, len(targets))
		for i := range targets {
			out[i] = i
		}
		return out
	}
	if len(tokens) == 1 {
		tok := tokens[0]
		matches := fuzzy.Find(tok, targets)
		// 保持同分时的原始稳定顺序。
		slices.SortStableFunc(matches, func(a, b fuzzy.Match) int {
			if c := cmp.Compare(b.Score, a.Score); c != 0 {
				return c
			}
			return cmp.Compare(a.Index, b.Index)
		})
		out := make([]int, len(matches))
		for i, m := range matches {
			out[i] = m.Index
		}
		return out
	}

	type scored struct {
		idx   int
		score int
	}
	var ranked []scored
	single := make([]string, 1)
	for i, target := range targets {
		single[0] = target
		total := 0
		ok := true
		for _, tok := range tokens {
			ms := fuzzy.Find(tok, single)
			if len(ms) == 0 {
				ok = false
				break
			}
			total += ms[0].Score
		}
		if ok {
			ranked = append(ranked, scored{idx: i, score: total})
		}
	}
	slices.SortStableFunc(ranked, func(a, b scored) int {
		if c := cmp.Compare(b.score, a.score); c != 0 {
			return c
		}
		return cmp.Compare(a.idx, b.idx)
	})
	out := make([]int, len(ranked))
	for i, r := range ranked {
		out[i] = r.idx
	}
	return out
}

// MatchDiffPath 归一化路径分隔符后执行统一模糊路径匹配。
func MatchDiffPath(path, query string) bool {
	return FuzzyMatchText(query, filepath.ToSlash(path))
}

// PartitionStagedIndices 按暂存状态将索引拆分为（已暂存, 未暂存），各自保持原顺序。
func PartitionStagedIndices(staged []bool) (stagedIdx, unstagedIdx []int) {
	for i, s := range staged {
		if s {
			stagedIdx = append(stagedIdx, i)
		} else {
			unstagedIdx = append(unstagedIdx, i)
		}
	}
	return stagedIdx, unstagedIdx
}

// FilterModelChoices 统一按名称、ID、分组执行模糊筛选与排序。
func FilterModelChoices(choices []workflow.ConfigOptionChoice, query string) []workflow.ConfigOptionChoice {
	if len(choices) == 0 {
		return nil
	}
	if strings.TrimSpace(query) == "" {
		return slices.Clone(choices)
	}
	haystacks := make([]string, len(choices))
	for i, c := range choices {
		haystacks[i] = c.Name + " " + c.Value + " " + c.Group
	}
	indices := FuzzyRankIndices(query, haystacks)
	out := make([]workflow.ConfigOptionChoice, 0, len(indices))
	for _, idx := range indices {
		out = append(out, choices[idx])
	}
	return out
}

// FilterBranches 统一使用 sahilm/fuzzy 对本地与远端分支执行模糊筛选并保持当前分支优先。
func FilterBranches(branches []app.BranchEntry, query string) []app.BranchEntry {
	if len(branches) == 0 {
		return nil
	}
	if strings.TrimSpace(query) == "" {
		return slices.Clone(branches)
	}
	haystacks := make([]string, len(branches))
	for i, b := range branches {
		haystacks[i] = b.Name + " " + b.Upstream + " " + b.Subject
	}
	indices := FuzzyRankIndices(query, haystacks)
	out := make([]app.BranchEntry, 0, len(indices))
	for _, idx := range indices {
		out = append(out, branches[idx])
	}
	return out
}
