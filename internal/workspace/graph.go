package workspace

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// ReadCommitGraph 通过只读 git log 解析分支与提交拓扑（绝不使用 shell 拼接）。
func (m *GitManager) ReadCommitGraph(ctx context.Context, repo string, opts GraphOptions) (CommitGraphResult, error) {
	if err := checkGitEnv(); err != nil {
		return CommitGraphResult{}, err
	}
	limit := opts.Limit
	if limit <= 0 {
		limit = DefaultGraphLimit
	}
	if limit > HardGraphLimit {
		limit = HardGraphLimit
	}
	dir, err := canonical(repo)
	if err != nil {
		return CommitGraphResult{}, err
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return CommitGraphResult{}, fmt.Errorf("expected repository directory")
	}
	rawTop, err := m.git(ctx, dir, "rev-parse", "--path-format=absolute", "--show-toplevel")
	if err != nil {
		return CommitGraphResult{}, err
	}
	top, err := canonical(rawTop)
	if err != nil {
		return CommitGraphResult{}, err
	}

	headSHA, _ := m.git(ctx, top, "rev-parse", "--verify", "HEAD^{commit}")
	branch, _ := m.git(ctx, top, "symbolic-ref", "--quiet", "--short", "HEAD")

	args := []string{
		"log",
		"--date-order",
		"--decorate=short",
		"-n", strconv.Itoa(limit + 1),
		"--format=%H%x1f%P%x1f%D%x1f%an%x1f%cI%x1f%s%x1e",
	}
	if opts.IncludeAll {
		args = append(args, "--all")
	} else if headSHA != "" {
		args = append(args, headSHA)
	}
	seenExtra := make(map[string]bool)
	for _, ref := range opts.ExtraRefs {
		trimmed := strings.TrimSpace(ref)
		if !shaPattern.MatchString(trimmed) || seenExtra[trimmed] {
			continue
		}
		if verified, verr := m.git(ctx, top, "rev-parse", "--verify", trimmed+"^{commit}"); verr == nil && shaPattern.MatchString(verified) {
			seenExtra[trimmed] = true
			args = append(args, verified)
		}
	}

	raw, err := m.gitBytes(ctx, top, args...)
	if err != nil {
		return CommitGraphResult{}, err
	}
	nodes := parseCommitGraph(raw)
	truncated := false
	if len(nodes) > limit {
		nodes = nodes[:limit]
		truncated = true
	}
	return CommitGraphResult{
		HeadSHA:   strings.TrimSpace(headSHA),
		Branch:    strings.TrimSpace(branch),
		Nodes:     nodes,
		Truncated: truncated,
	}, nil
}

func parseCommitGraph(raw []byte) []CommitGraphNode {
	records := bytes.Split(raw, []byte{0x1e})
	nodes := make([]CommitGraphNode, 0, len(records))
	for _, rec := range records {
		trimmed := bytes.TrimSpace(rec)
		if len(trimmed) == 0 {
			continue
		}
		fields := bytes.Split(trimmed, []byte{0x1f})
		if len(fields) < 6 {
			continue
		}
		sha := string(bytes.TrimSpace(fields[0]))
		if sha == "" {
			continue
		}
		short := sha
		if len(short) > 8 {
			short = short[:8]
		}
		var parents []string
		for _, p := range strings.Fields(string(fields[1])) {
			if p != "" {
				parents = append(parents, p)
			}
		}
		var refs []string
		rawDeco := strings.TrimSpace(string(fields[2]))
		if rawDeco != "" {
			for _, part := range strings.Split(rawDeco, ",") {
				if r := strings.TrimSpace(part); r != "" {
					refs = append(refs, r)
				}
			}
		}
		author := strings.TrimSpace(string(fields[3]))
		var committedAt time.Time
		if ts := strings.TrimSpace(string(fields[4])); ts != "" {
			if parsed, err := time.Parse(time.RFC3339, ts); err == nil {
				committedAt = parsed.UTC()
			}
		}
		subject := strings.TrimSpace(string(fields[5]))
		nodes = append(nodes, CommitGraphNode{
			SHA:         sha,
			ShortSHA:    short,
			Parents:     parents,
			Refs:        refs,
			Author:      author,
			Subject:     subject,
			CommittedAt: committedAt,
		})
	}
	return nodes
}
