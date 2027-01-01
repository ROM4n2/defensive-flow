package app

import (
	"context"
	"errors"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// compactCommandsWait 为冷启动 ACP 会话等待异步 available_commands_update 的有界窗口。
var compactCommandsWait = 2 * time.Second

func (s *Service) checkCompactSupported(
	ctx context.Context,
	sessionID, laneID, profileOverride string,
	prof executor.AgentProfile,
) (supported bool, reason string, guardErr error) {
	if prof.Protocol != executor.ProtocolACP && prof.Driver != "acp" {
		return false, "当前执行器为 CLI 通道，不支持 ACP 原生 /compact", nil
	}
	lane := normalizeLaneID(laneID)
	snap := s.GetSessionControls(sessionID, lane)
	needWarm := !snap.Connected || (profileOverride != "" && snap.ProfileID != "" && snap.ProfileID != profileOverride)
	var (
		subCh <-chan workflow.SessionControlsSnapshot
		unsub func()
	)
	if needWarm || len(snap.Commands) == 0 {
		subCh, unsub = s.SubscribeSessionControls(sessionID, lane)
		defer unsub()
	}
	if needWarm {
		warmed, err := s.WarmSessionControls(ctx, sessionID, lane, profileOverride)
		if err != nil {
			var ae *AppError
			if errors.As(err, &ae) && (ae.Code == "guard_paused" || ae.Code == "incompatible_schema" || ae.Code == "corrupt_record" || ae.Code == "unsupported_strict_guard" || ae.Code == "guard_init_failed") {
				return false, "", err
			}
			return false, "无法建立 ACP 会话以核验 /compact 能力: " + err.Error(), nil
		}
		snap = warmed
	}
	if snap.Connected && len(snap.Commands) == 0 && subCh != nil {
		snap = s.waitForCompactCommands(ctx, sessionID, lane, profileOverride, subCh)
	}
	if !workflow.HasSlashCommand(snap.Commands, "compact") {
		return false, "当前 ACP 执行器未声明 /compact 能力", nil
	}
	return true, "", nil
}

// waitForCompactCommands 在冷启动 ACP 会话期间等待异步 available_commands_update，超时或取消时返回当前快照。
func (s *Service) waitForCompactCommands(
	ctx context.Context,
	sessionID, lane, profileOverride string,
	subCh <-chan workflow.SessionControlsSnapshot,
) workflow.SessionControlsSnapshot {
	// 多数 ACP 实现（如 codex-acp/opencode-acp）在 NewSession 返回后才异步推送 available_commands_update。
	snap := s.GetSessionControls(sessionID, lane)
	if len(snap.Commands) != 0 || compactCommandsWait <= 0 {
		return snap
	}
	timer := time.NewTimer(compactCommandsWait)
	defer timer.Stop()
	for len(snap.Commands) == 0 {
		select {
		case next, ok := <-subCh:
			if !ok {
				return snap
			}
			if profileOverride == "" || next.ProfileID == "" || next.ProfileID == profileOverride {
				snap = next
			}
		case <-timer.C:
			return s.GetSessionControls(sessionID, lane)
		case <-ctx.Done():
			return snap
		}
	}
	return snap
}
