package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func TestTributaryParallelNonBlockingWithMainStemAndTwoWorktrees(t *testing.T) {
	runParallel(t)
	repo, _, task := makeRepoFixture(t)
	baseSHA := task.BaseSHA

	var (
		mu             sync.Mutex
		tribAGate      = make(chan struct{})
		tribAStarted   = make(chan struct{})
		mainFinished   bool
		observedKeys   = map[string]string{}
		firstTribReady bool
	)

	rt := newFakeSessionRuntime(func(_ context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
		mu.Lock()
		observedKeys[req.SessionKey] = req.WorkDir
		mu.Unlock()

		switch {
		case strings.Contains(req.Prompt, "支流A任务"):
			mu.Lock()
			if !firstTribReady {
				firstTribReady = true
				close(tribAStarted)
			}
			mu.Unlock()
			<-tribAGate
			target := filepath.Join(req.WorkDir, "a.txt")
			if err := os.WriteFile(target, []byte("from A\n"), 0o600); err != nil {
				return executor.InvokeResult{}, err
			}
			return executor.InvokeResult{Text: "支流A完成"}, nil
		case strings.Contains(req.Prompt, "支流B任务"):
			target := filepath.Join(req.WorkDir, "b.txt")
			if err := os.WriteFile(target, []byte("from B\n"), 0o600); err != nil {
				return executor.InvokeResult{}, err
			}
			return executor.InvokeResult{Text: "支流B完成"}, nil
		default:
			mu.Lock()
			mainFinished = true
			mu.Unlock()
			return executor.InvokeResult{Text: "主河道正常响应"}, nil
		}
	})
	svc, _ := newSessionTestService(t, rt)

	created, err := svc.CreateSession(t.Context(), CreateSessionRequest{Repo: repo, ProfileID: "opencode-acp"})
	if err != nil {
		t.Fatalf("CreateSession failed: %v", err)
	}

	var (
		wg      sync.WaitGroup
		resA    StartTributaryResult
		resB    StartTributaryResult
		errA    error
		errB    error
		mainRes SendSessionMessageResult
		mainErr error
	)

	wg.Add(1)
	go func() {
		defer wg.Done()
		resA, errA = svc.StartTributary(t.Context(), StartTributaryRequest{
			SessionID:      created.Session.ID,
			Title:          "支流A",
			Brief:          "支流A任务",
			WorkerProfile:  "codex-cli",
			SkipAutoVerify: true,
		})
	}()

	<-tribAStarted

	// 支流 A 运行期间，主河道和支流 B 必须可立即并行完成。
	mainRes, mainErr = svc.SendSessionMessage(t.Context(), SendSessionMessageRequest{
		SessionID: created.Session.ID,
		Message:   "讨论下一件事",
	})
	if mainErr != nil {
		t.Fatalf("main stem blocked while tributary A running: %v", mainErr)
	}
	resB, errB = svc.StartTributary(t.Context(), StartTributaryRequest{
		SessionID:      created.Session.ID,
		Title:          "支流B",
		Brief:          "支流B任务",
		WorkerProfile:  "codex-cli",
		SkipAutoVerify: true,
	})
	if errB != nil {
		t.Fatalf("tributary B failed while tributary A running: %v", errB)
	}

	close(tribAGate)
	wg.Wait()
	if errA != nil {
		t.Fatalf("tributary A failed: %v", errA)
	}
	if !mainFinished || !strings.Contains(mainRes.Message.Content, "主河道正常响应") {
		t.Fatalf("unexpected main stem result: %+v", mainRes.Message)
	}
	if resA.View.Tributary.WorktreePath == resB.View.Tributary.WorktreePath {
		t.Fatalf("tributaries must have separate worktrees: %s", resA.View.Tributary.WorktreePath)
	}
	if resA.View.Tributary.WorktreeBranch == resB.View.Tributary.WorktreeBranch {
		t.Fatalf("tributaries must have separate branches: %s", resA.View.Tributary.WorktreeBranch)
	}
	// 主仓库必须保持干净未污染。
	info, err := svc.workspaces.InspectRepo(t.Context(), repo)
	if err != nil || !info.Clean || info.HeadSHA != baseSHA {
		t.Fatalf("main repo must remain clean at baseSHA, got err=%v info=%+v", err, info)
	}
}

func TestTributarySilentVerifyAndTieredConfluenceL0L1L2(t *testing.T) {
	runParallel(t)
	repo, _, _ := makeRepoFixture(t)
	rt := newFakeSessionRuntime(func(_ context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
		switch {
		case strings.Contains(req.Prompt, "l0-noedit"):
			return executor.InvokeResult{Text: "仅调查，无需改动"}, nil
		case strings.Contains(req.Prompt, "l2-systemic"):
			_ = os.WriteFile(filepath.Join(req.WorkDir, "p.go"), []byte("package p\nfunc F() int { return 2 }\n"), 0o600)
			return executor.InvokeResult{Text: "完成修复\n【体系改进建议】建议为上游 CLI 增加跳过无关测试参数"}, nil
		default:
			_ = os.WriteFile(filepath.Join(req.WorkDir, "p.go"), []byte("package p\nfunc F() int { return 999 }\n"), 0o600)
			return executor.InvokeResult{Text: "已修改 p.go"}, nil
		}
	})
	svc, _ := newSessionTestService(t, rt)
	created, err := svc.CreateSession(t.Context(), CreateSessionRequest{Repo: repo, ProfileID: "opencode-acp"})
	if err != nil {
		t.Fatal(err)
	}

	// 1. L0：纯调查无改动。
	l0, err := svc.StartTributary(t.Context(), StartTributaryRequest{
		SessionID:     created.Session.ID,
		Brief:         "l0-noedit",
		WorkerProfile: "codex-cli",
	})
	if err != nil {
		t.Fatal(err)
	}
	if l0.View.Tributary.ConfluenceTier != TierL0 || !l0.View.Tributary.NoEdit {
		t.Fatalf("expected L0 no-edit, got %+v", l0.View.Tributary)
	}

	// 2. L2（体系改进建议）：即使验证通过也应主动上浮主河道。
	l2Sugg, err := svc.StartTributary(t.Context(), StartTributaryRequest{
		SessionID:     created.Session.ID,
		Brief:         "l2-systemic",
		WorkerProfile: "codex-cli",
		VerifyCommand: []string{"go", "version"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if l2Sugg.View.Tributary.LatestCommitSHA == "" {
		t.Fatalf("expected committed edit for l2-systemic, got %+v", l2Sugg.View.Tributary)
	}
	if l2Sugg.View.Tributary.ConfluenceTier != TierL2 || l2Sugg.View.Tributary.SystemicSuggestion == "" {
		t.Fatalf("expected L2 with systemic suggestion, got %+v", l2Sugg.View.Tributary)
	}
	if l2Sugg.ConfluenceMsg == nil || l2Sugg.ConfluenceMsg.Confluence == nil || l2Sugg.ConfluenceMsg.Confluence.Tier != TierL2 {
		t.Fatalf("expected L2 confluence card on main stem, got %+v", l2Sugg.ConfluenceMsg)
	}

	// 3. L1（首次局部验证失败）-> 连续第二次失败升级为 L2。
	l1, err := svc.StartTributary(t.Context(), StartTributaryRequest{
		SessionID:     created.Session.ID,
		Brief:         "will-fail-verify",
		WorkerProfile: "codex-cli",
		VerifyCommand: []string{"go", "test", "./nonexistent-pkg"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if l1.View.Tributary.ConfluenceTier != TierL1 || l1.View.Tributary.VerifyFailCount != 1 {
		t.Fatalf("expected L1 after first verify fail, got %+v", l1.View.Tributary)
	}

	v2, err := svc.RunTributaryVerify(t.Context(), RunTributaryVerifyRequest{
		SessionID:   created.Session.ID,
		TributaryID: l1.View.Tributary.ID,
		Command:     []string{"go", "test", "./nonexistent-pkg"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if v2.View.Tributary.ConfluenceTier != TierL2 || v2.View.Tributary.VerifyFailCount != 2 {
		t.Fatalf("expected escalation to L2 after second verify fail, got %+v", v2.View.Tributary)
	}
}

func TestTributaryDirectFollowUpChatAndOriginalBriefVisible(t *testing.T) {
	runParallel(t)
	repo, _, _ := makeRepoFixture(t)
	var seenPrompts []string
	rt := newFakeSessionRuntime(func(_ context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
		seenPrompts = append(seenPrompts, req.Prompt)
		return executor.InvokeResult{Text: "收到并已处理"}, nil
	})
	svc, _ := newSessionTestService(t, rt)
	created, err := svc.CreateSession(t.Context(), CreateSessionRequest{Repo: repo, ProfileID: "opencode-acp"})
	if err != nil {
		t.Fatal(err)
	}
	originalBrief := "完整保留原始派工任务书内容 XYZ-123"
	started, err := svc.StartTributary(t.Context(), StartTributaryRequest{
		SessionID:      created.Session.ID,
		Brief:          originalBrief,
		WorkerProfile:  "codex-cli",
		SkipAutoVerify: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(started.View.Messages) < 2 || started.View.Messages[0].Sender != "user" || started.View.Messages[0].Content != originalBrief {
		t.Fatalf("expected message #1 to preserve exact original brief, got %+v", started.View.Messages)
	}

	follow, err := svc.SendTributaryMessage(t.Context(), SendTributaryMessageRequest{
		SessionID:      created.Session.ID,
		TributaryID:    started.View.Tributary.ID,
		Message:        "请补充边界说明",
		SkipAutoVerify: true,
	})
	if err != nil {
		t.Fatalf("SendTributaryMessage failed: %v", err)
	}
	if len(follow.View.Messages) < 4 || follow.View.Tributary.TurnCount != 2 {
		t.Fatalf("expected 4 messages and 2 turns, got msgs=%d turns=%d", len(follow.View.Messages), follow.View.Tributary.TurnCount)
	}
	if len(seenPrompts) != 2 || seenPrompts[1] != "请补充边界说明" {
		t.Fatalf("expected clean follow-up prompt without hook pollution, got %+v", seenPrompts)
	}
}

func TestTributaryAbsorbAndAtMentionZeroHookContextHandoff(t *testing.T) {
	runParallel(t)
	repo, _, _ := makeRepoFixture(t)
	var coordPrompt string
	rt := newFakeSessionRuntime(func(_ context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
		if req.Role == workflow.RoleBuilder {
			return executor.InvokeResult{Text: "最臃肿模块是 internal/adapters/sqlite"}, nil
		}
		coordPrompt = req.Prompt
		return executor.InvokeResult{Text: "已吸收支流结论"}, nil
	})
	svc, _ := newSessionTestService(t, rt)
	created, err := svc.CreateSession(t.Context(), CreateSessionRequest{Repo: repo, ProfileID: "opencode-acp"})
	if err != nil {
		t.Fatal(err)
	}
	started, err := svc.StartTributary(t.Context(), StartTributaryRequest{
		SessionID:      created.Session.ID,
		Title:          "排查最臃肿模块",
		Brief:          "找出最臃肿模块",
		WorkerProfile:  "codex-cli",
		SkipAutoVerify: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	tribID := started.View.Tributary.ID

	absorbed, err := svc.AbsorbTributaryToMain(created.Session.ID, tribID)
	if err != nil {
		t.Fatalf("AbsorbTributaryToMain failed: %v", err)
	}
	if !absorbed.View.Tributary.Absorbed || !strings.Contains(absorbed.Summary, tribID) {
		t.Fatalf("expected absorbed tributary summary, got %+v summary=%q", absorbed.View.Tributary, absorbed.Summary)
	}

	// 主河道中通过 @<tribID> 引用支流，应将精简摘要干净地附加到协调者 prompt。
	if _, err := svc.SendSessionMessage(t.Context(), SendSessionMessageRequest{
		SessionID: created.Session.ID,
		Message:   "基于 @" + tribID + " 讨论下一步拆分",
	}); err != nil {
		t.Fatalf("SendSessionMessage with @mention failed: %v", err)
	}
	if !strings.Contains(coordPrompt, tribID) || !strings.Contains(coordPrompt, "internal/adapters/sqlite") {
		t.Fatalf("expected @mention context injected cleanly into coordinator prompt, got: %s", coordPrompt)
	}
}

func TestTributaryOnStartedFiresBeforeWorkerFinishes(t *testing.T) {
	runParallel(t)
	repo, _, _ := makeRepoFixture(t)
	workerStarted := make(chan struct{})
	releaseWorker := make(chan struct{})
	rt := newFakeSessionRuntime(func(_ context.Context, _ executor.SessionTurnRequest) (executor.InvokeResult, error) {
		close(workerStarted)
		<-releaseWorker
		return executor.InvokeResult{Text: "done after onStarted"}, nil
	})
	svc, _ := newSessionTestService(t, rt)
	created, err := svc.CreateSession(t.Context(), CreateSessionRequest{Repo: repo, ProfileID: "opencode-acp"})
	if err != nil {
		t.Fatal(err)
	}

	var (
		gotStarted  bool
		startedTrib TributaryView
		startedMain SessionView
		startMu     sync.Mutex
		doneCh      = make(chan error, 1)
	)
	const brief = "实时运行态推送验证任务"
	go func() {
		_, sErr := svc.StartTributary(t.Context(), StartTributaryRequest{
			SessionID:      created.Session.ID,
			Brief:          brief,
			WorkerProfile:  "codex-cli",
			SkipAutoVerify: true,
			OnStarted: func(tv TributaryView, mv SessionView) {
				startMu.Lock()
				gotStarted = true
				startedTrib = tv
				startedMain = mv
				startMu.Unlock()
			},
		})
		doneCh <- sErr
	}()

	<-workerStarted
	startMu.Lock()
	ok := gotStarted
	tv := startedTrib
	mv := startedMain
	startMu.Unlock()
	if !ok {
		close(releaseWorker)
		t.Fatalf("expected OnStarted to fire before worker completes")
	}
	if tv.Tributary.Status != "running" || tv.Tributary.WorktreePath == "" {
		t.Fatalf("expected running tributary with worktree path, got %+v", tv.Tributary)
	}
	if len(tv.Messages) != 1 || tv.Messages[0].Content != brief {
		t.Fatalf("expected verbatim brief as message #1, got %+v", tv.Messages)
	}
	if len(mv.Tributaries) == 0 || mv.Tributaries[0].ID != tv.Tributary.ID {
		t.Fatalf("expected main view tributaries to include running node, got %+v", mv.Tributaries)
	}

	close(releaseWorker)
	if err := <-doneCh; err != nil {
		t.Fatalf("StartTributary failed: %v", err)
	}
}

func TestTributaryStartsAndCommitsWhenSourceRepoHasUntrackedFiles(t *testing.T) {
	runParallel(t)
	repo, _, _ := makeRepoFixture(t)
	untracked := filepath.Join(repo, "untracked.tmp")
	if err := os.WriteFile(untracked, []byte("wip\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	turn := 0
	rt := newFakeSessionRuntime(func(_ context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
		turn++
		name := "trib-turn1.txt"
		if turn > 1 {
			name = "trib-turn2.txt"
		}
		if err := os.WriteFile(filepath.Join(req.WorkDir, name), []byte("ok\n"), 0o600); err != nil {
			return executor.InvokeResult{}, err
		}
		return executor.InvokeResult{Text: "done"}, nil
	})
	svc, _ := newSessionTestService(t, rt)
	created, err := svc.CreateSession(t.Context(), CreateSessionRequest{Repo: repo, ProfileID: "opencode-acp"})
	if err != nil {
		t.Fatal(err)
	}

	started, err := svc.StartTributary(t.Context(), StartTributaryRequest{
		SessionID:      created.Session.ID,
		Brief:          "在有未跟踪文件的源仓库上开支流",
		WorkerProfile:  "codex-cli",
		SkipAutoVerify: true,
	})
	if err != nil {
		t.Fatalf("StartTributary should succeed when source repo has untracked files: %v", err)
	}
	if started.View.Tributary.LatestCommitSHA == "" {
		t.Fatalf("expected committed edit in tributary worktree, got %+v", started.View.Tributary)
	}

	follow, err := svc.SendTributaryMessage(t.Context(), SendTributaryMessageRequest{
		SessionID:      created.Session.ID,
		TributaryID:    started.View.Tributary.ID,
		Message:        "继续补充",
		SkipAutoVerify: true,
	})
	if err != nil {
		t.Fatalf("SendTributaryMessage should succeed when source repo has untracked files: %v", err)
	}
	if follow.View.Tributary.LatestCommitSHA == started.View.Tributary.LatestCommitSHA {
		t.Fatalf("expected new commit SHA after follow-up")
	}
	// 主仓库未跟踪文件必须完好无损。
	if data, rErr := os.ReadFile(untracked); rErr != nil || string(data) != "wip\n" {
		t.Fatalf("expected source repo untracked file untouched, got err=%v data=%q", rErr, string(data))
	}
}
