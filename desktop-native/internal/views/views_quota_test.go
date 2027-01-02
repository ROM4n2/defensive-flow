package views

import (
	"strings"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/egoist/mygo/ui"
)

func TestQuotaStateSyncAndApplySettingsPatch(t *testing.T) {
	qs := NewQuotaState()
	if qs.Hidden.Peek() || qs.CLIProbeEnabled.Peek() || !qs.SettingsShowQuotas.Peek() || qs.SettingsCLIProbe.Peek() {
		t.Fatalf("unexpected default QuotaState flags")
	}
	qs.PopoverOpen.Set(true)
	qs.SyncSettings(app.WorkbenchSettings{
		HideSubscriptionQuotas: true,
		EnableCLIQuotaProbe:    true,
	})
	if !qs.Hidden.Peek() || !qs.CLIProbeEnabled.Peek() || qs.PopoverOpen.Peek() {
		t.Fatalf("expected Hidden=true, CLIProbeEnabled=true and popover closed")
	}
	if qs.SettingsShowQuotas.Peek() || !qs.SettingsCLIProbe.Peek() {
		t.Fatalf("expected draft flags synced from settings")
	}

	qs.SettingsShowQuotas.Set(true)
	qs.SettingsCLIProbe.Set(false)
	var req app.UpdateSettingsRequest
	qs.ApplySettingsPatch(&req)
	if req.HideSubscriptionQuotas == nil || *req.HideSubscriptionQuotas {
		t.Fatalf("expected HideSubscriptionQuotas=false in patch, got %v", req.HideSubscriptionQuotas)
	}
	if req.EnableCLIQuotaProbe == nil || *req.EnableCLIQuotaProbe {
		t.Fatalf("expected EnableCLIQuotaProbe=false in patch, got %v", req.EnableCLIQuotaProbe)
	}
}

func TestQuotaCapsulePopoverAndSettingsRender(t *testing.T) {
	qs := NewQuotaState()
	now := time.Now().UTC()
	qs.Overview.Set(workflow.QuotaOverview{
		UpdatedAt: now,
		Providers: []workflow.ProviderQuotaSnapshot{
			{
				Provider:    workflow.QuotaProviderCodex,
				DisplayName: "Codex",
				Status:      workflow.QuotaStatusOK,
				PlanType:    "plus",
				Source:      workflow.QuotaSourceLocalJSONL,
				Windows: []workflow.QuotaWindow{
					{ID: "primary", Label: "5h", WindowKind: workflow.QuotaWindow5h, RemainingPct: 72, ResetsAt: now.Add(2 * time.Hour), Available: true},
					{ID: "secondary", Label: "周", WindowKind: workflow.QuotaWindowWeekly, RemainingPct: 45, ResetsAt: now.Add(48 * time.Hour), Available: true},
				},
			},
			{
				Provider:    workflow.QuotaProviderAntigravity,
				DisplayName: "Antigravity",
				Status:      workflow.QuotaStatusDisabled,
				Source:      workflow.QuotaSourceCLIProbe,
				ErrorHint:   "默认关闭（开启后会写 CLI 缓存/日志）",
				Windows: []workflow.QuotaWindow{
					{ID: "gemini-weekly", Label: "Gemini 周", WindowKind: workflow.QuotaWindowWeekly, RemainingPct: 100, Disabled: true, Available: false},
				},
			},
		},
	})

	var refreshed, openedSettings int
	actions := QuotaActions{
		OnRefreshQuotas:     func(force bool) { if force { refreshed++ } },
		OnOpenQuotaSettings: func() { openedSettings++ },
	}
	tt := ui.NewTester(func() {
		ui.Column().Children(func() {
			renderQuotaCapsule(qs, actions)
			renderQuotaSettingsSection(qs)
		})
	}, 960, 720)
	defer tt.Close()
	tt.Frame()

	if !tt.HasText("Codex 45%") {
		t.Fatalf("expected capsule to show lowest available window Codex 45%%, got %v", tt.Texts())
	}
	if !tt.HasText("在侧栏底部显示订阅额度") || !tt.HasText("Antigravity 用量命令行查询") || !tt.HasText("默认关闭，开启后执行 agy usage 会写入其自身缓存与日志。") {
		t.Fatalf("expected quota settings checkboxes rendered, got %v", tt.Texts())
	}

	// 点击胶囊展开 Popover，验证明细与说明文案，且不显示假 100%。
	if err := tt.Click("本地订阅额度"); err != nil {
		t.Fatalf("click quota capsule failed: %v", err)
	}
	tt.Frame()
	for _, want := range []string{"Codex · plus", "剩余 72%", "剩余 45%", "未启用", "Claude Code 可在 CLI 执行 /usage"} {
		found := false
		for _, txt := range tt.Texts() {
			if strings.Contains(txt, want) {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("popover missing %q in %v", want, tt.Texts())
		}
	}
	for _, txt := range tt.Texts() {
		if strings.Contains(txt, "100%") {
			t.Fatalf("disabled bucket leaked fake 100%%: %q", txt)
		}
	}

	// 手动刷新触发 force=true。
	if err := tt.Click("刷新订阅额度"); err != nil {
		t.Fatalf("click refresh failed: %v", err)
	}
	tt.Frame()
	if refreshed != 1 {
		t.Fatalf("expected refreshed=1, got %d", refreshed)
	}

	// 打开设置按钮关闭 Popover 并触发回调。
	if err := tt.Click("打开订阅额度设置"); err != nil {
		t.Fatalf("click open settings failed: %v", err)
	}
	tt.Frame()
	if openedSettings != 1 || qs.PopoverOpen.Peek() {
		t.Fatalf("expected openedSettings=1 and popover closed, got %d open=%v", openedSettings, qs.PopoverOpen.Peek())
	}

	// 隐藏开关生效后 L0 胶囊消失。
	qs.Hidden.Set(true)
	tt.Frame()
	if tt.HasText("Codex 45%") {
		t.Fatalf("expected capsule hidden when Hidden=true, got %v", tt.Texts())
	}
	if u, ow := tt.Untracked(), tt.OwnedWrites(); len(u) != 0 || len(ow) != 0 {
		t.Fatalf("reactivity leak untracked=%v owned=%v", u, ow)
	}
}
