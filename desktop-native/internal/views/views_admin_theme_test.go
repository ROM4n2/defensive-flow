package views

import (
	"strings"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/egoist/mygo/ui"
)

func assertZeroSignals(t *testing.T, tt *ui.Tester) {
	t.Helper()
	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("untracked signal reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) != 0 {
		t.Fatalf("owned writes: %v", w)
	}
}

func TestM5AgentsViewDualThemeCardsAndForm(t *testing.T) {
	for _, themeMode := range []string{app.ThemeLight, app.ThemeDark} {
		t.Run(themeMode, func(t *testing.T) {
			st := NewUIState()
			st.SyncThemeMode(themeMode)
			st.LeftCollapsed.Set(true)
			st.Admin.ActiveView.Set("agents")
			st.Admin.SyncAgentsCatalog(sampleAdminCatalog())

			var saved app.AgentProfile
			sh := NewWorkbenchShell(st, Actions{
				AdminActions: AdminActions{
					OnSaveCustomAgent: func(p app.AgentProfile) { saved = p },
				},
			})
			tt := ui.NewTester(sh.Render, 1280, 1500)
			defer tt.Close()
			tt.SetScale(1.5)
			tt.Advance(16 * time.Millisecond)
			tt.Frame()

			for _, want := range []string{
				"Agents", "默认助手", "已就绪（4）", "未安装（1）",
				"已就绪", "已安装 · 首次使用验证", "未安装", "不兼容", "探测错误", "＋ 添加自定义 Agent",
			} {
				if !tt.HasText(want) {
					t.Fatalf("theme=%s missing text %q in %v", themeMode, want, tt.Texts())
				}
			}

			// 展开左侧栏图标按钮保留原有 Label。
			if err := tt.Click("展开左侧栏"); err != nil {
				t.Fatalf("click expand sidebar failed: %v", err)
			}
			if st.LeftCollapsed.Peek() {
				t.Fatal("expected LeftCollapsed=false after clicking 展开左侧栏")
			}

			if err := tt.Click("＋ 添加自定义 Agent"); err != nil {
				t.Fatalf("click open custom form failed: %v", err)
			}
			tt.Frame()
			if err := tt.Click("▸ 高级选项"); err != nil {
				t.Fatalf("click expand form advanced failed: %v", err)
			}
			tt.Frame()
			st.Admin.FormID.Set("m5-agent")
			st.Admin.FormCommand.Set("m5cmd")
			tt.Frame()
			if err := tt.Click("保存 Agent"); err != nil {
				t.Fatalf("click submit agent failed: %v", err)
			}
			if saved.ID != "m5-agent" || saved.Command != "m5cmd" {
				t.Fatalf("unexpected saved agent: %+v", saved)
			}
			assertZeroSignals(t, tt)
		})
	}
}

func TestM5SettingsModalThemeSegmentedDualSaveAndReset(t *testing.T) {
	for _, themeMode := range []string{app.ThemeLight, app.ThemeDark} {
		t.Run(themeMode, func(t *testing.T) {
			st := NewUIState()
			st.SyncSettings(app.WorkbenchSettings{
				BranchDispatchMode: app.BranchDispatchAuto,
				ThemeMode:          themeMode,
				IndexPath:          "D:/cfg/index.json",
			})
			st.Admin.SettingsOpen.Set(true)

			var lastReq app.UpdateSettingsRequest
			sh := NewWorkbenchShell(st, Actions{
				AdminActions: AdminActions{
					OnSaveSettings: func(req app.UpdateSettingsRequest) { lastReq = req },
				},
			})
			tt := ui.NewTester(sh.Render, 1280, 1500)
			defer tt.Close()
			tt.SetScale(1.5)
			tt.Advance(16 * time.Millisecond)
			tt.Frame()

			for _, want := range []string{"设置", "外观主题", "跟随系统", "浅色", "深色"} {
				if !tt.HasText(want) {
					t.Fatalf("theme=%s missing settings text %q", themeMode, want)
				}
			}

			// 验证主题分段切换 0/1/2 与双字段保存。
			for idx, expectTheme := range []string{app.ThemeSystem, app.ThemeLight, app.ThemeDark} {
				st.Admin.SettingsThemeMode.Set(idx)
				st.Admin.SettingsDispatchMode.Set(idx % 2)
				tt.Frame()
				if err := tt.Click("保存设置"); err != nil {
					t.Fatalf("click save failed at idx=%d: %v", idx, err)
				}
				if lastReq.BranchDispatchMode == nil || lastReq.ThemeMode == nil || *lastReq.ThemeMode != expectTheme {
					t.Fatalf("idx=%d expected dual-field save ThemeMode=%q, got %+v", idx, expectTheme, lastReq)
				}
			}

			// 修改草稿后点击取消，必须重置为持久化配置。
			st.Admin.SettingsDispatchMode.Set(1)
			st.Admin.SettingsThemeMode.Set(0)
			tt.Frame()
			if err := tt.Click("取消"); err != nil {
				t.Fatalf("click cancel failed: %v", err)
			}
			tt.Frame()
			wantThemeIdx := 1
			if themeMode == app.ThemeDark {
				wantThemeIdx = 2
			}
			if st.Admin.SettingsThemeMode.Peek() != wantThemeIdx || st.Admin.SettingsDispatchMode.Peek() != 0 {
				t.Fatalf("cancel did not reset draft: themeIdx=%d dispatch=%d", st.Admin.SettingsThemeMode.Peek(), st.Admin.SettingsDispatchMode.Peek())
			}

			// 重新打开后再改草稿并点击 vector 关闭图标，同样必须重置。
			st.Admin.SettingsOpen.Set(true)
			tt.Frame()
			st.Admin.SettingsThemeMode.Set(0)
			tt.Frame()
			if err := tt.Click("关闭设置"); err != nil {
				t.Fatalf("click close icon failed: %v", err)
			}
			tt.Frame()
			if st.Admin.SettingsOpen.Peek() || st.Admin.SettingsThemeMode.Peek() != wantThemeIdx {
				t.Fatalf("close icon did not reset draft: open=%v themeIdx=%d", st.Admin.SettingsOpen.Peek(), st.Admin.SettingsThemeMode.Peek())
			}
			assertZeroSignals(t, tt)
		})
	}

	t.Run("nil_settings_reset", func(t *testing.T) {
		st := NewUIState()
		st.Admin.SettingsOpen.Set(true)
		sh := NewWorkbenchShell(st, Actions{})
		tt := ui.NewTester(sh.Render, 1280, 1500)
		defer tt.Close()
		tt.SetScale(1.5)
		tt.Advance(16 * time.Millisecond)
		tt.Frame()

		st.Admin.SettingsThemeMode.Set(2)
		st.Admin.SettingsDispatchMode.Set(1)
		tt.Frame()
		if err := tt.Click("关闭设置"); err != nil {
			t.Fatalf("click close icon failed: %v", err)
		}
		tt.Frame()
		if st.Admin.SettingsOpen.Peek() || st.Admin.SettingsThemeMode.Peek() != 0 || st.Admin.SettingsDispatchMode.Peek() != 0 {
			t.Fatalf("nil settings close did not reset draft: open=%v themeIdx=%d dispatch=%d",
				st.Admin.SettingsOpen.Peek(), st.Admin.SettingsThemeMode.Peek(), st.Admin.SettingsDispatchMode.Peek())
		}
		assertZeroSignals(t, tt)
	})
}

func TestM5PaletteBannersOverlaysAndErrorBoundaryDualTheme(t *testing.T) {
	for _, themeMode := range []string{app.ThemeLight, app.ThemeDark} {
		t.Run(themeMode, func(t *testing.T) {
			st := NewUIState()
			st.SyncThemeMode(themeMode)
			st.Admin.Extensions.Set(app.ExtensionCatalog{
				Commands: []app.CommandContribution{
					{ID: "theme.toggle", Title: "切换外观主题", Category: "视图", Shortcut: "Ctrl+T", When: "always"},
				},
			})
			st.Projects.Set([]app.ProjectGroup{{Repo: "D:/repo/demo", RepoName: "demo"}})
			st.LastError.Set(&app.AppError{Code: "net_err", Message: "连接失败", Detail: "超时", Retryable: true})
			st.StatusNotice.Set("主题已更新")
			st.Admin.PaletteOpen.Set(true)

			sh := NewWorkbenchShell(st, Actions{})
			tt := ui.NewTester(sh.Render, 1280, 960)
			defer tt.Close()
			tt.SetScale(1.5)
			tt.Advance(16 * time.Millisecond)
			tt.Frame()

			for _, want := range []string{"命令面板", "ESC", "切换外观主题", "Ctrl+T", "[net_err] 连接失败", "可重试", "主题已更新"} {
				if !tt.HasText(want) {
					t.Fatalf("theme=%s missing text %q in %v", themeMode, want, tt.Texts())
				}
			}

			if err := tt.Click("关闭命令面板"); err != nil {
				t.Fatalf("click close palette failed: %v", err)
			}
			if err := tt.Click("关闭提示"); err != nil {
				t.Fatalf("click close error banner failed: %v", err)
			}
			if err := tt.Click("关闭状态提示"); err != nil {
				t.Fatalf("click close status toast failed: %v", err)
			}
			tt.Frame()
			if st.Admin.PaletteOpen.Peek() || st.LastError.Peek() != nil || st.StatusNotice.Peek() != "" {
				t.Fatal("expected palette, error banner, and toast all dismissed")
			}
			assertZeroSignals(t, tt)
		})
	}

	// 错误边界在深浅主题下均可捕获脱敏并恢复。
	for _, themeMode := range []string{app.ThemeLight, app.ThemeDark} {
		t.Run("error_boundary_"+themeMode, func(t *testing.T) {
			st := NewUIState()
			st.SyncThemeMode(themeMode)
			shouldPanic := true
			var reported string
			tt := ui.NewTester(func() {
				ui.Themed(func() *ui.Theme {
					return BuildTheme(st.ThemeMode.Get(), false, ui.Preferences{})
				}).Children(func() {
					SafeRender(st, func(msg, _ string) { reported = msg }, func() {
						if shouldPanic {
							panic("crash ghp_1234567890abcdef1234")
						}
						ui.Text("已恢复视图")
					})
				})
			}, 900, 640)
			defer tt.Close()
			tt.SetScale(1.5)
			tt.Frame()

			if !tt.HasText("界面遇到渲染异常") || strings.Contains(reported, "ghp_1234567890abcdef1234") {
				t.Fatalf("expected redacted panic fallback, reported=%q", reported)
			}
			shouldPanic = false
			if err := tt.Click("恢复界面"); err != nil {
				t.Fatalf("click recover failed: %v", err)
			}
			tt.Frame()
			if !tt.HasText("已恢复视图") {
				t.Fatalf("expected recovered UI, got %v", tt.Texts())
			}
			assertZeroSignals(t, tt)
		})
	}
}
