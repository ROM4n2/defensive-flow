package views

import (
	"fmt"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (sh *WorkbenchShell) renderRecoveryActionBanner(trib workflow.TributarySnapshot) {
	rec := trib.Recovery
	if rec == nil {
		return
	}
	needsBanner := trib.Phase == workflow.PhaseNeedsConfirmation ||
		rec.Disposition == workflow.RecoveryNeedsConfirmation ||
		rec.Disposition == workflow.RecoveryIncompatibleSchema ||
		rec.Disposition == workflow.RecoveryCorruptRecord
	if !needsBanner {
		return
	}

	deliv := sh.state.Delivery
	isIncompat := rec.Disposition == workflow.RecoveryIncompatibleSchema
	isCorrupt := rec.Disposition == workflow.RecoveryCorruptRecord
	expanded := deliv.RecoveryExpanded.Get()[trib.TributaryID]
	busyMap := deliv.BusyKeys.Get()
	busy := busyMap["rec:"+trib.TributaryID] || busyMap["claim:"+trib.TributaryID] || busyMap["abandon:"+trib.TributaryID]

	headline := "恢复现场待人工确认（未清理工作树、未自动重派）"
	if isIncompat {
		minV, maxV := rec.SupportedMin, rec.SupportedMax
		if minV == 0 {
			minV = 1
		}
		if maxV == 0 {
			maxV = 1
		}
		headline = fmt.Sprintf("检查点版本不兼容（磁盘 v%d · 支持 v%d..v%d）", rec.DiskSchemaVersion, minV, maxV)
	} else if isCorrupt {
		headline = "检查点记录损坏（原文件已原样保留）"
	}

	accPassed := trib.Acceptance != nil && trib.Acceptance.AllRequiredPassed
	accLabel, accBg := "尚未通过独立验收", amberBgSoft
	if accPassed {
		accLabel, accBg = "独立验收通过", jadeBgSoft
	}

	ui.Column().Style(
		s.Width(s.Fill),
		s.Padding(8, 12),
		s.Gap(6),
		s.Background(dangerSoft),
		s.BorderWidth(0, 0, 1, 0),
		s.BorderColor(s.Palette.Danger),
	).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Wrap(true), s.Gap(6)).Children(func() {
			prefix := "▸ "
			if expanded {
				prefix = "▾ "
			}
			ui.Button(prefix+headline).
				Label("展开恢复现场").
				OnClick(func() {
					next := cloneBoolMap(deliv.RecoveryExpanded.Peek())
					next[trib.TributaryID] = !expanded
					deliv.RecoveryExpanded.Set(next)
				}).Style(s.Padding(2, 4), s.FontSize(12), s.FontWeight(s.Semibold))
			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
				if trib.ExecutorExited {
					out := trib.ExecutorOutcome
					if out == "" {
						out = "exited"
					}
					ui.Badge(fmt.Sprintf("执行器已退出（%s）", out))
				}
				ui.Badge(accLabel).Style(s.Background(accBg))
			})
		})

		if rec.Reason != "" {
			ui.Text(rec.Reason).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		}

		ui.Row().Style(s.Gap(6), s.Wrap(true), s.Align(s.Center)).Children(func() {
			// incompatible_schema 与 corrupt_record 严格只读：隐藏认领/核对/放弃按钮。
			if !isIncompat && !isCorrupt && rec.CanClaimCandidate {
				ui.Button("认领当前候选并独立验收").Disabled(busy).OnClick(func() {
					if sh.actions.OnClaimRecoveredCandidate != nil {
						sh.actions.OnClaimRecoveredCandidate(trib.TributaryID, rec.AttemptID)
					}
				}).Style(s.Padding(3, 8), s.FontSize(11), s.Background(jadeBgSoft), s.TextColor(jadeColor))
			}
			if !isIncompat && !isCorrupt {
				ui.Button("重新核对").Disabled(busy).OnClick(func() {
					if sh.actions.OnReconcileTributary != nil {
						sh.actions.OnReconcileTributary(trib.TributaryID)
					}
				}).Style(s.Padding(3, 8), s.FontSize(11))
			}
			if rec.WorktreePath != "" {
				ui.Button("打开目录人工处理").OnClick(func() {
					if sh.actions.OnOpenTerminal != nil {
						sh.actions.OnOpenTerminal(rec.WorktreePath)
					}
				}).Style(s.Padding(3, 8), s.FontSize(11))
			}
			if !isIncompat && !isCorrupt {
				ui.Button("放弃旧尝试").Disabled(busy).OnClick(func() {
					if sh.actions.OnAbandonAttempt != nil {
						sh.actions.OnAbandonAttempt(trib.TributaryID, rec.AttemptID)
					}
				}).Style(s.Padding(3, 8), s.FontSize(11))
			}
		})

		if !expanded {
			return
		}
		ui.Column().Style(s.Width(s.Fill), s.Padding(6, 8), s.Gap(2), s.Radius(6), s.Background(s.Palette.Surface)).Children(func() {
			ui.Text("预期分支："+fallbackDash(rec.ExpectedBranch)).Style(s.FontSize(11))
			ui.Text("实际分支："+fallbackDash(rec.ActualBranch)).Style(s.FontSize(11))
			ui.Text("起始提交："+shortAcceptSHA(rec.StartSHA)).Style(s.FontSize(11))
			ui.Text("当前 HEAD："+shortAcceptSHA(rec.HeadSHA)).Style(s.FontSize(11))
			if len(rec.DirtyPaths) > 0 {
				limit := min(len(rec.DirtyPaths), 6)
				ui.Text("未提交文件："+strings.Join(rec.DirtyPaths[:limit], ", ")).Style(s.FontSize(11))
			}
		})
	})
}

func fallbackDash(v string) string {
	if strings.TrimSpace(v) == "" {
		return "-"
	}
	return v
}
