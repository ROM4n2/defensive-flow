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

const wbHandoffUsage = "usage: dfs-flow wb handoff <export|preview|accept|list> [flags]"

func splitCSVFlags(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if v := strings.TrimSpace(part); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func wbHandoff(ctx context.Context, args []string, out io.Writer, svc *app.Service) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		return emitWorkbenchInputError(out, "wb handoff", hasJSONFlag(args), errors.New(wbHandoffUsage))
	}
	switch args[0] {
	case "export":
		return wbHandoffExport(ctx, args[1:], out, svc)
	case "preview":
		return wbHandoffPreview(ctx, args[1:], out, svc)
	case "accept":
		return wbHandoffAccept(ctx, args[1:], out, svc)
	case "list":
		return wbHandoffList(args[1:], out, svc)
	default:
		return emitWorkbenchInputError(out, "wb handoff", hasJSONFlag(args[1:]), errors.New(wbHandoffUsage))
	}
}

func wbHandoffExport(ctx context.Context, args []string, out io.Writer, svc *app.Service) error {
	fs := flag.NewFlagSet("wb handoff export", flag.ContinueOnError)
	session := fs.String("session", "", "session ID")
	tributary := fs.String("tributary", "", "tributary ID")
	kind := fs.String("kind", "", "handoff kind (role_handoff|executor_handoff|cross_project_handoff)")
	targetRole := fs.String("target-role", "", "target role (planner|builder|reviewer)")
	targetProfile := fs.String("target-profile", "", "target executor profile ID")
	scope := fs.String("scope", "", "comma-separated relative scope paths")
	goal := fs.String("goal", "", "redacted handoff goal summary")
	unfinished := fs.String("unfinished", "", "comma-separated unfinished items")
	blocking := fs.String("blocking", "", "blocking reason summary")
	outFile := fs.String("out", "", "optional offline JSON output path")
	asJSON := fs.Bool("json", false, "emit JSON")
	wantJSON, err := parseWorkbenchFlags(fs, args)
	if err != nil {
		return emitWorkbenchInputError(out, "wb handoff export", wantJSON || *asJSON, err)
	}
	if fs.NArg() != 0 || strings.TrimSpace(*session) == "" || strings.TrimSpace(*tributary) == "" {
		return emitWorkbenchInputError(out, "wb handoff export", wantJSON || *asJSON,
			errors.New("usage: dfs-flow wb handoff export --session SESSION_ID --tributary TRIB_ID [flags]"))
	}
	res, err := svc.ExportHandoffEnvelope(ctx, app.ExportHandoffRequest{
		SessionID:       strings.TrimSpace(*session),
		TributaryID:     strings.TrimSpace(*tributary),
		Kind:            workflow.HandoffKind(strings.TrimSpace(*kind)),
		TargetRole:      workflow.Role(strings.TrimSpace(*targetRole)),
		TargetProfile:   strings.TrimSpace(*targetProfile),
		AllowedScope:    splitCSVFlags(*scope),
		Goal:            *goal,
		UnfinishedItems: splitCSVFlags(*unfinished),
		BlockingReason:  *blocking,
		OutputPath:      strings.TrimSpace(*outFile),
	})
	return emitWorkbenchResult(out, "wb handoff export", *asJSON, res, false, err, func(w io.Writer, r app.ExportHandoffResult) error {
		_, wErr := fmt.Fprintf(w, "已导出交接信封：%s | 类型：%s | 摘要：%s | 路径：%s\n",
			r.Envelope.HandoffID, r.Envelope.Kind, r.Envelope.ContentSHA256, r.Path)
		return wErr
	})
}

func wbHandoffPreview(ctx context.Context, args []string, out io.Writer, svc *app.Service) error {
	fs := flag.NewFlagSet("wb handoff preview", flag.ContinueOnError)
	session := fs.String("session", "", "target session ID")
	tributary := fs.String("tributary", "", "target tributary ID")
	handoffID := fs.String("id", "", "handoff ID in tributary store")
	filePath := fs.String("file", "", "offline envelope JSON path")
	asJSON := fs.Bool("json", false, "emit JSON")
	wantJSON, err := parseWorkbenchFlags(fs, args)
	if err != nil {
		return emitWorkbenchInputError(out, "wb handoff preview", wantJSON || *asJSON, err)
	}
	if fs.NArg() != 0 || strings.TrimSpace(*session) == "" || strings.TrimSpace(*tributary) == "" ||
		(strings.TrimSpace(*handoffID) == "" && strings.TrimSpace(*filePath) == "") {
		return emitWorkbenchInputError(out, "wb handoff preview", wantJSON || *asJSON,
			errors.New("usage: dfs-flow wb handoff preview --session SESSION_ID --tributary TRIB_ID (--id ID | --file PATH) [--json]"))
	}
	res, err := svc.PreviewHandoffEnvelope(ctx, app.PreviewHandoffRequest{
		SessionID:    strings.TrimSpace(*session),
		TributaryID:  strings.TrimSpace(*tributary),
		HandoffID:    strings.TrimSpace(*handoffID),
		EnvelopePath: strings.TrimSpace(*filePath),
	})
	return emitWorkbenchResult(out, "wb handoff preview", *asJSON, res, false, err, func(w io.Writer, r app.PreviewHandoffResult) error {
		flags := make([]string, 0, len(r.Preview.RiskFlags))
		for _, f := range r.Preview.RiskFlags {
			flags = append(flags, string(f))
		}
		_, wErr := fmt.Fprintf(w, "预览裁决：%s | 需显式确认：%v | 可接续：%v | 风险：%s\n",
			r.Preview.Verdict, r.Preview.RequiresExplicitApproval, r.Preview.CanAccept, orDash(strings.Join(flags, ",")))
		return wErr
	})
}

func wbHandoffAccept(ctx context.Context, args []string, out io.Writer, svc *app.Service) error {
	fs := flag.NewFlagSet("wb handoff accept", flag.ContinueOnError)
	session := fs.String("session", "", "target session ID")
	tributary := fs.String("tributary", "", "target tributary ID")
	handoffID := fs.String("id", "", "handoff ID in tributary store")
	filePath := fs.String("file", "", "offline envelope JSON path")
	targetProfile := fs.String("target-profile", "", "recipient executor profile ID")
	confirm := fs.Bool("confirm", false, "explicit user confirmation binding")
	expectedSHA := fs.String("expected-sha", "", "reviewed content_sha256 binding")
	scope := fs.String("scope", "", "comma-separated accepted relative scope paths")
	asJSON := fs.Bool("json", false, "emit JSON")
	wantJSON, err := parseWorkbenchFlags(fs, args)
	if err != nil {
		return emitWorkbenchInputError(out, "wb handoff accept", wantJSON || *asJSON, err)
	}
	if fs.NArg() != 0 || strings.TrimSpace(*session) == "" || strings.TrimSpace(*tributary) == "" ||
		(strings.TrimSpace(*handoffID) == "" && strings.TrimSpace(*filePath) == "") {
		return emitWorkbenchInputError(out, "wb handoff accept", wantJSON || *asJSON,
			errors.New("usage: dfs-flow wb handoff accept --session SESSION_ID --tributary TRIB_ID (--id ID | --file PATH) [--confirm --expected-sha SHA] [--json]"))
	}
	res, err := svc.AcceptHandoffEnvelope(ctx, app.AcceptHandoffRequest{
		SessionID:             strings.TrimSpace(*session),
		TributaryID:           strings.TrimSpace(*tributary),
		HandoffID:             strings.TrimSpace(*handoffID),
		EnvelopePath:          strings.TrimSpace(*filePath),
		TargetProfile:         strings.TrimSpace(*targetProfile),
		ConfirmedByUser:       *confirm,
		ExpectedContentSHA256: strings.TrimSpace(*expectedSHA),
		AcceptedScope:         splitCSVFlags(*scope),
	})
	return emitWorkbenchResult(out, "wb handoff accept", *asJSON, res, true, err, func(w io.Writer, r app.AcceptHandoffResult) error {
		_, wErr := fmt.Fprintf(w, "接续结果：%s | 幂等命中：%v | 新尝试：%s | 执行器：%s\n",
			r.Acceptance.HandoffID, r.AlreadyAccepted, orDash(r.Acceptance.NewAttemptID), orDash(r.Acceptance.RecipientProfile))
		return wErr
	})
}

func wbHandoffList(args []string, out io.Writer, svc *app.Service) error {
	fs := flag.NewFlagSet("wb handoff list", flag.ContinueOnError)
	session := fs.String("session", "", "session ID")
	tributary := fs.String("tributary", "", "tributary ID")
	asJSON := fs.Bool("json", false, "emit JSON")
	wantJSON, err := parseWorkbenchFlags(fs, args)
	if err != nil {
		return emitWorkbenchInputError(out, "wb handoff list", wantJSON || *asJSON, err)
	}
	if fs.NArg() != 0 || strings.TrimSpace(*session) == "" || strings.TrimSpace(*tributary) == "" {
		return emitWorkbenchInputError(out, "wb handoff list", wantJSON || *asJSON,
			errors.New("usage: dfs-flow wb handoff list --session SESSION_ID --tributary TRIB_ID [--json]"))
	}
	res, err := svc.ListHandoffEnvelopes(strings.TrimSpace(*session), strings.TrimSpace(*tributary))
	return emitWorkbenchResult(out, "wb handoff list", *asJSON, res, false, err, func(w io.Writer, r app.ListHandoffsResult) error {
		if _, wErr := fmt.Fprintf(w, "信封数：%d | 已接纳：%d\n", len(r.Envelopes), len(r.Ledger.Acceptances)); wErr != nil {
			return wErr
		}
		for _, env := range r.Envelopes {
			if _, wErr := fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", env.HandoffID, env.Kind, env.Target.Role, env.Goal); wErr != nil {
				return wErr
			}
		}
		return nil
	})
}
