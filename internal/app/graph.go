package app

import (
	"context"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/workspace"
)

// GitGraphNode 是只读提交图中的单个节点视图。
type GitGraphNode struct {
	SHA         string    `json:"sha"`
	ShortSHA    string    `json:"short_sha"`
	Parents     []string  `json:"parents,omitempty"`
	Refs        []string  `json:"refs,omitempty"`
	Author      string    `json:"author"`
	Subject     string    `json:"subject"`
	CommittedAt time.Time `json:"committed_at,omitzero"`
}

// GitGraphView 返回指定仓库的只读 Git Graph 拓扑视图。
type GitGraphView struct {
	Repo      string         `json:"repo"`
	HeadSHA   string         `json:"head_sha"`
	Branch    string         `json:"branch"`
	Nodes     []GitGraphNode `json:"nodes"`
	Truncated bool           `json:"truncated"`
}

// ReadRepoGitGraph 直接基于源仓库路径读取只读 Git Graph。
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

// ReadCommitDetail 只读读取指定提交的完整正文、改动文件清单与 diff。
func (s *Service) ReadCommitDetail(ctx context.Context, repo, sha string) (CommitDetail, error) {
	repoRoot, err := s.resolveRepoRootForFiles(repo)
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
