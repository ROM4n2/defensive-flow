package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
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

func TestParseDFSReceiptEventsAndSanitizedIssueDraft(t *testing.T) {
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
	repo := t.TempDir()
	runner := fakeDFSRunner{
		handler: func(spec proc.Spec) (proc.Result, string, error) {
			joined := strings.Join(spec.Args, " ")
			switch {
			case joined == "--version":
				return proc.Result{Exited: true, ExitCode: 0}, "dfs-cli 5.4.0\n", nil
			case strings.HasSuffix(joined, "receipt --markdown"):
				return proc.Result{Exited: true, ExitCode: 0}, "## dfs-cli receipt\n", nil
			case strings.HasSuffix(joined, "receipt"):
				return proc.Result{Exited: true, ExitCode: 0}, "receipt: current (scope=all, runner=go, source=executed)\n", nil
			case strings.HasSuffix(joined, "inspect --stats"):
				return proc.Result{Exited: true, ExitCode: 0}, "Totals: runs=2 passed=2\n", nil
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
