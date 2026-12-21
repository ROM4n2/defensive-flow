package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// DeleteRun 删除指定运行任务：始终移出最近索引；deleteDisk=true 时校验无活锁且不与源仓库重叠后删除磁盘目录，
// deleteDisk=false 时写入 hidden_runs 列表防止 DirScanSource 将其重新扫出。
func (s *Service) DeleteRun(_ context.Context, runDir string, deleteDisk bool) (WorkbenchSettings, error) {
	resolvedDir, runFile, err := resolveRunPaths(runDir)
	if err != nil {
		return WorkbenchSettings{}, err
	}
	if lock := s.inspectLockFile(resolvedDir); lock.Held && lock.Status == LockActive {
		return WorkbenchSettings{}, appErr("run_locked", "当前任务正在执行中，请先中止后再删除", "", resolvedDir, true)
	}
	raw, err := readRegularFile(runFile)
	if err != nil {
		return WorkbenchSettings{}, appErr("input", "目标目录不是有效的工作台运行目录（缺少 run.json）", err.Error(), resolvedDir, false)
	}
	var head struct {
		Repo string `json:"repo"`
	}
	_ = json.Unmarshal(raw, &head)

	idx, err := s.indexStore.Load()
	if err != nil {
		return WorkbenchSettings{}, err
	}
	target := normalizeCatalogPath(resolvedDir)
	nextEntries := make([]RecentEntry, 0, len(idx.Entries))
	for _, e := range idx.Entries {
		if normalizeCatalogPath(e.RunDir) == target {
			continue
		}
		nextEntries = append(nextEntries, e)
	}
	idx.Entries = nextEntries

	if deleteDisk {
		if strings.TrimSpace(head.Repo) != "" && pathsOverlap(head.Repo, resolvedDir) {
			return WorkbenchSettings{}, appErr("input", "运行目录与源仓库重叠，已拒绝删除磁盘文件", resolvedDir, "", false)
		}
		if err := os.RemoveAll(resolvedDir); err != nil {
			return WorkbenchSettings{}, appErr("evidence", "删除运行目录失败", err.Error(), resolvedDir, false)
		}
		nextHidden := make([]string, 0, len(idx.HiddenRuns))
		for _, h := range idx.HiddenRuns {
			if normalizeCatalogPath(h) != target {
				nextHidden = append(nextHidden, h)
			}
		}
		idx.HiddenRuns = nextHidden
	} else {
		alreadyHidden := false
		for _, h := range idx.HiddenRuns {
			if normalizeCatalogPath(h) == target {
				alreadyHidden = true
				break
			}
		}
		if !alreadyHidden {
			idx.HiddenRuns = append(idx.HiddenRuns, filepath.Clean(resolvedDir))
		}
	}

	if err := s.indexStore.Save(idx); err != nil {
		return WorkbenchSettings{}, err
	}
	return s.buildSettings(idx), nil
}
