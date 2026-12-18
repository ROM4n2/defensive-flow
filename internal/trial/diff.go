package trial

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	// DefaultDiffMaxBytes 限制单次读取提交补丁的默认最大字节数（64 KiB）。
	DefaultDiffMaxBytes = 64 * 1024
	// HardDiffMaxBytes 限制单次读取提交补丁的硬性上限字节数（256 KiB）。
	HardDiffMaxBytes = 256 * 1024
)

// DiffFileStat 描述两次提交间单个受影响文件的变更类型与行数统计。
type DiffFileStat struct {
	Path      string `json:"path"`
	Status    string `json:"status"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
	Binary    bool   `json:"binary,omitempty"`
}

// CommitDiff 描述只读对比两个 Git 提交得到的变更摘要与有界补丁内容。
type CommitDiff struct {
	FromSHA    string         `json:"from_sha"`
	ToSHA      string         `json:"to_sha"`
	Files      []DiffFileStat `json:"files"`
	Patch      string         `json:"patch,omitempty"`
	Truncated  bool           `json:"truncated"`
	TotalBytes int64          `json:"total_bytes"`
}

// ReadCommitDiff 只读对比仓库中两个已提交对象（fromSHA..toSHA）的文件统计与有界补丁，绝不读取工作区未提交内容。
func ReadCommitDiff(ctx context.Context, repo, fromSHA, toSHA, filterPath string, statOnly bool, maxBytes int64) (CommitDiff, error) {
	if err := checkGitEnv(); err != nil {
		return CommitDiff{}, err
	}
	if !sha.MatchString(fromSHA) || !sha.MatchString(toSHA) {
		return CommitDiff{}, fmt.Errorf("invalid commit SHA")
	}
	if maxBytes < 0 {
		return CommitDiff{}, fmt.Errorf("invalid maxBytes: %d", maxBytes)
	}
	if maxBytes == 0 {
		maxBytes = DefaultDiffMaxBytes
	}
	if maxBytes > HardDiffMaxBytes {
		maxBytes = HardDiffMaxBytes
	}
	if filterPath != "" {
		if err := validateDiffPath(filterPath); err != nil {
			return CommitDiff{}, err
		}
	}

	dir, err := canonical(repo)
	if err != nil {
		return CommitDiff{}, err
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return CommitDiff{}, fmt.Errorf("expected repository directory")
	}
	rawTop, err := git(ctx, dir, "rev-parse", "--path-format=absolute", "--show-toplevel")
	if err != nil {
		return CommitDiff{}, err
	}
	top, err := canonical(rawTop)
	if err != nil {
		return CommitDiff{}, err
	}

	for _, rev := range []string{fromSHA, toSHA} {
		if _, err := git(ctx, top, "rev-parse", "--verify", rev+"^{commit}"); err != nil {
			return CommitDiff{}, err
		}
	}

	buildDiffArgs := func(extra ...string) []string {
		args := make([]string, 0, 7+len(extra))
		args = append(args, "diff", "--no-ext-diff", "--no-textconv", "--no-color")
		args = append(args, extra...)
		args = append(args, fromSHA, toSHA, "--")
		if filterPath != "" {
			args = append(args, filterPath)
		}
		return args
	}

	nsRaw, err := gitBytes(ctx, top, buildDiffArgs("--name-status", "-z")...)
	if err != nil {
		return CommitDiff{}, err
	}
	numRaw, err := gitBytes(ctx, top, buildDiffArgs("--numstat", "-z")...)
	if err != nil {
		return CommitDiff{}, err
	}
	files, err := parseDiffStats(nsRaw, numRaw)
	if err != nil {
		return CommitDiff{}, err
	}

	res := CommitDiff{
		FromSHA: fromSHA,
		ToSHA:   toSHA,
		Files:   files,
	}
	if statOnly {
		return res, nil
	}

	patchRaw, err := gitBytes(ctx, top, buildDiffArgs()...)
	if err != nil {
		return CommitDiff{}, err
	}
	res.TotalBytes = int64(len(patchRaw))
	res.Patch, res.Truncated = truncateUTF8(patchRaw, maxBytes)
	return res, nil
}

func validateDiffPath(p string) error {
	if p == "." || !fs.ValidPath(p) || filepath.IsAbs(p) || strings.ContainsAny(p, "\\:\n\r\t") {
		return fmt.Errorf("invalid diff filter path: %q", p)
	}
	for _, r := range p {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("invalid diff filter path: %q", p)
		}
	}
	return nil
}

type numStatEntry struct {
	Path      string
	Additions int
	Deletions int
	Binary    bool
}

func parseDiffStats(nsRaw, numRaw []byte) ([]DiffFileStat, error) {
	nsTokens := splitNullTokens(nsRaw)
	files := make([]DiffFileStat, 0)
	for i := 0; i < len(nsTokens); {
		rawStatus := nsTokens[i]
		if rawStatus == "" {
			return nil, fmt.Errorf("unexpected empty diff status token")
		}
		if strings.HasPrefix(rawStatus, "R") || strings.HasPrefix(rawStatus, "C") {
			if i+2 >= len(nsTokens) {
				return nil, fmt.Errorf("truncated rename/copy name-status entry")
			}
			files = append(files, DiffFileStat{
				Path:   nsTokens[i+2],
				Status: rawStatus[:1],
			})
			i += 3
			continue
		}
		if i+1 >= len(nsTokens) {
			return nil, fmt.Errorf("truncated name-status entry")
		}
		files = append(files, DiffFileStat{
			Path:   nsTokens[i+1],
			Status: rawStatus,
		})
		i += 2
	}

	numTokens := splitNullTokens(numRaw)
	nums := make([]numStatEntry, 0, len(files))
	for i := 0; i < len(numTokens); {
		entry := numTokens[i]
		addStr, rest, ok := strings.Cut(entry, "\t")
		delStr, pathPart, ok2 := strings.Cut(rest, "\t")
		if !ok || !ok2 {
			return nil, fmt.Errorf("invalid numstat entry: %q", entry)
		}
		var path string
		if pathPart == "" {
			if i+2 >= len(numTokens) {
				return nil, fmt.Errorf("truncated rename/copy numstat entry")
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
			add, err := strconv.Atoi(addStr)
			if err != nil {
				return nil, fmt.Errorf("invalid numstat additions %q: %w", addStr, err)
			}
			del, err := strconv.Atoi(delStr)
			if err != nil {
				return nil, fmt.Errorf("invalid numstat deletions %q: %w", delStr, err)
			}
			stat.Additions = add
			stat.Deletions = del
		}
		nums = append(nums, stat)
	}

	byPath := make(map[string]numStatEntry, len(nums))
	for _, n := range nums {
		byPath[n.Path] = n
	}
	for i := range files {
		if i < len(nums) && nums[i].Path == files[i].Path {
			files[i].Additions = nums[i].Additions
			files[i].Deletions = nums[i].Deletions
			files[i].Binary = nums[i].Binary
			continue
		}
		if n, ok := byPath[files[i].Path]; ok {
			files[i].Additions = n.Additions
			files[i].Deletions = n.Deletions
			files[i].Binary = n.Binary
		}
	}
	return files, nil
}

func splitNullTokens(data []byte) []string {
	if len(data) == 0 {
		return nil
	}
	trimmed := bytes.TrimSuffix(data, []byte{0})
	if len(trimmed) == 0 {
		return nil
	}
	parts := bytes.Split(trimmed, []byte{0})
	tokens := make([]string, len(parts))
	for i, p := range parts {
		tokens[i] = string(p)
	}
	return tokens
}

func truncateUTF8(data []byte, maxBytes int64) (string, bool) {
	if int64(len(data)) <= maxBytes {
		return string(data), false
	}
	cut := int(maxBytes)
	start := max(0, cut-utf8.UTFMax)
	for i := cut - 1; i >= start; i-- {
		if utf8.RuneStart(data[i]) {
			if !utf8.FullRune(data[i:cut]) {
				cut = i
			}
			break
		}
	}
	return string(data[:cut]), true
}
