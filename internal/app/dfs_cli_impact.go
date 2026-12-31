// dfs_cli_impact.go 负责 `dfs-cli inspect --impact --json` 的窄防腐层解析与脱敏查询。
// 仅保留只读诊断元数据与环境变量键名，不向外部层暴露 dfs-cli 内部 JSON 协议或环境变量值。
package app

import (
	"context"
	"encoding/json"
	"strings"
)

const dfsMaxChangedEnvKeys = 20

// DFSImpactInspectSummary 描述从 `dfs-cli inspect --impact --json` 只读解析出的影响选择与缓存诊断摘要。
// 仅保留脱敏元数据与环境变量键名（绝不接触环境变量值或完整测试单元内部实现细节）。
type DFSImpactInspectSummary struct {
	Adapter             string   `json:"adapter,omitempty"`
	Mode                string   `json:"mode,omitempty"`
	Decision            string   `json:"decision"` // impact | reuse_full | fallback | unknown
	BaselineSource      string   `json:"baseline_source,omitempty"`
	BaselineTree        string   `json:"baseline_tree,omitempty"`
	CurrentTree         string   `json:"current_tree,omitempty"`
	Modules             []string `json:"modules,omitempty"`
	ChangedFilesCount   int      `json:"changed_files_count"`
	TotalTestable       int      `json:"total_testable"`
	SelectedCount       int      `json:"selected_count"`
	RunCount            int      `json:"run_count"`
	ReuseCount          int      `json:"reuse_count"`
	MatchedTriggers     []string `json:"matched_triggers,omitempty"`
	FallbackReason      string   `json:"fallback_reason,omitempty"`
	ChangedEnvKeys      []string `json:"changed_env_keys,omitempty"`
	RemovedEnvKeysCount int      `json:"removed_env_keys_count,omitempty"`
}

type dfsImpactInspectJSONV1 struct {
	SchemaVersion       int      `json:"schema_version"`
	ReadOnly            bool     `json:"read_only"`
	Advisory            bool     `json:"advisory"`
	Adapter             string   `json:"adapter"`
	Mode                string   `json:"mode"`
	Decision            string   `json:"decision"`
	BaselineSource      string   `json:"baseline_source"`
	BaselineTree        string   `json:"baseline_tree"`
	CurrentTree         string   `json:"current_tree"`
	Modules             []string `json:"modules"`
	ChangedFilesCount   int      `json:"changed_files_count"`
	TotalTestable       int      `json:"total_testable"`
	SelectedCount       int      `json:"selected_count"`
	RunCount            int      `json:"run_count"`
	ReuseCount          int      `json:"reuse_count"`
	MatchedTriggers     []string `json:"matched_triggers"`
	FallbackReason      string   `json:"fallback_reason"`
	ChangedEnvKeys      []string `json:"changed_env_keys"`
	RemovedEnvKeysCount int      `json:"removed_env_keys_count"`
}

func parseDFSImpactInspectJSON(raw string) (*DFSImpactInspectSummary, string, error) {
	var wire dfsImpactInspectJSONV1
	if err := json.Unmarshal([]byte(strings.TrimSpace(raw)), &wire); err != nil {
		return nil, "", err
	}
	if wire.SchemaVersion != dfsSupportedJSONSchemaVersion {
		return nil, unsupportedSchemaNotice("inspect --impact --json", wire.SchemaVersion), nil
	}
	decision := strings.ToLower(strings.TrimSpace(wire.Decision))
	switch decision {
	case "impact", "reuse_full", "fallback":
	default:
		decision = "unknown"
	}
	modules := filterNonEmptyTrimmed(wire.Modules, 0)
	triggers := filterNonEmptyTrimmed(wire.MatchedTriggers, 0)
	envKeys := sanitizeEnvKeyNames(wire.ChangedEnvKeys, dfsMaxChangedEnvKeys)
	sum := &DFSImpactInspectSummary{
		Adapter:             strings.TrimSpace(wire.Adapter),
		Mode:                strings.TrimSpace(wire.Mode),
		Decision:            decision,
		BaselineSource:      strings.TrimSpace(wire.BaselineSource),
		BaselineTree:        strings.TrimSpace(wire.BaselineTree),
		CurrentTree:         strings.TrimSpace(wire.CurrentTree),
		Modules:             modules,
		ChangedFilesCount:   wire.ChangedFilesCount,
		TotalTestable:       wire.TotalTestable,
		SelectedCount:       wire.SelectedCount,
		RunCount:            wire.RunCount,
		ReuseCount:          wire.ReuseCount,
		MatchedTriggers:     triggers,
		FallbackReason:      redactHostPaths(strings.TrimSpace(wire.FallbackReason)),
		ChangedEnvKeys:      envKeys,
		RemovedEnvKeysCount: wire.RemovedEnvKeysCount,
	}
	return sum, "", nil
}

func filterNonEmptyTrimmed(items []string, limit int) []string {
	var out []string
	for _, item := range items {
		t := strings.TrimSpace(item)
		if t == "" {
			continue
		}
		out = append(out, t)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out
}

func sanitizeEnvKeyNames(items []string, limit int) []string {
	var out []string
	for _, item := range items {
		// 防御性剥离 "=" 及其后的值，确保仅保留环境变量键名。
		key, _, _ := strings.Cut(item, "=")
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		out = append(out, key)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out
}

func (s *Service) inspectDFSImpact(ctx context.Context, bin, repoRoot string) (*DFSImpactInspectSummary, string) {
	res, stdout, _, err := s.runDFSQuickSplit(ctx, bin, repoRoot, []string{"-C", repoRoot, "inspect", "--impact", "--json"}, dfsReadOnlyTimeout)
	if err == nil && res.ExitCode == 0 && strings.TrimSpace(stdout) != "" {
		if sum, notice, parseErr := parseDFSImpactInspectJSON(stdout); parseErr == nil {
			return sum, notice
		}
	}
	return nil, ""
}
