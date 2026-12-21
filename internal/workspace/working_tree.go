package workspace

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const maxUntrackedPreviewBytes = 64 * 1024

func (m *GitManager) resolveRepoTop(ctx context.Context, repo string) (string, error) {
	if err := checkGitEnv(); err != nil {
		return "", err
	}
	dir, err := canonical(repo)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("expected repository directory")
	}
	rawTop, err := m.git(ctx, dir, "rev-parse", "--path-format=absolute", "--show-toplevel")
	if err != nil {
		return "", err
	}
	return canonical(rawTop)
}

// ReadWorkingTreeStatus 返回工作区当前所有已跟踪变更与未跟踪文件的状态清单。
func (m *GitManager) ReadWorkingTreeStatus(ctx context.Context, repo string) ([]WorkingTreeFile, error) {
	top, err := m.resolveRepoTop(ctx, repo)
	if err != nil {
		return nil, err
	}
	raw, err := m.gitBytes(ctx, top, "status", "--porcelain=v1", "-z", "-uall")
	if err != nil {
		return nil, err
	}
	return parsePorcelainStatusZ(raw)
}

// parsePorcelainStatusZ 解析 `git status --porcelain=v1 -z -uall` 输出，安全处理空格、UTF-8 与重命名路径。
func parsePorcelainStatusZ(raw []byte) ([]WorkingTreeFile, error) {
	tokens := splitNullTokens(raw)
	files := make([]WorkingTreeFile, 0, len(tokens))
	for i := 0; i < len(tokens); {
		tok := tokens[i]
		if len(tok) < 4 || tok[2] != ' ' {
			return nil, fmt.Errorf("unexpected porcelain status entry: %q", tok)
		}
		x := tok[0]
		y := tok[1]
		path := tok[3:]
		f := WorkingTreeFile{
			Path: path,
		}
		switch {
		case x == '?' && y == '?':
			f.Status = "?"
			f.Untracked = true
		case x == 'R' || y == 'R' || x == 'C' || y == 'C':
			f.Status = "R"
			f.Staged = x != ' ' && x != '?'
			if i+1 < len(tokens) {
				f.OrigPath = tokens[i+1]
				i++
			}
		case x == 'D' || y == 'D':
			f.Status = "D"
			f.Staged = x != ' ' && x != '?'
		case x == 'A' || y == 'A':
			f.Status = "A"
			f.Staged = x != ' ' && x != '?'
		default:
			f.Status = "M"
			f.Staged = x != ' ' && x != '?'
		}
		files = append(files, f)
		i++
	}
	return files, nil
}

// ReadWorkingTreeDiff 只读获取主工作区相对 HEAD 的全部未提交改动（含已跟踪与未跟踪文件预览）。
func (m *GitManager) ReadWorkingTreeDiff(ctx context.Context, repo string, opts DiffOptions) (WorkingTreeDiffResult, error) {
	maxBytes := opts.MaxBytes
	if maxBytes < 0 {
		return WorkingTreeDiffResult{}, fmt.Errorf("invalid maxBytes: %d", maxBytes)
	}
	if maxBytes == 0 {
		maxBytes = DefaultDiffMaxBytes
	}
	if maxBytes > HardDiffMaxBytes {
		maxBytes = HardDiffMaxBytes
	}
	if opts.FilterPath != "" {
		if err := validateDiffPath(opts.FilterPath); err != nil {
			return WorkingTreeDiffResult{}, err
		}
	}
	top, err := m.resolveRepoTop(ctx, repo)
	if err != nil {
		return WorkingTreeDiffResult{}, err
	}
	branch, _ := m.git(ctx, top, "symbolic-ref", "--short", "HEAD")
	if branch == "" {
		branch = "DETACHED"
	}
	headSHA, headErr := m.git(ctx, top, "rev-parse", "--verify", "HEAD^{commit}")
	hasHead := headErr == nil && shaPattern.MatchString(headSHA)

	rawStatus, err := m.gitBytes(ctx, top, "status", "--porcelain=v1", "-z", "-uall")
	if err != nil {
		return WorkingTreeDiffResult{}, err
	}
	files, err := parsePorcelainStatusZ(rawStatus)
	if err != nil {
		return WorkingTreeDiffResult{}, err
	}
	if opts.FilterPath != "" {
		filtered := files[:0]
		for _, f := range files {
			if f.Path == opts.FilterPath {
				filtered = append(filtered, f)
			}
		}
		files = filtered
	}

	buildArgs := func(extra ...string) []string {
		args := []string{"diff", "--no-ext-diff", "--no-textconv", "--no-color"}
		args = append(args, extra...)
		if hasHead {
			args = append(args, "HEAD")
		}
		args = append(args, "--")
		if opts.FilterPath != "" {
			args = append(args, opts.FilterPath)
		}
		return args
	}

	// 读取已跟踪文件的行数统计。
	numRaw, numErr := m.gitBytes(ctx, top, buildArgs("--numstat", "-z")...)
	if numErr == nil {
		nums := parseNumStatOnly(numRaw)
		byPath := make(map[string]numStatEntry, len(nums))
		for _, n := range nums {
			byPath[n.Path] = n
		}
		for i := range files {
			if n, ok := byPath[files[i].Path]; ok {
				files[i].Additions = n.Additions
				files[i].Deletions = n.Deletions
				files[i].Binary = n.Binary
			}
		}
	}

	// 为未跟踪文本文件计算行数统计并在非 StatOnly 模式下生成 synthetic unified diff。
	var patchBuf bytes.Buffer
	if !opts.StatOnly {
		if trackedPatch, pErr := m.gitBytes(ctx, top, buildArgs()...); pErr == nil && len(trackedPatch) > 0 {
			patchBuf.Write(trackedPatch)
			if !bytes.HasSuffix(trackedPatch, []byte("\n")) {
				patchBuf.WriteByte('\n')
			}
		}
	}

	for i := range files {
		if !files[i].Untracked {
			continue
		}
		fullPath := filepath.Join(top, filepath.FromSlash(files[i].Path))
		info, lerr := os.Lstat(fullPath)
		if lerr != nil || !info.Mode().IsRegular() {
			continue
		}
		data, rerr := os.ReadFile(fullPath)
		if rerr != nil {
			continue
		}
		if isLikelyBinary(data) {
			files[i].Binary = true
			continue
		}
		lines := splitLinesPreserve(string(data))
		files[i].Additions = len(lines)
		if opts.StatOnly || int64(patchBuf.Len()) > maxBytes {
			continue
		}
		previewLines := lines
		if len(data) > maxUntrackedPreviewBytes {
			previewLines = splitLinesPreserve(string(data[:maxUntrackedPreviewBytes]))
		}
		fmt.Fprintf(&patchBuf, "diff --git a/%s b/%s\nnew file mode 100644\n--- /dev/null\n+++ b/%s\n@@ -0,0 +1,%d @@\n", files[i].Path, files[i].Path, files[i].Path, len(previewLines))
		for _, ln := range previewLines {
			patchBuf.WriteByte('+')
			patchBuf.WriteString(ln)
			patchBuf.WriteByte('\n')
		}
	}

	res := WorkingTreeDiffResult{
		Repo:       top,
		Branch:     branch,
		HeadSHA:    headSHA,
		Files:      files,
		TotalBytes: int64(patchBuf.Len()),
	}
	if !opts.StatOnly {
		res.Patch, res.Truncated = truncateUTF8(patchBuf.Bytes(), maxBytes)
	}
	return res, nil
}

// DiscardWorkingTreeFile 安全放弃工作区中单个未提交文件的修改（已跟踪文件还原，未跟踪普通文件移除）。
func (m *GitManager) DiscardWorkingTreeFile(ctx context.Context, repo, relPath string) error {
	slashPath := filepath.ToSlash(strings.TrimSpace(relPath))
	if err := validateDiffPath(slashPath); err != nil {
		return err
	}
	lower := strings.ToLower(slashPath)
	if lower == ".git" || strings.HasPrefix(lower, ".git/") {
		return fmt.Errorf("refused to discard .git metadata: %s", slashPath)
	}
	top, err := m.resolveRepoTop(ctx, repo)
	if err != nil {
		return err
	}
	fullPath := filepath.Join(top, filepath.FromSlash(slashPath))
	if info, lerr := os.Lstat(fullPath); lerr == nil && info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("refused to discard symlink target: %s", slashPath)
	}

	files, err := m.ReadWorkingTreeStatus(ctx, top)
	if err != nil {
		return err
	}
	var target *WorkingTreeFile
	for i := range files {
		if files[i].Path == slashPath {
			target = &files[i]
			break
		}
	}
	if target == nil {
		return fmt.Errorf("file has no uncommitted changes: %s", slashPath)
	}
	if target.Untracked {
		info, lerr := os.Lstat(fullPath)
		if lerr != nil {
			return lerr
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("refused to remove non-regular untracked path: %s", slashPath)
		}
		return os.Remove(fullPath)
	}
	if target.Status == "A" && target.Staged {
		if _, err := m.gitBytes(ctx, top, "rm", "-f", "--cached", "--", slashPath); err != nil {
			return err
		}
		if info, lerr := os.Lstat(fullPath); lerr == nil && info.Mode().IsRegular() {
			_ = os.Remove(fullPath)
		}
		return nil
	}
	_, err = m.gitBytes(ctx, top, "restore", "--staged", "--worktree", "--", slashPath)
	return err
}

func parseNumStatOnly(numRaw []byte) []numStatEntry {
	numTokens := splitNullTokens(numRaw)
	nums := make([]numStatEntry, 0, len(numTokens))
	for i := 0; i < len(numTokens); {
		entry := numTokens[i]
		addStr, rest, ok := strings.Cut(entry, "\t")
		delStr, pathPart, ok2 := strings.Cut(rest, "\t")
		if !ok || !ok2 {
			i++
			continue
		}
		var path string
		if pathPart == "" {
			if i+2 >= len(numTokens) {
				break
			}
			path = numTokens[i+2]
			i += 3
		} else {
			path = pathPart
			i++
		}
		stat := numStatEntry{Path: path}
		if addStr == "-" && delStr == "-" {
			stat.Binary = true
		} else {
			add, _ := strconv.Atoi(addStr)
			del, _ := strconv.Atoi(delStr)
			stat.Additions = add
			stat.Deletions = del
		}
		nums = append(nums, stat)
	}
	return nums
}

func isLikelyBinary(data []byte) bool {
	sample := data
	if len(sample) > 8192 {
		sample = sample[:8192]
	}
	return bytes.IndexByte(sample, 0) >= 0
}

func splitLinesPreserve(s string) []string {
	if s == "" {
		return nil
	}
	normalized := strings.ReplaceAll(s, "\r\n", "\n")
	normalized = strings.TrimSuffix(normalized, "\n")
	return strings.Split(normalized, "\n")
}
