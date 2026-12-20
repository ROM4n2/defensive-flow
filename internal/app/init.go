package app

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/evidence"
	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// ProbeAgents 只读探测已注册 AgentProfile 在本机 PATH 上的可用性。
func (s *Service) ProbeAgents(ctx context.Context) []AgentAvailability {
	return s.profiles.Probe(ctx)
}

// PreviewSpecFile 只读解析外部 task.json 并返回任务结构与原始字节 SHA-256 摘要。
func (s *Service) PreviewSpecFile(specPath string) (workflow.Task, string, error) {
	if strings.TrimSpace(specPath) == "" {
		return workflow.Task{}, "", appErr("input", "请选择任务文件", "", "", false)
	}
	data, err := readRegularFile(specPath)
	if err != nil {
		return workflow.Task{}, "", appErr("input", "读取任务文件失败", err.Error(), specPath, false)
	}
	digest := evidence.TaskDigest(data)
	task, err := evidence.ParseTask(data, digest)
	if err != nil {
		return workflow.Task{}, "", appErr("input", "任务文件校验失败", err.Error(), specPath, false)
	}
	return task, digest, nil
}

// ComputeTaskDigest 计算表单任务规范化 JSON 的 SHA-256 摘要并校验字段完整性。
func (s *Service) ComputeTaskDigest(task workflow.Task) (string, error) {
	if task.SchemaVersion == 0 {
		task.SchemaVersion = workflow.TaskSchemaVersion
	}
	if strings.TrimSpace(task.Revision) == "" {
		task.Revision = "1"
	}
	if task.Verify.Kind == "" {
		task.Verify.Kind = workflow.VerifyKindCommand
	}
	data, err := json.MarshalIndent(task, "", "  ")
	if err != nil {
		return "", appErr("input", "任务序列化失败", err.Error(), "", false)
	}
	digest := evidence.TaskDigest(data)
	if _, err := evidence.ParseTask(data, digest); err != nil {
		return "", appErr("input", "任务字段不完整或格式无效", err.Error(), "", false)
	}
	return digest, nil
}

// Inspect 只读载入并校验 v4（workbench）运行记录。
func (s *Service) Inspect(runPath string) (RunView, error) {
	runDir, runFile, err := resolveRunPaths(runPath)
	if err != nil {
		return RunView{}, err
	}
	raw, err := readRegularFile(runFile)
	if err != nil {
		return RunView{}, appErr("evidence", "读取运行记录失败", err.Error(), runFile, false)
	}
	var head struct {
		SchemaVersion int    `json:"schema_version"`
		Mode          string `json:"mode"`
	}
	if err := json.Unmarshal(raw, &head); err != nil {
		return RunView{}, appErr("evidence", "运行记录 JSON 解析失败", err.Error(), runFile, false)
	}
	if head.SchemaVersion != workflow.RunSchemaVersion || head.Mode != "workbench" {
		return RunView{}, appErr("input", "不支持的运行记录版本或模式", fmt.Sprintf("schema=%d mode=%s", head.SchemaVersion, head.Mode), runFile, false)
	}
	lock := s.inspectLockFile(runDir)
	loaded, err := loadWorkbench(runDir)
	if err != nil {
		return RunView{}, err
	}
	t := loaded.task
	s.recordRecentRun(runDir, loaded.snap.Repo)
	return buildRunView(runDir, runFile, loaded.snap.Repo, false, loaded.snap.Run, &t, loaded.snap.Hashes, loaded.snap.LastError, loaded.snap.HumanFeedback, loaded.snap.UpdatedAt, lock), nil
}

// InspectRepo 只读探测任意本地 Git 仓库的当前 HEAD、洁净状态与已跟踪常规文件。
func (s *Service) InspectRepo(ctx context.Context, repo string) (RepoInfo, error) {
	info, err := s.workspaces.InspectRepo(ctx, repo)
	if err != nil {
		return RepoInfo{}, appErr("git", "仓库探测失败", err.Error(), "", false)
	}
	return info, nil
}

func (s *Service) validateRoleProfile(id string, role workflow.Role) (executor.AgentProfile, error) {
	prof, err := s.profiles.Get(id)
	if err != nil {
		return executor.AgentProfile{}, appErr("input", fmt.Sprintf("未知 %s AgentProfile", role), id, "", false)
	}
	if !prof.SupportsRole(role) {
		return executor.AgentProfile{}, appErr("input", fmt.Sprintf("AgentProfile 不支持角色 %s", role), id, "", false)
	}
	return prof, nil
}

// Init 初始化新的 schema_version = 4 工作台运行目录，停在 intake（等待 Planner）。
func (s *Service) Init(ctx context.Context, req InitRequest) (RunView, error) {
	if strings.TrimSpace(req.Repo) == "" {
		return RunView{}, appErr("input", "必须指定源仓库", "", "", false)
	}
	repoInfo, err := s.workspaces.InspectRepo(ctx, req.Repo)
	if err != nil {
		return RunView{}, appErr("git", "源仓库不可用", err.Error(), "", false)
	}

	var taskBytes []byte
	switch {
	case req.SpecPath != "":
		taskBytes, err = readRegularFile(req.SpecPath)
		if err != nil {
			return RunView{}, appErr("input", "读取任务文件失败", err.Error(), req.SpecPath, false)
		}
	case req.Task != nil:
		t := *req.Task
		if t.SchemaVersion == 0 {
			t.SchemaVersion = workflow.TaskSchemaVersion
		}
		if strings.TrimSpace(t.Revision) == "" {
			t.Revision = "1"
		}
		if strings.TrimSpace(t.BaseSHA) == "" {
			t.BaseSHA = repoInfo.HeadSHA
		}
		if t.Verify.Kind == "" {
			t.Verify.Kind = workflow.VerifyKindCommand
		}
		taskBytes, err = json.MarshalIndent(t, "", "  ")
		if err != nil {
			return RunView{}, appErr("input", "序列化任务失败", err.Error(), "", false)
		}
	default:
		return RunView{}, appErr("input", "必须提供任务结构或任务文件路径", "", "", false)
	}

	digest := evidence.TaskDigest(taskBytes)
	task, err := evidence.ParseTask(taskBytes, digest)
	if err != nil {
		return RunView{}, appErr("input", "任务格式校验失败", err.Error(), "", false)
	}
	if _, err := s.validateRoleProfile(task.Roles.Planner, workflow.RolePlanner); err != nil {
		return RunView{}, err
	}
	if _, err := s.validateRoleProfile(task.Roles.Builder, workflow.RoleBuilder); err != nil {
		return RunView{}, err
	}
	if task.Roles.Reviewer != "" {
		if _, err := s.validateRoleProfile(task.Roles.Reviewer, workflow.RoleReviewer); err != nil {
			return RunView{}, err
		}
	}

	runID := rand.Text()
	run, err := workflow.NewWorkbench(task, runID, digest)
	if err != nil {
		return RunView{}, appErr("input", "初始化工作台状态机失败", err.Error(), "", false)
	}

	var outDir string
	if strings.TrimSpace(req.OutDir) == "" {
		generated, _, err := s.resolveInitOutDir(repoInfo.Root, req.ParentDir)
		if err != nil {
			return RunView{}, err
		}
		if err := os.MkdirAll(filepath.Dir(generated), 0o700); err != nil {
			return RunView{}, appErr("input", "创建默认运行父目录失败", err.Error(), generated, false)
		}
		outDir = generated
	} else {
		outParent, err := canonicalPath(filepath.Dir(req.OutDir))
		if err != nil {
			return RunView{}, appErr("input", "输出目录父路径无效", err.Error(), "", false)
		}
		outDir = filepath.Join(outParent, filepath.Base(req.OutDir))
		if pathsOverlap(repoInfo.Root, outDir) {
			return RunView{}, appErr("input", "输出目录不能与源仓库路径重叠", outDir, "", false)
		}
	}
	if err := os.Mkdir(outDir, 0o700); err != nil {
		return RunView{}, appErr("input", "创建运行输出目录失败（不能覆盖已有目录）", err.Error(), outDir, false)
	}
	if err := writeExclusiveFile(filepath.Join(outDir, "task.json"), taskBytes); err != nil {
		return RunView{}, appErr("input", "写入 task.json 失败", err.Error(), outDir, false)
	}
	snap := workbenchSnapshot{
		Run:       run,
		Repo:      repoInfo.Root,
		UpdatedAt: s.now(),
	}
	if err := writeAtomicJSON(filepath.Join(outDir, "run.json"), snap); err != nil {
		return RunView{}, appErr("input", "写入 run.json 失败", err.Error(), outDir, false)
	}
	return s.Inspect(outDir)
}
