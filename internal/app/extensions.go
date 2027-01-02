package app

import (
	"cmp"
	"slices"
	"sync"
)

// PanelContribution 声明右侧检查器或辅助区域的扩展面板贡献点（对齐 VS Code contributes.views）。
type PanelContribution struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Icon    string `json:"icon,omitempty"`
	Scope   string `json:"scope"`
	Order   int    `json:"order"`
	BuiltIn bool   `json:"built_in,omitempty"`
}

// CommandContribution 声明命令面板（Ctrl+K）的扩展命令贡献点（对齐 VS Code contributes.commands）。
type CommandContribution struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Category string `json:"category"`
	Shortcut string `json:"shortcut,omitempty"`
	When     string `json:"when,omitempty"`
}

// ExtensionManifest 描述一个内置或未来插件扩展的声明式贡献清单。
type ExtensionManifest struct {
	ID       string                `json:"id"`
	Name     string                `json:"name"`
	Version  string                `json:"version"`
	Panels   []PanelContribution   `json:"panels,omitempty"`
	Commands []CommandContribution `json:"commands,omitempty"`
}

// ExtensionCatalog 返回合并去重排序后的全部扩展清单、面板与命令视图。
type ExtensionCatalog struct {
	Manifests []ExtensionManifest   `json:"manifests"`
	Panels    []PanelContribution   `json:"panels"`
	Commands  []CommandContribution `json:"commands"`
}

// WorkbenchExtensionRegistry 管理内置与插件扩展的声明式贡献点注册表。
type WorkbenchExtensionRegistry struct {
	mu        sync.RWMutex
	manifests []ExtensionManifest
	byID      map[string]int
}

// NewWorkbenchExtensionRegistry 创建空扩展注册表。
func NewWorkbenchExtensionRegistry() *WorkbenchExtensionRegistry {
	return &WorkbenchExtensionRegistry{
		byID: make(map[string]int),
	}
}

// DefaultWorkbenchExtensionRegistry 返回包含内置工作台核心面板与命令的默认注册表。
func DefaultWorkbenchExtensionRegistry() *WorkbenchExtensionRegistry {
	reg := NewWorkbenchExtensionRegistry()
	reg.Register(coreWorkbenchManifest())
	return reg
}

func coreWorkbenchManifest() ExtensionManifest {
	return ExtensionManifest{
		ID:      "core.workbench",
		Name:    "dfs-flow 工作台核心",
		Version: "0.6.0",
		Panels: []PanelContribution{
			{ID: "graph", Title: "Git Graph", Icon: "git-branch", Scope: "both", Order: 10, BuiltIn: true},
			{ID: "diff", Title: "改动 Diff", Icon: "file-diff", Scope: "both", Order: 20, BuiltIn: true},
			{ID: "files", Title: "项目文件", Icon: "folder-code", Scope: "both", Order: 30, BuiltIn: true},
		},
		Commands: []CommandContribution{
			{ID: "project.add", Title: "添加本地项目文件夹", Category: "项目", When: "always"},
			{ID: "session.new", Title: "在当前项目新建协调者对话", Category: "会话", When: "hasProject"},
			{ID: "session.rename", Title: "重命名当前对话", Category: "会话", Shortcut: "F2", When: "hasSession"},
			{ID: "session.next_attention", Title: "跳转到下一条待处理对话", Category: "会话", Shortcut: "Ctrl+Shift+A", When: "always"},
			{ID: "session.copy_last_reply", Title: "复制最新一条助手回复", Category: "会话", Shortcut: "Ctrl+Shift+C", When: "hasSession"},
			{ID: "side_chat.toggle", Title: "切换只读旁聊（BTW）", Category: "会话", Shortcut: "Ctrl+Alt+S", When: "hasSession"},
			{ID: "session.fork", Title: "分叉当前协调者对话", Category: "会话", When: "hasSession"},
			{ID: "session.attach_acp", Title: "挂载已有 ACP 原生会话", Category: "会话", When: "hasProject"},
			{ID: "session.search_all", Title: "跨会话全文搜索", Category: "会话", Shortcut: "Ctrl+Shift+F", When: "always"},
			{ID: "git.worktrees", Title: "管理与清理 Git Worktree", Category: "项目", When: "hasProject"},
			{ID: "session.copy_md", Title: "复制当前对话为脱敏 Markdown", Category: "会话", When: "hasSession"},
			{ID: "session.export_md", Title: "导出当前对话为 Markdown 文件", Category: "会话", When: "hasSession"},
			{ID: "session.export_md_full", Title: "导出当前对话（含思考与工具明细）", Category: "会话", When: "hasSession"},
			{ID: "view.agents", Title: "打开 Agents 管理", Category: "工作台", When: "always"},
			{ID: "quota.refresh", Title: "刷新本地订阅额度", Category: "工作台", When: "always"},
			{ID: "settings.open", Title: "打开设置与诊断日志", Category: "工作台", When: "always"},
			{ID: "shortcuts.open", Title: "查看快捷键速查表", Category: "工作台", Shortcut: "Ctrl+/", When: "always"},
			{ID: "diag.export", Title: "导出诊断日志快照", Category: "诊断", When: "always"},
			{ID: "terminal.toggle", Title: "切换内置终端", Category: "终端", Shortcut: "Ctrl+`", When: "always"},
			{ID: "terminal.toggle_dock", Title: "切换内置终端停靠位（底部 / 右侧）", Category: "终端", When: "always"},
			{ID: "terminal.open_repo", Title: "在外部终端打开项目仓库", Category: "终端", When: "hasProject"},
			{ID: "ui.toggle_left", Title: "切换左侧项目栏", Category: "视图", When: "always"},
			{ID: "ui.toggle_right", Title: "切换右侧检查器", Category: "视图", When: "always"},
			{ID: "inspector.diff", Title: "打开右侧改动 Diff 面板", Category: "视图", When: "hasProject"},
			{ID: "theme.toggle", Title: "切换外观主题（跟随系统 / 浅色 / 深色）", Category: "视图", When: "always"},
		},
	}
}

// Register 注册或覆盖同 ID 的扩展清单。
func (r *WorkbenchExtensionRegistry) Register(m ExtensionManifest) {
	if r == nil || m.ID == "" {
		return
	}
	clone := ExtensionManifest{
		ID:       m.ID,
		Name:     m.Name,
		Version:  m.Version,
		Panels:   slices.Clone(m.Panels),
		Commands: slices.Clone(m.Commands),
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.byID == nil {
		r.byID = make(map[string]int)
	}
	if idx, exists := r.byID[clone.ID]; exists {
		r.manifests[idx] = clone
		return
	}
	r.byID[clone.ID] = len(r.manifests)
	r.manifests = append(r.manifests, clone)
}

// Catalog 返回合并、排序后的不可变扩展贡献快照。
func (r *WorkbenchExtensionRegistry) Catalog() ExtensionCatalog {
	if r == nil {
		return ExtensionCatalog{
			Manifests: []ExtensionManifest{},
			Panels:    []PanelContribution{},
			Commands:  []CommandContribution{},
		}
	}
	r.mu.RLock()
	defer r.mu.RUnlock()

	manifests := make([]ExtensionManifest, 0, len(r.manifests))
	panelByID := make(map[string]int)
	var panels []PanelContribution
	cmdByID := make(map[string]int)
	var commands []CommandContribution

	for _, m := range r.manifests {
		manifests = append(manifests, ExtensionManifest{
			ID:       m.ID,
			Name:     m.Name,
			Version:  m.Version,
			Panels:   slices.Clone(m.Panels),
			Commands: slices.Clone(m.Commands),
		})
		for _, p := range m.Panels {
			if p.ID == "" {
				continue
			}
			if idx, ok := panelByID[p.ID]; ok {
				panels[idx] = p
			} else {
				panelByID[p.ID] = len(panels)
				panels = append(panels, p)
			}
		}
		for _, c := range m.Commands {
			if c.ID == "" {
				continue
			}
			if idx, ok := cmdByID[c.ID]; ok {
				commands[idx] = c
			} else {
				cmdByID[c.ID] = len(commands)
				commands = append(commands, c)
			}
		}
	}
	slices.SortFunc(panels, func(a, b PanelContribution) int {
		if c := cmp.Compare(a.Order, b.Order); c != 0 {
			return c
		}
		return cmp.Compare(a.ID, b.ID)
	})
	if panels == nil {
		panels = []PanelContribution{}
	}
	if commands == nil {
		commands = []CommandContribution{}
	}
	return ExtensionCatalog{
		Manifests: manifests,
		Panels:    panels,
		Commands:  commands,
	}
}

// ListExtensions 返回当前工作台注册的声明式扩展贡献清单。
func (s *Service) ListExtensions() ExtensionCatalog {
	if s == nil || s.extensions == nil {
		return DefaultWorkbenchExtensionRegistry().Catalog()
	}
	return s.extensions.Catalog()
}
