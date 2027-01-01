package app

import (
	"cmp"
	"context"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// ProjectEntry 描述持久化在 workbench-index.json 中的已注册本地项目。
type ProjectEntry struct {
	Repo          string    `json:"repo"`
	Name          string    `json:"name"`
	AddedAt       time.Time `json:"added_at"`
	LastOpenedAt  time.Time `json:"last_opened_at"`
	Pinned        bool      `json:"pinned,omitempty"`
	DetectedStack string    `json:"detected_stack,omitempty"`
	DefaultVerify []string  `json:"default_verify,omitempty"`
}

// ArchivedProjectEntry 描述已从活动项目列表移入归档区、会话仍保留在磁盘的本地项目。
type ArchivedProjectEntry struct {
	Repo       string    `json:"repo"`
	Name       string    `json:"name,omitempty"`
	ArchivedAt time.Time `json:"archived_at"`
}

// ProjectInfo 返回面向桌面端与 CLI 的项目概览（含实时 Git 状态与技术栈探测）。
type ProjectInfo struct {
	Repo         string      `json:"repo"`
	Name         string      `json:"name"`
	Branch       string      `json:"branch"`
	HeadSHA      string      `json:"head_sha"`
	Clean        bool        `json:"clean"`
	Profile      RepoProfile `json:"profile"`
	SessionCount int         `json:"session_count"`
	Registered   bool        `json:"registered"`
}

// ListProjectsResult 返回合并后的项目列表、归档项目与当前工作台设置。
type ListProjectsResult struct {
	Projects         []ProjectGroup    `json:"projects"`
	ArchivedProjects []ProjectGroup    `json:"archived_projects,omitempty"`
	Settings         WorkbenchSettings `json:"settings"`
}

// ListProjects 合并已注册项目与本地会话关联仓库（排除已归档项目），按最近活动倒序返回活动与归档两组列表。
func (s *Service) ListProjects(_ context.Context, repoFilter string) (ListProjectsResult, error) {
	idx, err := s.indexStore.Load()
	if err != nil {
		return ListProjectsResult{}, err
	}
	filterKey := normalizeCatalogPath(repoFilter)
	byKey := make(map[string]int, len(idx.Projects))
	out := make([]ProjectGroup, 0, len(idx.Projects))
	sessRes, sessErr := s.ListSessions(repoFilter)

	for _, p := range idx.Projects {
		key := normalizeCatalogPath(p.Repo)
		if key == "" {
			continue
		}
		if filterKey != "" && key != filterKey {
			continue
		}
		var prof *RepoProfile
		if p.DetectedStack != "" {
			prof = &RepoProfile{
				Stack:           p.DetectedStack,
				SuggestedVerify: slices.Clone(p.DefaultVerify),
				Confidence:      "medium",
			}
		}
		if pos, exists := byKey[key]; exists {
			out[pos].Registered = true
			out[pos].LatestActivity = maxTime(out[pos].LatestActivity, maxTime(p.LastOpenedAt, p.AddedAt))
			continue
		}
		byKey[key] = len(out)
		out = append(out, ProjectGroup{
			Repo:           p.Repo,
			RepoName:       cmp.Or(p.Name, repoDisplayName(p.Repo)),
			Registered:     true,
			Profile:        prof,
			LatestActivity: maxTime(p.LastOpenedAt, p.AddedAt),
		})
	}

	archivedKeys := make(map[string]bool, len(idx.ArchivedProjects))
	archivedIndex := make(map[string]int, len(idx.ArchivedProjects))
	archivedOut := make([]ProjectGroup, 0, len(idx.ArchivedProjects))
	for _, a := range idx.ArchivedProjects {
		key := normalizeCatalogPath(a.Repo)
		if key == "" {
			continue
		}
		archivedKeys[key] = true
		if filterKey != "" && key != filterKey {
			continue
		}
		if _, active := byKey[key]; active {
			continue
		}
		if pos, exists := archivedIndex[key]; exists {
			archivedOut[pos].LatestActivity = maxTime(archivedOut[pos].LatestActivity, a.ArchivedAt)
			continue
		}
		archivedIndex[key] = len(archivedOut)
		archivedOut = append(archivedOut, ProjectGroup{
			Repo:           a.Repo,
			RepoName:       cmp.Or(a.Name, repoDisplayName(a.Repo)),
			Registered:     false,
			LatestActivity: a.ArchivedAt,
		})
	}

	if sessErr == nil {
		for _, sess := range sessRes.Sessions {
			key := normalizeCatalogPath(sess.Repo)
			if key == "" {
				continue
			}
			if filterKey != "" && key != filterKey {
				continue
			}
			if pos, exists := archivedIndex[key]; exists {
				if sess.UpdatedAt.After(archivedOut[pos].LatestActivity) {
					archivedOut[pos].LatestActivity = sess.UpdatedAt
				}
				continue
			}
			if pos, exists := byKey[key]; exists {
				if sess.UpdatedAt.After(out[pos].LatestActivity) {
					out[pos].LatestActivity = sess.UpdatedAt
				}
				continue
			}
			if archivedKeys[key] {
				continue
			}
			byKey[key] = len(out)
			out = append(out, ProjectGroup{
				Repo:           sess.Repo,
				RepoName:       repoDisplayName(sess.Repo),
				Registered:     false,
				LatestActivity: sess.UpdatedAt,
			})
		}
	}

	sortGroups := func(list []ProjectGroup) {
		slices.SortFunc(list, func(a, b ProjectGroup) int {
			if c := b.LatestActivity.Compare(a.LatestActivity); c != 0 {
				return c
			}
			return cmp.Compare(a.RepoName, b.RepoName)
		})
	}
	sortGroups(out)
	sortGroups(archivedOut)
	return ListProjectsResult{
		Projects:         out,
		ArchivedProjects: archivedOut,
		Settings:         s.buildSettings(idx),
	}, nil
}

// AddProject 验证本地 Git 仓库、探测技术栈与默认验证命令，并持久化到项目列表。
func (s *Service) AddProject(ctx context.Context, repoPath string) (ProjectInfo, error) {
	if strings.TrimSpace(repoPath) == "" {
		return ProjectInfo{}, appErr("input", "必须指定本地 Git 仓库目录", "", "", false)
	}
	repoInfo, err := s.workspaces.InspectRepo(ctx, repoPath)
	if err != nil {
		return ProjectInfo{}, appErr("git", "所选目录不是可用的 Git 仓库", err.Error(), repoPath, false)
	}
	profile := s.DetectRepoProfile(repoInfo.Root)

	idx, err := s.indexStore.Load()
	if err != nil {
		return ProjectInfo{}, err
	}
	now := s.now()
	key := normalizeCatalogPath(repoInfo.Root)
	found := false
	for i := range idx.Projects {
		if normalizeCatalogPath(idx.Projects[i].Repo) == key {
			idx.Projects[i].Repo = repoInfo.Root
			idx.Projects[i].Name = filepath.Base(repoInfo.Root)
			idx.Projects[i].LastOpenedAt = now
			idx.Projects[i].DetectedStack = profile.Stack
			idx.Projects[i].DefaultVerify = slices.Clone(profile.SuggestedVerify)
			found = true
			break
		}
	}
	if !found {
		idx.Projects = append(idx.Projects, ProjectEntry{
			Repo:          repoInfo.Root,
			Name:          filepath.Base(repoInfo.Root),
			AddedAt:       now,
			LastOpenedAt:  now,
			DetectedStack: profile.Stack,
			DefaultVerify: slices.Clone(profile.SuggestedVerify),
		})
	}
	idx.ArchivedProjects = removeArchivedProjects(idx.ArchivedProjects, key)
	if err := s.indexStore.Save(idx); err != nil {
		return ProjectInfo{}, err
	}
	sessionCount := 0
	if sessRes, serr := s.ListSessions(repoInfo.Root); serr == nil {
		sessionCount = len(sessRes.Sessions)
	}
	return ProjectInfo{
		Repo:         repoInfo.Root,
		Name:         filepath.Base(repoInfo.Root),
		Branch:       repoInfo.Branch,
		HeadSHA:      repoInfo.HeadSHA,
		Clean:        repoInfo.Clean,
		Profile:      profile,
		SessionCount: sessionCount,
		Registered:   true,
	}, nil
}

// RemoveProject 将项目从活动列表移入归档区；不删除本地仓库或任何会话目录，重新添加项目后恢复显示。
func (s *Service) RemoveProject(repoPath string) (WorkbenchSettings, error) {
	if strings.TrimSpace(repoPath) == "" {
		return WorkbenchSettings{}, appErr("input", "必须指定要移出的项目路径", "", "", false)
	}
	idx, err := s.indexStore.Load()
	if err != nil {
		return WorkbenchSettings{}, err
	}
	target := normalizeCatalogPath(repoPath)
	next := make([]ProjectEntry, 0, len(idx.Projects))
	name := ""
	for _, p := range idx.Projects {
		if normalizeCatalogPath(p.Repo) == target {
			if name == "" {
				name = p.Name
			}
			continue
		}
		next = append(next, p)
	}
	idx.Projects = next
	kept := make([]ArchivedProjectEntry, 0, len(idx.ArchivedProjects)+1)
	for _, a := range idx.ArchivedProjects {
		if normalizeCatalogPath(a.Repo) == target {
			if name == "" {
				name = a.Name
			}
			continue
		}
		kept = append(kept, a)
	}
	if name == "" {
		name = repoDisplayName(repoPath)
	}
	kept = append(kept, ArchivedProjectEntry{Repo: repoPath, Name: name, ArchivedAt: s.now()})
	idx.ArchivedProjects = kept
	if err := s.indexStore.Save(idx); err != nil {
		return WorkbenchSettings{}, err
	}
	return s.buildSettings(idx), nil
}

func removeArchivedProjects(list []ArchivedProjectEntry, key string) []ArchivedProjectEntry {
	if len(list) == 0 || key == "" {
		return list
	}
	out := make([]ArchivedProjectEntry, 0, len(list))
	for _, a := range list {
		if normalizeCatalogPath(a.Repo) == key {
			continue
		}
		out = append(out, a)
	}
	return out
}

// InspectProject 只读探测本地项目的 Git 状态、技术栈与会话数量。
func (s *Service) InspectProject(ctx context.Context, repoPath string) (ProjectInfo, error) {
	if strings.TrimSpace(repoPath) == "" {
		return ProjectInfo{}, appErr("input", "必须指定项目路径", "", "", false)
	}
	repoInfo, err := s.workspaces.InspectRepo(ctx, repoPath)
	if err != nil {
		return ProjectInfo{}, appErr("git", "项目仓库探测失败", err.Error(), repoPath, false)
	}
	profile := s.DetectRepoProfile(repoInfo.Root)

	registered := false
	if idx, lerr := s.indexStore.Load(); lerr == nil {
		key := normalizeCatalogPath(repoInfo.Root)
		for _, p := range idx.Projects {
			if normalizeCatalogPath(p.Repo) == key {
				registered = true
				break
			}
		}
	}
	sessionCount := 0
	if sessRes, serr := s.ListSessions(repoInfo.Root); serr == nil {
		sessionCount = len(sessRes.Sessions)
	}
	return ProjectInfo{
		Repo:         repoInfo.Root,
		Name:         filepath.Base(repoInfo.Root),
		Branch:       repoInfo.Branch,
		HeadSHA:      repoInfo.HeadSHA,
		Clean:        repoInfo.Clean,
		Profile:      profile,
		SessionCount: sessionCount,
		Registered:   registered,
	}, nil
}

func (s *Service) ensureProjectRegistered(repoRoot string, profile RepoProfile) {
	if s.indexStore == nil || strings.TrimSpace(repoRoot) == "" {
		return
	}
	idx, err := s.indexStore.Load()
	if err != nil {
		return
	}
	key := normalizeCatalogPath(repoRoot)
	now := s.now()
	for i := range idx.Projects {
		if normalizeCatalogPath(idx.Projects[i].Repo) == key {
			idx.Projects[i].LastOpenedAt = now
			if profile.Stack != "" && profile.Stack != "unknown" {
				idx.Projects[i].DetectedStack = profile.Stack
				idx.Projects[i].DefaultVerify = slices.Clone(profile.SuggestedVerify)
			}
			idx.ArchivedProjects = removeArchivedProjects(idx.ArchivedProjects, key)
			_ = s.indexStore.Save(idx)
			return
		}
	}
	idx.Projects = append(idx.Projects, ProjectEntry{
		Repo:          repoRoot,
		Name:          filepath.Base(repoRoot),
		AddedAt:       now,
		LastOpenedAt:  now,
		DetectedStack: profile.Stack,
		DefaultVerify: slices.Clone(profile.SuggestedVerify),
	})
	idx.ArchivedProjects = removeArchivedProjects(idx.ArchivedProjects, key)
	_ = s.indexStore.Save(idx)
}
