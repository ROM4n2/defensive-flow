package app

import (
	"bytes"
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/proc"
)

// runTributaryVerifyCommand 只在与指定 SHA 绑定的独立临时工作树中运行命令。
// 工作树无法创建、执行失败或验收后发生漂移，均不签发通过结果。
func (s *Service) runTributaryVerifyCommand(ctx context.Context, repo, commitSHA string, cmd []string) (*SessionVerifyCard, error) {
	start := time.Now()
	card := &SessionVerifyCard{Command: cmd, CommitSHA: commitSHA, ExitCode: -1}
	var outBuf bytes.Buffer
	skipped := false
	checkoutErr := s.workspaces.WithCandidateCheckout(ctx, repo, commitSHA, func(dir string) error {
		card.WorktreeDir = dir
		if len(cmd) == 0 {
			cmd = s.DetectRepoProfile(dir).SuggestedVerify
			card.Command = cmd
		}
		if len(cmd) == 0 || strings.TrimSpace(cmd[0]) == "" {
			skipped = true
			return nil
		}
		res, runErr := s.proc.Run(ctx, proc.Spec{
			Path:           cmd[0],
			Args:           cmd[1:],
			Dir:            dir,
			Stdout:         &outBuf,
			Stderr:         &outBuf,
			CeilingTimeout: defaultVerifyTimeout,
			GracePeriod:    2 * time.Second,
		})
		if res.Exited {
			card.ExitCode = res.ExitCode
		}
		if runErr != nil {
			return runErr
		}
		if res.Fault != proc.FaultNone || !res.Exited {
			return fmt.Errorf("verification process fault=%q exited=%t", res.Fault, res.Exited)
		}
		card.Passed = res.ExitCode == 0
		return nil
	})
	if skipped && checkoutErr == nil {
		return nil, nil
	}
	output := outBuf.String()
	if len(output) > maxVerifyOutputBytes {
		output = truncateUTF8(output, maxVerifyOutputBytes) + "\n…（已截断）"
	}
	if checkoutErr != nil {
		card.Passed = false
		// 命令零退出但工作树验证/清理失败时，不显示 0 作为有效成功退出码。
		if card.ExitCode == 0 {
			card.ExitCode = -1
		}
		output += "\n" + checkoutErr.Error()
	}
	card.Output = strings.TrimSpace(output)
	card.DurationMs = time.Since(start).Milliseconds()
	s.emitHook(ctx, HookPayload{Event: HookVerifyFinished, Repo: repo, CommitSHA: commitSHA, Meta: map[string]string{"passed": strconv.FormatBool(card.Passed), "exit_code": strconv.Itoa(card.ExitCode), "duration_ms": strconv.FormatInt(card.DurationMs, 10)}})
	return card, nil
}
