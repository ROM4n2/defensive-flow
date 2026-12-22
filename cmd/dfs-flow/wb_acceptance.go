package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

const (
	wbAcceptanceUsage       = "usage: dfs-flow wb acceptance [inspect|confirm|verify|manual|log] --session SESSION_ID --tributary TRIB_ID [flags]"
	acceptanceVerifyTimeout = 10 * time.Minute
)

func wbAcceptance(ctx context.Context, args []string, out io.Writer, svc *app.Service) error {
	action := "inspect"
	rest := args
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		action = args[0]
		rest = args[1:]
	}
	switch action {
	case "inspect":
		return wbAcceptanceInspect(rest, out, svc)
	case "confirm":
		return wbAcceptanceConfirm(rest, out, svc)
	case "verify":
		return wbAcceptanceVerify(ctx, rest, out, svc)
	case "manual":
		return wbAcceptanceManual(rest, out, svc)
	case "log":
		return wbAcceptanceLog(rest, out, svc)
	default:
		return emitWorkbenchInputError(out, "wb acceptance", hasJSONFlag(args), fmt.Errorf("未知验收子命令 %q；%s", action, wbAcceptanceUsage))
	}
}

func wbAcceptanceInspect(args []string, out io.Writer, svc *app.Service) error {
	fs := flag.NewFlagSet("wb acceptance", flag.ContinueOnError)
	session := fs.String("session", "", "session ID")
	tributary := fs.String("tributary", "", "tributary ID")
	version := fs.Int("version", 0, "acceptance spec version (0 = latest)")
	asJSON := fs.Bool("json", false, "emit JSON")
	wantJSON, err := parseWorkbenchFlags(fs, args)
	if err != nil {
		return emitWorkbenchInputError(out, "wb acceptance", wantJSON || *asJSON, err)
	}
	if fs.NArg() != 0 || strings.TrimSpace(*session) == "" || strings.TrimSpace(*tributary) == "" {
		return emitWorkbenchInputError(out, "wb acceptance", wantJSON || *asJSON, errors.New(wbAcceptanceUsage))
	}
	view, err := svc.InspectAcceptance(app.InspectAcceptanceRequest{
		SessionID:   strings.TrimSpace(*session),
		TributaryID: strings.TrimSpace(*tributary),
		SpecVersion: *version,
	})
	return emitWorkbenchResult(out, "wb acceptance", *asJSON, view, false, err, writeAcceptanceViewText)
}

func wbAcceptanceConfirm(args []string, out io.Writer, svc *app.Service) error {
	fs := flag.NewFlagSet("wb acceptance confirm", flag.ContinueOnError)
	session := fs.String("session", "", "session ID")
	tributary := fs.String("tributary", "", "tributary ID")
	specPath := fs.String("spec", "", "acceptance spec JSON file")
	asJSON := fs.Bool("json", false, "emit JSON")
	wantJSON, err := parseWorkbenchFlags(fs, args)
	if err != nil {
		return emitWorkbenchInputError(out, "wb acceptance", wantJSON || *asJSON, err)
	}
	if fs.NArg() != 0 || strings.TrimSpace(*session) == "" || strings.TrimSpace(*tributary) == "" || strings.TrimSpace(*specPath) == "" {
		return emitWorkbenchInputError(out, "wb acceptance", wantJSON || *asJSON, errors.New("usage: dfs-flow wb acceptance confirm --session SESSION_ID --tributary TRIB_ID --spec FILE [--json]"))
	}
	criteria, err := readAcceptanceSpecCriteria(*specPath)
	if err != nil {
		return emitWorkbenchInputError(out, "wb acceptance", wantJSON || *asJSON, err)
	}
	view, err := svc.ConfirmAcceptanceSpec(app.ConfirmAcceptanceSpecRequest{
		SessionID:   strings.TrimSpace(*session),
		TributaryID: strings.TrimSpace(*tributary),
		Criteria:    criteria,
	})
	return emitWorkbenchResult(out, "wb acceptance", *asJSON, view, false, err, writeAcceptanceViewText)
}

func wbAcceptanceVerify(ctx context.Context, args []string, out io.Writer, svc *app.Service) error {
	fs := flag.NewFlagSet("wb acceptance verify", flag.ContinueOnError)
	session := fs.String("session", "", "session ID")
	tributary := fs.String("tributary", "", "tributary ID")
	asJSON := fs.Bool("json", false, "emit JSON")
	wantJSON, err := parseWorkbenchFlags(fs, args)
	if err != nil {
		return emitWorkbenchInputError(out, "wb acceptance", wantJSON || *asJSON, err)
	}
	if fs.NArg() != 0 || strings.TrimSpace(*session) == "" || strings.TrimSpace(*tributary) == "" {
		return emitWorkbenchInputError(out, "wb acceptance", wantJSON || *asJSON, errors.New("usage: dfs-flow wb acceptance verify --session SESSION_ID --tributary TRIB_ID [--json]"))
	}
	verifyCtx, cancel := context.WithTimeout(ctx, acceptanceVerifyTimeout)
	defer cancel()
	view, err := svc.VerifyTributaryAcceptance(verifyCtx, app.VerifyTributaryAcceptanceRequest{
		SessionID:   strings.TrimSpace(*session),
		TributaryID: strings.TrimSpace(*tributary),
	})
	return emitWorkbenchResult(out, "wb acceptance", *asJSON, view, false, err, writeAcceptanceViewText)
}

func wbAcceptanceManual(args []string, out io.Writer, svc *app.Service) error {
	fs := flag.NewFlagSet("wb acceptance manual", flag.ContinueOnError)
	session := fs.String("session", "", "session ID")
	tributary := fs.String("tributary", "", "tributary ID")
	criterion := fs.String("criterion", "", "criterion ID")
	candidate := fs.String("candidate", "", "candidate commit SHA")
	version := fs.Int("version", 0, "acceptance spec version")
	note := fs.String("note", "", "confirmation note")
	asJSON := fs.Bool("json", false, "emit JSON")
	wantJSON, err := parseWorkbenchFlags(fs, args)
	if err != nil {
		return emitWorkbenchInputError(out, "wb acceptance", wantJSON || *asJSON, err)
	}
	if fs.NArg() != 0 || strings.TrimSpace(*session) == "" || strings.TrimSpace(*tributary) == "" ||
		strings.TrimSpace(*criterion) == "" || strings.TrimSpace(*candidate) == "" || *version <= 0 {
		return emitWorkbenchInputError(out, "wb acceptance", wantJSON || *asJSON, errors.New("usage: dfs-flow wb acceptance manual --session SESSION_ID --tributary TRIB_ID --criterion ID --candidate SHA --version N [--note TEXT] [--json]"))
	}
	view, err := svc.ConfirmManualCriterion(app.ConfirmManualCriterionRequest{
		SessionID:    strings.TrimSpace(*session),
		TributaryID:  strings.TrimSpace(*tributary),
		CriterionID:  strings.TrimSpace(*criterion),
		CandidateSHA: strings.TrimSpace(*candidate),
		SpecVersion:  *version,
		Note:         *note,
	})
	return emitWorkbenchResult(out, "wb acceptance", *asJSON, view, false, err, writeAcceptanceViewText)
}

func wbAcceptanceLog(args []string, out io.Writer, svc *app.Service) error {
	fs := flag.NewFlagSet("wb acceptance log", flag.ContinueOnError)
	session := fs.String("session", "", "session ID")
	tributary := fs.String("tributary", "", "tributary ID")
	criterion := fs.String("criterion", "", "criterion ID")
	version := fs.Int("version", 0, "acceptance spec version (0 = latest)")
	candidate := fs.String("candidate", "", "candidate commit SHA")
	asJSON := fs.Bool("json", false, "emit JSON")
	wantJSON, err := parseWorkbenchFlags(fs, args)
	if err != nil {
		return emitWorkbenchInputError(out, "wb acceptance", wantJSON || *asJSON, err)
	}
	if fs.NArg() != 0 || strings.TrimSpace(*session) == "" || strings.TrimSpace(*tributary) == "" || strings.TrimSpace(*criterion) == "" {
		return emitWorkbenchInputError(out, "wb acceptance", wantJSON || *asJSON, errors.New("usage: dfs-flow wb acceptance log --session SESSION_ID --tributary TRIB_ID --criterion ID [--version N] [--candidate SHA] [--json]"))
	}
	logView, err := svc.ReadAcceptanceCriterionLog(app.ReadAcceptanceCriterionLogRequest{
		SessionID:    strings.TrimSpace(*session),
		TributaryID:  strings.TrimSpace(*tributary),
		CriterionID:  strings.TrimSpace(*criterion),
		SpecVersion:  *version,
		CandidateSHA: strings.TrimSpace(*candidate),
	})
	return emitWorkbenchResult(out, "wb acceptance", *asJSON, logView, false, err, writeAcceptanceCriterionLogText)
}

func readAcceptanceSpecCriteria(path string) ([]workflow.CriterionSpec, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("读取验收规约文件失败: %w", err)
	}
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" {
		return nil, errors.New("验收规约文件为空")
	}
	var criteria []workflow.CriterionSpec
	if strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal([]byte(trimmed), &criteria); err != nil {
			return nil, fmt.Errorf("解析验收规约文件失败: %w", err)
		}
	} else {
		var doc struct {
			Criteria []workflow.CriterionSpec `json:"criteria"`
		}
		if err := json.Unmarshal([]byte(trimmed), &doc); err != nil {
			return nil, fmt.Errorf("解析验收规约文件失败: %w", err)
		}
		criteria = doc.Criteria
	}
	if len(criteria) == 0 {
		return nil, errors.New("验收规约至少需要一条条件")
	}
	return criteria, nil
}

func orDash(value string) string {
	if strings.TrimSpace(value) == "" {
		return "-"
	}
	return value
}

func writeAcceptanceViewText(out io.Writer, view app.AcceptanceView) error {
	versionLabel := "无"
	if view.HasSpec {
		versionLabel = fmt.Sprintf("v%d", view.SpecVersion)
	}
	if _, err := fmt.Fprintf(out, "支流：%s | 候选：%s | 规约：%s | 摘要：%s\n",
		view.TributaryID, orDash(view.CandidateSHA), versionLabel, view.Summary); err != nil {
		return err
	}
	if !view.HasSpec {
		return nil
	}
	gateLabel := "否"
	if view.GateEligible {
		gateLabel = "是"
	}
	if _, err := fmt.Fprintf(out, "规约 SHA：%s | 必过项通过：%v | 可汇入：%s | 闸门原因：%s\n",
		orDash(view.SpecSHA256), view.AllRequiredPassed, gateLabel, orDash(view.GateReason)); err != nil {
		return err
	}
	for _, h := range view.History {
		if _, err := fmt.Fprintf(out, "历史：v%d\t%s\t必过项通过=%v\t%s\n",
			h.SpecVersion, orDash(h.SpecSHA256), h.AllRequiredPassed, h.Summary); err != nil {
			return err
		}
	}
	if view.Table == nil {
		_, err := fmt.Fprintln(out, "证据：尚未生成（请先运行 verify 或触发验收）")
		return err
	}
	requiredByID := map[string]bool{}
	if view.Spec != nil {
		for _, criterion := range view.Spec.Criteria {
			requiredByID[criterion.ID] = criterion.Required
		}
	}
	for _, item := range view.Table.Items {
		required := "可选"
		if requiredByID[item.CriterionID] {
			required = "必过"
		}
		if _, err := fmt.Fprintf(out, "条件：%s\t%s\t%s\t%s\t候选=%s\t规约=v%d\t证据=%s\t复用=%s\t%s\n",
			item.CriterionID, item.Kind, item.Status, required,
			orDash(item.CandidateSHA), item.SpecVersion, orDash(item.EvidenceRef), orDash(item.ReusedFrom), item.Summary); err != nil {
			return err
		}
	}
	return nil
}

func writeAcceptanceCriterionLogText(out io.Writer, view app.AcceptanceCriterionLogView) error {
	exitLabel := "-"
	if view.ExitCode != nil {
		exitLabel = fmt.Sprintf("%d", *view.ExitCode)
	}
	if _, err := fmt.Fprintf(out, "条件：%s | 类型：%s | 状态：%s\n", view.CriterionID, view.Kind, view.Status); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(out, "候选：%s | 规约：v%d | 规约 SHA：%s\n",
		orDash(view.CandidateSHA), view.SpecVersion, orDash(view.SpecSHA256)); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(out, "证据引用：%s | 复用来源：%s | 退出码：%s | 截断：%v\n",
		orDash(view.EvidenceRef), orDash(view.ReusedFrom), exitLabel, view.Truncated); err != nil {
		return err
	}
	if len(view.Argv) > 0 {
		if _, err := fmt.Fprintf(out, "命令：%s\n", strings.Join(view.Argv, " ")); err != nil {
			return err
		}
	}
	if view.Summary != "" {
		if _, err := fmt.Fprintf(out, "摘要：%s\n", view.Summary); err != nil {
			return err
		}
	}
	if view.Stdout != "" {
		if _, err := fmt.Fprintf(out, "stdout:\n%s\n", view.Stdout); err != nil {
			return err
		}
	}
	if view.Stderr != "" {
		if _, err := fmt.Fprintf(out, "stderr:\n%s\n", view.Stderr); err != nil {
			return err
		}
	}
	return nil
}
