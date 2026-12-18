// Package workflow 定义独立于 CLI 或 GUI 的工作台阶段状态机与转移规则。
package workflow

import (
	"fmt"
	"slices"
	"strings"
)

type Stage string

const (
	Intake   Stage = "intake"
	Plan     Stage = "plan"
	Build    Stage = "build"
	Verify   Stage = "verify"
	Complete Stage = "complete"
)

const attemptLimit = 2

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

type Run struct {
	SchemaVersion int       `json:"schema_version"`
	Mode          string    `json:"mode"`
	Stage         Stage     `json:"stage"`
	Brief         string    `json:"brief"`
	Acceptance    string    `json:"acceptance"`
	ADR           string    `json:"adr,omitempty"`
	Plan          string    `json:"plan,omitempty"`
	Candidate     string    `json:"candidate,omitempty"`
	Events        []Event   `json:"events"`
	RunID         string    `json:"run_id,omitempty"`
	SpecSHA256    string    `json:"spec_sha256,omitempty"`
	BaseSHA       string    `json:"base_sha,omitempty"`
	Gate          Gate      `json:"gate,omitempty"`
	Builder       string    `json:"builder,omitempty"`
	Attempts      []Attempt `json:"attempts,omitempty"`
	StopReason    string    `json:"stop_reason,omitempty"`
	task          Task
}

type Event struct {
	Role      string `json:"role"`
	Decision  string `json:"decision"`
	Candidate string `json:"candidate,omitempty"`
	Evidence  string `json:"evidence,omitempty"`
}

func validHex(s string, n int) bool {
	return len(s) == n && strings.Trim(s, "0123456789abcdef") == ""
}

func validBuilderID(s string) bool {
	if len(s) == 0 || len(s) > 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		isLower := c >= 'a' && c <= 'z'
		isDigit := c >= '0' && c <= '9'
		if i == 0 && !isLower && !isDigit {
			return false
		}
		if !isLower && !isDigit && c != '-' && c != '_' {
			return false
		}
	}
	return true
}

// ValidateTask 校验任务契约版本、摘要、基准提交及必填字段。
func ValidateTask(task Task, runID, digest string) error {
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

func isFailureStopReason(reason string) bool {
	switch reason {
	case "timeout", "idle_timeout", "ceiling_timeout", "process", "build_error", "incomplete", "evidence", "drift", "input", "git", "executor":
		return true
	default:
		return false
	}
}

func (r *Run) advance(expected, next Stage, event Event) error {
	if err := r.activeWorkbench(); err != nil {
		return err
	}
	if r.StopReason != "" {
		return fmt.Errorf("run stopped: %s", r.StopReason)
	}
	if r.Stage != expected {
		return fmt.Errorf("stage %q does not accept %q (requires %q)", r.Stage, event.Decision, expected)
	}
	r.Stage = next
	r.Events = append(slices.Clip(r.Events), event)
	return nil
}

func (r *Run) submit(candidate string) error {
	if strings.TrimSpace(candidate) == "" {
		return fmt.Errorf("candidate is required")
	}
	for _, event := range r.Events {
		if event.Decision == "rejected" && event.Candidate == candidate {
			return fmt.Errorf("candidate %q was rejected; submit a new candidate", candidate)
		}
	}
	if err := r.advance(Build, Verify, Event{Role: "builder", Decision: "submitted", Candidate: candidate}); err != nil {
		return err
	}
	r.Candidate = candidate
	return nil
}

func (r *Run) verdict(candidate string, pass bool, evidence string) error {
	if candidate == "" || candidate != r.Candidate {
		return fmt.Errorf("verdict candidate %q does not match current candidate %q", candidate, r.Candidate)
	}
	if strings.TrimSpace(evidence) == "" {
		return fmt.Errorf("verifier evidence is required")
	}
	next, decision := Build, "rejected"
	if pass {
		next, decision = Complete, "accepted"
	}
	return r.advance(Verify, next, Event{Role: "verifier", Decision: decision, Candidate: candidate, Evidence: evidence})
}
