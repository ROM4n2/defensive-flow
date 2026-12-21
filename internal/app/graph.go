package app

import (
	"context"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/ROM4n2/defensive-flow/internal/workspace"
)

// GitGraphNode 是由 internal/app 唯一叠加工作台状态的提交图节点视图。
type GitGraphNode struct {
	SHA                string    `json:"sha"`
	ShortSHA           string    `json:"short_sha"`
	Parents            []string  `json:"parents,omitempty"`
	Refs               []string  `json:"refs,omitempty"`
	Author             string    `json:"author"`
	Subject            string    `json:"subject"`
	CommittedAt        time.Time `json:"committed_at,omitzero"`
	IsBase             bool      `json:"is_base,omitempty"`
	IsCurrentCandidate bool      `json:"is_current_candidate,omitempty"`
	IsDelivered        bool      `json:"is_delivered,omitempty"`
	Attempt            int       `json:"attempt,omitempty"`
	BuilderProfile     string    `json:"builder_profile,omitempty"`
	VerifyOutcome      string    `json:"verify_outcome,omitempty"`
	ReviewVerdict      string    `json:"review_verdict,omitempty"`
}

// GitGraphView 返回指定运行目录关联仓库的纯 Git Graph 拓扑与运行状态叠加视图。
type GitGraphView struct {
	RunDir           string         `json:"run_dir"`
	Repo             string         `json:"repo"`
	HeadSHA          string         `json:"head_sha"`
	Branch           string         `json:"branch"`
	BaseSHA          string         `json:"base_sha,omitempty"`
	CurrentCandidate string         `json:"current_candidate,omitempty"`
	Nodes            []GitGraphNode `json:"nodes"`
	Truncated        bool           `json:"truncated"`
}

// ReadGitGraph 基于只读 git log 构建仓库提交拓扑，并由服务端统一叠加运行候选/验收/审查标记。
func (s *Service) ReadGitGraph(ctx context.Context, runDir string, limit int) (GitGraphView, error) {
	resolvedDir, _, err := resolveRunPaths(runDir)
	if err != nil {
		return GitGraphView{}, err
	}
	loaded, err := loadWorkbench(resolvedDir)
	if err != nil {
		return GitGraphView{}, err
	}
	snap := loaded.snap
	if snap.Repo == "" {
		return GitGraphView{}, appErr("input", "当前运行未记录源仓库路径", "", resolvedDir, false)
	}

	var extraRefs []string
	if snap.BaseSHA != "" {
		extraRefs = append(extraRefs, snap.BaseSHA)
	}
	if snap.Candidate != "" {
		extraRefs = append(extraRefs, snap.Candidate)
	}
	attemptBySHA := make(map[string]workflow.Attempt, len(snap.Attempts))
	for _, att := range snap.Attempts {
		if att.Key.Candidate != "" {
			extraRefs = append(extraRefs, att.Key.Candidate)
			attemptBySHA[att.Key.Candidate] = att
		}
	}

	graphCtx, cancel := context.WithTimeout(ctx, s.diffTimeoutOrDefault())
	defer cancel()
	raw, err := s.workspaces.ReadCommitGraph(graphCtx, snap.Repo, workspace.GraphOptions{
		Limit:      limit,
		IncludeAll: true,
		ExtraRefs:  extraRefs,
	})
	if err != nil {
		return GitGraphView{}, appErr("git", "读取 Git Graph 失败", err.Error(), snap.Repo, false)
	}

	nodes := make([]GitGraphNode, 0, len(raw.Nodes))
	for _, n := range raw.Nodes {
		gn := GitGraphNode{
			SHA:                n.SHA,
			ShortSHA:           n.ShortSHA,
			Parents:            n.Parents,
			Refs:               n.Refs,
			Author:             n.Author,
			Subject:            n.Subject,
			CommittedAt:        n.CommittedAt,
			IsBase:             snap.BaseSHA != "" && n.SHA == snap.BaseSHA,
			IsCurrentCandidate: snap.Candidate != "" && n.SHA == snap.Candidate,
			IsDelivered:        snap.Stage == workflow.Complete && snap.Candidate != "" && n.SHA == snap.Candidate,
		}
		if att, ok := attemptBySHA[n.SHA]; ok {
			gn.Attempt = att.Key.Attempt
			gn.BuilderProfile = att.BuilderProfile
			if att.Report != nil {
				gn.VerifyOutcome = att.Report.Outcome
			}
			if att.Review != nil {
				gn.ReviewVerdict = att.Review.Verdict
			}
		}
		nodes = append(nodes, gn)
	}
	return GitGraphView{
		RunDir:           resolvedDir,
		Repo:             snap.Repo,
		HeadSHA:          raw.HeadSHA,
		Branch:           raw.Branch,
		BaseSHA:          snap.BaseSHA,
		CurrentCandidate: snap.Candidate,
		Nodes:            nodes,
		Truncated:        raw.Truncated,
	}, nil
}

// ReadRepoGitGraph 直接基于源仓库路径读取只读 Git Graph（无需先创建运行任务）。
func (s *Service) ReadRepoGitGraph(ctx context.Context, repo string, limit int) (GitGraphView, error) {
	repoInfo, err := s.workspaces.InspectRepo(ctx, repo)
	if err != nil {
		return GitGraphView{}, appErr("git", "项目仓库探测失败", err.Error(), repo, false)
	}
	graphCtx, cancel := context.WithTimeout(ctx, s.diffTimeoutOrDefault())
	defer cancel()
	raw, err := s.workspaces.ReadCommitGraph(graphCtx, repoInfo.Root, workspace.GraphOptions{
		Limit:      limit,
		IncludeAll: true,
	})
	if err != nil {
		return GitGraphView{}, appErr("git", "读取 Git Graph 失败", err.Error(), repoInfo.Root, false)
	}
	nodes := make([]GitGraphNode, 0, len(raw.Nodes))
	for _, n := range raw.Nodes {
		nodes = append(nodes, GitGraphNode{
			SHA:         n.SHA,
			ShortSHA:    n.ShortSHA,
			Parents:     n.Parents,
			Refs:        n.Refs,
			Author:      n.Author,
			Subject:     n.Subject,
			CommittedAt: n.CommittedAt,
		})
	}
	return GitGraphView{
		Repo:      repoInfo.Root,
		HeadSHA:   raw.HeadSHA,
		Branch:    raw.Branch,
		Nodes:     nodes,
		Truncated: raw.Truncated,
	}, nil
}

// CommitDetail 对入口层重导出单个提交完整详情类型，避免入口穿透引用 internal/workspace。
type CommitDetail = workspace.CommitDetail

// ReadCommitDetail 只读读取指定提交的完整正文、改动文件清单与 diff（支持传 repo 或 runDir）。
func (s *Service) ReadCommitDetail(ctx context.Context, repo, runDir, sha string) (CommitDetail, error) {
	repoRoot, err := s.resolveRepoRootForFiles(runDir, repo)
	if err != nil {
		return CommitDetail{}, err
	}
	detailCtx, cancel := context.WithTimeout(ctx, s.diffTimeoutOrDefault())
	defer cancel()
	detail, err := s.workspaces.ReadCommitDetail(detailCtx, repoRoot, sha, 128*1024)
	if err != nil {
		return CommitDetail{}, appErr("git", "读取提交详情失败", err.Error(), sha, false)
	}
	return detail, nil
}

func (s *Service) diffTimeoutOrDefault() time.Duration {
	if s.diffTimeout > 0 {
		return s.diffTimeout
	}
	return defaultDiffTimeout
}
