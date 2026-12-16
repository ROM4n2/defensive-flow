package workflow

import (
	"fmt"
	"slices"
	"strings"
)

type Task struct {
	SchemaVersion int    `json:"schema_version"`
	Revision      string `json:"revision"`
	Brief         string `json:"brief"`
	Acceptance    string `json:"acceptance"`
	ADR           string `json:"adr"`
	Plan          string `json:"plan"`
	BaseSHA       string `json:"base_sha"`
	SeedSHA       string `json:"seed_sha,omitempty"`
	EditPath      string `json:"edit_path"`
	Package       string `json:"package"`
	Test          string `json:"test"`
}

type Key struct {
	RunID      string `json:"run_id"`
	SpecSHA256 string `json:"spec_sha256"`
	Attempt    int    `json:"attempt"`
	Candidate  string `json:"candidate"`
}

type Report struct {
	Key      Key    `json:"key"`
	Outcome  string `json:"outcome"`
	Reason   string `json:"reason"`
	Evidence string `json:"evidence"`
}

type Attempt struct {
	Key    Key     `json:"key"`
	Source string  `json:"source"`
	Report *Report `json:"report,omitempty"`
}

func validHex(s string, n int) bool {
	return len(s) == n && strings.Trim(s, "0123456789abcdef") == ""
}

func validateTask(task Task, runID, digest string) error {
	if task.SchemaVersion != 1 || !validHex(digest, 64) || !validHex(task.BaseSHA, 40) {
		return fmt.Errorf("invalid task version, digest or base SHA")
	}
	if task.SeedSHA != "" && (!validHex(task.SeedSHA, 40) || task.SeedSHA == task.BaseSHA) {
		return fmt.Errorf("invalid seed SHA")
	}
	for _, field := range []string{runID, task.Revision, task.Brief, task.Acceptance, task.ADR, task.Plan, task.EditPath, task.Package, task.Test} {
		if strings.TrimSpace(field) == "" {
			return fmt.Errorf("run ID and task fields must be nonempty")
		}
	}
	return nil
}

// NewTrial 接收入口已核对原始字节摘要的任务；仓库内容由协调器检查。
func NewTrial(task Task, runID, digest string) (Run, error) {
	if err := validateTask(task, runID, digest); err != nil {
		return Run{}, err
	}
	return Run{SchemaVersion: 2, Mode: "trial", Stage: Intake, Brief: task.Brief, Acceptance: task.Acceptance,
		RunID: runID, SpecSHA256: digest, BaseSHA: task.BaseSHA, task: task}, nil
}

// 任务不写入快照，反序列化得到的记录只供查看。
func (r *Run) activeTrial() error {
	if r.Mode != "trial" || r.SchemaVersion != 2 || r.task.SchemaVersion != 1 || r.StopReason != "" || r.Stage == Complete {
		return fmt.Errorf("an active trial is required")
	}
	return nil
}

const attemptLimit = 2

func (r *Run) BeginAttempt(sha, source string) (Key, error) {
	if err := r.activeTrial(); err != nil {
		return Key{}, err
	}
	n := len(r.Attempts) + 1
	if n > attemptLimit || !validHex(sha, 40) || sha == r.BaseSHA {
		return Key{}, fmt.Errorf("invalid candidate or attempt limit reached")
	}
	if n == 1 && r.task.SeedSHA != "" {
		if source != "seed" || sha != r.task.SeedSHA {
			return Key{}, fmt.Errorf("expected confirmed seed")
		}
	} else if source != "codex" && source != "claude" {
		return Key{}, fmt.Errorf("unknown builder source")
	} else if n > 1 && r.Attempts[0].Source != "seed" && r.Attempts[0].Source != source {
		return Key{}, fmt.Errorf("cannot switch builders during a trial")
	}
	if err := r.submit(sha); err != nil {
		return Key{}, err
	}
	key := Key{r.RunID, r.SpecSHA256, n, sha}
	r.Attempts = append(slices.Clip(r.Attempts), Attempt{Key: key, Source: source})
	return key, nil
}

func (r *Run) ApplyReport(report Report) error {
	if err := r.activeTrial(); err != nil {
		return err
	}
	n := len(r.Attempts)
	if r.Stage != Verify || n == 0 {
		return fmt.Errorf("no pending attempt")
	}
	pending := r.Attempts[n-1]
	if pending.Report != nil || pending.Key != report.Key || report.Key != (Key{r.RunID, r.SpecSHA256, n, r.Candidate}) {
		return fmt.Errorf("report does not match pending attempt")
	}
	if report.Evidence != fmt.Sprintf("attempts/%d/result.json", n) {
		return fmt.Errorf("invalid evidence reference")
	}
	switch report.Outcome {
	case "blocked":
		if err := r.Stop(report.Reason); err != nil {
			return err
		}
	case "accepted", "rejected":
		pass := report.Outcome == "accepted"
		if (pass && report.Reason != "") || (!pass && report.Reason != "test_failed") {
			return fmt.Errorf("invalid verdict reason")
		}
		if err := r.verdict(report.Key.Candidate, pass, report.Evidence); err != nil {
			return err
		}
		if !pass && n == attemptLimit {
			r.StopReason = "attempt_limit"
		}
	default:
		return fmt.Errorf("unknown outcome")
	}
	// 协调器在副本上试算，发布前不能改写原快照的底层数组。
	r.Attempts = slices.Clone(r.Attempts)
	r.Attempts[n-1].Report = &report
	return nil
}

func isFailureStopReason(reason string) bool {
	switch reason {
	case "timeout", "process", "build_error", "incomplete", "evidence", "drift", "input", "git", "executor":
		return true
	default:
		return false
	}
}

func (r *Run) Stop(reason string) error {
	if err := r.activeTrial(); err != nil {
		return err
	}
	if !isFailureStopReason(reason) {
		return fmt.Errorf("invalid stop reason")
	}
	r.StopReason = reason
	return nil
}
