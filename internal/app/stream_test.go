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

func TestStreamEventsPersistenceTruncationAndReplay(t *testing.T) {
	t.Setenv("DFS_FLOW_CONFIG_DIR", filepath.Join(t.TempDir(), "cfg"))
	t.Setenv("DFS_FLOW_RUNS_DIR", filepath.Join(t.TempDir(), "runs"))

	repo, outDir, task := makeRepoFixture(t)
	var live []StreamEvent
	inv := scriptedInvoker{fn: func(_ context.Context, req executor.InvokeRequest) (executor.InvokeResult, error) {
		if req.OnEvent != nil {
			req.OnEvent(executor.StreamEvent{Kind: executor.StreamThinking, Title: "分析", Summary: "检查 p.go"})
			req.OnEvent(executor.StreamEvent{Kind: executor.StreamToolCall, Title: "Read", Detail: strings.Repeat("x", MaxStreamDetailBytes+500)})
		}
		return executor.InvokeResult{Text: "# Plan v1\n- update p.go"}, nil
	}}
	svc := NewServiceWithDeps(Dependencies{Invoker: inv})
	if _, err := svc.Init(t.Context(), InitRequest{Repo: repo, OutDir: outDir, Task: &task}); err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	if _, err := svc.RunPlan(t.Context(), PlanRequest{
		RunDir: outDir,
		OnStream: func(ev StreamEvent) {
			live = append(live, ev)
		},
	}, nil); err != nil {
		t.Fatalf("RunPlan failed: %v", err)
	}
	if len(live) != 2 || live[0].Role != workflow.RolePlanner {
		t.Fatalf("unexpected live stream events: %+v", live)
	}
	if len(live[1].Detail) <= MaxStreamDetailBytes || !strings.Contains(live[1].Detail, "已截断") {
		t.Fatalf("expected truncated detail, got len=%d", len(live[1].Detail))
	}

	page1, err := svc.ReadStreamEvents(outDir, 0, 1)
	if err != nil || len(page1.Events) != 1 || page1.Total != 2 || page1.EOF || page1.NextOffset != 1 {
		t.Fatalf("unexpected page1: %+v err=%v", page1, err)
	}
	page2, err := svc.ReadStreamEvents(outDir, page1.NextOffset, 10)
	if err != nil || len(page2.Events) != 1 || !page2.EOF {
		t.Fatalf("unexpected page2: %+v err=%v", page2, err)
	}
	if _, err := os.Stat(filepath.Join(outDir, streamFileName)); err != nil {
		t.Fatalf("expected stream file persisted: %v", err)
	}
}
