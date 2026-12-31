package app

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/proc"
)

const dfsSupportedJSONSchemaVersion = 1

// DFSImpactSummary 描述 Flow 自有的脱敏影响选择计数字段（不暴露内部单元名）。
type DFSImpactSummary struct {
	Ran           int `json:"ran"`
	Reused        int `json:"reused"`
	Total         int `json:"total"`
	UnitsCount    int `json:"units_count"`
	TriggersCount int `json:"triggers_count"`
}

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

// DFSStatsSummary 描述 Flow 自有的结构化运行统计摘要。
type DFSStatsSummary struct {
	Status        string         `json:"status"` // ok | absent | corrupt | unknown
	Runs          int            `json:"runs"`
	Passed        int            `json:"passed"`
	Blocked       int            `json:"blocked"`
	Canceled      int            `json:"canceled"`
	TimedOut      int            `json:"timed_out"`
	ReuseRate     *float64       `json:"reuse_rate,omitempty"`
	ImpactRate    *float64       `json:"impact_rate,omitempty"`
	UnitReuseRate *float64       `json:"unit_reuse_rate,omitempty"`
	Fallbacks     map[string]int `json:"fallbacks,omitempty"`
	RecentCount   int            `json:"recent_count"`
}

// DFSEventSummary 描述 Flow 自有的结构化 CLI 摩擦/观测事件摘要。
type DFSEventSummary struct {
	Timestamp string `json:"timestamp"`
	Severity  string `json:"severity,omitempty"`
	Kind      string `json:"kind"`
	Command   string `json:"command,omitempty"`
	Version   string `json:"version,omitempty"`
	Detail    string `json:"detail,omitempty"`
}

// 以下 v1 wire struct 严格保持包内未导出，禁止外部层直接耦合 dfs-cli JSON 协议。
type dfsReceiptJSONV1 struct {
	SchemaVersion           int                   `json:"schema_version"`
	ReadOnly                bool                  `json:"read_only"`
	HasReceipt              bool                  `json:"has_receipt"`
	Worktree                string                `json:"worktree"`
	Head                    string                `json:"head"`
	Tree                    string                `json:"tree"`
	ReceiptTree             string                `json:"receipt_tree"`
	BaselineTree            string                `json:"baseline_tree"`
	Status                  string                `json:"status"`
	Scope                   string                `json:"scope"`
	ScopeLabel              string                `json:"scope_label"`
	Runner                  string                `json:"runner"`
	Source                  string                `json:"source"`
	VerifiedAt              string                `json:"verified_at"`
	CommandStatus           string                `json:"command_status"`
	ConfigCommandConfigured bool                  `json:"config_command_configured"`
	StopEvidence            dfsStopEvidenceJSONV1 `json:"stop_evidence"`
	Acceptance              dfsAcceptanceJSONV1   `json:"acceptance"`
	ImpactSummary           *dfsImpactJSONV1      `json:"impact_summary"`
	CLINoticesCount         int                   `json:"cli_notices_count"`
}

type dfsStopEvidenceJSONV1 struct {
	Status             string `json:"status"`
	MatchesCurrentTree bool   `json:"matches_current_tree"`
	IsStopPass         bool   `json:"is_stop_pass"`
	Note               string `json:"note"`
}

type dfsAcceptanceJSONV1 struct {
	Status   string `json:"status"`
	Verified bool   `json:"verified"`
	Note     string `json:"note"`
}

type dfsImpactJSONV1 struct {
	Ran           int `json:"ran"`
	Reused        int `json:"reused"`
	Total         int `json:"total"`
	UnitsCount    int `json:"units_count"`
	TriggersCount int `json:"triggers_count"`
}

type dfsStatsJSONV1 struct {
	SchemaVersion int               `json:"schema_version"`
	ReadOnly      bool              `json:"read_only"`
	Status        string            `json:"status"`
	Totals        dfsStatsTotalsV1  `json:"totals"`
	Rates         dfsStatsRatesV1   `json:"rates"`
	Fallbacks     map[string]int    `json:"fallbacks"`
	Recent        []json.RawMessage `json:"recent"`
}

type dfsStatsTotalsV1 struct {
	Runs     int `json:"runs"`
	Passed   int `json:"passed"`
	Blocked  int `json:"blocked"`
	Canceled int `json:"canceled"`
	TimedOut int `json:"timed_out"`
}

type dfsStatsRatesV1 struct {
	Reuse     *float64 `json:"reuse"`
	Impact    *float64 `json:"impact"`
	UnitReuse *float64 `json:"unit_reuse"`
}

type dfsEventsJSONV1 struct {
	SchemaVersion int             `json:"schema_version"`
	ReadOnly      bool            `json:"read_only"`
	MaxEntries    int             `json:"max_entries"`
	Count         int             `json:"count"`
	Events        []dfsEventV1Row `json:"events"`
}

type dfsEventV1Row struct {
	Timestamp string `json:"timestamp"`
	Severity  string `json:"severity"`
	Kind      string `json:"kind"`
	Command   string `json:"command"`
	Version   string `json:"version"`
	Detail    string `json:"detail"`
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

func unsupportedSchemaNotice(surface string, got int) string {
	return fmt.Sprintf("dfs-cli %s 返回未支持的 schema_version=%d（当前仅支持 v%d），已 fail-closed，请升级工作台。", surface, got, dfsSupportedJSONSchemaVersion)
}

func isUnsupportedJSONFlag(res proc.Result, stdout, stderr string) bool {
	if res.ExitCode == 0 {
		return false
	}
	combined := strings.ToLower(stdout + "\n" + stderr)
	if !strings.Contains(combined, "--json") {
		return false
	}
	return strings.Contains(combined, "unknown flag") ||
		strings.Contains(combined, "flag provided but not defined") ||
		strings.Contains(combined, "unrecognized") ||
		strings.Contains(combined, "unexpected argument")
}

func parseDFSReceiptJSON(raw string) (DFSReceiptSummary, error) {
	var wire dfsReceiptJSONV1
	if err := json.Unmarshal([]byte(strings.TrimSpace(raw)), &wire); err != nil {
		return DFSReceiptSummary{}, err
	}
	if wire.SchemaVersion != dfsSupportedJSONSchemaVersion {
		return DFSReceiptSummary{
			Status:       "unknown",
			ContractMode: "schema-unsupported",
			SchemaNotice: unsupportedSchemaNotice("receipt --json", wire.SchemaVersion),
		}, nil
	}
	status := strings.ToLower(strings.TrimSpace(wire.Status))
	switch status {
	case "current", "expired", "no_evidence", "unknown":
	default:
		status = "unknown"
	}
	scope := strings.TrimSpace(wire.ScopeLabel)
	if scope == "" {
		scope = strings.TrimSpace(wire.Scope)
	}
	acceptance := strings.TrimSpace(wire.Acceptance.Status)
	if note := strings.TrimSpace(wire.Acceptance.Note); note != "" && note != "not recorded" {
		if acceptance != "" {
			acceptance += " (" + note + ")"
		} else {
			acceptance = note
		}
	}
	var impact *DFSImpactSummary
	if wire.ImpactSummary != nil {
		impact = &DFSImpactSummary{
			Ran:           wire.ImpactSummary.Ran,
			Reused:        wire.ImpactSummary.Reused,
			Total:         wire.ImpactSummary.Total,
			UnitsCount:    wire.ImpactSummary.UnitsCount,
			TriggersCount: wire.ImpactSummary.TriggersCount,
		}
	}
	summary := DFSReceiptSummary{
		Status:           status,
		Scope:            scope,
		Runner:           strings.TrimSpace(wire.Runner),
		Source:           strings.TrimSpace(wire.Source),
		Worktree:         strings.TrimSpace(wire.Worktree),
		Head:             strings.TrimSpace(wire.Head),
		Tree:             strings.TrimSpace(wire.Tree),
		ReceiptTree:      strings.TrimSpace(wire.ReceiptTree),
		VerifiedAt:       strings.TrimSpace(wire.VerifiedAt),
		Acceptance:       acceptance,
		StopEvidenceNote: strings.TrimSpace(wire.StopEvidence.Note),
		ContractMode:     "json-v1",
		Impact:           impact,
	}
	summary.RawText = formatDFSReceiptSummary(summary)
	return summary, nil
}

func formatDFSReceiptSummary(sum DFSReceiptSummary) string {
	var b strings.Builder
	fmt.Fprintf(&b, "receipt: %s", sum.Status)
	var meta []string
	if sum.Scope != "" {
		meta = append(meta, "scope="+sum.Scope)
	}
	if sum.Runner != "" {
		meta = append(meta, "runner="+sum.Runner)
	}
	if sum.Source != "" {
		meta = append(meta, "source="+sum.Source)
	}
	if len(meta) > 0 {
		fmt.Fprintf(&b, " (%s)", strings.Join(meta, ", "))
	}
	if sum.Worktree != "" || sum.Head != "" || sum.Tree != "" {
		fmt.Fprintf(&b, "\nworktree: %s @ HEAD %s / tree %s", sum.Worktree, sum.Head, sum.Tree)
	}
	if sum.VerifiedAt != "" {
		fmt.Fprintf(&b, "\nverified_at: %s", sum.VerifiedAt)
	}
	if sum.Acceptance != "" {
		fmt.Fprintf(&b, "\nacceptance: %s", sum.Acceptance)
	}
	return b.String()
}

func parseDFSStatsJSON(raw string) (*DFSStatsSummary, string, string, error) {
	var wire dfsStatsJSONV1
	if err := json.Unmarshal([]byte(strings.TrimSpace(raw)), &wire); err != nil {
		return nil, "", "", err
	}
	if wire.SchemaVersion != dfsSupportedJSONSchemaVersion {
		return nil, "", unsupportedSchemaNotice("inspect --stats --json", wire.SchemaVersion), nil
	}
	status := strings.ToLower(strings.TrimSpace(wire.Status))
	if status == "" {
		status = "unknown"
	}
	sum := &DFSStatsSummary{
		Status:        status,
		Runs:          wire.Totals.Runs,
		Passed:        wire.Totals.Passed,
		Blocked:       wire.Totals.Blocked,
		Canceled:      wire.Totals.Canceled,
		TimedOut:      wire.Totals.TimedOut,
		ReuseRate:     wire.Rates.Reuse,
		ImpactRate:    wire.Rates.Impact,
		UnitReuseRate: wire.Rates.UnitReuse,
		RecentCount:   len(wire.Recent),
	}
	if len(wire.Fallbacks) > 0 {
		sum.Fallbacks = maps.Clone(wire.Fallbacks)
	}
	return sum, formatDFSStatsSummary(sum), "", nil
}

func formatDFSStatsSummary(st *DFSStatsSummary) string {
	if st == nil {
		return ""
	}
	if st.Status != "ok" {
		return "stats: " + st.Status
	}
	var b strings.Builder
	fmt.Fprintf(&b, "runs=%d passed=%d blocked=%d canceled=%d timed_out=%d", st.Runs, st.Passed, st.Blocked, st.Canceled, st.TimedOut)
	if len(st.Fallbacks) > 0 {
		keys := slices.Sorted(maps.Keys(st.Fallbacks))
		var parts []string
		for _, k := range keys {
			parts = append(parts, fmt.Sprintf("%s=%d", k, st.Fallbacks[k]))
		}
		fmt.Fprintf(&b, " fallbacks=[%s]", strings.Join(parts, ", "))
	}
	return b.String()
}

func parseDFSEventsJSON(raw string) ([]DFSEventSummary, []string, string, string, error) {
	var wire dfsEventsJSONV1
	if err := json.Unmarshal([]byte(strings.TrimSpace(raw)), &wire); err != nil {
		return nil, nil, "", "", err
	}
	if wire.SchemaVersion != dfsSupportedJSONSchemaVersion {
		return nil, nil, "", unsupportedSchemaNotice("inspect --events --json", wire.SchemaVersion), nil
	}
	events := make([]DFSEventSummary, 0, len(wire.Events))
	anomalies := make([]string, 0, len(wire.Events))
	var lines []string
	for _, row := range wire.Events {
		ev := DFSEventSummary{
			Timestamp: strings.TrimSpace(row.Timestamp),
			Severity:  strings.TrimSpace(row.Severity),
			Kind:      strings.TrimSpace(row.Kind),
			Command:   strings.TrimSpace(row.Command),
			Version:   strings.TrimSpace(row.Version),
			Detail:    strings.TrimSpace(row.Detail),
		}
		events = append(events, ev)
		var parts []string
		if ev.Timestamp != "" {
			parts = append(parts, "["+ev.Timestamp+"]")
		}
		if ev.Severity != "" {
			parts = append(parts, "["+ev.Severity+"]")
		}
		if ev.Kind != "" {
			parts = append(parts, ev.Kind)
		}
		if ev.Detail != "" {
			parts = append(parts, ev.Detail)
		}
		line := strings.Join(parts, " ")
		anomalies = append(anomalies, line)
		lines = append(lines, "- "+line)
	}
	return events, anomalies, strings.Join(lines, "\n"), "", nil
}

const dfsMaxChangedEnvKeys = 20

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

func (s *Service) runDFSQuickSplit(ctx context.Context, bin, dir string, args []string, timeout time.Duration) (proc.Result, string, string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	stdout := &boundedBuffer{max: dfsMaxOutputBytes}
	stderr := &boundedBuffer{max: dfsMaxOutputBytes}
	res, err := s.proc.Run(cctx, proc.Spec{
		Path:           bin,
		Args:           args,
		Dir:            dir,
		Stdout:         stdout,
		Stderr:         stderr,
		CeilingTimeout: timeout,
	})
	return res, stdout.String(), stderr.String(), err
}

func (s *Service) inspectDFSReceipt(ctx context.Context, bin, repoRoot string) DFSReceiptSummary {
	res, stdout, stderr, err := s.runDFSQuickSplit(ctx, bin, repoRoot, []string{"-C", repoRoot, "receipt", "--json"}, dfsReadOnlyTimeout)
	if err == nil && res.ExitCode == 0 && strings.TrimSpace(stdout) != "" {
		if sum, parseErr := parseDFSReceiptJSON(stdout); parseErr == nil {
			return sum
		}
	}
	if isUnsupportedJSONFlag(res, stdout, stderr) {
		_, recOut, _ := s.runDFSQuick(ctx, bin, repoRoot, []string{"-C", repoRoot, "receipt"}, dfsReadOnlyTimeout)
		sum := ParseDFSReceiptText(recOut)
		sum.ContractMode = "legacy-text"
		return sum
	}
	return DFSReceiptSummary{Status: "unknown", ContractMode: "json-error", RawText: firstNonEmptyLine(stderr + "\n" + stdout)}
}

func (s *Service) inspectDFSStats(ctx context.Context, bin, repoRoot string) (summary *DFSStatsSummary, raw, schemaNotice string) {
	res, stdout, stderr, err := s.runDFSQuickSplit(ctx, bin, repoRoot, []string{"-C", repoRoot, "inspect", "--stats", "--json"}, dfsReadOnlyTimeout)
	if err == nil && res.ExitCode == 0 && strings.TrimSpace(stdout) != "" {
		if sum, text, notice, parseErr := parseDFSStatsJSON(stdout); parseErr == nil {
			return sum, text, notice
		}
	}
	if isUnsupportedJSONFlag(res, stdout, stderr) {
		if _, statsOut, textErr := s.runDFSQuick(ctx, bin, repoRoot, []string{"-C", repoRoot, "inspect", "--stats"}, dfsReadOnlyTimeout); textErr == nil {
			return nil, statsOut, ""
		}
	}
	return nil, "", ""
}

func (s *Service) inspectDFSEvents(ctx context.Context, bin, repoRoot string) (events []DFSEventSummary, anomalies []string, raw, schemaNotice string) {
	res, stdout, stderr, err := s.runDFSQuickSplit(ctx, bin, repoRoot, []string{"-C", repoRoot, "inspect", "--events", "--json"}, dfsReadOnlyTimeout)
	if err == nil && res.ExitCode == 0 && strings.TrimSpace(stdout) != "" {
		if evs, anom, text, notice, parseErr := parseDFSEventsJSON(stdout); parseErr == nil {
			return evs, anom, text, notice
		}
	}
	if isUnsupportedJSONFlag(res, stdout, stderr) {
		if _, eventsOut, textErr := s.runDFSQuick(ctx, bin, repoRoot, []string{"-C", repoRoot, "inspect", "--events"}, dfsReadOnlyTimeout); textErr == nil {
			_, parsed := ParseDFSEventsText(eventsOut)
			return nil, parsed, eventsOut, ""
		}
	}
	return nil, nil, "", ""
}
