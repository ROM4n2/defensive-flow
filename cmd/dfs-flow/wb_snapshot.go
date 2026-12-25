package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func wbSnapshot(ctx context.Context, args []string, out io.Writer, svc *app.Service) error {
	fs := flag.NewFlagSet("wb snapshot", flag.ContinueOnError)
	session := fs.String("session", "", "session ID")
	asJSON := fs.Bool("json", false, "emit JSON")
	wantJSON, err := parseWorkbenchFlags(fs, args)
	if err != nil {
		return emitWorkbenchInputError(out, "wb snapshot", wantJSON || *asJSON, err)
	}
	if fs.NArg() != 0 || strings.TrimSpace(*session) == "" {
		return emitWorkbenchInputError(out, "wb snapshot", wantJSON || *asJSON, errors.New("usage: dfs-flow wb snapshot --session SESSION_ID [--json]"))
	}
	queryCtx, cancel := context.WithTimeout(ctx, repoQueryTimeout)
	defer cancel()
	snap, err := svc.GetSessionSnapshot(queryCtx, strings.TrimSpace(*session))
	return emitWorkbenchResult(out, "wb snapshot", *asJSON, snap, false, err, writeSnapshotText)
}

func wbCheckpoint(ctx context.Context, args []string, out io.Writer, svc *app.Service) error {
	fs := flag.NewFlagSet("wb checkpoint", flag.ContinueOnError)
	session := fs.String("session", "", "session ID")
	tributary := fs.String("tributary", "", "tributary ID")
	asJSON := fs.Bool("json", false, "emit JSON")
	wantJSON, err := parseWorkbenchFlags(fs, args)
	if err != nil {
		return emitWorkbenchInputError(out, "wb checkpoint", wantJSON || *asJSON, err)
	}
	if fs.NArg() != 0 || strings.TrimSpace(*session) == "" || strings.TrimSpace(*tributary) == "" {
		return emitWorkbenchInputError(out, "wb checkpoint", wantJSON || *asJSON, errors.New("usage: dfs-flow wb checkpoint --session SESSION_ID --tributary TRIB_ID [--json]"))
	}
	queryCtx, cancel := context.WithTimeout(ctx, repoQueryTimeout)
	defer cancel()
	res, err := svc.InspectTributaryCheckpoint(queryCtx, strings.TrimSpace(*session), strings.TrimSpace(*tributary))
	return emitWorkbenchResult(out, "wb checkpoint", *asJSON, res, false, err, writeCheckpointText)
}

func writeSnapshotText(out io.Writer, snap workflow.SessionSnapshot) error {
	if _, err := fmt.Fprintf(out, "会话：%s | 版本：v%d | 主阶段：%s | 支流：%d | 待办：%d\n",
		snap.SessionID, snap.StateVersion, snap.MainPhase, len(snap.Tributaries), len(snap.PendingActions)); err != nil {
		return err
	}
	for _, t := range snap.Tributaries {
		label := "无验收规约 / 未验证"
		if t.Acceptance != nil && strings.TrimSpace(t.Acceptance.Label) != "" {
			label = t.Acceptance.Label
		}
		if _, err := fmt.Fprintf(out, "支流：%s | 阶段：%s | 候选：%s | 执行器退出：%v(%s) | 验收：%s\n",
			t.TributaryID, t.Phase, orDash(t.CandidateSHA), t.ExecutorExited, orDash(t.ExecutorOutcome), label); err != nil {
			return err
		}
	}
	for _, a := range snap.PendingActions {
		if _, err := fmt.Fprintf(out, "待办：[%s] %s (%s)\n", a.Kind, a.Title, orDash(a.Reason)); err != nil {
			return err
		}
	}
	return nil
}

func writeCheckpointText(out io.Writer, res app.ReconcileTributaryResult) error {
	obs := res.Observation
	if _, err := fmt.Fprintf(out, "支流：%s | 判定：%s | 尝试：%s | 可认领：%v | 洁净：%v\n",
		res.View.Tributary.ID, obs.Disposition, orDash(obs.AttemptID), obs.CanClaimCandidate, obs.Clean); err != nil {
		return err
	}
	if obs.Reason != "" {
		if _, err := fmt.Fprintf(out, "说明：%s\n", obs.Reason); err != nil {
			return err
		}
	}
	if obs.ExpectedBranch != "" || obs.ActualBranch != "" {
		if _, err := fmt.Fprintf(out, "分支：预期 %s | 实际 %s\n", orDash(obs.ExpectedBranch), orDash(obs.ActualBranch)); err != nil {
			return err
		}
	}
	if obs.StartSHA != "" || obs.HeadSHA != "" {
		if _, err := fmt.Fprintf(out, "提交：起始 %s | 当前 %s\n", orDash(obs.StartSHA), orDash(obs.HeadSHA)); err != nil {
			return err
		}
	}
	if len(obs.DirtyPaths) > 0 {
		if _, err := fmt.Fprintf(out, "未提交文件：%s\n", strings.Join(obs.DirtyPaths, ", ")); err != nil {
			return err
		}
	}
	return nil
}
