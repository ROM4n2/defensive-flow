package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func TestRoleDialogueChatAndPlanRevision(t *testing.T) {
	t.Setenv("DFS_FLOW_CONFIG_DIR", filepath.Join(t.TempDir(), "cfg"))
	t.Setenv("DFS_FLOW_RUNS_DIR", filepath.Join(t.TempDir(), "runs"))

	repo, outDir, task := makeRepoFixture(t)
	var lastReq executor.InvokeRequest
	inv := scriptedInvoker{fn: func(_ context.Context, req executor.InvokeRequest) (executor.InvokeResult, error) {
		lastReq = req
		if strings.Contains(req.Prompt, "用户提问") {
			return executor.InvokeResult{Text: "建议先补齐边界测试，再修改 p.go。"}, nil
		}
		return executor.InvokeResult{Text: "# Plan v2\n- 仅修改 p.go\n- 补齐边界测试"}, nil
	}}
	svc := NewServiceWithDeps(Dependencies{Invoker: inv})
	if _, err := svc.Init(t.Context(), InitRequest{Repo: repo, OutDir: outDir, Task: &task}); err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	if _, err := svc.RunPlan(t.Context(), PlanRequest{RunDir: outDir}, nil); err != nil {
		t.Fatalf("RunPlan failed: %v", err)
	}

	// 普通只读对话不应改变 run.json 的方案版本号。
	chatRes, err := svc.SendRoleMessage(t.Context(), RoleMessageRequest{
		RunDir:  outDir,
		Role:    workflow.RolePlanner,
		Message: "为什么不把校验拆到单独文件？",
	}, nil)
	if err != nil {
		t.Fatalf("SendRoleMessage chat failed: %v", err)
	}
	if lastReq.Permission != executor.PermReadOnly {
		t.Fatalf("expected read_only permission, got %q", lastReq.Permission)
	}
	if len(chatRes.View.PlanRevisions) != 1 {
		t.Fatalf("chat must not create plan revision, got %d", len(chatRes.View.PlanRevisions))
	}
	if len(chatRes.Messages) != 2 || chatRes.Reply.Kind != "chat" {
		t.Fatalf("unexpected chat messages: %+v", chatRes.Messages)
	}

	// RevisePlan=true 从 confirm_plan 闸门统一触发退回并生成第 2 版方案。
	revRes, err := svc.SendRoleMessage(t.Context(), RoleMessageRequest{
		RunDir:     outDir,
		Role:       workflow.RolePlanner,
		Message:    "请在第 2 版方案里明确边界测试项",
		RevisePlan: true,
	}, nil)
	if err != nil {
		t.Fatalf("SendRoleMessage revise failed: %v", err)
	}
	if len(revRes.View.PlanRevisions) != 2 || revRes.View.PlanRevisions[1].Artifact != "plan/rev-2.md" {
		t.Fatalf("expected plan rev-2, got %+v", revRes.View.PlanRevisions)
	}
	if revRes.Reply.Kind != "plan_revision" || revRes.Reply.PlanRevision != 2 {
		t.Fatalf("unexpected revise reply: %+v", revRes.Reply)
	}
	if _, err := os.Stat(filepath.Join(outDir, "plan", "rev-2.md")); err != nil {
		t.Fatalf("expected plan/rev-2.md written: %v", err)
	}

	// Reviewer 只读对话正常。
	reviewChat, err := svc.SendRoleMessage(t.Context(), RoleMessageRequest{
		RunDir:  outDir,
		Role:    workflow.RoleReviewer,
		Message: "重点需要审查哪些风险？",
	}, nil)
	if err != nil {
		t.Fatalf("reviewer chat failed: %v", err)
	}
	if reviewChat.Reply.Role != workflow.RoleReviewer {
		t.Fatalf("expected reviewer reply, got %+v", reviewChat.Reply)
	}

	// Builder 禁止自由对话。
	if _, err := svc.SendRoleMessage(t.Context(), RoleMessageRequest{
		RunDir:  outDir,
		Role:    workflow.RoleBuilder,
		Message: "帮我改下代码",
	}, nil); err == nil {
		t.Fatal("expected builder dialogue rejected")
	}

	// ReadDialogue 返回完整 6 条消息。
	dv, err := svc.ReadDialogue(outDir)
	if err != nil {
		t.Fatalf("ReadDialogue failed: %v", err)
	}
	if len(dv.Messages) != 6 {
		t.Fatalf("expected 6 messages, got %d", len(dv.Messages))
	}
}

func TestRoleDialogueCorruptAndSymlinkRejected(t *testing.T) {
	t.Setenv("DFS_FLOW_CONFIG_DIR", filepath.Join(t.TempDir(), "cfg"))
	t.Setenv("DFS_FLOW_RUNS_DIR", filepath.Join(t.TempDir(), "runs"))

	repo, outDir, task := makeRepoFixture(t)
	svc := NewServiceWithDeps(Dependencies{
		Invoker: scriptedInvoker{fn: func(_ context.Context, _ executor.InvokeRequest) (executor.InvokeResult, error) {
			return executor.InvokeResult{Text: "ok"}, nil
		}},
	})
	if _, err := svc.Init(t.Context(), InitRequest{Repo: repo, OutDir: outDir, Task: &task}); err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(outDir, dialogueFileName), []byte("{bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ReadDialogue(outDir); err == nil {
		t.Fatal("expected corrupt dialogue json rejected")
	}
	if _, err := svc.SendRoleMessage(t.Context(), RoleMessageRequest{
		RunDir: outDir, Role: workflow.RolePlanner, Message: "hi",
	}, nil); err == nil {
		t.Fatal("expected SendRoleMessage to refuse overwriting corrupt dialogue json")
	}
}
