package app

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/ROM4n2/defensive-flow/internal/workspace"
)

func (s *Service) precheckTributaryGuard(tribDir string) error {
	rec, err := loadGuardState(tribDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if rec.GuardState == workflow.GuardStatePausedFailure {
		return appErr("guard_paused", "守卫处于 paused_guard_failure 状态，禁止执行受保护操作", rec.PauseReason, guardStatePath(tribDir), false)
	}
	return nil
}

// resolveTributaryGuard 从磁盘权威 guard/state.json 恢复严格模式守卫配置与 AllowedScope。
// 标准模式（文件不存在或 GuardMode != strict）返回 (nil, nil, nil)；
// 损坏、不兼容版本或已暂停状态一律 Fail-Closed 返回错误，绝不降级至无守卫会话。
func (s *Service) resolveTributaryGuard(
	ctx context.Context,
	sessionID, tribID, tribDir, attemptID string,
) (*executor.StrictGuardConfig, []string, error) {
	rec, err := loadGuardState(tribDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil, nil
		}
		return nil, nil, err
	}
	if rec.GuardState == workflow.GuardStatePausedFailure {
		return nil, nil, appErr("guard_paused", "守卫处于 paused_guard_failure 状态，禁止执行受保护操作", rec.PauseReason, guardStatePath(tribDir), false)
	}
	if rec.GuardMode != workflow.GuardModeStrict {
		return nil, nil, nil
	}
	effectiveAttempt := strings.TrimSpace(attemptID)
	if effectiveAttempt == "" {
		effectiveAttempt = rec.AttemptID
	}
	var charterCopy *workflow.ExecutionCharter
	var allowedScope []string
	if rec.Charter != nil {
		cp := *rec.Charter
		if effectiveAttempt != "" && workflow.ValidAttemptID(effectiveAttempt) {
			cp.AttemptID = effectiveAttempt
		}
		cp.AllowedScope = slices.Clone(rec.Charter.AllowedScope)
		charterCopy = &cp
		allowedScope = slices.Clone(cp.AllowedScope)
	}
	cfg := s.NewStrictGuardConfig(
		ctx,
		sessionID,
		tribID,
		effectiveAttempt,
		rec.PolicyVersion,
		s.guardPlatform,
		charterCopy,
		nil,
		proc.DefaultEnvRedactor(),
	)
	return cfg, allowedScope, nil
}

// beginTributaryTurnGuarded 先执行守卫预检（避免损坏/暂停守卫污染 checkpoint），
// 再写入新尝试检查点并构建绑定新 AttemptID 的严格守卫配置。
func (s *Service) beginTributaryTurnGuarded(
	ctx context.Context,
	tribDir string,
	mainRec SessionRecord,
	trib *TributaryRecord,
	wsSess workspace.Session,
	parentSHA string,
) (workflow.AttemptCheckpoint, *executor.StrictGuardConfig, []string, error) {
	if gErr := s.precheckTributaryGuard(tribDir); gErr != nil {
		return workflow.AttemptCheckpoint{}, nil, nil, gErr
	}
	cp, cpErr := s.beginTributaryAttempt(tribDir, mainRec, trib, wsSess, parentSHA)
	if cpErr != nil {
		return workflow.AttemptCheckpoint{}, nil, nil, cpErr
	}
	guardCfg, allowedScope, gErr := s.resolveTributaryGuard(ctx, mainRec.ID, trib.ID, tribDir, cp.AttemptID)
	if gErr != nil {
		return cp, nil, nil, gErr
	}
	return cp, guardCfg, allowedScope, nil
}

func isStrictGuardError(err error) bool {
	return errors.Is(err, executor.ErrUnsupportedStrictGuard) ||
		errors.Is(err, executor.ErrGuardInitFailed) ||
		errors.Is(err, executor.ErrCapabilityRevoked) ||
		errors.Is(err, executor.ErrGuardPaused) ||
		errors.Is(err, executor.ErrPermissionDenied)
}

func (s *Service) mapTributaryExecErr(ctx context.Context, invErr error) *AppError {
	if isStrictGuardError(invErr) {
		return guardErrToAppErr(invErr)
	}
	code := classifyStepErr(ctx, invErr, "executor")
	return appErr(code, "支流 Worker 执行失败", invErr.Error(), "", true)
}
