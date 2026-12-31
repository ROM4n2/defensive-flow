package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/proc"
)

type fakeDFSRunner struct {
	handler func(spec proc.Spec) (proc.Result, string, error)
}

func (f fakeDFSRunner) Run(_ context.Context, spec proc.Spec) (proc.Result, error) {
	res, out, err := f.handler(spec)
	if spec.Stdout != nil && out != "" {
		_, _ = spec.Stdout.Write([]byte(out))
	}
	return res, err
}

type fakeDFSSplitRunner struct {
	handler func(spec proc.Spec) (proc.Result, string, string, error)
}

func (f fakeDFSSplitRunner) Run(_ context.Context, spec proc.Spec) (proc.Result, error) {
	res, stdout, stderr, err := f.handler(spec)
	if spec.Stdout != nil && stdout != "" {
		_, _ = spec.Stdout.Write([]byte(stdout))
	}
	if spec.Stderr != nil && stderr != "" {
		_, _ = spec.Stderr.Write([]byte(stderr))
	}
	return res, err
}

func TestParseDFSReceiptEventsAndSanitizedIssueDraft(t *testing.T) {
	runParallel(t)
	rawReceipt := `receipt: current (scope=all, runner=go, source=executed)
worktree: dfs-flow @ HEAD 0e2fdb3397 / tree d041e6ff74
verified_at: 2026-12-29T18:30:53+00:00
command: go test ./...
acceptance: none`
	sum := ParseDFSReceiptText(rawReceipt)
	if sum.Status != "current" || sum.Scope != "all" || sum.Runner != "go" || sum.Source != "executed" {
		t.Fatalf("unexpected receipt summary: %+v", sum)
	}
	if sum.Head != "0e2fdb3397" || sum.Tree != "d041e6ff74" || sum.Acceptance != "none" {
		t.Fatalf("unexpected worktree fields: %+v", sum)
	}
	if miss := ParseDFSReceiptText("no receipt recorded"); miss.Status != "missing" {
		t.Fatalf("expected missing status, got %q", miss.Status)
	}

	winSample := "D:" + `\secret\repo\file.go`
	posixSample := "/" + "Users" + "/alice/work/foo.go"
	rawEvents := "CLI events (last 2/2):\n" +
		"  - [2026-12-29T08:08:27+00:00] [warn] unmatched_diff_runner on " + winSample + "\n" +
		"  - [2026-12-29T08:13:04+00:00] [warn] stalled under " + posixSample
	cnt, anomalies := ParseDFSEventsText(rawEvents)
	if cnt != 2 || len(anomalies) != 2 {
		t.Fatalf("expected 2 events, got %d (%v)", cnt, anomalies)
	}
	draft := BuildSanitizedDFSIssueDraft("dfs-cli 5.4.0", anomalies)
	if strings.Contains(draft, "secret") || strings.Contains(draft, "alice") {
		t.Fatalf("host paths were not redacted in draft:\n%s", draft)
	}
	if !strings.Contains(draft, "<host-path>") || !strings.Contains(draft, "<home-path>") {
		t.Fatalf("expected redaction placeholders in draft:\n%s", draft)
	}
}

func TestDFSCLIMissingDegradesSilently(t *testing.T) {
	runParallel(t)
	repo := t.TempDir()
	svc := NewServiceWithDeps(Dependencies{
		IndexStore: NewFileRunIndexStore(filepath.Join(t.TempDir(), "index.json")),
		DiagLog:    NewFileDiagLogStore(filepath.Join(t.TempDir(), "diag.jsonl")),
	})
	svc.dfsLookPath = func(string) (string, error) { return "", errors.New("not found") }

	st, err := svc.InspectDFSStatus(context.Background(), repo)
	if err != nil {
		t.Fatalf("expected nil error when dfs-cli missing, got %v", err)
	}
	if st.Installed || st.HasConfig {
		t.Fatalf("unexpected status: %+v", st)
	}
	if _, err := svc.RunDFSCommand(context.Background(), RunDFSCommandRequest{Repo: repo, Action: "run"}); err == nil {
		t.Fatal("expected error when running command without dfs-cli")
	}
}

func TestDFSCLIInspectRunAllowlistAndTomlGuards(t *testing.T) {
	runParallel(t)
	repo := t.TempDir()
	runner := fakeDFSRunner{
		handler: func(spec proc.Spec) (proc.Result, string, error) {
			joined := strings.Join(spec.Args, " ")
			switch {
			case joined == "--version":
				return proc.Result{Exited: true, ExitCode: 0}, "dfs-cli 5.4.0\n", nil
			case strings.HasSuffix(joined, "receipt --json"):
				return proc.Result{Exited: true, ExitCode: 0}, `{"schema_version":1,"read_only":true,"status":"current","scope":"full","scope_label":"all","runner":"go","source":"executed"}`, nil
			case strings.HasSuffix(joined, "receipt --markdown"):
				return proc.Result{Exited: true, ExitCode: 0}, "## dfs-cli receipt\n", nil
			case strings.HasSuffix(joined, "receipt"):
				return proc.Result{Exited: true, ExitCode: 0}, "receipt: current (scope=all, runner=go, source=executed)\n", nil
			case strings.HasSuffix(joined, "inspect --stats --json"):
				return proc.Result{Exited: true, ExitCode: 0}, `{"schema_version":1,"read_only":true,"status":"ok","totals":{"runs":2,"passed":2},"rates":{},"fallbacks":{},"recent":[]}`, nil
			case strings.HasSuffix(joined, "inspect --stats"):
				return proc.Result{Exited: true, ExitCode: 0}, "Totals: runs=2 passed=2\n", nil
			case strings.HasSuffix(joined, "inspect --events --json"):
				return proc.Result{Exited: true, ExitCode: 0}, `{"schema_version":1,"read_only":true,"max_entries":50,"count":1,"events":[{"timestamp":"2026-12-29","severity":"warn","kind":"test","detail":"sample"}]}`, nil
			case strings.HasSuffix(joined, "inspect --events"):
				return proc.Result{Exited: true, ExitCode: 0}, "  - [2026-12-29] [warn] test\n", nil
			case strings.HasSuffix(joined, "inspect --toml"):
				return proc.Result{Exited: true, ExitCode: 0}, "[tests]\ncommand = [\"go\", \"test\", \"./...\"]\n[NEXT] review before saving\n", nil
			case strings.HasSuffix(joined, "check --mode ci"):
				return proc.Result{Exited: true, ExitCode: 0}, "[PASS] ci clean\n", nil
			case strings.HasSuffix(joined, "run"):
				return proc.Result{Exited: true, ExitCode: 0}, "verified: all\n", nil
			default:
				return proc.Result{Exited: true, ExitCode: 1}, "unexpected args: " + joined, nil
			}
		},
	}
	svc := NewServiceWithDeps(Dependencies{
		Proc:       runner,
		IndexStore: NewFileRunIndexStore(filepath.Join(t.TempDir(), "index.json")),
		DiagLog:    NewFileDiagLogStore(filepath.Join(t.TempDir(), "diag.jsonl")),
	})
	svc.dfsLookPath = func(string) (string, error) { return "dfs-cli", nil }

	// 拒绝白名单外动作。
	if _, err := svc.RunDFSCommand(context.Background(), RunDFSCommandRequest{Repo: repo, Action: "rm -rf /"}); err == nil {
		t.Fatal("expected allowlist rejection for invalid action")
	}

	// 预览初始化 .dfs.toml 提案。
	prev, err := svc.PreviewDFSToml(context.Background(), repo)
	if err != nil {
		t.Fatalf("PreviewDFSToml failed: %v", err)
	}
	if prev.AlreadyExists || !strings.Contains(prev.ProposedContent, "[tests]") || !strings.Contains(prev.Notice, "[NEXT]") {
		t.Fatalf("unexpected preview: %+v", prev)
	}

	// 未确认不得写入。
	if _, err := svc.WriteDFSToml(context.Background(), WriteDFSTomlRequest{Repo: repo, Content: prev.ProposedContent, Confirmed: false}); err == nil {
		t.Fatal("expected confirmation guard error")
	}

	// 确认写入成功。
	st, err := svc.WriteDFSToml(context.Background(), WriteDFSTomlRequest{Repo: repo, Content: prev.ProposedContent, Confirmed: true})
	if err != nil {
		t.Fatalf("WriteDFSToml failed: %v", err)
	}
	if !st.Installed || !st.HasConfig || st.Receipt.Status != "current" || st.EventCount != 1 || st.IssueDraft == "" {
		t.Fatalf("unexpected status after write: %+v", st)
	}

	// 已存在且未允许覆盖时拒绝。
	if _, err := svc.WriteDFSToml(context.Background(), WriteDFSTomlRequest{Repo: repo, Content: "[tests]\n", Confirmed: true, Overwrite: false}); err == nil {
		t.Fatal("expected overwrite conflict error")
	}
	raw, err := os.ReadFile(filepath.Join(repo, ".dfs.toml"))
	if err != nil || !strings.Contains(string(raw), "command = [\"go\", \"test\", \"./...\"]") {
		t.Fatalf("unexpected .dfs.toml contents: %q err=%v", string(raw), err)
	}

	// run 与 check-ci 均成功。
	res, err := svc.RunDFSCommand(context.Background(), RunDFSCommandRequest{Repo: repo, Action: "check-ci"})
	if err != nil || !res.Passed || res.Action != "check-ci" {
		t.Fatalf("check-ci failed: %+v err=%v", res, err)
	}
}

func TestDFSCLIJSONV1ContractAndStderrIsolation(t *testing.T) {
	runParallel(t)
	repo := t.TempDir()
	// 覆盖 receipt --json 四种状态与 impact_summary。
	for _, tc := range []struct {
		name string
		raw  string
		want string
	}{
		{
			name: "current-with-impact",
			raw: `{
				"schema_version": 1, "read_only": true, "has_receipt": true,
				"worktree": "dfs-flow", "head": "abc123", "tree": "def456", "receipt_tree": "def456",
				"status": "current", "scope": "impact", "scope_label": "affected",
				"runner": "go", "source": "mixed", "verified_at": "2026-12-30T07:00:00+00:00",
				"stop_evidence": {"status": "current", "matches_current_tree": true, "is_stop_pass": false, "note": "tree matches"},
				"acceptance": {"status": "none", "verified": false, "note": "not recorded"},
				"impact_summary": {"ran": 2, "reused": 5, "total": 7, "units_count": 7, "triggers_count": 3},
				"cli_notices_count": 1, "future_ignored_field": true
			}`,
			want: "current",
		},
		{name: "expired", raw: `{"schema_version":1,"read_only":true,"status":"expired"}`, want: "expired"},
		{name: "no_evidence", raw: `{"schema_version":1,"read_only":true,"status":"no_evidence"}`, want: "no_evidence"},
		{name: "unknown", raw: `{"schema_version":1,"read_only":true,"status":"mystery"}`, want: "unknown"},
	} {
		sum, err := parseDFSReceiptJSON(tc.raw)
		if err != nil {
			t.Fatalf("%s: unexpected error: %v", tc.name, err)
		}
		if sum.Status != tc.want || sum.ContractMode != "json-v1" || sum.SchemaNotice != "" {
			t.Fatalf("%s: unexpected summary: %+v", tc.name, sum)
		}
		if tc.name == "current-with-impact" {
			if sum.Impact == nil || sum.Impact.Ran != 2 || sum.Impact.Reused != 5 || sum.Impact.Total != 7 || sum.Impact.UnitsCount != 7 || sum.Impact.TriggersCount != 3 {
				t.Fatalf("unexpected impact summary: %+v", sum.Impact)
			}
			if sum.Scope != "affected" || sum.StopEvidenceNote != "tree matches" || sum.ReceiptTree != "def456" {
				t.Fatalf("unexpected mapped fields: %+v", sum)
			}
		}
	}

	// inspect --stats --json：ok / absent / corrupt。
	for _, st := range []string{"ok", "absent", "corrupt"} {
		raw := `{"schema_version":1,"read_only":true,"status":"` + st + `","totals":{"runs":6,"passed":5,"blocked":1,"canceled":0,"timed_out":0},"rates":{"reuse":0.5,"impact":0.25,"unit_reuse":null},"fallbacks":{"env_changed":1},"recent":[{}]}`
		got, text, notice, err := parseDFSStatsJSON(raw)
		if err != nil || notice != "" || got == nil || got.Status != st || text == "" {
			t.Fatalf("stats %s failed: got=%+v text=%q notice=%q err=%v", st, got, text, notice, err)
		}
		if st == "ok" && (got.Runs != 6 || got.Passed != 5 || got.Blocked != 1 || got.RecentCount != 1 || got.Fallbacks["env_changed"] != 1 || got.ReuseRate == nil || *got.ReuseRate != 0.5) {
			t.Fatalf("unexpected ok stats: %+v", got)
		}
	}

	// 验证 stdout JSON 与 stderr 警告严格隔离，且动态路径可正确脱敏。
	winSample := "D:" + `\secret\repo\file.go`
	posixSample := "/" + "Users" + "/alice/work/foo.go"
	runner := fakeDFSSplitRunner{
		handler: func(spec proc.Spec) (proc.Result, string, string, error) {
			joined := strings.Join(spec.Args, " ")
			switch {
			case joined == "--version":
				return proc.Result{Exited: true, ExitCode: 0}, "dfs-cli 5.4.0\n", "", nil
			case strings.HasSuffix(joined, "receipt --json"):
				return proc.Result{Exited: true, ExitCode: 0},
					`{"schema_version":1,"read_only":true,"status":"expired","scope":"full","scope_label":"all","runner":"go","source":"executed","stop_evidence":{"note":"worktree changed"}}`,
					"warning: benign stderr notice\n", nil
			case strings.HasSuffix(joined, "receipt --markdown"):
				return proc.Result{Exited: true, ExitCode: 0}, "## receipt\n", "", nil
			case strings.HasSuffix(joined, "inspect --stats --json"):
				return proc.Result{Exited: true, ExitCode: 0},
					`{"schema_version":1,"read_only":true,"status":"ok","totals":{"runs":3,"passed":3},"rates":{"reuse":0.33,"impact":null,"unit_reuse":null},"fallbacks":{},"recent":[]}`,
					"", nil
			case strings.HasSuffix(joined, "inspect --impact --json"):
				return proc.Result{Exited: true, ExitCode: 0},
					`{"schema_version":1,"read_only":true,"advisory":true,"adapter":"go","mode":"auto","decision":"fallback","baseline_source":"impact_baseline","baseline_tree":"aaa111","current_tree":"bbb222","modules":[".","desktop-native"],"changed_files_count":2,"total_testable":13,"selected_count":0,"run_count":0,"reuse_count":0,"matched_triggers":[],"fallback_reason":"env changed under ` + strings.ReplaceAll(winSample, `\`, `\\`) + `","changed_env_keys":["ANTIGRAVITY_SESSION","BAD_KEY=secret"],"removed_env_keys_count":2}`,
					"stderr warning ignored\n", nil
			case strings.HasSuffix(joined, "inspect --events --json"):
				return proc.Result{Exited: true, ExitCode: 0},
					`{"schema_version":1,"read_only":true,"max_entries":50,"count":2,"events":[{"timestamp":"2026-12-30T01:00:00Z","severity":"warn","kind":"unmatched_diff_runner","detail":"hit ` + strings.ReplaceAll(winSample, `\`, `\\`) + `"},{"timestamp":"2026-12-30T02:00:00Z","kind":"impact_fallback","detail":"seen ` + posixSample + `"}]}`,
					"stderr warning ignored\n", nil
			default:
				return proc.Result{Exited: true, ExitCode: 1}, "", "unexpected args: " + joined, nil
			}
		},
	}
	svc := NewServiceWithDeps(Dependencies{
		Proc:       runner,
		IndexStore: NewFileRunIndexStore(filepath.Join(t.TempDir(), "index.json")),
		DiagLog:    NewFileDiagLogStore(filepath.Join(t.TempDir(), "diag.jsonl")),
	})
	svc.dfsLookPath = func(string) (string, error) { return "dfs-cli", nil }

	st, err := svc.InspectDFSStatus(context.Background(), repo)
	if err != nil {
		t.Fatalf("InspectDFSStatus failed: %v", err)
	}
	if st.Receipt.Status != "expired" || st.Receipt.ContractMode != "json-v1" || st.Receipt.StopEvidenceNote != "worktree changed" {
		t.Fatalf("unexpected receipt status: %+v", st.Receipt)
	}
	if st.Stats == nil || st.Stats.Runs != 3 || st.Stats.Passed != 3 {
		t.Fatalf("unexpected stats: %+v", st.Stats)
	}
	if st.EventCount != 2 || len(st.Events) != 2 || st.Events[0].Kind != "unmatched_diff_runner" {
		t.Fatalf("unexpected events: count=%d events=%+v", st.EventCount, st.Events)
	}
	if strings.Contains(st.IssueDraft, "secret") || strings.Contains(st.IssueDraft, "alice") {
		t.Fatalf("issue draft leaked host path:\n%s", st.IssueDraft)
	}
	if !strings.Contains(st.IssueDraft, "<host-path>") || !strings.Contains(st.IssueDraft, "<home-path>") {
		t.Fatalf("expected redaction placeholders in draft:\n%s", st.IssueDraft)
	}
	if st.ImpactInspect == nil || st.ImpactInspect.Decision != "fallback" || st.ImpactInspect.Mode != "auto" || st.ImpactInspect.TotalTestable != 13 {
		t.Fatalf("unexpected impact inspect: %+v", st.ImpactInspect)
	}
	if !slices.Equal(st.ImpactInspect.Modules, []string{".", "desktop-native"}) {
		t.Fatalf("unexpected impact modules: %v", st.ImpactInspect.Modules)
	}
	if !slices.Equal(st.ImpactInspect.ChangedEnvKeys, []string{"ANTIGRAVITY_SESSION", "BAD_KEY"}) || st.ImpactInspect.RemovedEnvKeysCount != 2 {
		t.Fatalf("expected sanitized env key names only, got keys=%v removed=%d", st.ImpactInspect.ChangedEnvKeys, st.ImpactInspect.RemovedEnvKeysCount)
	}
	if strings.Contains(st.ImpactInspect.FallbackReason, "secret") || !strings.Contains(st.ImpactInspect.FallbackReason, "<host-path>") {
		t.Fatalf("expected redacted fallback reason, got %q", st.ImpactInspect.FallbackReason)
	}
}

func TestDFSCLISchemaV2FailClosedWithoutTextFallback(t *testing.T) {
	runParallel(t)
	repo := t.TempDir()
	var calls []string
	runner := fakeDFSSplitRunner{
		handler: func(spec proc.Spec) (proc.Result, string, string, error) {
			joined := strings.Join(spec.Args, " ")
			calls = append(calls, joined)
			switch {
			case joined == "--version":
				return proc.Result{Exited: true, ExitCode: 0}, "dfs-cli 6.0.0\n", "", nil
			case strings.HasSuffix(joined, "receipt --json"):
				return proc.Result{Exited: true, ExitCode: 0}, `{"schema_version":2,"read_only":true,"status":"current"}`, "", nil
			case strings.HasSuffix(joined, "receipt --markdown"):
				return proc.Result{Exited: true, ExitCode: 0}, "", "", nil
			case strings.HasSuffix(joined, "inspect --stats --json"):
				return proc.Result{Exited: true, ExitCode: 0}, `{"schema_version":2,"read_only":true,"status":"ok"}`, "", nil
			case strings.HasSuffix(joined, "inspect --impact --json"):
				return proc.Result{Exited: true, ExitCode: 0}, `{"schema_version":2,"read_only":true,"decision":"impact"}`, "", nil
			case strings.HasSuffix(joined, "inspect --events --json"):
				return proc.Result{Exited: true, ExitCode: 0}, `{"schema_version":2,"read_only":true,"events":[]}`, "", nil
			default:
				t.Fatalf("unexpected fallback command called for schema v2: %s", joined)
				return proc.Result{Exited: true, ExitCode: 1}, "", "", nil
			}
		},
	}
	svc := NewServiceWithDeps(Dependencies{
		Proc:       runner,
		IndexStore: NewFileRunIndexStore(filepath.Join(t.TempDir(), "index.json")),
		DiagLog:    NewFileDiagLogStore(filepath.Join(t.TempDir(), "diag.jsonl")),
	})
	svc.dfsLookPath = func(string) (string, error) { return "dfs-cli", nil }

	st, err := svc.InspectDFSStatus(context.Background(), repo)
	if err != nil {
		t.Fatalf("InspectDFSStatus failed: %v", err)
	}
	if st.Receipt.Status != "unknown" || st.Receipt.ContractMode != "schema-unsupported" {
		t.Fatalf("expected fail-closed unknown status, got %+v", st.Receipt)
	}
	if st.Receipt.SchemaNotice == "" || st.SchemaNotice == "" || st.Stats != nil || len(st.Events) != 0 {
		t.Fatalf("expected schema notice and nil stats/events, got %+v", st)
	}
	if st.ImpactInspect != nil || !strings.Contains(st.SchemaNotice, "inspect --impact --json") {
		t.Fatalf("expected fail-closed impact inspect notice, got impact=%+v notice=%q", st.ImpactInspect, st.SchemaNotice)
	}
	if slices.ContainsFunc(calls, func(c string) bool { return strings.HasSuffix(c, " receipt") || strings.HasSuffix(c, "inspect --stats") || strings.HasSuffix(c, "inspect --events") }) {
		t.Fatalf("legacy text fallback must not run on schema_version mismatch: %v", calls)
	}
}

func TestDFSCLILegacyUnsupportedJSONFlagFallsBackToText(t *testing.T) {
	runParallel(t)
	repo := t.TempDir()
	runner := fakeDFSSplitRunner{
		handler: func(spec proc.Spec) (proc.Result, string, string, error) {
			joined := strings.Join(spec.Args, " ")
			switch {
			case joined == "--version":
				return proc.Result{Exited: true, ExitCode: 0}, "dfs-cli 5.3.0\n", "", nil
			case strings.HasSuffix(joined, "--json"):
				return proc.Result{Exited: true, ExitCode: 2}, "", "flag provided but not defined: --json\n", nil
			case strings.HasSuffix(joined, "receipt --markdown"):
				return proc.Result{Exited: true, ExitCode: 0}, "## legacy\n", "", nil
			case strings.HasSuffix(joined, "receipt"):
				return proc.Result{Exited: true, ExitCode: 0}, "receipt: current (scope=all, runner=go, source=executed)\n", "", nil
			case strings.HasSuffix(joined, "inspect --stats"):
				return proc.Result{Exited: true, ExitCode: 0}, "Totals: runs=1 passed=1\n", "", nil
			case strings.HasSuffix(joined, "inspect --events"):
				return proc.Result{Exited: true, ExitCode: 0}, "  - [2026-12-29] [warn] old-event\n", "", nil
			default:
				return proc.Result{Exited: true, ExitCode: 1}, "", "unexpected: " + joined, nil
			}
		},
	}
	svc := NewServiceWithDeps(Dependencies{
		Proc:       runner,
		IndexStore: NewFileRunIndexStore(filepath.Join(t.TempDir(), "index.json")),
		DiagLog:    NewFileDiagLogStore(filepath.Join(t.TempDir(), "diag.jsonl")),
	})
	svc.dfsLookPath = func(string) (string, error) { return "dfs-cli", nil }

	st, err := svc.InspectDFSStatus(context.Background(), repo)
	if err != nil {
		t.Fatalf("InspectDFSStatus failed: %v", err)
	}
	if st.Receipt.Status != "current" || st.Receipt.ContractMode != "legacy-text" {
		t.Fatalf("expected legacy-text fallback current, got %+v", st.Receipt)
	}
	if st.StatsRaw != "Totals: runs=1 passed=1" || st.EventCount != 1 {
		t.Fatalf("unexpected legacy stats/events: %+v", st)
	}
	if st.ImpactInspect != nil {
		t.Fatalf("expected nil impact inspect on legacy CLI, got %+v", st.ImpactInspect)
	}
}

func TestDFSCLIExtractTomlAdvisoryHeader(t *testing.T) {
	runParallel(t)
	raw := "# Advisory proposal only: existing .dfs.toml was preserved and not modified.\n" +
		"[tests]\ncommand = [\"go\", \"test\", \"./...\"]\n" +
		"[BLOCK] nested projects require a reviewed whole-repository command\n" +
		"[NEXT] review before saving\n"
	tomlContent, notice := ExtractDFSTomlProposal(raw)
	if strings.Contains(tomlContent, "Advisory proposal only") || strings.Contains(tomlContent, "[BLOCK]") || strings.Contains(tomlContent, "[NEXT]") {
		t.Fatalf("notice lines leaked into toml content:\n%s", tomlContent)
	}
	if !strings.Contains(tomlContent, "command = [\"go\", \"test\", \"./...\"]") {
		t.Fatalf("expected clean TOML body, got:\n%s", tomlContent)
	}
	for _, want := range []string{"Advisory proposal only:", "[BLOCK]", "[NEXT]"} {
		if !strings.Contains(notice, want) {
			t.Fatalf("expected %q in notice, got:\n%s", want, notice)
		}
	}
}

func TestDFSCLIPreviewTomlExistingIncludesAdvisory(t *testing.T) {
	runParallel(t)
	repo := t.TempDir()
	existing := "[tests]\ncommand = [\"go\", \"test\", \"./...\"]\n"
	if err := os.WriteFile(filepath.Join(repo, ".dfs.toml"), []byte(existing), 0o600); err != nil {
		t.Fatalf("write existing .dfs.toml: %v", err)
	}
	runner := fakeDFSRunner{
		handler: func(spec proc.Spec) (proc.Result, string, error) {
			joined := strings.Join(spec.Args, " ")
			if strings.HasSuffix(joined, "inspect --toml") {
				return proc.Result{Exited: true, ExitCode: 1},
					"# Advisory proposal only: existing .dfs.toml was preserved and not modified.\n[tests]\ncommand = [\"go\", \"test\", \"./...\"]\n\n[tests.cache]\nstrict_env = true\n[BLOCK] nested projects\n",
					nil
			}
			return proc.Result{Exited: true, ExitCode: 1}, "unexpected: " + joined, nil
		},
	}
	svc := NewServiceWithDeps(Dependencies{
		Proc:       runner,
		IndexStore: NewFileRunIndexStore(filepath.Join(t.TempDir(), "index.json")),
		DiagLog:    NewFileDiagLogStore(filepath.Join(t.TempDir(), "diag.jsonl")),
	})
	svc.dfsLookPath = func(string) (string, error) { return "dfs-cli", nil }

	prev, err := svc.PreviewDFSToml(context.Background(), repo)
	if err != nil {
		t.Fatalf("PreviewDFSToml failed: %v", err)
	}
	if !prev.AlreadyExists || prev.ExistingContent != existing || prev.ProposedContent != existing {
		t.Fatalf("existing .dfs.toml must stay preserved as default proposal: %+v", prev)
	}
	if !strings.Contains(prev.AdvisoryProposal, "strict_env = true") {
		t.Fatalf("expected advisory proposal, got %q", prev.AdvisoryProposal)
	}
	if !strings.Contains(prev.AdvisoryNotice, "Advisory proposal only:") || !strings.Contains(prev.AdvisoryNotice, "[BLOCK]") {
		t.Fatalf("expected advisory notice, got %q", prev.AdvisoryNotice)
	}
}
