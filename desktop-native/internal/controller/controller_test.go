package controller

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

type fakeBackend struct {
	mu sync.Mutex

	settings     app.WorkbenchSettings
	sessions     map[string]app.SessionView
	tributaries  map[string]app.TributaryView
	snapshots    map[string]workflow.SessionSnapshot
	deltaChans   map[string]chan workflow.StateDeltaEvent
	unsubCalls   atomic.Int32
	resyncCalls  atomic.Int32
	resyncGate   chan struct{}
	resyncFn     func(ctx context.Context, sessionID string) (workflow.SessionSnapshot, error)
	sendMsgFn    func(ctx context.Context, req app.SendSessionMessageRequest) (app.SendSessionMessageResult, error)
	startTribFn     func(ctx context.Context, req app.StartTributaryRequest) (app.StartTributaryResult, error)
	startTribHit    atomic.Int32
	updatePropFn    func(sessionID, messageID, proposalID, status, tribID string) (app.SessionView, error)
	wtDiffFn        func(ctx context.Context, req app.WorkingTreeDiffRequest) (app.WorkingTreeDiffResult, error)
	discardFn       func(ctx context.Context, req app.DiscardWorkingTreeFileRequest) error
	extFn           func() app.ExtensionCatalog
	verifyTribFn    func(ctx context.Context, req app.RunTributaryVerifyRequest) (app.RunTributaryVerifyResult, error)
	verifyAcceptFn  func(ctx context.Context, req app.VerifyTributaryAcceptanceRequest) (app.AcceptanceView, error)
	resolveGuardFn  func(ctx context.Context, req app.ResolveGuardApprovalRequest) (app.GuardStateView, error)
	claimFn         func(ctx context.Context, req app.ClaimRecoveredCandidateRequest) (app.ReconcileTributaryResult, error)
	abandonFn       func(ctx context.Context, req app.AbandonUnconfirmedAttemptRequest) (app.ReconcileTributaryResult, error)
	acceptHandoffFn func(ctx context.Context, req app.AcceptHandoffRequest) (app.AcceptHandoffResult, error)
	listAgentsFn    func(ctx context.Context) (app.AgentsCatalogResult, error)
	refreshAgentsFn func(ctx context.Context) (app.AgentsCatalogResult, error)
	saveAgentFn     func(ctx context.Context, prof app.AgentProfile) (app.AgentsCatalogResult, error)
	delAgentFn         func(ctx context.Context, id string) (app.AgentsCatalogResult, error)
	delAgentFallbackFn func(ctx context.Context, id, fallbackID string) (app.AgentsCatalogResult, error)
	testAgentFn        func(ctx context.Context, profileID string) (app.AgentEntry, error)
	rolesFn            func(ctx context.Context, roles workflow.RoleBindings) (app.AgentsCatalogResult, error)
	updateSettingsFn func(req app.UpdateSettingsRequest) (app.WorkbenchSettings, error)
	recordDiagFn    func(entry app.DiagLogEntry)
	readDiagFn      func(req app.DiagLogReadRequest) (app.DiagLogView, error)
	exportDiagFn    func(destPath string) (app.DiagLogExportResult, error)
	closed          atomic.Int32
}

func newFakeBackend() *fakeBackend {
	return &fakeBackend{
		settings:    app.WorkbenchSettings{BranchDispatchMode: app.BranchDispatchConfirm},
		sessions:    make(map[string]app.SessionView),
		tributaries: make(map[string]app.TributaryView),
		snapshots:   make(map[string]workflow.SessionSnapshot),
		deltaChans:  make(map[string]chan workflow.StateDeltaEvent),
	}
}

func (f *fakeBackend) ListProjects(context.Context, string) (app.ListProjectsResult, error) {
	return app.ListProjectsResult{Settings: f.settings}, nil
}

func (f *fakeBackend) AddProject(_ context.Context, p string) (app.ProjectInfo, error) {
	return app.ProjectInfo{Repo: p, Name: "repo"}, nil
}

func (f *fakeBackend) RemoveProject(string) (app.WorkbenchSettings, error) {
	return f.settings, nil
}

func (f *fakeBackend) InspectProject(_ context.Context, p string) (app.ProjectInfo, error) {
	return app.ProjectInfo{Repo: p, Name: "repo", Clean: true}, nil
}

func (f *fakeBackend) GetSettings() (app.WorkbenchSettings, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.settings, nil
}

func (f *fakeBackend) ProbeAgents(context.Context) []app.AgentAvailability { return nil }

func (f *fakeBackend) CreateSession(_ context.Context, req app.CreateSessionRequest) (app.SessionView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := "sess-1"
	v := app.SessionView{Session: app.SessionRecord{ID: id, Repo: req.Repo, RepoName: "repo", Title: req.Title, ProfileID: req.ProfileID}}
	f.sessions[id] = v
	return v, nil
}

func (f *fakeBackend) ListSessions(string) (app.ListSessionsResult, error) {
	return app.ListSessionsResult{}, nil
}

func (f *fakeBackend) InspectSession(sessionID string) (app.SessionView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	v, ok := f.sessions[sessionID]
	if !ok {
		return app.SessionView{}, errors.New("session not found")
	}
	return v, nil
}

func (f *fakeBackend) SendSessionMessage(ctx context.Context, req app.SendSessionMessageRequest) (app.SendSessionMessageResult, error) {
	if f.sendMsgFn != nil {
		return f.sendMsgFn(ctx, req)
	}
	return app.SendSessionMessageResult{}, nil
}

func (f *fakeBackend) CancelSessionTurn(string) bool       { return false }
func (f *fakeBackend) DeleteSession(context.Context, string) error { return nil }
func (f *fakeBackend) CloseSessions(context.Context)       { f.closed.Add(1) }

func (f *fakeBackend) InspectDFSStatus(context.Context, string) (app.DFSRepoStatus, error) {
	return app.DFSRepoStatus{}, nil
}
func (f *fakeBackend) RunDFSCommand(context.Context, app.RunDFSCommandRequest) (app.DFSCommandResult, error) {
	return app.DFSCommandResult{}, nil
}
func (f *fakeBackend) PreviewDFSToml(context.Context, string) (app.PreviewDFSTomlResult, error) {
	return app.PreviewDFSTomlResult{}, nil
}
func (f *fakeBackend) WriteDFSToml(context.Context, app.WriteDFSTomlRequest) (app.DFSRepoStatus, error) {
	return app.DFSRepoStatus{}, nil
}
func (f *fakeBackend) ListInteractiveTerminals() []workflow.InteractiveTerminalSnapshot {
	return nil
}
func (f *fakeBackend) InspectInteractiveTerminal(string) (workflow.InteractiveTerminalSnapshot, error) {
	return workflow.InteractiveTerminalSnapshot{}, nil
}
func (f *fakeBackend) TakeOverInteractiveTerminal(string) (workflow.InteractiveTerminalSnapshot, error) {
	return workflow.InteractiveTerminalSnapshot{}, nil
}
func (f *fakeBackend) HandBackInteractiveTerminal(string) (workflow.InteractiveTerminalSnapshot, error) {
	return workflow.InteractiveTerminalSnapshot{}, nil
}
func (f *fakeBackend) CancelInteractiveTerminal(string) (workflow.InteractiveTerminalSnapshot, error) {
	return workflow.InteractiveTerminalSnapshot{}, nil
}
func (f *fakeBackend) AttachInteractiveViewer(string) (app.InteractiveViewerConn, workflow.InteractiveTerminalSnapshot, error) {
	return nil, workflow.InteractiveTerminalSnapshot{}, nil
}
func (f *fakeBackend) SubscribeInteractiveTerminal(string) (<-chan workflow.InteractiveTerminalSnapshot, func(), error) {
	return nil, func() {}, nil
}

func (f *fakeBackend) StartTributary(ctx context.Context, req app.StartTributaryRequest) (app.StartTributaryResult, error) {
	f.startTribHit.Add(1)
	if f.startTribFn != nil {
		return f.startTribFn(ctx, req)
	}
	return app.StartTributaryResult{}, nil
}

func (f *fakeBackend) InspectTributary(_, tribID string) (app.TributaryView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	tv, ok := f.tributaries[tribID]
	if !ok {
		return app.TributaryView{}, errors.New("tributary not found")
	}
	return tv, nil
}

func (f *fakeBackend) SendTributaryMessage(context.Context, app.SendTributaryMessageRequest) (app.SendTributaryMessageResult, error) {
	return app.SendTributaryMessageResult{}, nil
}

func (f *fakeBackend) CancelTributaryTurn(string, string) bool { return false }

func (f *fakeBackend) RunTributaryVerify(ctx context.Context, req app.RunTributaryVerifyRequest) (app.RunTributaryVerifyResult, error) {
	if f.verifyTribFn != nil {
		return f.verifyTribFn(ctx, req)
	}
	return app.RunTributaryVerifyResult{}, nil
}

func (f *fakeBackend) AbsorbTributaryToMain(string, string) (app.AbsorbTributaryResult, error) {
	return app.AbsorbTributaryResult{}, nil
}

func (f *fakeBackend) UpdateBranchProposalStatus(sessionID, messageID, proposalID, status, tribID string) (app.SessionView, error) {
	if f.updatePropFn != nil {
		return f.updatePropFn(sessionID, messageID, proposalID, status, tribID)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	v := f.sessions[sessionID]
	for i := range v.Messages {
		if v.Messages[i].ID != messageID {
			continue
		}
		for j := range v.Messages[i].BranchProposals {
			if v.Messages[i].BranchProposals[j].ID == proposalID {
				v.Messages[i].BranchProposals[j].Status = status
				if tribID != "" {
					v.Messages[i].BranchProposals[j].TributaryID = tribID
				}
			}
		}
	}
	f.sessions[sessionID] = v
	return v, nil
}

func (f *fakeBackend) GetSessionSnapshot(ctx context.Context, sessionID string) (workflow.SessionSnapshot, error) {
	f.resyncCalls.Add(1)
	if f.resyncGate != nil {
		select {
		case <-f.resyncGate:
		case <-ctx.Done():
			return workflow.SessionSnapshot{}, ctx.Err()
		}
	}
	if f.resyncFn != nil {
		return f.resyncFn(ctx, sessionID)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return workflow.CloneSnapshot(f.snapshots[sessionID]), nil
}

func (f *fakeBackend) SubscribeStateEvents(sessionID string) (<-chan workflow.StateDeltaEvent, func()) {
	f.mu.Lock()
	ch := f.deltaChans[sessionID]
	if ch == nil {
		ch = make(chan workflow.StateDeltaEvent, 16)
		f.deltaChans[sessionID] = ch
	}
	f.mu.Unlock()
	var once sync.Once
	return ch, func() {
		once.Do(func() { f.unsubCalls.Add(1) })
	}
}

func (f *fakeBackend) OpenWorktreeTerminal(context.Context, app.OpenTerminalRequest) (app.TerminalLaunchResult, error) {
	return app.TerminalLaunchResult{}, nil
}

func TestStepTrackerSingleFlightRekeyAndCancelAll(t *testing.T) {
	tr := NewStepTracker()
	ctx1, cancel1, done1, ok := tr.Start("session:s1:main")
	if !ok || ctx1 == nil {
		t.Fatal("expected first Start to succeed")
	}
	if _, _, _, ok2 := tr.Start("session:s1:main"); ok2 {
		t.Fatal("expected duplicate single-flight Start to be rejected")
	}
	if !tr.HasActiveSteps() {
		t.Fatal("expected active steps")
	}
	cancel1(nil)
	done1()
	if tr.HasActiveSteps() {
		t.Fatal("expected no active steps after done")
	}

	lctx, lcancel, rekey, ldone, initKey, ok := tr.StartLaunch("s1")
	if !ok || initKey == "" {
		t.Fatal("expected non-empty temporary launch key")
	}
	rekey("trib-42")
	if tr.Cancel("session:s1:trib:trib-42") != true {
		t.Fatal("expected cancel by rekeyed tribID key to succeed")
	}
	select {
	case <-lctx.Done():
	case <-time.After(time.Second):
		t.Fatal("expected launch context cancelled after rekey cancel")
	}
	lcancel(nil)
	ldone()
	if tr.HasActiveSteps() {
		t.Fatal("expected clean tracker after rekeyed step finish")
	}

	// CancelAllAndWait timeout returns false when step ignores cancel.
	_, _, hangDone, ok := tr.Start("session:s1:trib:hang")
	if !ok {
		t.Fatal("expected hang start to succeed")
	}
	if tr.CancelAllAndWait(25 * time.Millisecond) {
		t.Fatal("expected CancelAllAndWait to return false on timeout")
	}
	hangDone()
	if !tr.CancelAllAndWait(100 * time.Millisecond) {
		t.Fatal("expected CancelAllAndWait to return true once finished")
	}
}

func TestResolveCompletionAndApplyMention(t *testing.T) {
	tribs := []app.TributarySummary{
		{ID: "t-auth", Title: "修复鉴权"},
		{ID: "t-ui", Title: "Sidebar 迁移"},
	}

	m := ResolveCompletion("main", "/br", tribs)
	if m == nil || m.Kind != CompletionSlash || len(m.Items) != 1 || m.Items[0].Command != "/branch" {
		t.Fatalf("unexpected slash completion: %+v", m)
	}
	if byDesc := ResolveCompletion("main", "/验证", tribs); byDesc == nil || len(byDesc.Items) != 1 || byDesc.Items[0].Command != "/verify" {
		t.Fatalf("expected description match for /verify, got %+v", byDesc)
	}
	if mention := ResolveCompletion("main", "请参考 @auth", tribs); mention == nil || mention.Kind != CompletionMention || len(mention.Items) != 1 || mention.Items[0].TributaryID != "t-auth" {
		t.Fatalf("unexpected mention completion: %+v", mention)
	}
	if disabled := ResolveCompletion("tributary", "请参考 @auth", tribs); disabled != nil {
		t.Fatalf("expected @ mention disabled in tributary mode, got %+v", disabled)
	}
	if got := ApplyMentionCompletion("请结合 @au", "t-auth"); got != "请结合 @t-auth " {
		t.Fatalf("ApplyMentionCompletion=%q want %q", got, "请结合 @t-auth ")
	}

	agentCmds := []workflow.SlashCommand{
		{Name: "review", Description: "review diff", InputHint: "ref", Source: "agent"},
		{Name: "branch", Description: "duplicate builtin", Source: "agent"},
		{Name: "compact", Description: "compress context", Source: "agent"},
	}
	merged := ResolveCompletion("main", "/", tribs, agentCmds...)
	if merged == nil || len(merged.Items) != 7 {
		t.Fatalf("expected 5 builtin + 2 deduped agent cmds, got %+v", merged)
	}
	mid := ResolveCompletion("main", "请帮我 /rev", tribs, agentCmds...)
	if mid == nil || len(mid.Items) != 1 || mid.Items[0].Source != "agent" || mid.Items[0].InputHint != "ref" {
		t.Fatalf("expected mid-sentence native slash completion, got %+v", mid)
	}
	if next, isBuiltin := ApplySlashCompletion("请帮我 /rev", mid.Items[0]); isBuiltin || next != "请帮我 /review " {
		t.Fatalf("ApplySlashCompletion agent=%q builtin=%v", next, isBuiltin)
	}
	if next, isBuiltin := ApplySlashCompletion("/btw", merged.Items[4]); isBuiltin || next != "/btw " {
		t.Fatalf("expected parameterized /btw completion, got next=%q builtin=%v", next, isBuiltin)
	}
	if _, isBuiltin := ApplySlashCompletion("/branch", merged.Items[0]); !isBuiltin {
		t.Fatalf("expected builtin flag for /branch")
	}
}
