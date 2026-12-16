// Package workflow defines the product transitions independently of the CLI or GUI.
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

func NewDemo(brief, acceptance string) Run {
	return Run{SchemaVersion: 1, Mode: "simulation", Stage: Intake, Brief: brief, Acceptance: acceptance}
}

func (r *Run) advance(expected, next Stage, event Event) error {
	if r.Mode == "trial" {
		if err := r.activeTrial(); err != nil {
			return err
		}
	} else if r.Mode == "workbench" {
		if err := r.activeWorkbench(); err != nil {
			return err
		}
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

func (r *Run) Confirm() error {
	if r.Mode == "workbench" {
		return fmt.Errorf("workbench requires ConfirmTask")
	}
	if strings.TrimSpace(r.Brief) == "" || strings.TrimSpace(r.Acceptance) == "" {
		return fmt.Errorf("brief and acceptance criteria are required")
	}
	return r.advance(Intake, Plan, Event{Role: "lead", Decision: "confirmed"})
}

func (r *Run) RecordPlan(adr, plan string) error {
	if r.Mode == "workbench" {
		return fmt.Errorf("workbench requires ConfirmTask")
	}
	if r.Mode == "trial" && (adr != r.task.ADR || plan != r.task.Plan) {
		return fmt.Errorf("plan differs from confirmed task")
	}
	if strings.TrimSpace(adr) == "" || strings.TrimSpace(plan) == "" {
		return fmt.Errorf("both ADR and plan are required")
	}
	if err := r.advance(Plan, Build, Event{Role: "architect", Decision: "planned"}); err != nil {
		return err
	}
	r.ADR, r.Plan = adr, plan
	return nil
}

func (r *Run) Submit(candidate string) error {
	if r.Mode != "simulation" || r.SchemaVersion != 1 {
		return fmt.Errorf("trial requires BeginAttempt")
	}
	return r.submit(candidate)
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

func (r *Run) Verdict(candidate string, pass bool, evidence string) error {
	if r.Mode != "simulation" || r.SchemaVersion != 1 {
		return fmt.Errorf("trial requires ApplyReport")
	}
	return r.verdict(candidate, pass, evidence)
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
