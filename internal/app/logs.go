package app

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
)

// ReadLog 分块或尾部读取指定轮次的 stdout/stderr 证据日志或 diagnostic 诊断日志。
// Attempt=0 表示当前运行最新已记录轮次；Offset 与 Tail 互斥，单次读取受 MaxLogChunkBytes 限制。
func (s *Service) ReadLog(req LogRequest) (LogChunk, error) {
	resolvedDir, _, err := resolveRunPaths(req.RunDir)
	if err != nil {
		return LogChunk{}, err
	}
	if req.Offset < 0 {
		return LogChunk{}, appErr("input", "日志偏移量不能为负数", fmt.Sprintf("offset=%d", req.Offset), "", false)
	}
	if req.Tail < 0 {
		return LogChunk{}, appErr("input", "日志尾部读取字节数不能为负数", fmt.Sprintf("tail=%d", req.Tail), "", false)
	}
	if req.Offset > 0 && req.Tail > 0 {
		return LogChunk{}, appErr("input", "offset 与 tail 不能同时指定", fmt.Sprintf("offset=%d tail=%d", req.Offset, req.Tail), "", false)
	}
	if req.Attempt < 0 {
		return LogChunk{}, appErr("input", "无效轮次编号", fmt.Sprintf("attempt=%d", req.Attempt), "", false)
	}
	switch req.Stream {
	case "stdout", "stderr", "diagnostic":
	default:
		return LogChunk{}, appErr("input", "非法日志流名称", req.Stream, "", false)
	}

	view, err := s.Inspect(resolvedDir)
	if err != nil {
		return LogChunk{}, err
	}
	attempts := view.Run.Attempts
	attempt := req.Attempt
	if attempt == 0 {
		for _, a := range attempts {
			if a.Key.Attempt > attempt {
				attempt = a.Key.Attempt
			}
		}
		if attempt == 0 {
			return LogChunk{}, appErr("input", "当前运行尚无已记录轮次", "", "", false)
		}
	}
	source := ""
	found := false
	for _, a := range attempts {
		if a.Key.Attempt == attempt {
			source = a.BuilderProfile
			found = true
			break
		}
	}
	if !found {
		return LogChunk{}, appErr("input", "无效轮次编号", fmt.Sprintf("attempt=%d", attempt), "", false)
	}

	var logPath string
	switch req.Stream {
	case "stdout", "stderr":
		attemptDir := filepath.Join(resolvedDir, "attempts", strconv.Itoa(attempt))
		realAttemptDir, err := canonicalPath(attemptDir)
		if err != nil || realAttemptDir != attemptDir {
			return LogChunk{}, appErr("evidence", "轮次证据目录不存在或路径越界", attemptDir, "", false)
		}
		logPath = filepath.Join(realAttemptDir, req.Stream+".log")
	case "diagnostic":
		if source == "" || source == "seed" {
			return LogChunk{}, appErr("evidence", "该轮次没有登记可读取的诊断日志", fmt.Sprintf("attempt=%d source=%s", attempt, source), "", false)
		}
		logPath = filepath.Join(resolvedDir, fmt.Sprintf("%s-%d.local.log", source, attempt))
	}
	return readLogChunkAt(logPath, req.Offset, req.Tail, req.Limit)
}

// ReadPlanArtifact 只读读取指定方案修订（plan/rev-<n>.md）的正文片段；revision == 0 表示最新修订。
func (s *Service) ReadPlanArtifact(runDir string, revision int) (LogChunk, error) {
	resolvedDir, _, err := resolveRunPaths(runDir)
	if err != nil {
		return LogChunk{}, err
	}
	if revision < 0 {
		return LogChunk{}, appErr("input", "无效方案修订编号", fmt.Sprintf("revision=%d", revision), "", false)
	}
	view, err := s.Inspect(resolvedDir)
	if err != nil {
		return LogChunk{}, err
	}
	revs := view.Run.PlanRevisions
	if len(revs) == 0 {
		return LogChunk{}, appErr("input", "当前运行尚无已记录的方案修订", "", "", false)
	}
	idx := -1
	if revision == 0 {
		best := -1
		for i, rev := range revs {
			if rev.Revision > best {
				best = rev.Revision
				idx = i
			}
		}
	} else {
		for i, rev := range revs {
			if rev.Revision == revision {
				idx = i
				break
			}
		}
	}
	if idx < 0 {
		return LogChunk{}, appErr("input", "未找到指定方案修订", fmt.Sprintf("revision=%d", revision), "", false)
	}
	target := revs[idx]
	expectedRel := fmt.Sprintf("plan/rev-%d.md", target.Revision)
	if target.Artifact != expectedRel {
		return LogChunk{}, appErr("evidence", "非法方案文件路径", target.Artifact, "", false)
	}
	planDir := filepath.Join(resolvedDir, "plan")
	realPlanDir, err := canonicalPath(planDir)
	if err != nil || realPlanDir != planDir {
		return LogChunk{}, appErr("evidence", "方案目录不存在或路径越界", planDir, "", false)
	}
	return readLogChunkAt(filepath.Join(realPlanDir, fmt.Sprintf("rev-%d.md", target.Revision)), 0, 0, MaxLogChunkBytes)
}

func readLogChunkAt(logPath string, offset, tail, limit int64) (LogChunk, error) {
	if limit <= 0 || limit > MaxLogChunkBytes {
		limit = MaxLogChunkBytes
	}
	info, err := os.Lstat(logPath)
	if err != nil {
		return LogChunk{}, appErr("evidence", "日志文件不存在", err.Error(), logPath, false)
	}
	if !info.Mode().IsRegular() {
		return LogChunk{}, appErr("evidence", "日志不是普通文件", logPath, logPath, false)
	}
	total := info.Size()
	start := offset
	if tail > 0 {
		if tail > MaxLogChunkBytes {
			tail = MaxLogChunkBytes
		}
		start = total - tail
		if start < 0 {
			start = 0
		}
	}
	if start >= total {
		return LogChunk{
			Path:   logPath,
			Offset: start,
			Next:   total,
			Total:  total,
			EOF:    true,
		}, nil
	}
	f, err := os.Open(logPath)
	if err != nil {
		return LogChunk{}, appErr("evidence", "打开日志失败", err.Error(), logPath, false)
	}
	defer func() { _ = f.Close() }()
	if _, err := f.Seek(start, io.SeekStart); err != nil {
		return LogChunk{}, appErr("evidence", "定位日志偏移失败", err.Error(), logPath, false)
	}
	buf := make([]byte, limit)
	n, err := io.ReadFull(f, buf)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return LogChunk{}, appErr("evidence", "读取日志失败", err.Error(), logPath, false)
	}
	next := start + int64(n)
	return LogChunk{
		Path:    logPath,
		Offset:  start,
		Next:    next,
		Total:   total,
		EOF:     next >= total,
		Content: string(buf[:n]),
	}, nil
}
