package main

import (
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/desktop-native/internal/views"
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/egoist/mygo/ui"
)

func TestWireM3AdminAgentsSettingsDiagAndPanicPersistence(t *testing.T) {
	cfgDir := filepath.Join(t.TempDir(), "cfg")
	t.Setenv("DFS_FLOW_CONFIG_DIR", cfgDir)

	svc := app.NewServiceWithDeps(app.Dependencies{SessionsDir: filepath.Join(t.TempDir(), "sessions")})
	st := views.NewUIState()
	var copiedMu sync.Mutex
	var copiedText string

	var qMu sync.Mutex
	var queue []func()
	postUI := func(fn func()) { qMu.Lock(); queue = append(queue, fn); qMu.Unlock() }
	drain := func() {
		for {
			qMu.Lock()
			if len(queue) == 0 {
				qMu.Unlock()
				return
			}
			fns := queue
			queue = nil
			qMu.Unlock()
			for _, fn := range fns {
				fn()
			}
		}
	}
	waitUI := func(cond func() bool) {
		t.Helper()
		waitCond(t, func() bool {
			drain()
			return cond()
		})
	}

	w := newRuntimeWiring(st, &closeGuard{}, postUI)
	w.copyTextFn = func(s string) {
		copiedMu.Lock()
		copiedText = s
		copiedMu.Unlock()
	}
	var pickedCount atomic.Int32
	w.pickDirFn = func(string) (string, error) {
		pickedCount.Add(1)
		return "D:/picked/dir", nil
	}
	w.ctrl = controller.NewWorkbenchController(svc, w.callbacks(w.pickDirFn))
	defer w.close()
	acts := w.actions()

	// Agents list, refresh, save custom, default roles, delete.
	acts.OnOpenAgents()
	waitUI(func() bool {
		return st.Admin.ActiveView.Peek() == "agents" && !st.Admin.AgentsBusy.Peek() && st.Admin.AgentsCatalog.Peek() != nil
	})
	acts.OnRefreshAgents()
	waitUI(func() bool { return !st.Admin.AgentsBusy.Peek() })

	acts.OnSaveCustomAgent(app.AgentProfile{
		ID: "my-local-acp", Label: "My Local ACP", Protocol: "acp", Driver: "acp",
		Command: "my-local-acp", Args: []string{"acp"},
		Roles: []workflow.Role{workflow.RolePlanner, workflow.RoleBuilder},
	})
	waitUI(func() bool {
		cat := st.Admin.AgentsCatalog.Peek()
		if cat == nil || st.Admin.AgentsBusy.Peek() {
			return false
		}
		for _, a := range cat.Agents {
			if a.Profile.ID == "my-local-acp" {
				return true
			}
		}
		return false
	})

	acts.OnSaveDefaultRoles(workflow.RoleBindings{Planner: "agy-acp", Builder: "codex-cli", Reviewer: "claude-cli"})
	waitUI(func() bool {
		cat := st.Admin.AgentsCatalog.Peek()
		return cat != nil && !st.Admin.AgentsBusy.Peek() && cat.DefaultRoles.Planner == "agy-acp"
	})

	acts.OnDeleteCustomAgent("my-local-acp")
	waitUI(func() bool {
		cat := st.Admin.AgentsCatalog.Peek()
		if cat == nil || st.Admin.AgentsBusy.Peek() {
			return false
		}
		for _, a := range cat.Agents {
			if a.Profile.ID == "my-local-acp" {
				return false
			}
		}
		return true
	})

	// Bound custom agent delete with fallback + single-agent test connection.
	acts.OnSaveCustomAgent(app.AgentProfile{
		ID: "bound-local-acp", Label: "Bound Local ACP", Protocol: "acp", Driver: "acp",
		Command: "bound-missing-bin-xyz", Args: []string{"acp"},
		Roles: []workflow.Role{workflow.RolePlanner, workflow.RoleBuilder, workflow.RoleReviewer},
	})
	waitUI(func() bool {
		cat := st.Admin.AgentsCatalog.Peek()
		if cat == nil || st.Admin.AgentsBusy.Peek() {
			return false
		}
		for _, a := range cat.Agents {
			if a.Profile.ID == "bound-local-acp" {
				return true
			}
		}
		return false
	})
	acts.OnTestAgent("bound-local-acp")
	waitUI(func() bool { return !st.Admin.AgentsBusy.Peek() })
	acts.OnSaveDefaultRoles(workflow.RoleBindings{Planner: "bound-local-acp", Builder: "codex-cli", Reviewer: "claude-cli"})
	waitUI(func() bool {
		cat := st.Admin.AgentsCatalog.Peek()
		return cat != nil && !st.Admin.AgentsBusy.Peek() && cat.DefaultRoles.Planner == "bound-local-acp"
	})
	acts.OnDeleteCustomAgentWithFallback("bound-local-acp", "agy-acp")
	waitUI(func() bool {
		cat := st.Admin.AgentsCatalog.Peek()
		if cat == nil || st.Admin.AgentsBusy.Peek() || cat.DefaultRoles.Planner != "agy-acp" {
			return false
		}
		for _, a := range cat.Agents {
			if a.Profile.ID == "bound-local-acp" {
				return false
			}
		}
		return true
	})

	// Settings open & save (no speech models fetch on open or diag refresh).
	acts.OnOpenSettings()
	waitUI(func() bool {
		return st.Admin.SettingsOpen.Peek() && !st.Admin.DiagLoading.Peek() && len(st.Admin.Extensions.Peek().Commands) == 25
	})
	w.wg.Wait()
	drain()
	if len(st.Admin.Speech.Models.Peek()) != 0 {
		t.Fatalf("OnOpenSettings must not eagerly fetch speech models, got %d", len(st.Admin.Speech.Models.Peek()))
	}
	confirm := app.BranchDispatchConfirm
	acts.OnSaveSettings(app.UpdateSettingsRequest{BranchDispatchMode: &confirm})
	waitUI(func() bool {
		ws := st.Admin.Settings.Peek()
		return ws != nil && ws.BranchDispatchMode == app.BranchDispatchConfirm && !st.Admin.SettingsOpen.Peek()
	})

	// Panic boundary writes redacted diag log, then read/copy/export diag log.
	acts.OnRenderPanic("boom [REDACTED]", "stack trace line 1")
	waitUI(func() bool {
		v, err := svc.ReadDiagLog(app.DiagLogReadRequest{Limit: 10})
		return err == nil && len(v.Entries) > 0 && v.Entries[len(v.Entries)-1].Op == "ui.panic_boundary"
	})
	acts.OnRefreshDiagLog()
	waitUI(func() bool {
		log := st.Admin.DiagLog.Peek()
		return log != nil && len(log.Entries) > 0 && !st.Admin.DiagLoading.Peek()
	})
	w.wg.Wait()
	drain()
	if len(st.Admin.Speech.Models.Peek()) != 0 {
		t.Fatalf("OnRefreshDiagLog must not fetch speech models, got %d", len(st.Admin.Speech.Models.Peek()))
	}
	acts.OnCopyDiagLog(st.Admin.DiagLog.Peek().RawTail)
	copiedMu.Lock()
	gotCopied := copiedText
	copiedMu.Unlock()
	if gotCopied == "" {
		t.Fatal("expected copied diag log text non-empty")
	}
	acts.OnExportDiagLog()
	waitUI(func() bool { return st.Admin.DiagNotice.Peek() != "" })

	// Dispatch all 8 core palette commands with real handlers and verify side effects.
	prevRight := st.Inspector.Collapsed.Peek()
	acts.OnRunPaletteCommand("ui.toggle_left")
	if !st.LeftCollapsed.Peek() {
		t.Fatal("ui.toggle_left must toggle LeftCollapsed")
	}
	acts.OnRunPaletteCommand("ui.toggle_right")
	if st.Inspector.Collapsed.Peek() == prevRight {
		t.Fatal("ui.toggle_right must toggle Inspector.Collapsed")
	}
	acts.OnRunPaletteCommand("shortcuts.open")
	if !st.Nav.ShortcutsOpen.Peek() {
		t.Fatal("shortcuts.open must open ShortcutsOpen")
	}
	acts.OnRunPaletteCommand("view.agents")
	acts.OnRunPaletteCommand("settings.open")
	acts.OnRunPaletteCommand("diag.export")
	acts.OnRunPaletteCommand("project.add")
	waitUI(func() bool {
		return !st.Admin.AgentsBusy.Peek() && !st.Admin.DiagLoading.Peek() && pickedCount.Load() == 1
	})
	st.SelectedRepo.Set(t.TempDir())
	acts.OnRunPaletteCommand("session.new")
	acts.OnRunPaletteCommand("terminal.open_repo")
	w.wg.Wait()
	drain()
}

func TestWireM3StaleAgentsSeqAndRefcountedBusy(t *testing.T) {
	st := views.NewUIState()
	var qMu sync.Mutex
	var queue []func()
	postUI := func(fn func()) { qMu.Lock(); queue = append(queue, fn); qMu.Unlock() }
	drain := func() {
		for {
			qMu.Lock()
			if len(queue) == 0 {
				qMu.Unlock()
				return
			}
			fns := queue
			queue = nil
			qMu.Unlock()
			for _, fn := range fns {
				fn()
			}
		}
	}

	w := newRuntimeWiring(st, &closeGuard{}, postUI)
	defer w.close()

	// Start op1 (older) and op2 (newer) concurrently.
	seq1 := w.beginAgentsOp()
	seq2 := w.beginAgentsOp()
	drain()
	if !st.Admin.AgentsBusy.Peek() {
		t.Fatal("expected AgentsBusy=true with 2 in-flight ops")
	}

	// op2 completes first -> updates catalog, but AgentsBusy stays true because op1 is still running.
	cat2 := app.AgentsCatalogResult{DefaultRoles: workflow.RoleBindings{Planner: "agy-acp", Builder: "codex-cli"}}
	w.applyAgentsCatalogIfLatest(seq2, cat2)
	w.endAgentsOp()
	drain()
	if !st.Admin.AgentsBusy.Peek() {
		t.Fatal("AgentsBusy must stay true until all in-flight ops finish")
	}
	if got := st.Admin.AgentsCatalog.Peek(); got == nil || got.DefaultRoles.Planner != "agy-acp" {
		t.Fatalf("expected latest catalog cat2 applied, got %+v", got)
	}

	// op1 completes late -> MUST NOT overwrite cat2; AgentsBusy now drops to false.
	cat1 := app.AgentsCatalogResult{DefaultRoles: workflow.RoleBindings{Planner: "claude-cli", Builder: "codex-cli"}}
	w.applyAgentsCatalogIfLatest(seq1, cat1)
	w.endAgentsOp()
	drain()
	if st.Admin.AgentsBusy.Peek() {
		t.Fatal("AgentsBusy must be false when in-flight count hits 0")
	}
	if got := st.Admin.AgentsCatalog.Peek(); got == nil || got.DefaultRoles.Planner != "agy-acp" {
		t.Fatalf("stale op1 overwrote latest catalog: %+v", got)
	}
}

func TestWireM3SaveSettingsClosesModalUnderFlushWatch(t *testing.T) {
	cfgDir := filepath.Join(t.TempDir(), "cfg")
	t.Setenv("DFS_FLOW_CONFIG_DIR", cfgDir)
	svc := app.NewServiceWithDeps(app.Dependencies{SessionsDir: filepath.Join(t.TempDir(), "sessions")})
	st := views.NewUIState()

	var qMu sync.Mutex
	var queue []func()
	postUI := func(fn func()) { qMu.Lock(); queue = append(queue, fn); qMu.Unlock() }

	w := newRuntimeWiring(st, &closeGuard{}, postUI)
	w.ctrl = controller.NewWorkbenchController(svc, w.callbacks(nil))
	defer w.close()
	acts := w.actions()
	sh := views.NewWorkbenchShell(st, acts)

	tt := ui.NewTester(sh.Render, 1024, 768)
	defer tt.Close()
	st.Admin.SettingsOpen.Set(true)
	tt.Frame()

	confirm := app.BranchDispatchConfirm
	acts.OnSaveSettings(app.UpdateSettingsRequest{BranchDispatchMode: &confirm})
	// Flush each posted closure in its own frame, matching MyGo's per-ctx.Post reactive flush.
	waitCond(t, func() bool {
		qMu.Lock()
		var fn func()
		if len(queue) > 0 {
			fn = queue[0]
			queue = queue[1:]
		}
		qMu.Unlock()
		if fn != nil {
			fn()
			tt.Frame()
		}
		return !st.Admin.SettingsSaving.Peek()
	})
	w.wg.Wait()
	for {
		qMu.Lock()
		if len(queue) == 0 {
			qMu.Unlock()
			break
		}
		fn := queue[0]
		queue = queue[1:]
		qMu.Unlock()
		fn()
		tt.Frame()
	}
	if st.Admin.SettingsOpen.Peek() {
		t.Fatal("SettingsModal remained stuck open after successful save under per-post flush")
	}
}
