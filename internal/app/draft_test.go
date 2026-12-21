package app

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

type fakeDraftInvoker struct {
	reply string
}

func (f fakeDraftInvoker) Invoke(_ context.Context, _ executor.InvokeRequest) (executor.InvokeResult, error) {
	return executor.InvokeResult{Text: f.reply}, nil
}

func TestExtractPlannerContractAndFallback(t *testing.T) {
	md := "# 实现方案\n\n步骤1\n\n```dfs-contract\n{\"brief\":\"修复登录超时\",\"acceptance\":\"所有测试通过\",\"verify\":{\"kind\":\"command\",\"command\":[\"go\",\"test\",\"./...\"]},\"scope\":[\"internal/auth\"]}\n```\n"
	prop, found, err := ExtractPlannerContract(md)
	if !found || err != nil {
		t.Fatalf("expected valid contract block, found=%v err=%v", found, err)
	}
	if prop.Brief != "修复登录超时" || prop.Verify == nil || !slices.Equal(prop.Verify.Command, []string{"go", "test", "./..."}) {
		t.Fatalf("unexpected proposal: %+v", prop)
	}

	if _, found, err := ExtractPlannerContract("# 普通方案无契约块"); found || err != nil {
		t.Fatalf("expected not found without error, got found=%v err=%v", found, err)
	}

	if _, found, err := ExtractPlannerContract("```dfs-contract\n{bad-json\n```"); !found || err == nil {
		t.Fatalf("expected found=true and parse error on invalid JSON, got found=%v err=%v", found, err)
	}
}

func TestDraftLifecycleInitPlanExtractAndFreeze(t *testing.T) {
	repo, _, _ := makeRepoFixture(t)
	if err := os.WriteFile(filepath.Join(repo, "go.mod"), []byte("module example.com/draft\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	base := t.TempDir()
	t.Setenv("DFS_FLOW_CONFIG_DIR", filepath.Join(base, "config"))
	t.Setenv("DFS_FLOW_RUNS_DIR", filepath.Join(base, "runs"))

	var hookEvents []HookEventName
	hook := &stubHook{id: "test-hook", events: []HookEventName{HookRunCreated, HookPlanConfirmed}}
	inv := fakeDraftInvoker{
		reply: "# 方案\n\n1. 修改 foo.go\n\n```dfs-contract\n{\"brief\":\"优化解析器\",\"acceptance\":\"边界测试全绿\",\"verify\":{\"kind\":\"command\",\"command\":[\"go\",\"test\",\"./...\"]},\"scope\":[]}\n```\n",
	}
	svc := NewServiceWithDeps(Dependencies{
		Invoker: inv,
		Hooks:   []LifecycleHook{hook},
	})
	ctx := t.Context()

	// 1. 零表单初始化草稿（不传 brief/acceptance/verify），应自动创建运行目录并无 task.json。
	draftView, err := svc.InitDraft(ctx, InitDraftRequest{Repo: repo})
	if err != nil {
		t.Fatalf("InitDraft failed: %v", err)
	}
	if draftView.ContractFrozen || draftView.Draft == nil || !draftView.Actions.CanEditDraft {
		t.Fatalf("expected unfrozen draft view, got %+v", draftView)
	}
	if _, err := os.Stat(filepath.Join(draftView.RunDir, "task.json")); !os.IsNotExist(err) {
		t.Fatalf("draft run must not create task.json before ConfirmPlan, err=%v", err)
	}
	if !slices.Equal(draftView.Draft.Verify.Command, []string{"go", "test", "./..."}) {
		t.Fatalf("expected auto-detected Go verify command, got %+v", draftView.Draft.Verify)
	}

	// 2. RunPlan 提取 ```dfs-contract 更新 draft.json 并进入 plan/confirm_plan。
	planned, err := svc.RunPlan(ctx, PlanRequest{RunDir: draftView.RunDir}, nil)
	if err != nil {
		t.Fatalf("RunPlan on draft failed: %v", err)
	}
	if planned.ContractFrozen || planned.Stage != workflow.Plan || planned.Gate != workflow.GateConfirmPlan {
		t.Fatalf("expected draft in plan/confirm_plan, got %+v", planned)
	}
	if planned.Draft == nil || planned.Draft.Brief != "优化解析器" || planned.Draft.Acceptance != "边界测试全绿" || planned.Draft.Incomplete {
		t.Fatalf("expected contract extracted into draft, got %+v", planned.Draft)
	}

	// 3. ConfirmPlan 原子冻结契约、生成不可变 task.json 与 spec_sha256，推进至 build。
	frozen, err := svc.ConfirmPlan(ctx, ConfirmPlanRequest{
		RunDir:     draftView.RunDir,
		Acceptance: "边界测试与回归全绿",
		Note:       "ok",
	})
	if err != nil {
		t.Fatalf("ConfirmPlan freeze failed: %v", err)
	}
	if !frozen.ContractFrozen || frozen.Stage != workflow.Build || frozen.SpecSHA256 == "" || frozen.Task == nil {
		t.Fatalf("expected frozen run in build stage, got %+v", frozen)
	}
	if frozen.Task.Acceptance != "边界测试与回归全绿" {
		t.Fatalf("expected inline override acceptance saved into task.json, got %q", frozen.Task.Acceptance)
	}
	if _, err := os.Stat(filepath.Join(draftView.RunDir, "task.json")); err != nil {
		t.Fatalf("expected immutable task.json after freeze: %v", err)
	}

	// 4. 冻结后禁止再调用 UpdateDraft。
	newBrief := "late edit"
	if _, err := svc.UpdateDraft(ctx, UpdateDraftRequest{RunDir: draftView.RunDir, Brief: &newBrief}); err == nil {
		t.Fatalf("expected UpdateDraft rejected after freeze")
	}

	// 5. Inspect 严格重放冻结后的运行快照必须通过。
	reloaded, err := svc.Inspect(draftView.RunDir)
	if err != nil || !reloaded.ContractFrozen || reloaded.SpecSHA256 != frozen.SpecSHA256 {
		t.Fatalf("Inspect after freeze failed: err=%v view=%+v", err, reloaded)
	}

	// 6. 校验钩子触发顺序。
	hookEvents = hook.seen
	if !slices.Equal(hookEvents, []HookEventName{HookRunCreated, HookPlanConfirmed}) {
		t.Fatalf("unexpected hook events: %+v", hookEvents)
	}
	_ = strings.TrimSpace("")
}

func TestDraftPlanInvalidContractJSONFallsBackWithoutFailingPlan(t *testing.T) {
	repo, _, _ := makeRepoFixture(t)
	base := t.TempDir()
	t.Setenv("DFS_FLOW_CONFIG_DIR", filepath.Join(base, "config"))
	t.Setenv("DFS_FLOW_RUNS_DIR", filepath.Join(base, "runs"))

	svc := NewServiceWithDeps(Dependencies{
		Invoker: fakeDraftInvoker{reply: "# 方案\n\n```dfs-contract\n{broken\n```\n"},
	})
	ctx := t.Context()
	draftView, err := svc.InitDraft(ctx, InitDraftRequest{Repo: repo})
	if err != nil {
		t.Fatal(err)
	}
	planned, err := svc.RunPlan(ctx, PlanRequest{RunDir: draftView.RunDir}, nil)
	if err != nil {
		t.Fatalf("invalid dfs-contract JSON must not fail RunPlan: %v", err)
	}
	if planned.Draft == nil || !planned.Draft.Incomplete {
		t.Fatalf("expected draft marked incomplete on invalid contract JSON, got %+v", planned.Draft)
	}
	// 缺项时 ConfirmPlan 必须拒绝并给出明确 input 错误。
	if _, err := svc.ConfirmPlan(ctx, ConfirmPlanRequest{RunDir: draftView.RunDir}); err == nil {
		t.Fatalf("expected ConfirmPlan rejected when draft missing brief/acceptance/verify")
	}
}
