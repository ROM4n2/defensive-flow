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

// ReadCommitDetail 只读读取单个提交的完整正文、变更文件统计与有界 unified diff。
func (m *GitManager) ReadCommitDetail(ctx context.Context, repo, sha string, maxBytes int64) (CommitDetail, error) {
	if err := checkGitEnv(); err != nil {
		return CommitDetail{}, err
	}
	trimmed := strings.TrimSpace(sha)
	if len(trimmed) < 7 || len(trimmed) > 40 || strings.HasPrefix(trimmed, "-") || strings.Trim(trimmed, "0123456789abcdefABCDEF") != "" {
		return CommitDetail{}, fmt.Errorf("invalid commit sha: %q", sha)
	}
	if maxBytes <= 0 {
		maxBytes = 128 * 1024
	}
	if maxBytes > 256*1024 {
		maxBytes = 256 * 1024
	}

	dir, err := canonical(repo)
	if err != nil {
		return CommitDetail{}, err
	}
	rawTop, err := m.git(ctx, dir, "rev-parse", "--path-format=absolute", "--show-toplevel")
	if err != nil {
		return CommitDetail{}, err
	}
	top, err := canonical(rawTop)
	if err != nil {
		return CommitDetail{}, err
	}

	// 单次 git show 同时返回元信息、--numstat 与 --patch，将提交详情子进程开销减半。
	combined, err := m.gitBytes(ctx, top, "show", "--no-ext-diff", "--numstat", "--patch",
		"--format=%H%x1f%h%x1f%P%x1f%D%x1f%an%x1f%ae%x1f%aI%x1f%s%x1f%b%x1e", trimmed)
	if err != nil {
		return CommitDetail{}, err
	}
	return parseCommitDetailCombined(combined, maxBytes), nil
}

func parseCommitDetailCombined(raw []byte, maxBytes int64) CommitDetail {
	var d CommitDetail
	d.Files = []DiffFileStat{}
	parts := bytes.SplitN(raw, []byte{0x1e}, 2)
	fields := bytes.Split(parts[0], []byte{0x1f})
	if len(fields) >= 9 {
		d.SHA = string(bytes.TrimSpace(fields[0]))
		d.ShortSHA = string(bytes.TrimSpace(fields[1]))
		for _, p := range strings.Fields(string(fields[2])) {
			if p != "" {
				d.Parents = append(d.Parents, p)
			}
		}
		if deco := strings.TrimSpace(string(fields[3])); deco != "" {
			for _, r := range strings.Split(deco, ",") {
				if tr := strings.TrimSpace(r); tr != "" {
					d.Refs = append(d.Refs, tr)
				}
			}
		}
		d.Author = strings.TrimSpace(string(fields[4]))
		d.AuthorEmail = strings.TrimSpace(string(fields[5]))
		if ts := strings.TrimSpace(string(fields[6])); ts != "" {
			if parsed, err := time.Parse(time.RFC3339, ts); err == nil {
				d.CommittedAt = parsed.UTC()
			}
		}
		d.Subject = strings.TrimSpace(string(fields[7]))
		d.Body = strings.TrimSpace(string(fields[8]))
	}
	if len(parts) == 2 {
		tail := parts[1]
		numstatBytes := tail
		var patchBytes []byte
		if idx := bytes.Index(tail, []byte("\ndiff --git ")); idx >= 0 {
			numstatBytes = tail[:idx]
			patchBytes = tail[idx+1:]
		} else if bytes.HasPrefix(tail, []byte("diff --git ")) {
			numstatBytes = nil
			patchBytes = tail
		}
		for _, line := range strings.Split(string(numstatBytes), "\n") {
			trimmed := strings.TrimSpace(line)
			if trimmed == "" {
				continue
			}
			cols := strings.SplitN(trimmed, "\t", 3)
			if len(cols) < 3 {
				continue
			}
			fs := DiffFileStat{
				Path:   cols[2],
				Status: "M",
			}
			if cols[0] == "-" || cols[1] == "-" {
				fs.Binary = true
			} else {
				fs.Additions, _ = strconv.Atoi(cols[0])
				fs.Deletions, _ = strconv.Atoi(cols[1])
			}
			d.Files = append(d.Files, fs)
		}
		d.TotalBytes = int64(len(patchBytes))
		if d.TotalBytes > maxBytes {
			d.Patch = string(patchBytes[:maxBytes])
			d.Truncated = true
		} else {
			d.Patch = string(patchBytes)
		}
	}
	return d
}
