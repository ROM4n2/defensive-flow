package controller

import (
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/app"
)

// PaletteItemKind 区分命令面板中的命令项与项目切换项。
type PaletteItemKind string

const (
	PaletteItemCommand PaletteItemKind = "command"
	PaletteItemProject PaletteItemKind = "project"
)

// PaletteItem 表示命令面板中的单条可筛选、可派发条目。
type PaletteItem struct {
	Kind     PaletteItemKind
	ID       string
	Title    string
	Category string
	Shortcut string
	When     string
	Repo     string
	RepoName string
}

// BuildPaletteItems 从声明式扩展命令与已注册项目构建统一命令面板条目列表。
func BuildPaletteItems(commands []app.CommandContribution, projects []app.ProjectGroup) []PaletteItem {
	items := make([]PaletteItem, 0, len(commands)+len(projects))
	for _, cmd := range commands {
		cat := cmd.Category
		if cat == "" {
			cat = "工作台"
		}
		items = append(items, PaletteItem{
			Kind:     PaletteItemCommand,
			ID:       cmd.ID,
			Title:    cmd.Title,
			Category: cat,
			Shortcut: cmd.Shortcut,
			When:     cmd.When,
		})
	}
	for _, p := range projects {
		name := p.RepoName
		if name == "" {
			name = p.Repo
		}
		items = append(items, PaletteItem{
			Kind:     PaletteItemProject,
			ID:       "proj:" + p.Repo,
			Title:    name,
			Category: "切换项目",
			When:     "always",
			Repo:     p.Repo,
			RepoName: name,
		})
	}
	return items
}

// FilterPaletteItems 严格按 when 可见性及统一模糊检索（sahilm/fuzzy）过滤并排序命令面板条目。
func FilterPaletteItems(items []PaletteItem, query string, hasProject, hasSession bool) []PaletteItem {
	visible := make([]PaletteItem, 0, len(items))
	haystacks := make([]string, 0, len(items))
	for _, item := range items {
		if !isPaletteItemVisible(item, hasProject, hasSession) {
			continue
		}
		visible = append(visible, item)
		haystacks = append(haystacks, item.Category+" "+item.Title+" "+item.ID+" "+item.RepoName+" "+item.Repo)
	}
	if strings.TrimSpace(query) == "" {
		return visible
	}
	indices := FuzzyRankIndices(query, haystacks)
	out := make([]PaletteItem, 0, len(indices))
	for _, idx := range indices {
		out = append(out, visible[idx])
	}
	return out
}

func isPaletteItemVisible(item PaletteItem, hasProject, hasSession bool) bool {
	if item.Kind == PaletteItemProject {
		return true
	}
	switch item.When {
	case "", "always":
		return true
	case "hasProject":
		return hasProject
	case "hasSession":
		return hasSession
	default:
		return true
	}
}
