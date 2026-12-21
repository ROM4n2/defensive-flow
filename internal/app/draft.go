package app

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

const draftFileName = "draft.json"

var dfsContractFenceRe = regexp.MustCompile("(?s)```dfs-contract\\s*\\n(.*?)\\n```")

// TaskDraft 描述尚未冻结为不可变 task.json 的任务契约草案。
type TaskDraft struct {
	Brief       string                `json:"brief,omitempty"`
	Acceptance  string                `json:"acceptance,omitempty"`
	BaseSHA     string                `json:"base_sha"`
	Scope       []string              `json:"scope,omitempty"`
	Verify      workflow.VerifySpec   `json:"verify"`
	Roles       workflow.RoleBindings `json:"roles"`
	MaxAttempts int                   `json:"max_attempts,omitempty"`
	Incomplete  bool                  `json:"incomplete,omitempty"`
	Missing     []string              `json:"missing,omitempty"`
	UpdatedAt   time.Time             `json:"updated_at"`
}

// InitDraftRequest 只需仓库路径（与可选开场简述）即可零表单开启 Planner 讨论草稿。
type InitDraftRequest struct {
	Repo        string                 `json:"repo"`
	Brief       string                 `json:"brief,omitempty"`
	Roles       *workflow.RoleBindings `json:"roles,omitempty"`
	MaxAttempts int                    `json:"max_attempts,omitempty"`
	ParentDir   string                 `json:"parent_dir,omitempty"`
	Source      string                 `json:"source,omitempty"`
}

// UpdateDraftRequest 在草稿态未冻结前按需更新任务契约草案字段。
type UpdateDraftRequest struct {
	RunDir      string                 `json:"run_dir"`
	Brief       *string                `json:"brief,omitempty"`
	Acceptance  *string                `json:"acceptance,omitempty"`
	Scope       *[]string              `json:"scope,omitempty"`
	Verify      *workflow.VerifySpec   `json:"verify,omitempty"`
	Roles       *workflow.RoleBindings `json:"roles,omitempty"`
	MaxAttempts *int                   `json:"max_attempts,omitempty"`
	Source      string                 `json:"source,omitempty"`
}

// PlannerContractProposal 表示从 Planner 输出的 ```dfs-contract 围栏块提取出的契约建议。
type PlannerContractProposal struct {
	Brief      string               `json:"brief,omitempty"`
	Acceptance string               `json:"acceptance,omitempty"`
	Verify     *workflow.VerifySpec `json:"verify,omitempty"`
	Scope      []string             `json:"scope,omitempty"`
}

func computeDraftMissing(d TaskDraft) []string {
	var missing []string
	if strings.TrimSpace(d.Brief) == "" {
		missing = append(missing, "brief")
	}
	if strings.TrimSpace(d.Acceptance) == "" {
		missing = append(missing, "acceptance")
	}
	switch d.Verify.Kind {
	case workflow.VerifyKindGoTest:
		if strings.TrimSpace(d.Verify.Package) == "" || strings.TrimSpace(d.Verify.Test) == "" {
			missing = append(missing, "verify")
		}
	default:
		if len(d.Verify.Command) == 0 || strings.TrimSpace(d.Verify.Command[0]) == "" {
			missing = append(missing, "verify")
		}
	}
	return missing
}

func refreshDraftCompleteness(d *TaskDraft) {
	if d.Verify.Kind == "" {
		d.Verify.Kind = workflow.VerifyKindCommand
	}
	d.Missing = computeDraftMissing(*d)
	d.Incomplete = len(d.Missing) > 0
}

func loadDraftFile(runDir string) (*TaskDraft, error) {
	path := filepath.Join(runDir, draftFileName)
	data, err := readRegularFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, appErr("evidence", "草稿运行缺少 draft.json", err.Error(), path, false)
		}
		return nil, appErr("evidence", "读取 draft.json 失败", err.Error(), path, false)
	}
	var d TaskDraft
	if err := json.Unmarshal(data, &d); err != nil {
		return nil, appErr("evidence", "draft.json 解析失败", err.Error(), path, false)
	}
	refreshDraftCompleteness(&d)
	return &d, nil
}

func saveDraftFile(runDir string, d *TaskDraft) error {
	refreshDraftCompleteness(d)
	path := filepath.Join(runDir, draftFileName)
	if err := writeAtomicJSON(path, d); err != nil {
		return appErr("evidence", "写入 draft.json 失败", err.Error(), path, false)
	}
	return nil
}

func (s *Service) resolveDefaultRoles(override *workflow.RoleBindings) workflow.RoleBindings {
	if override != nil && strings.TrimSpace(override.Planner) != "" && strings.TrimSpace(override.Builder) != "" {
		return *override
	}
	roles := workflow.RoleBindings{
		Planner:  "claude-cli",
		Builder:  "codex-cli",
		Reviewer: "claude-cli",
	}
	if s.agentStore != nil {
		if cfg, err := s.agentStore.Load(); err == nil {
			if strings.TrimSpace(cfg.DefaultRoles.Planner) != "" {
				roles.Planner = cfg.DefaultRoles.Planner
			}
			if strings.TrimSpace(cfg.DefaultRoles.Builder) != "" {
				roles.Builder = cfg.DefaultRoles.Builder
			}
			roles.Reviewer = cfg.DefaultRoles.Reviewer
		}
	}
	if override != nil {
		if strings.TrimSpace(override.Planner) != "" {
			roles.Planner = override.Planner
		}
		if strings.TrimSpace(override.Builder) != "" {
			roles.Builder = override.Builder
		}
		if strings.TrimSpace(override.Reviewer) != "" {
			roles.Reviewer = override.Reviewer
		}
	}
	return roles
}

// InitDraft 零表单创建草稿态 v4 运行目录（静默创建输出目录，不生成 task.json，停在 intake）。
func (s *Service) InitDraft(ctx context.Context, req InitDraftRequest) (RunView, error) {
	if strings.TrimSpace(req.Repo) == "" {
		return RunView{}, appErr("input", "必须指定源仓库", "", "", false)
	}
	repoInfo, err := s.workspaces.InspectRepo(ctx, req.Repo)
	if err != nil {
		return RunView{}, appErr("git", "源仓库不可用", err.Error(), req.Repo, false)
	}
	profile := s.DetectRepoProfile(repoInfo.Root)
	roles := s.resolveDefaultRoles(req.Roles)
	if _, err := s.validateRoleProfile(roles.Planner, workflow.RolePlanner); err != nil {
		return RunView{}, err
	}
	if _, err := s.validateRoleProfile(roles.Builder, workflow.RoleBuilder); err != nil {
		return RunView{}, err
	}
	if roles.Reviewer != "" {
		if _, err := s.validateRoleProfile(roles.Reviewer, workflow.RoleReviewer); err != nil {
			return RunView{}, err
		}
	}

	runID := rand.Text()
	run, err := workflow.NewDraftWorkbench(runID, repoInfo.HeadSHA, req.Brief, roles, req.MaxAttempts)
	if err != nil {
		return RunView{}, appErr("input", "初始化草稿工作台状态机失败", err.Error(), "", false)
	}

	generated, _, err := s.resolveInitOutDir(repoInfo.Root, req.ParentDir)
	if err != nil {
		return RunView{}, err
	}
	outDir, err := prepareInitOutDir(repoInfo.Root, generated)
	if err != nil {
		return RunView{}, err
	}
	if err := os.Mkdir(outDir, 0o700); err != nil {
		return RunView{}, appErr("input", "创建运行输出目录失败", err.Error(), outDir, false)
	}

	verify := workflow.VerifySpec{Kind: workflow.VerifyKindCommand}
	if len(profile.SuggestedVerify) > 0 {
		verify.Command = slices.Clone(profile.SuggestedVerify)
	}
	now := s.now()
	draft := &TaskDraft{
		Brief:       strings.TrimSpace(req.Brief),
		BaseSHA:     repoInfo.HeadSHA,
		Verify:      verify,
		Roles:       roles,
		MaxAttempts: run.MaxAttempts,
		UpdatedAt:   now,
	}
	if err := saveDraftFile(outDir, draft); err != nil {
		return RunView{}, err
	}
	snap := workbenchSnapshot{
		Run:       run,
		Repo:      repoInfo.Root,
		UpdatedAt: now,
	}
	if err := writeAtomicJSON(filepath.Join(outDir, "run.json"), snap); err != nil {
		return RunView{}, appErr("input", "写入 run.json 失败", err.Error(), outDir, false)
	}
	s.ensureProjectRegistered(repoInfo.Root, profile)
	s.emitHook(ctx, HookPayload{
		Event:  HookRunCreated,
		RunDir: outDir,
		Repo:   repoInfo.Root,
		Stage:  run.Stage,
		Meta:   map[string]string{"draft": "true", "stack": profile.Stack},
	})
	return s.Inspect(outDir)
}

// UpdateDraft 在契约未冻结前更新 draft.json 并同步 run.json 的摘要字段。
func (s *Service) UpdateDraft(_ context.Context, req UpdateDraftRequest) (RunView, error) {
	resolvedDir, _, err := resolveRunPaths(req.RunDir)
	if err != nil {
		return RunView{}, err
	}
	sourceTag := strings.TrimSpace(req.Source)
	if sourceTag == "" {
		sourceTag = "app"
	}
	unlock, err := s.acquireRunLock(resolvedDir, sourceTag, "update_draft")
	if err != nil {
		return RunView{}, err
	}
	defer unlock()

	loaded, err := loadWorkbench(resolvedDir)
	if err != nil {
		return RunView{}, err
	}
	if !loaded.snap.Draft || loaded.draft == nil {
		return RunView{}, appErr("stale_gate", "任务契约已冻结，不能再修改草稿", "", "", true)
	}
	d := *loaded.draft
	if req.Brief != nil {
		d.Brief = strings.TrimSpace(*req.Brief)
	}
	if req.Acceptance != nil {
		d.Acceptance = strings.TrimSpace(*req.Acceptance)
	}
	if req.Scope != nil {
		cleaned := make([]string, 0, len(*req.Scope))
		for _, item := range *req.Scope {
			if t := strings.TrimSpace(item); t != "" {
				cleaned = append(cleaned, t)
			}
		}
		d.Scope = cleaned
	}
	if req.Verify != nil {
		d.Verify = *req.Verify
	}
	if req.Roles != nil {
		if _, err := s.validateRoleProfile(req.Roles.Planner, workflow.RolePlanner); err != nil {
			return RunView{}, err
		}
		if _, err := s.validateRoleProfile(req.Roles.Builder, workflow.RoleBuilder); err != nil {
			return RunView{}, err
		}
		if req.Roles.Reviewer != "" {
			if _, err := s.validateRoleProfile(req.Roles.Reviewer, workflow.RoleReviewer); err != nil {
				return RunView{}, err
			}
		}
		d.Roles = *req.Roles
	}
	if req.MaxAttempts != nil {
		if *req.MaxAttempts < 1 || *req.MaxAttempts > workflow.MaxAllowedAttempts {
			return RunView{}, appErr("input", "最大编码轮次超出范围", fmt.Sprintf("max_attempts=%d", *req.MaxAttempts), "", false)
		}
		d.MaxAttempts = *req.MaxAttempts
	}
	now := s.now()
	d.UpdatedAt = now
	if err := saveDraftFile(resolvedDir, &d); err != nil {
		return RunView{}, err
	}
	loaded.snap.Brief = d.Brief
	loaded.snap.Acceptance = d.Acceptance
	loaded.snap.Roles = d.Roles
	loaded.snap.MaxAttempts = d.MaxAttempts
	loaded.snap.UpdatedAt = now
	if err := writeAtomicJSON(filepath.Join(resolvedDir, "run.json"), loaded.snap); err != nil {
		return RunView{}, appErr("evidence", "保存 run.json 失败", err.Error(), resolvedDir, false)
	}
	loaded.draft = &d
	return s.inspectUnlocked(loaded)
}

// ExtractPlannerContract 从 Planner 的 Markdown 输出中提取最后一个 ```dfs-contract JSON 块。
func ExtractPlannerContract(planMarkdown string) (PlannerContractProposal, bool, error) {
	matches := dfsContractFenceRe.FindAllStringSubmatch(planMarkdown, -1)
	if len(matches) == 0 {
		return PlannerContractProposal{}, false, nil
	}
	rawJSON := strings.TrimSpace(matches[len(matches)-1][1])
	var proposal PlannerContractProposal
	if err := json.Unmarshal([]byte(rawJSON), &proposal); err != nil {
		return PlannerContractProposal{}, true, err
	}
	return proposal, true, nil
}

func (s *Service) applyPlannerContractToDraft(runDir string, draft *TaskDraft, planMarkdown string) bool {
	if draft == nil {
		return false
	}
	proposal, found, parseErr := ExtractPlannerContract(planMarkdown)
	if parseErr != nil {
		s.RecordDiagEvent(DiagLogEntry{
			Source:  "app",
			Level:   "warn",
			Op:      "ExtractPlannerContract",
			OK:      false,
			Code:    "protocol",
			Message: "Planner 契约草案 JSON 解析失败，保留 Markdown 方案待人工补全",
			Detail:  parseErr.Error(),
			Meta:    map[string]string{"run_dir": runDir},
		})
		draft.Incomplete = true
		refreshDraftCompleteness(draft)
		draft.UpdatedAt = s.now()
		_ = saveDraftFile(runDir, draft)
		return false
	}
	if !found {
		refreshDraftCompleteness(draft)
		draft.UpdatedAt = s.now()
		_ = saveDraftFile(runDir, draft)
		return false
	}
	if strings.TrimSpace(draft.Brief) == "" && strings.TrimSpace(proposal.Brief) != "" {
		draft.Brief = strings.TrimSpace(proposal.Brief)
	}
	if strings.TrimSpace(draft.Acceptance) == "" && strings.TrimSpace(proposal.Acceptance) != "" {
		draft.Acceptance = strings.TrimSpace(proposal.Acceptance)
	}
	if proposal.Verify != nil && len(proposal.Verify.Command) > 0 && strings.TrimSpace(proposal.Verify.Command[0]) != "" {
		draft.Verify = *proposal.Verify
	} else if proposal.Verify != nil && proposal.Verify.Kind == workflow.VerifyKindGoTest && proposal.Verify.Package != "" && proposal.Verify.Test != "" {
		draft.Verify = *proposal.Verify
	}
	if len(draft.Scope) == 0 && len(proposal.Scope) > 0 {
		cleaned := make([]string, 0, len(proposal.Scope))
		for _, item := range proposal.Scope {
			if t := strings.TrimSpace(item); t != "" {
				cleaned = append(cleaned, t)
			}
		}
		draft.Scope = cleaned
	}
	draft.UpdatedAt = s.now()
	_ = saveDraftFile(runDir, draft)
	return true
}
