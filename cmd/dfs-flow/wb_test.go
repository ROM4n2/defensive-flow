package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

type wbFake struct{}

func (wbFake) Source() string { return "claude" }
func (wbFake) Edit(_ context.Context, d string, _ workflow.Task, _ string) error {
	return os.WriteFile(filepath.Join(d, "p.go"), []byte("package p\nconst X=1\n"), 0o600)
}

type wbScriptedBuilder struct {
	source string
	edit   func(ctx context.Context, dir string, task workflow.Task, feedback string) error
}

func (b wbScriptedBuilder) Source() string { return b.source }
func (b wbScriptedBuilder) Edit(ctx context.Context, dir string, task workflow.Task, feedback string) error {
	return b.edit(ctx, dir, task, feedback)
}

// writeRunLock 在指定运行目录写入 run.lock，供锁探测、解锁与失败快照用例复用。
func writeRunLock(t *testing.T, dir string, pid int, lockID string) {
	t.Helper()
	host, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(map[string]any{
		"pid":        pid,
		"host":       host,
		"lock_id":    lockID,
		"source":     "cli",
		"operation":  "step",
		"started_at": time.Now().UTC(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "run.lock"), payload, 0o600); err != nil {
		t.Fatal(err)
	}
}

func initCLITestRepo(t *testing.T) (repo string, specPath string, digest string) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("USERPROFILE", root)

	repo = filepath.Join(root, "repo")
	git := func(args ...string) string {
		bin, err := exec.LookPath("git")
		if err != nil {
			t.Fatalf("resolve git: %v", err)
		}
		c := exec.Command(bin, args...)
		c.Dir = repo
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatal(err, string(out))
		}
		return strings.TrimSpace(string(out))
	}
	if err := os.Mkdir(repo, 0o700); err != nil {
		t.Fatal(err)
	}
	git("init", "-b", "main")
	git("config", "user.name", "wb")
	git("config", "user.email", "wb@example.org")
	for name, body := range map[string]string{
		"go.mod":    "module example.org/p\n\ngo 1.26\n",
		"p.go":      "package p\nconst X=0\n",
		"p_test.go": "package p\nimport \"testing\"\nfunc TestX(t *testing.T){if X!=1{t.Fatal(X)}}\n",
	} {
		if err := os.WriteFile(filepath.Join(repo, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	git("add", ".")
	git("commit", "-m", "base")

	task := workflow.Task{
		SchemaVersion: 1,
		Revision:      "1",
		Brief:         "set X=1",
		Acceptance:    "TestX passes",
		ADR:           "adr",
		Plan:          "plan",
		BaseSHA:       git("rev-parse", "HEAD"),
		EditPath:      "p.go",
		Package:       "example.org/p",
		Test:          "TestX",
	}
	taskBytes, err := json.MarshalIndent(task, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	specPath = filepath.Join(root, "task.json")
	if err := os.WriteFile(specPath, taskBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	digest, err = app.NewService(nil).ComputeTaskDigest(task)
	if err != nil {
		t.Fatal(err)
	}
	return repo, specPath, digest
}

func decodeSingleEnvelope[T any](t *testing.T, raw []byte) app.Envelope[T] {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(bytes.TrimSpace(raw)))
	var env app.Envelope[T]
	if err := dec.Decode(&env); err != nil {
		t.Fatalf("expected valid JSON envelope, got err=%v\nraw:\n%s", err, raw)
	}
	var trailing any
	if err := dec.Decode(&trailing); err == nil {
		t.Fatalf("expected single JSON value, got trailing value:\n%s", raw)
	}
	if env.ProtocolVersion != app.ProtocolVersion {
		t.Fatalf("expected protocol_version=%d, got %d", app.ProtocolVersion, env.ProtocolVersion)
	}
	return env
}

func TestMainHelperProcess(t *testing.T) {
	if os.Getenv("DFS_FLOW_TEST_MAIN") != "1" {
		return
	}
	// 仅在存在独立 -- 分隔符时转发参数调用真实 main()。
	for i, arg := range os.Args {
		if arg == "--" {
			os.Args = append([]string{"dfs-flow"}, os.Args[i+1:]...)
			main()
			return
		}
	}
	os.Exit(2)
}

func TestWorkbenchCLIFlowAndStatusParity(t *testing.T) {
	repo, specPath, digest := initCLITestRepo(t)
	root := filepath.Dir(specPath)
	outDir := filepath.Join(root, "wb-run")
	svc := app.NewService(func(string) (app.Builder, error) { return wbFake{}, nil })

	var out bytes.Buffer
	if err := executeWithService([]string{"wb", "init", "--repo", repo, "--spec", specPath, "--out", outDir, "--builder", "claude"}, &out, svc); err != nil {
		t.Fatal(err)
	}

	inspectCLI := func() app.RunView {
		out.Reset()
		if err := executeWithService([]string{"wb", "inspect", "--dir", outDir, "--json"}, &out, svc); err != nil {
			t.Fatal(err)
		}
		env := decodeSingleEnvelope[app.RunView](t, out.Bytes())
		if !env.OK || env.Data == nil {
			t.Fatalf("unexpected inspect envelope: %+v", env)
		}
		return *env.Data
	}

	v := inspectCLI()
	if v.Stage != workflow.Intake || v.Gate != workflow.GateConfirmTask || !v.Actions.CanConfirmTask {
		t.Fatalf("unexpected CLI init view: %+v", v)
	}

	out.Reset()
	if err := executeWithService([]string{"wb", "confirm", "--dir", outDir, "--confirm", digest}, &out, svc); err != nil {
		t.Fatal(err)
	}
	v = inspectCLI()
	if v.Stage != workflow.Build || v.Gate != workflow.GateNone || !v.Actions.CanExecuteStep {
		t.Fatalf("unexpected CLI confirm view: %+v", v)
	}

	out.Reset()
	if err := executeWithService([]string{"wb", "step", "--dir", outDir, "--builder", "claude"}, &out, svc); err != nil {
		t.Fatal(err)
	}
	v = inspectCLI()
	if v.Stage != workflow.Verify || v.Gate != workflow.GateReviewDelivery || !v.Actions.CanConfirmDelivery || v.Progress.AttemptCount != 1 {
		t.Fatalf("unexpected CLI step view: %+v", v)
	}

	out.Reset()
	if err := executeWithService([]string{"wb", "deliver", "--dir", outDir, "--candidate", v.Candidate}, &out, svc); err != nil {
		t.Fatal(err)
	}
	v = inspectCLI()
	if v.Stage != workflow.Complete || v.Gate != workflow.GateNone || v.Actions.CanConfirmDelivery {
		t.Fatalf("unexpected CLI deliver view: %+v", v)
	}

	// 测试 wb return 在 confirm_task 闸门退回任务。
	outDir2 := filepath.Join(root, "wb-return-task")
	out.Reset()
	if err := executeWithService([]string{"wb", "init", "--repo", repo, "--spec", specPath, "--out", outDir2, "--builder", "claude"}, &out, svc); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := executeWithService([]string{"wb", "return", "--dir", outDir2, "--reason", "需求不完整"}, &out, svc); err != nil {
		t.Fatal(err)
	}
	v2 := inspectCLI2(t, &out, outDir2, svc)
	if v2.StopReason != "user_returned" || v2.Stage != workflow.Intake {
		t.Fatalf("unexpected returned task CLI view: %+v", v2)
	}
}

func TestWorkbenchEnvelopeV1AllSubcommands(t *testing.T) {
	repo, specPath, digest := initCLITestRepo(t)
	root := filepath.Dir(specPath)

	svc := app.NewService(func(string) (app.Builder, error) {
		return wbScriptedBuilder{
			source: "claude",
			edit: func(_ context.Context, dir string, _ workflow.Task, feedback string) error {
				if feedback == "" {
					return os.WriteFile(filepath.Join(dir, "p.go"), []byte("package p\nconst X=1\n"), 0o600)
				}
				return os.WriteFile(filepath.Join(dir, "p.go"), []byte("package p\nconst X=1\nconst Y=2\n"), 0o600)
			},
		}, nil
	})

	var out bytes.Buffer

	// 1. wb repo --json (成功与失败)
	if err := executeWithService([]string{"wb", "repo", "--repo", repo, "--json"}, &out, svc); err != nil {
		t.Fatal(err)
	}
	repoEnv := decodeSingleEnvelope[app.RepoInfo](t, out.Bytes())
	if !repoEnv.OK || repoEnv.Command != "wb repo" || repoEnv.Data == nil || !repoEnv.Data.Clean || len(repoEnv.Data.EditPaths) == 0 {
		t.Fatalf("unexpected wb repo envelope: %+v", repoEnv)
	}

	out.Reset()
	if err := executeWithService([]string{"wb", "repo", "--repo", filepath.Join(root, "missing"), "--json"}, &out, svc); err == nil {
		t.Fatal("expected wb repo failure on missing path")
	}
	repoErrEnv := decodeSingleEnvelope[app.RepoInfo](t, out.Bytes())
	if repoErrEnv.OK || repoErrEnv.Error == nil || repoErrEnv.Error.Code != "git" || repoErrEnv.Error.SuggestedAction != app.ActionRefresh {
		t.Fatalf("unexpected wb repo error envelope: %+v", repoErrEnv)
	}

	// 2. wb init --json (成功与参数错误)
	out.Reset()
	if err := executeWithService([]string{"wb", "init", "--json"}, &out, svc); err == nil {
		t.Fatal("expected wb init usage error")
	}
	initErrEnv := decodeSingleEnvelope[app.RunView](t, out.Bytes())
	if initErrEnv.OK || initErrEnv.Command != "wb init" || initErrEnv.Error == nil || initErrEnv.Error.Code != "input" || initErrEnv.Error.SuggestedAction != app.ActionFixInput {
		t.Fatalf("unexpected wb init error envelope: %+v", initErrEnv)
	}

	runDir := filepath.Join(root, "wb-env-run")
	out.Reset()
	if err := executeWithService([]string{"wb", "init", "--repo", repo, "--spec", specPath, "--out", runDir, "--builder", "claude", "--json"}, &out, svc); err != nil {
		t.Fatal(err)
	}
	initEnv := decodeSingleEnvelope[app.RunView](t, out.Bytes())
	if !initEnv.OK || initEnv.Command != "wb init" || initEnv.Data == nil || initEnv.Data.SpecSHA256 != digest {
		t.Fatalf("unexpected wb init envelope: %+v", initEnv)
	}

	// 3. wb inspect --json
	out.Reset()
	if err := executeWithService([]string{"wb", "inspect", "--dir", runDir, "--json"}, &out, svc); err != nil {
		t.Fatal(err)
	}
	inspectEnv := decodeSingleEnvelope[app.RunView](t, out.Bytes())
	if !inspectEnv.OK || inspectEnv.Command != "wb inspect" || inspectEnv.Data == nil || !inspectEnv.Data.Actions.CanConfirmTask {
		t.Fatalf("unexpected wb inspect envelope: %+v", inspectEnv)
	}

	// 4. wb confirm --json (错误 SHA 与正确 SHA)
	out.Reset()
	if err := executeWithService([]string{"wb", "confirm", "--dir", runDir, "--confirm", strings.Repeat("0", 64), "--json"}, &out, svc); err == nil {
		t.Fatal("expected wb confirm stale_gate error")
	}
	confirmErrEnv := decodeSingleEnvelope[app.RunView](t, out.Bytes())
	if confirmErrEnv.OK || confirmErrEnv.Error == nil || confirmErrEnv.Error.Code != "stale_gate" || confirmErrEnv.Error.SuggestedAction != app.ActionRefresh {
		t.Fatalf("unexpected wb confirm error envelope: %+v", confirmErrEnv)
	}

	out.Reset()
	if err := executeWithService([]string{"wb", "confirm", "--dir", runDir, "--confirm", digest, "--json"}, &out, svc); err != nil {
		t.Fatal(err)
	}
	confirmEnv := decodeSingleEnvelope[app.RunView](t, out.Bytes())
	if !confirmEnv.OK || confirmEnv.Command != "wb confirm" || confirmEnv.Data == nil || !confirmEnv.Data.Actions.CanExecuteStep {
		t.Fatalf("unexpected wb confirm envelope: %+v", confirmEnv)
	}

	// 5. wb step --json 第 1 轮 (accepted, review_delivery) + wb return 退回 + 第 2 轮 (accepted)
	out.Reset()
	if err := executeWithService([]string{"wb", "step", "--dir", runDir, "--json"}, &out, svc); err != nil {
		t.Fatal(err)
	}
	step1Env := decodeSingleEnvelope[app.RunView](t, out.Bytes())
	if !step1Env.OK || step1Env.Command != "wb step" || step1Env.Data == nil || step1Env.Data.Gate != workflow.GateReviewDelivery {
		t.Fatalf("unexpected wb step 1 envelope: %+v", step1Env)
	}
	cand1 := step1Env.Data.Candidate

	// 6. wb logs --json (stdout / stderr / offset-tail 互斥)
	out.Reset()
	if err := executeWithService([]string{"wb", "logs", "--dir", runDir, "--attempt", "1", "--stream", "stdout", "--tail", "128", "--json"}, &out, svc); err != nil {
		t.Fatal(err)
	}
	logsEnv := decodeSingleEnvelope[app.LogChunk](t, out.Bytes())
	if !logsEnv.OK || logsEnv.Command != "wb logs" || logsEnv.Data == nil || logsEnv.Data.Total <= 0 {
		t.Fatalf("unexpected wb logs envelope: %+v", logsEnv)
	}

	out.Reset()
	if err := executeWithService([]string{"wb", "logs", "--dir", runDir, "--stream", "stdout", "--offset", "1", "--tail", "2", "--json"}, &out, svc); err == nil {
		t.Fatal("expected wb logs conflict error")
	}
	logsErrEnv := decodeSingleEnvelope[app.LogChunk](t, out.Bytes())
	if logsErrEnv.OK || logsErrEnv.Error == nil || logsErrEnv.Error.Code != "input" || logsErrEnv.Error.SuggestedAction != app.ActionFixInput {
		t.Fatalf("unexpected wb logs error envelope: %+v", logsErrEnv)
	}

	// 7. wb return --json (在 review_delivery 退回候选并继续第 2 轮)
	out.Reset()
	if err := executeWithService([]string{"wb", "return", "--dir", runDir, "--candidate", cand1, "--reason", "please add Y=2", "--json"}, &out, svc); err != nil {
		t.Fatal(err)
	}
	retEnv := decodeSingleEnvelope[app.RunView](t, out.Bytes())
	if !retEnv.OK || retEnv.Command != "wb return" || retEnv.Data == nil || !retEnv.Data.Actions.CanExecuteStep {
		t.Fatalf("unexpected wb return envelope: %+v", retEnv)
	}

	out.Reset()
	if err := executeWithService([]string{"wb", "step", "--dir", runDir, "--json"}, &out, svc); err != nil {
		t.Fatal(err)
	}
	step2Env := decodeSingleEnvelope[app.RunView](t, out.Bytes())
	if !step2Env.OK || step2Env.Data == nil || step2Env.Data.Gate != workflow.GateReviewDelivery || step2Env.Data.Progress.AttemptCount != 2 {
		t.Fatalf("unexpected wb step 2 envelope: %+v", step2Env)
	}
	cand2 := step2Env.Data.Candidate

	// 8. wb diff --json (base, prev, stat-only, path, stale_candidate)
	out.Reset()
	if err := executeWithService([]string{"wb", "diff", "--dir", runDir, "--against", "prev", "--path", "p.go", "--json"}, &out, svc); err != nil {
		t.Fatal(err)
	}
	diffEnv := decodeSingleEnvelope[app.DiffView](t, out.Bytes())
	if !diffEnv.OK || diffEnv.Command != "wb diff" || diffEnv.Data == nil || diffEnv.Data.Against != "prev" || !strings.Contains(diffEnv.Data.Patch, "+const Y=2") {
		t.Fatalf("unexpected wb diff prev envelope: %+v", diffEnv)
	}

	out.Reset()
	if err := executeWithService([]string{"wb", "diff", "--dir", runDir, "--stat-only", "--json"}, &out, svc); err != nil {
		t.Fatal(err)
	}
	statEnv := decodeSingleEnvelope[app.DiffView](t, out.Bytes())
	if !statEnv.OK || statEnv.Data == nil || statEnv.Data.Patch != "" || len(statEnv.Data.Files) != 1 {
		t.Fatalf("unexpected wb diff stat-only envelope: %+v", statEnv)
	}

	out.Reset()
	if err := executeWithService([]string{"wb", "diff", "--dir", runDir, "--candidate", strings.Repeat("a", 40), "--json"}, &out, svc); err == nil {
		t.Fatal("expected stale_candidate error on unregistered SHA")
	}
	diffErrEnv := decodeSingleEnvelope[app.DiffView](t, out.Bytes())
	if diffErrEnv.OK || diffErrEnv.Error == nil || diffErrEnv.Error.Code != "stale_candidate" || diffErrEnv.Error.SuggestedAction != app.ActionRefresh {
		t.Fatalf("unexpected wb diff stale_candidate envelope: %+v", diffErrEnv)
	}

	// 9. wb deliver --json (stale_candidate 与成功交付)
	out.Reset()
	if err := executeWithService([]string{"wb", "deliver", "--dir", runDir, "--candidate", strings.Repeat("b", 40), "--json"}, &out, svc); err == nil {
		t.Fatal("expected stale_candidate error on wb deliver")
	}
	delErrEnv := decodeSingleEnvelope[app.RunView](t, out.Bytes())
	if delErrEnv.OK || delErrEnv.Error == nil || delErrEnv.Error.Code != "stale_candidate" {
		t.Fatalf("unexpected wb deliver error envelope: %+v", delErrEnv)
	}

	out.Reset()
	if err := executeWithService([]string{"wb", "deliver", "--dir", runDir, "--candidate", cand2, "--json"}, &out, svc); err != nil {
		t.Fatal(err)
	}
	delEnv := decodeSingleEnvelope[app.RunView](t, out.Bytes())
	if !delEnv.OK || delEnv.Command != "wb deliver" || delEnv.Data == nil || delEnv.Data.Stage != workflow.Complete {
		t.Fatalf("unexpected wb deliver envelope: %+v", delEnv)
	}
}

// TestWorkbenchJSONFlagAfterPositionalEmitsEnvelope 覆盖 --json 写在游离位置参数之后（flag 解析已停止）时，
// 十个子命令的用法错误分支仍须输出单条合法 Envelope，而不是回落到 stderr 纯文本。
func TestWorkbenchJSONFlagAfterPositionalEmitsEnvelope(t *testing.T) {
	svc := app.NewService(func(string) (app.Builder, error) { return wbFake{}, nil })
	for _, cmd := range []string{"repo", "init", "inspect", "confirm", "step", "diff", "logs", "deliver", "return", "unlock"} {
		var out bytes.Buffer
		args := []string{"wb", cmd, "stray-positional", "--json"}
		if err := executeWithService(args, &out, svc); err == nil {
			t.Fatalf("%v: expected usage error", args)
		}
		env := decodeSingleEnvelope[any](t, out.Bytes())
		if env.OK || env.Command != "wb "+cmd || env.Error == nil || env.Error.Code != "input" || env.Error.SuggestedAction != app.ActionFixInput {
			t.Fatalf("%v: unexpected envelope: %+v", args, env)
		}
	}
}

// TestWorkbenchJSONFlagOnlyWhenParsed 覆盖 --json 只作为解析期真 flag 才算 JSON 意图：
// 被 --builder 当作值的 --json、以及写在 -- 之后的 --json 都必须走纯文本错误路径。
func TestWorkbenchJSONFlagOnlyWhenParsed(t *testing.T) {
	svc := app.NewService(func(string) (app.Builder, error) { return wbFake{}, nil })
	for _, args := range [][]string{
		{"wb", "step", "--builder", "--json"},
		{"wb", "inspect", "--dir", t.TempDir(), "--", "--json"},
	} {
		var out bytes.Buffer
		if err := executeWithService(args, &out, svc); err == nil {
			t.Fatalf("%v: expected usage error", args)
		}
		if out.Len() != 0 {
			t.Fatalf("%v: expected no JSON envelope on stdout, got %q", args, out.String())
		}
	}
}

func TestWorkbenchCLIStepFailureCancelAndUnlock(t *testing.T) {
	repo, specPath, digest := initCLITestRepo(t)
	root := filepath.Dir(specPath)

	// 测试 1：真实进程执行 wb step --json 失败路径（含初始化后非法 builder/已停机或参数错误），确保退出码非 0 且 stderr 为空、stdout 含单个合法 JSON。
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	subInitDir := filepath.Join(root, "wb-sub-step")
	subSvc := app.NewService(func(string) (app.Builder, error) { return wbFake{}, nil })
	var prepOut bytes.Buffer
	if err := executeWithService([]string{"wb", "init", "--repo", repo, "--spec", specPath, "--out", subInitDir, "--builder", "claude"}, &prepOut, subSvc); err != nil {
		t.Fatal(err)
	}
	if err := executeWithService([]string{"wb", "confirm", "--dir", subInitDir, "--confirm", digest}, &prepOut, subSvc); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(exe, "-test.run=^TestMainHelperProcess$", "--", "wb", "step", "--dir", subInitDir, "--builder", "codex", "--json")
	cmd.Env = append(os.Environ(), "DFS_FLOW_TEST_MAIN=1")
	var subOut, subErr bytes.Buffer
	cmd.Stdout = &subOut
	cmd.Stderr = &subErr
	runErr := cmd.Run()
	if runErr == nil {
		t.Fatalf("expected non-zero exit code from main() on wb step --json error")
	}
	if subErr.Len() != 0 {
		t.Fatalf("expected empty stderr in --json mode, got: %q", subErr.String())
	}
	subEnv := decodeSingleEnvelope[app.RunView](t, subOut.Bytes())
	if subEnv.OK || subEnv.Error == nil || subEnv.Error.Code != "input" || subEnv.Error.SuggestedAction != app.ActionFixInput {
		t.Fatalf("unexpected subprocess json envelope: %+v", subEnv)
	}

	// 验证未知子命令与非法 flag 在 --json 模式下仍输出单条合法封套。
	for _, badArgs := range [][]string{
		{"wb", "unknown", "--json"},
		{"wb", "diff", "--dir", subInitDir, "--no-such-flag", "--json"},
	} {
		prepOut.Reset()
		if err := executeWithService(badArgs, &prepOut, subSvc); err == nil {
			t.Fatalf("expected error for %v", badArgs)
		}
		badEnv := decodeSingleEnvelope[any](t, prepOut.Bytes())
		if badEnv.OK || badEnv.Error == nil || badEnv.Error.Code != "input" || badEnv.Error.SuggestedAction != app.ActionFixInput {
			t.Fatalf("unexpected bad-flag envelope for %v: %+v", badArgs, badEnv)
		}
	}

	// 测试 2：wb step --json 执行失败返回 RunView + AppError（含 log_path）。
	runFail := filepath.Join(root, "wb-step-fail")
	failSvc := app.NewService(func(string) (app.Builder, error) {
		return wbScriptedBuilder{
			source: "claude",
			edit: func(_ context.Context, _ string, _ workflow.Task, _ string) error {
				return errors.New("builder boom")
			},
		}, nil
	})
	var out bytes.Buffer
	if err := executeWithService([]string{"wb", "init", "--repo", repo, "--spec", specPath, "--out", runFail, "--builder", "claude"}, &out, failSvc); err != nil {
		t.Fatal(err)
	}
	if err := executeWithService([]string{"wb", "confirm", "--dir", runFail, "--confirm", digest}, &out, failSvc); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := executeWithService([]string{"wb", "step", "--dir", runFail, "--json"}, &out, failSvc); err == nil {
		t.Fatal("expected wb step failure")
	}
	stepFailEnv := decodeSingleEnvelope[app.RunView](t, out.Bytes())
	if stepFailEnv.OK || stepFailEnv.Data == nil || stepFailEnv.Data.StopReason != "executor" || stepFailEnv.Error == nil || stepFailEnv.Error.Code != "executor" || stepFailEnv.Error.SuggestedAction != app.ActionInspectLogs {
		t.Fatalf("expected wb step failure envelope with RunView and AppError, got: %+v", stepFailEnv)
	}
	// fake 执行器不写诊断日志，故 error.log_path 由 internal/app 层用例覆盖，这里只断言 stage 完整。
	if stepFailEnv.Data.Stage == "" {
		t.Fatalf("expected failure envelope to carry stage, got: %+v", stepFailEnv)
	}

	// 测试 3：wb step --json 上下文取消传递与安全收尾落盘。
	runCancel := filepath.Join(root, "wb-step-cancel")
	cancelCtx, cancel := context.WithCancel(t.Context())
	defer cancel()
	cancelSvc := app.NewService(func(string) (app.Builder, error) {
		return wbScriptedBuilder{
			source: "claude",
			edit: func(ctx context.Context, _ string, _ workflow.Task, _ string) error {
				cancel()
				<-ctx.Done()
				return ctx.Err()
			},
		}, nil
	})
	if err := executeWithService([]string{"wb", "init", "--repo", repo, "--spec", specPath, "--out", runCancel, "--builder", "claude"}, &out, cancelSvc); err != nil {
		t.Fatal(err)
	}
	if err := executeWithService([]string{"wb", "confirm", "--dir", runCancel, "--confirm", digest}, &out, cancelSvc); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := executeWithContext(cancelCtx, []string{"wb", "step", "--dir", runCancel, "--json"}, &out, cancelSvc); err == nil {
		t.Fatal("expected wb step cancelled error")
	}
	cancelEnv := decodeSingleEnvelope[app.RunView](t, out.Bytes())
	if cancelEnv.OK || cancelEnv.Data == nil || cancelEnv.Data.StopReason != "cancelled" || cancelEnv.Error == nil || cancelEnv.Error.Code != "cancelled" {
		t.Fatalf("unexpected cancelled wb step envelope: %+v", cancelEnv)
	}
	out.Reset()
	if err := executeWithService([]string{"wb", "inspect", "--dir", runCancel, "--json"}, &out, cancelSvc); err != nil {
		t.Fatal(err)
	}
	afterCancelEnv := decodeSingleEnvelope[app.RunView](t, out.Bytes())
	if afterCancelEnv.Data == nil || afterCancelEnv.Data.Lock.Held || afterCancelEnv.Data.StopReason != "cancelled" {
		t.Fatalf("expected unlocked cancelled run after wb step returns, got: %+v", afterCancelEnv)
	}

	// 测试 4：wb unlock --json 覆盖 stale 解锁、active 拒绝与 --force --reason 强解。
	// 4a. active 锁禁止强制解除；后面用 stale 锁验证默认恢复。
	writeRunLock(t, runCancel, os.Getpid(), "active-lock-1")
	out.Reset()
	if err := executeWithService([]string{"wb", "confirm", "--dir", runCancel, "--confirm", digest, "--json"}, &out, cancelSvc); err == nil {
		t.Fatal("expected run_locked on active lock")
	}
	activeLockedEnv := decodeSingleEnvelope[app.RunView](t, out.Bytes())
	if activeLockedEnv.OK || activeLockedEnv.Error == nil || activeLockedEnv.Error.Code != "run_locked" || activeLockedEnv.Error.SuggestedAction != app.ActionRefresh {
		t.Fatalf("expected run_locked(refresh), got: %+v", activeLockedEnv)
	}

	out.Reset()
	if err := executeWithService([]string{"wb", "unlock", "--dir", runCancel, "--json"}, &out, cancelSvc); err == nil {
		t.Fatal("expected lock_active rejection without --force")
	}
	unlockDenyEnv := decodeSingleEnvelope[app.UnlockResult](t, out.Bytes())
	if unlockDenyEnv.OK || unlockDenyEnv.Error == nil || unlockDenyEnv.Error.Code != "lock_active" || unlockDenyEnv.Error.SuggestedAction != app.ActionRefresh {
		t.Fatalf("expected lock_active envelope, got: %+v", unlockDenyEnv)
	}

	out.Reset()
	if err := executeWithService([]string{"wb", "unlock", "--dir", runCancel, "--force", "--reason", "verified idle operator", "--json"}, &out, cancelSvc); err == nil {
		t.Fatal("active lock must not be forcibly removed")
	}
	forceUnlockEnv := decodeSingleEnvelope[app.UnlockResult](t, out.Bytes())
	if forceUnlockEnv.OK || forceUnlockEnv.Error == nil || forceUnlockEnv.Error.Code != "lock_active" {
		t.Fatalf("unexpected force unlock envelope: %+v", forceUnlockEnv)
	}

	// 4b. stale 锁：触发 run_locked(unlock_stale)，默认 wb unlock 直接解锁。
	writeRunLock(t, runCancel, 99999999, "stale-lock-1")
	out.Reset()
	if err := executeWithService([]string{"wb", "confirm", "--dir", runCancel, "--confirm", digest, "--json"}, &out, cancelSvc); err == nil {
		t.Fatal("expected run_locked on stale lock")
	}
	staleLockedEnv := decodeSingleEnvelope[app.RunView](t, out.Bytes())
	if staleLockedEnv.OK || staleLockedEnv.Error == nil || staleLockedEnv.Error.Code != "run_locked" || staleLockedEnv.Error.SuggestedAction != app.ActionUnlockStale {
		t.Fatalf("expected run_locked(unlock_stale), got: %+v", staleLockedEnv)
	}

	out.Reset()
	if err := executeWithService([]string{"wb", "unlock", "--dir", runCancel, "--json"}, &out, cancelSvc); err != nil {
		t.Fatal(err)
	}
	staleUnlockEnv := decodeSingleEnvelope[app.UnlockResult](t, out.Bytes())
	if !staleUnlockEnv.OK || !staleUnlockEnv.Data.Unlocked || staleUnlockEnv.Data.Forced || staleUnlockEnv.Data.Previous.Status != app.LockStale {
		t.Fatalf("unexpected stale unlock envelope: %+v", staleUnlockEnv)
	}
}

// TestWorkbenchCLIFailureViewsAndGates 覆盖失败封套的只读快照兜底、confirm --run 的嵌套失败语义，
// 以及 return 在任务确认闸门对无效 flag 的显式拒绝。
func TestWorkbenchCLIFailureViewsAndGates(t *testing.T) {
	repo, specPath, digest := initCLITestRepo(t)
	root := filepath.Dir(specPath)
	svc := app.NewService(func(string) (app.Builder, error) { return wbFake{}, nil })
	var out bytes.Buffer

	runDir := filepath.Join(root, "wb-failure-view")
	if err := executeWithService([]string{"wb", "init", "--repo", repo, "--spec", specPath, "--out", runDir, "--builder", "claude"}, &out, svc); err != nil {
		t.Fatal(err)
	}
	if err := executeWithService([]string{"wb", "confirm", "--dir", runDir, "--confirm", digest}, &out, svc); err != nil {
		t.Fatal(err)
	}

	// 1. step 遇 active 锁失败时仍带回只读快照，调用方可据此定位锁状态。
	writeRunLock(t, runDir, os.Getpid(), "active-view-lock")
	out.Reset()
	if err := executeWithService([]string{"wb", "step", "--dir", runDir, "--json"}, &out, svc); err == nil {
		t.Fatal("expected run_locked failure")
	}
	lockedEnv := decodeSingleEnvelope[app.RunView](t, out.Bytes())
	if lockedEnv.OK || lockedEnv.Error == nil || lockedEnv.Error.Code != "run_locked" {
		t.Fatalf("expected run_locked envelope, got: %+v", lockedEnv)
	}
	if lockedEnv.Data == nil || lockedEnv.Data.RunDir == "" || lockedEnv.Data.Lock.Status != app.LockActive {
		t.Fatalf("expected failure envelope to carry latest RunView with active lock, got: %+v", lockedEnv)
	}
	if err := os.Remove(filepath.Join(runDir, "run.lock")); err != nil {
		t.Fatal(err)
	}

	// 2. 运行目录不存在时无快照可用，封套只带 error。
	missingDir := filepath.Join(root, "wb-missing-run")
	out.Reset()
	if err := executeWithService([]string{"wb", "step", "--dir", missingDir, "--json"}, &out, svc); err == nil {
		t.Fatal("expected step failure on missing run dir")
	}
	missingEnv := decodeSingleEnvelope[app.RunView](t, out.Bytes())
	if missingEnv.OK || missingEnv.Data != nil || missingEnv.Error == nil || missingEnv.Error.Code == "" {
		t.Fatalf("expected error-only envelope for unreadable run dir, got: %+v", missingEnv)
	}

	// 3. inspect / return 的 Service 报错同样输出合法封套。
	for _, args := range [][]string{
		{"wb", "inspect", "--dir", missingDir, "--json"},
		{"wb", "return", "--dir", missingDir, "--reason", "路径不存在", "--json"},
	} {
		out.Reset()
		if err := executeWithService(args, &out, svc); err == nil {
			t.Fatalf("%v: expected service error", args)
		}
		env := decodeSingleEnvelope[app.RunView](t, out.Bytes())
		if env.OK || env.Command != "wb "+args[1] || env.Error == nil || env.Error.Code == "" || env.Error.SuggestedAction == "" {
			t.Fatalf("%v: unexpected service error envelope: %+v", args, env)
		}
	}

	// 4. return 在任务确认闸门只退回任务，传 --candidate 必须显式拒绝而不是静默忽略。
	initDir := filepath.Join(root, "wb-return-task-gate")
	if err := executeWithService([]string{"wb", "init", "--repo", repo, "--spec", specPath, "--out", initDir, "--builder", "claude"}, &out, svc); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := executeWithService([]string{"wb", "return", "--dir", initDir, "--reason", "需求不清", "--candidate", strings.Repeat("a", 40), "--json"}, &out, svc); err == nil {
		t.Fatal("expected input error for --candidate at confirm_task gate")
	}
	gateEnv := decodeSingleEnvelope[app.RunView](t, out.Bytes())
	if gateEnv.OK || gateEnv.Error == nil || gateEnv.Error.Code != "input" || gateEnv.Error.SuggestedAction != app.ActionFixInput {
		t.Fatalf("expected input envelope for --candidate at confirm_task gate, got: %+v", gateEnv)
	}

	// 5. confirm --run 的 step 阶段失败仍回显 command=wb confirm，data 为 step 视图。
	failSvc := app.NewService(func(string) (app.Builder, error) {
		return wbScriptedBuilder{
			source: "claude",
			edit: func(_ context.Context, _ string, _ workflow.Task, _ string) error {
				return errors.New("builder boom")
			},
		}, nil
	})
	runNowDir := filepath.Join(root, "wb-confirm-run-fail")
	if err := executeWithService([]string{"wb", "init", "--repo", repo, "--spec", specPath, "--out", runNowDir, "--builder", "claude"}, &out, failSvc); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := executeWithService([]string{"wb", "confirm", "--dir", runNowDir, "--confirm", digest, "--run", "--json"}, &out, failSvc); err == nil {
		t.Fatal("expected confirm --run step failure")
	}
	runNowEnv := decodeSingleEnvelope[app.RunView](t, out.Bytes())
	if runNowEnv.OK || runNowEnv.Command != "wb confirm" || runNowEnv.Error == nil || runNowEnv.Error.Code != "executor" || runNowEnv.Error.SuggestedAction != app.ActionInspectLogs {
		t.Fatalf("unexpected confirm --run failure envelope: %+v", runNowEnv)
	}
	if runNowEnv.Data == nil || runNowEnv.Data.StopReason != "executor" || runNowEnv.Data.Stage == "" {
		t.Fatalf("expected confirm --run failure envelope to carry step RunView, got: %+v", runNowEnv)
	}
	// 6. 非工作台记录（v1 模拟）不可被 Inspect 接受，且不得冒充 step 的失败快照。
	legacyDir := filepath.Join(root, "wb-legacy-sim")
	if err := os.MkdirAll(legacyDir, 0o700); err != nil {
		t.Fatal(err)
	}
	legacyRun := []byte(`{"schema_version":1,"mode":"simulation","stage":"build","brief":"legacy","acceptance":"legacy","events":[]}`)
	if err := os.WriteFile(filepath.Join(legacyDir, "run.json"), legacyRun, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Inspect(legacyDir); err == nil {
		t.Fatal("legacy v1 fixture must be rejected by Inspect")
	}
	out.Reset()
	if err := executeWithService([]string{"wb", "step", "--dir", legacyDir, "--json"}, &out, svc); err == nil {
		t.Fatal("expected step failure on legacy v1 run dir")
	}
	legacyEnv := decodeSingleEnvelope[app.RunView](t, out.Bytes())
	if legacyEnv.OK || legacyEnv.Error == nil || legacyEnv.Data != nil {
		t.Fatalf("expected error-only envelope for non-workbench run dir, got: %+v", legacyEnv)
	}
}

func inspectCLI2(t *testing.T, out *bytes.Buffer, dir string, svc *app.Service) app.RunView {
	t.Helper()
	out.Reset()
	if err := executeWithService([]string{"wb", "inspect", "--dir", dir, "--json"}, out, svc); err != nil {
		t.Fatal(err)
	}
	env := decodeSingleEnvelope[app.RunView](t, out.Bytes())
	if !env.OK || env.Data == nil {
		t.Fatalf("unexpected inspect envelope: %+v", env)
	}
	return *env.Data
}
