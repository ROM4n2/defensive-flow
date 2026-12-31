package views

import (
	"maps"
	"sync"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// OpenFileTab 表示项目文件面板中打开的单个文件标签。
type OpenFileTab struct {
	Scope string
	Path  string
	Name  string
}

// InspectorActions 封装右栏检查器与证据引用相关的意图回调。
type InspectorActions struct {
	OnChangeInspectorTab     func(tabID string)
	OnRefreshInspector       func()
	OnCompareCommits         func(fromSHA, toSHA string)
	OnDiscardWorkingTreeFile func(path string)
	OnLoadCommitDetail       func(repo, sha string)
	OnOpenCommitInDiff       func(detail app.CommitDetail)
	OnOpenRepoFile           func(path string)
	OnLoadDir                func(repo, dir string)
	OnSearchFiles            func(repo, query string)
	OnOpenFile               func(repo, path string)
	OnSaveFile               func(repo, path, content string)
	OnQuoteEvidence          func(q controller.EvidenceQuote)
	OnCopyText               func(text, label string)
}

type cachedDiffEntry struct {
	state    *editor.DiffState
	rawPatch string
	layout   editor.DiffLayout
}

type cachedEditorEntry struct {
	state   *editor.State
	content string
}

// InspectorState 集中持有 Wave M2 右栏检查器、Diff、Git Graph、文件与 Markdown 编辑器状态。
type InspectorState struct {
	Collapsed *ui.Signal[bool]
	Width     *ui.Signal[float32]
	Maximized *ui.Signal[bool]
	ActiveTab *ui.Signal[int] // 0=graph, 1=diff, 2=files
	Panels    *ui.Signal[[]app.PanelContribution]

	DiffSourceMode     *ui.Signal[string] // "working" | "compare"
	DiffLayout         *ui.Signal[int]    // 0=unified, 1=split
	Diff               *ui.Signal[*app.DiffView]
	DiffLoading        *ui.Signal[bool]
	DiffError          *ui.Signal[string]
	WTDiff             *ui.Signal[*app.WorkingTreeDiffResult]
	WTLoading          *ui.Signal[bool]
	WTError            *ui.Signal[string]
	WTScopeLabel       *ui.Signal[string]
	LastRefreshedAt    *ui.Signal[string]
	DiscardingPath     *ui.Signal[string]
	PendingDiscardPath *ui.Signal[string]
	DiscardDialogOpen  *ui.Signal[bool]
	DiffClosedFiles    *ui.Signal[map[string]bool]
	DiffFilterQuery    *ui.Signal[string]
	SelectedFromSHA    *ui.Signal[string]
	SelectedToSHA      *ui.Signal[string]

	Graph               *ui.Signal[*app.GitGraphView]
	GraphLoading        *ui.Signal[bool]
	GraphError          *ui.Signal[string]
	SelectedCommitSHA   *ui.Signal[string]
	CommitDetailOpen    *ui.Signal[bool]
	CommitDetailLoading *ui.Signal[bool]
	CommitDetailError   *ui.Signal[string]
	CommitDetailCache   *ui.Signal[map[string]app.CommitDetail]
	CommitFilterFile    *ui.Signal[string]

	FilesRepo         *ui.Signal[string]
	FileQuery         *ui.Signal[string]
	DirCache          *ui.Signal[map[string][]app.WorkspaceFileEntry]
	LoadingDirs       *ui.Signal[map[string]bool]
	ExpandedDirs      *ui.Signal[map[string]bool]
	SearchEntries     *ui.Signal[[]app.WorkspaceFileEntry]
	SearchLoading     *ui.Signal[bool]
	OpenTabs          *ui.Signal[[]OpenFileTab]
	ActiveFileKey     *ui.Signal[string]
	FileCache         *ui.Signal[map[string]app.FileContentView]
	FileError         *ui.Signal[string]
	SavingFile        *ui.Signal[bool]
	MdMode            *ui.Signal[int] // 0=preview, 1=split, 2=source
	MdDraft           *ui.Signal[string]
	MdDraftKey        *ui.Signal[string]
	MdDirty           *ui.Signal[bool]
	MdFrontmatterOpen *ui.Signal[bool]
	PendingFileSwitch *ui.Signal[string]
	PendingCloseTab   *ui.Signal[string]
	DirtyDialogOpen   *ui.Signal[bool]

	cacheMu     sync.Mutex
	diffStates  map[string]*cachedDiffEntry
	codeEditors map[string]*cachedEditorEntry
}

// NewInspectorState 创建初始化完备的右栏检查器状态。
func NewInspectorState() *InspectorState {
	return &InspectorState{
		Collapsed:           ui.NewSignal(true),
		Width:               ui.NewSignal[float32](440),
		Maximized:           ui.NewSignal(false),
		ActiveTab:           ui.NewSignal(0),
		Panels:              ui.NewSignalFunc([]app.PanelContribution{}, nil),
		DiffSourceMode:      ui.NewSignal("compare"),
		DiffLayout:          ui.NewSignal(0),
		Diff:                ui.NewSignalFunc[*app.DiffView](nil, nil),
		DiffLoading:         ui.NewSignal(false),
		DiffError:           ui.NewSignal(""),
		WTDiff:              ui.NewSignalFunc[*app.WorkingTreeDiffResult](nil, nil),
		WTLoading:           ui.NewSignal(false),
		WTError:             ui.NewSignal(""),
		WTScopeLabel:        ui.NewSignal("主仓库"),
		LastRefreshedAt:     ui.NewSignal(""),
		DiscardingPath:      ui.NewSignal(""),
		PendingDiscardPath:  ui.NewSignal(""),
		DiscardDialogOpen:   ui.NewSignal(false),
		DiffClosedFiles:     ui.NewSignalFunc(map[string]bool{}, nil),
		DiffFilterQuery:     ui.NewSignal(""),
		SelectedFromSHA:     ui.NewSignal(""),
		SelectedToSHA:       ui.NewSignal(""),
		Graph:               ui.NewSignalFunc[*app.GitGraphView](nil, nil),
		GraphLoading:        ui.NewSignal(false),
		GraphError:          ui.NewSignal(""),
		SelectedCommitSHA:   ui.NewSignal(""),
		CommitDetailOpen:    ui.NewSignal(false),
		CommitDetailLoading: ui.NewSignal(false),
		CommitDetailError:   ui.NewSignal(""),
		CommitDetailCache:   ui.NewSignalFunc(map[string]app.CommitDetail{}, nil),
		CommitFilterFile:    ui.NewSignal(""),
		FilesRepo:           ui.NewSignal(""),
		FileQuery:           ui.NewSignal(""),
		DirCache:            ui.NewSignalFunc(map[string][]app.WorkspaceFileEntry{}, nil),
		LoadingDirs:         ui.NewSignalFunc(map[string]bool{}, nil),
		ExpandedDirs:        ui.NewSignalFunc(map[string]bool{}, nil),
		SearchEntries:       ui.NewSignalFunc([]app.WorkspaceFileEntry{}, nil),
		SearchLoading:       ui.NewSignal(false),
		OpenTabs:            ui.NewSignalFunc([]OpenFileTab{}, nil),
		ActiveFileKey:       ui.NewSignal(""),
		FileCache:           ui.NewSignalFunc(map[string]app.FileContentView{}, nil),
		FileError:           ui.NewSignal(""),
		SavingFile:          ui.NewSignal(false),
		MdMode:              ui.NewSignal(0),
		MdDraft:             ui.NewSignal(""),
		MdDraftKey:          ui.NewSignal(""),
		MdDirty:             ui.NewSignal(false),
		MdFrontmatterOpen:   ui.NewSignal(false),
		PendingFileSwitch:   ui.NewSignal(""),
		PendingCloseTab:     ui.NewSignal(""),
		DirtyDialogOpen:     ui.NewSignal(false),
		diffStates:          make(map[string]*cachedDiffEntry),
		codeEditors:         make(map[string]*cachedEditorEntry),
	}
}

// ResetForRepo 在切换仓库时完整清空 Diff/Graph/Discard/文件标签/缓存与提交详情。
func (is *InspectorState) ResetForRepo(repo string) {
	is.FilesRepo.Set(repo)
	is.WTDiff.Set(nil)
	is.WTLoading.Set(false)
	is.WTError.Set("")
	is.Diff.Set(nil)
	is.DiffLoading.Set(false)
	is.DiffError.Set("")
	is.SelectedFromSHA.Set("")
	is.SelectedToSHA.Set("")
	is.DiffClosedFiles.Set(map[string]bool{})
	is.DiffFilterQuery.Set("")
	is.PendingDiscardPath.Set("")
	is.DiscardDialogOpen.Set(false)
	is.DiscardingPath.Set("")
	is.Graph.Set(nil)
	is.GraphLoading.Set(false)
	is.GraphError.Set("")
	is.LastRefreshedAt.Set("")
	is.FileQuery.Set("")
	is.DirCache.Set(map[string][]app.WorkspaceFileEntry{})
	is.LoadingDirs.Set(map[string]bool{})
	is.ExpandedDirs.Set(map[string]bool{})
	is.SearchEntries.Set([]app.WorkspaceFileEntry{})
	is.SearchLoading.Set(false)
	is.OpenTabs.Set([]OpenFileTab{})
	is.ActiveFileKey.Set("")
	is.FileCache.Set(map[string]app.FileContentView{})
	is.FileError.Set("")
	is.SavingFile.Set(false)
	is.MdMode.Set(0)
	is.MdDraft.Set("")
	is.MdDraftKey.Set("")
	is.MdDirty.Set(false)
	is.PendingFileSwitch.Set("")
	is.PendingCloseTab.Set("")
	is.DirtyDialogOpen.Set(false)
	is.CommitDetailOpen.Set(false)
	is.SelectedCommitSHA.Set("")
	is.CommitFilterFile.Set("")
	is.CommitDetailCache.Set(map[string]app.CommitDetail{})
	is.CommitDetailLoading.Set(false)
	is.CommitDetailError.Set("")
	is.cacheMu.Lock()
	is.diffStates = make(map[string]*cachedDiffEntry)
	is.codeEditors = make(map[string]*cachedEditorEntry)
	is.cacheMu.Unlock()
}

// SyncMarkdownForKey 按当前缓存同步 Markdown 草稿与只读模式，防止跨文件草稿串写。
func (is *InspectorState) SyncMarkdownForKey(key string) {
	is.MdDirty.Set(false)
	if f, ok := is.FileCache.Peek()[key]; ok && f.Kind == "markdown" {
		is.MdDraftKey.Set(key)
		is.MdDraft.Set(f.Content)
		if f.Truncated || f.Scope != "repo" {
			is.MdMode.Set(0)
		}
	}
}

// TabID 返回当前选中的检查器标签 ID。
func (is *InspectorState) TabID() string {
	switch is.ActiveTab.Peek() {
	case 1:
		return "diff"
	case 2:
		return "files"
	default:
		return "graph"
	}
}

// SetTabID 按 ID 切换检查器标签。
func (is *InspectorState) SetTabID(id string) {
	switch id {
	case "diff":
		is.ActiveTab.Set(1)
	case "files":
		is.ActiveTab.Set(2)
	default:
		is.ActiveTab.Set(0)
	}
}

// DiffStateFor 返回按 key 复用的 editor.DiffState，仅在补丁或布局变更时刷新。
func (is *InspectorState) DiffStateFor(
	key string,
	fp editor.FilePatch,
	layout editor.DiffLayout,
	onGutter func(editor.DiffLineRange),
) *editor.DiffState {
	formatted := fp.Format()
	is.cacheMu.Lock()
	defer is.cacheMu.Unlock()
	ent := is.diffStates[key]
	if ent == nil || ent.layout != layout {
		ds := &editor.DiffState{
			Layout:         layout,
			LineSelection:  true,
			OnGutterButton: onGutter,
		}
		ds.SetPatch(fp)
		ent = &cachedDiffEntry{state: ds, rawPatch: formatted, layout: layout}
		is.diffStates[key] = ent
		return ds
	}
	ent.state.OnGutterButton = onGutter
	if ent.rawPatch != formatted {
		ent.state.SetPatch(fp)
		ent.rawPatch = formatted
	}
	return ent.state
}

// CurrentDiffState 返回已缓存的 DiffState（可能为 nil）。
func (is *InspectorState) CurrentDiffState(key string) *editor.DiffState {
	is.cacheMu.Lock()
	defer is.cacheMu.Unlock()
	if ent := is.diffStates[key]; ent != nil {
		return ent.state
	}
	return nil
}

// CodeEditorFor 返回只读代码预览缓存的 editor.State。
func (is *InspectorState) CodeEditorFor(key string, file app.FileContentView) *editor.State {
	is.cacheMu.Lock()
	defer is.cacheMu.Unlock()
	ent := is.codeEditors[key]
	if ent == nil || ent.content != file.Content {
		buf := editor.NewBuffer(file.Content)
		if lang := editor.LanguageFor(file.Path); lang != nil {
			buf.SetLanguage(lang)
		}
		st := &editor.State{
			Buffer:      buf,
			ReadOnly:    true,
			LineNumbers: editor.LineNumbersOn,
			NoFolding:   true,
			Label:       file.Path,
		}
		ent = &cachedEditorEntry{state: st, content: file.Content}
		is.codeEditors[key] = ent
	}
	return ent.state
}

func cloneFileCache(in map[string]app.FileContentView) map[string]app.FileContentView {
	out := make(map[string]app.FileContentView, len(in)+1)
	maps.Copy(out, in)
	return out
}

func cloneDirCache(in map[string][]app.WorkspaceFileEntry) map[string][]app.WorkspaceFileEntry {
	out := make(map[string][]app.WorkspaceFileEntry, len(in)+1)
	maps.Copy(out, in)
	return out
}

func cloneCommitCache(in map[string]app.CommitDetail) map[string]app.CommitDetail {
	out := make(map[string]app.CommitDetail, len(in)+1)
	maps.Copy(out, in)
	return out
}
