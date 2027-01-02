package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

const (
	codexMaxScanFiles  = 5
	codexMaxTailBytes  = 16 * 1024 * 1024
	codexMaxLineBytes  = 64 * 1024
	codexTailChunkSize = 256 * 1024
	codexMinUnixSec    = 1_000_000_000
	codexMaxUnixSec    = 100_000_000_000
)

var codexRateLimitsMarker = []byte(`"rate_limits"`)

type codexSessionCandidate struct {
	path        string
	modTimeNano int64
	size        int64
}

type codexEventLine struct {
	Type    string            `json:"type"`
	Payload *codexEventPayload `json:"payload"`
}

type codexEventPayload struct {
	Type       string           `json:"type"`
	RateLimits *codexRateLimits `json:"rate_limits"`
}

type codexRateLimits struct {
	LimitID   string          `json:"limit_id"`
	PlanType  string          `json:"plan_type"`
	Primary   *codexRateWin   `json:"primary"`
	Secondary *codexRateWin   `json:"secondary"`
}

type codexRateWin struct {
	UsedPercent   *float64 `json:"used_percent"`
	WindowMinutes int      `json:"window_minutes"`
	ResetsAt      int64    `json:"resets_at"`
}

func unavailableCodexSnapshot(now time.Time, hint string) workflow.ProviderQuotaSnapshot {
	return workflow.ProviderQuotaSnapshot{
		Provider:    workflow.QuotaProviderCodex,
		DisplayName: "Codex",
		Status:      workflow.QuotaStatusUnavailable,
		Source:      workflow.QuotaSourceLocalJSONL,
		FetchedAt:   now,
		ErrorHint:   sanitizeQuotaHint(hint),
	}
}

func collectCodexRolloutFiles(home string) []codexSessionCandidate {
	root := filepath.Join(home, ".codex", "sessions")
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return nil
	}
	var out []codexSessionCandidate
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 || !d.Type().IsRegular() {
			return nil
		}
		if !strings.HasSuffix(strings.ToLower(d.Name()), ".jsonl") {
			return nil
		}
		fi, err := d.Info()
		if err != nil || !fi.Mode().IsRegular() {
			return nil
		}
		out = append(out, codexSessionCandidate{
			path:        path,
			modTimeNano: fi.ModTime().UnixNano(),
			size:        fi.Size(),
		})
		return nil
	})
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].modTimeNano != out[j].modTimeNano {
			return out[i].modTimeNano > out[j].modTimeNano
		}
		if out[i].size != out[j].size {
			return out[i].size > out[j].size
		}
		return out[i].path < out[j].path
	})
	return out
}

func latestCodexFingerprint(home string) codexFingerprint {
	files := collectCodexRolloutFiles(home)
	if len(files) == 0 {
		return codexFingerprint{}
	}
	return codexFingerprint{
		path:        files[0].path,
		modTimeNano: files[0].modTimeNano,
		size:        files[0].size,
	}
}

func readCodexQuotaSnapshot(ctx context.Context, home string, homeErr error, now time.Time) workflow.ProviderQuotaSnapshot {
	if homeErr != nil || strings.TrimSpace(home) == "" {
		return unavailableCodexSnapshot(now, "无法定位用户主目录")
	}
	files := collectCodexRolloutFiles(home)
	if len(files) == 0 {
		return unavailableCodexSnapshot(now, "未找到本地 Codex 会话快照")
	}
	if len(files) > codexMaxScanFiles {
		files = files[:codexMaxScanFiles]
	}

	var fallback *workflow.ProviderQuotaSnapshot
	for _, cand := range files {
		if ctx.Err() != nil {
			if fallback != nil {
				return *fallback
			}
			return unavailableCodexSnapshot(now, "扫描本地 Codex 会话超时")
		}
		snap, isPreferred, err := scanCodexFileTail(ctx, cand.path, now)
		if err != nil || snap == nil {
			continue
		}
		if isPreferred {
			return *snap
		}
		if fallback == nil {
			cp := cloneProviderSnapshot(*snap)
			fallback = &cp
		}
	}
	if fallback != nil {
		return *fallback
	}
	return unavailableCodexSnapshot(now, "暂无有效额度快照，请先使用 Codex")
}

// scanCodexFileTail 从文件尾部最多读取 16MiB，反向按分块扫描换行，
// 超过 64KiB 的无关超长行在流式阶段直接丢弃以防 OOM。
func scanCodexFileTail(ctx context.Context, path string, now time.Time) (*workflow.ProviderQuotaSnapshot, bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()

	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		return nil, false, errors.New("not a regular file")
	}
	size := fi.Size()
	if size <= 0 {
		return nil, false, nil
	}
	minOffset := int64(0)
	if size > codexMaxTailBytes {
		minOffset = size - codexMaxTailBytes
	}

	pos := size
	var carry []byte
	skippingLong := false
	buf := make([]byte, codexTailChunkSize)
	var fallback *workflow.ProviderQuotaSnapshot

	for pos > minOffset {
		if ctx.Err() != nil {
			return fallback, false, ctx.Err()
		}
		readLen := int64(codexTailChunkSize)
		if pos-minOffset < readLen {
			readLen = pos - minOffset
		}
		start := pos - readLen
		n, rerr := f.ReadAt(buf[:readLen], start)
		if rerr != nil && !errors.Is(rerr, io.EOF) {
			return fallback, false, rerr
		}
		chunk := buf[:n]
		pos = start

		for len(chunk) > 0 {
			nl := bytes.LastIndexByte(chunk, '\n')
			if nl < 0 {
				if skippingLong {
					break
				}
				if len(chunk)+len(carry) > codexMaxLineBytes {
					skippingLong = true
					carry = carry[:0]
					break
				}
				merged := make([]byte, len(chunk)+len(carry))
				copy(merged, chunk)
				copy(merged[len(chunk):], carry)
				carry = merged
				break
			}

			seg := chunk[nl+1:]
			chunk = chunk[:nl]
			if skippingLong {
				skippingLong = false
				carry = carry[:0]
				continue
			}
			var line []byte
			if len(carry) == 0 {
				line = seg
			} else if len(seg)+len(carry) <= codexMaxLineBytes {
				line = make([]byte, len(seg)+len(carry))
				copy(line, seg)
				copy(line[len(seg):], carry)
				carry = carry[:0]
			} else {
				carry = carry[:0]
				continue
			}
			if snap, preferred := parseCodexQuotaLine(line, now); snap != nil {
				if preferred {
					return snap, true, nil
				}
				if fallback == nil {
					cp := cloneProviderSnapshot(*snap)
					fallback = &cp
				}
			}
		}
	}

	// 仅在扫描覆盖到文件开头时处理首行残段；16MiB 截断边界处的半行直接丢弃。
	if pos == 0 && !skippingLong && len(carry) > 0 && len(carry) <= codexMaxLineBytes {
		if snap, preferred := parseCodexQuotaLine(carry, now); snap != nil {
			if preferred {
				return snap, true, nil
			}
			if fallback == nil {
				return snap, false, nil
			}
		}
	}
	return fallback, false, nil
}

func parseCodexQuotaLine(line []byte, now time.Time) (*workflow.ProviderQuotaSnapshot, bool) {
	line = bytes.TrimSpace(line)
	if len(line) == 0 || !bytes.Contains(line, codexRateLimitsMarker) {
		return nil, false
	}
	var ev codexEventLine
	if err := json.Unmarshal(line, &ev); err != nil {
		return nil, false
	}
	if ev.Type != "event_msg" || ev.Payload == nil || ev.Payload.Type != "token_count" || ev.Payload.RateLimits == nil {
		return nil, false
	}
	rl := ev.Payload.RateLimits
	windows := make([]workflow.QuotaWindow, 0, 2)
	if w, ok := convertCodexWindow("primary", workflow.QuotaWindow5h, rl.Primary); ok {
		windows = append(windows, w)
	}
	if w, ok := convertCodexWindow("secondary", workflow.QuotaWindowWeekly, rl.Secondary); ok {
		windows = append(windows, w)
	}
	if len(windows) == 0 {
		return nil, false
	}
	limitID := strings.ToLower(strings.TrimSpace(rl.LimitID))
	preferred := limitID == "codex"
	snap := &workflow.ProviderQuotaSnapshot{
		Provider:    workflow.QuotaProviderCodex,
		DisplayName: "Codex",
		Status:      workflow.QuotaStatusOK,
		PlanType:    strings.TrimSpace(rl.PlanType),
		Windows:     windows,
		Source:      workflow.QuotaSourceLocalJSONL,
		FetchedAt:   now,
	}
	return snap, preferred
}

func convertCodexWindow(id, fallbackKind string, in *codexRateWin) (workflow.QuotaWindow, bool) {
	if in == nil || in.UsedPercent == nil {
		return workflow.QuotaWindow{}, false
	}
	kind := fallbackKind
	if in.WindowMinutes > 0 {
		if in.WindowMinutes <= 360 {
			kind = workflow.QuotaWindow5h
		} else {
			kind = workflow.QuotaWindowWeekly
		}
	}
	label := "5h"
	if kind == workflow.QuotaWindowWeekly {
		label = "周"
	}
	var resetsAt time.Time
	if in.ResetsAt >= codexMinUnixSec && in.ResetsAt < codexMaxUnixSec {
		resetsAt = time.Unix(in.ResetsAt, 0).UTC()
	}
	return workflow.QuotaWindow{
		ID:           id,
		Label:        label,
		WindowKind:   kind,
		RemainingPct: workflow.ClampRemainingPct(100 - *in.UsedPercent),
		ResetsAt:     resetsAt,
		Available:    true,
	}, true
}
