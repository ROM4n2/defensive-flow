package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/app"
)

func wbGuard(args []string, out io.Writer, svc *app.Service) error {
	fs := flag.NewFlagSet("wb guard", flag.ContinueOnError)
	session := fs.String("session", "", "session ID")
	tributary := fs.String("tributary", "", "tributary ID")
	asJSON := fs.Bool("json", false, "emit JSON")
	wantJSON, err := parseWorkbenchFlags(fs, args)
	if err != nil {
		return emitWorkbenchInputError(out, "wb guard", wantJSON || *asJSON, err)
	}
	if fs.NArg() != 0 || strings.TrimSpace(*session) == "" || strings.TrimSpace(*tributary) == "" {
		return emitWorkbenchInputError(out, "wb guard", wantJSON || *asJSON, errors.New("usage: dfs-flow wb guard --session SESSION_ID --tributary TRIB_ID [--json]"))
	}
	view, err := svc.InspectGuardState(strings.TrimSpace(*session), strings.TrimSpace(*tributary))
	return emitWorkbenchResult(out, "wb guard", *asJSON, view, false, err, writeGuardText)
}

func writeGuardText(out io.Writer, view app.GuardStateView) error {
	if _, err := fmt.Fprintf(out, "支流：%s | 模式：%s | 守卫态：%s | 策略：%s (v%d) | 撤权：%d | 待审批：%d\n",
		view.TributaryID, view.GuardMode, view.GuardState, view.PolicyVersion, view.PolicySeq, len(view.Revocations), len(view.PendingApprovals)); err != nil {
		return err
	}
	if view.PauseReason != "" {
		if _, err := fmt.Fprintf(out, "暂停原因：%s\n", view.PauseReason); err != nil {
			return err
		}
	}
	for _, r := range view.Revocations {
		if _, err := fmt.Fprintf(out, "撤权：[%v] %s %s (%s)\n", r.Active, r.Capability, orDash(r.TargetPrefix), orDash(r.Reason)); err != nil {
			return err
		}
	}
	for _, p := range view.PendingApprovals {
		if _, err := fmt.Fprintf(out, "待审批：%s | %s %s (%s)\n", p.ActionID, p.Operation, orDash(p.TargetPath), orDash(p.Reason)); err != nil {
			return err
		}
	}
	return nil
}
