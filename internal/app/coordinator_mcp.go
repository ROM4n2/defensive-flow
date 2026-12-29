package app

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/workspace"
)

const coordinatorMCPServerName = "dfs-flow"

type dispatchTributaryInput struct {
	Title         string `json:"title" jsonschema:"简短支流标题（建议 4-24 字）"`
	Brief         string `json:"brief" jsonschema:"完整、自包含、可直接执行的任务说明"`
	WorkerProfile string `json:"worker_profile,omitempty" jsonschema:"可选指定 Worker Profile ID"`
}

type dispatchTributaryOutput struct {
	OK           bool   `json:"ok"`
	ProposalID   string `json:"proposal_id"`
	Title        string `json:"title"`
	DispatchMode string `json:"dispatch_mode"`
}

type listTributariesInput struct{}

type listTributariesOutput struct {
	Tributaries []TributarySummary `json:"tributaries"`
}

// coordinatorMCPEndpoint 是基于官方 modelcontextprotocol/go-sdk 的每会话临时 Streamable HTTP MCP 端点。
// 仅监听 127.0.0.1:0 且强制 Bearer Token 鉴权，零磁盘写入，会话关闭即销毁。
type coordinatorMCPEndpoint struct {
	sessionID string
	url       string
	token     string
	listener  net.Listener
	server    *http.Server

	mu        sync.Mutex
	proposals []BranchProposal
	seenKeys  map[string]bool
}

func boolPtr(v bool) *bool { return &v }

func newBearerToken() string {
	var b [32]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func proposalDedupeKey(title, brief string) string {
	norm := func(s string) string {
		return strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(s)), " "))
	}
	return norm(title) + "\n" + norm(brief)
}

func (e *coordinatorMCPEndpoint) endpoint() executor.MCPServerEndpoint {
	return executor.MCPServerEndpoint{
		Name: coordinatorMCPServerName,
		URL:  e.url,
		Headers: map[string]string{
			"Authorization": "Bearer " + e.token,
		},
	}
}

func (e *coordinatorMCPEndpoint) beginTurn() {
	e.mu.Lock()
	e.proposals = nil
	e.seenKeys = make(map[string]bool)
	e.mu.Unlock()
}

func (e *coordinatorMCPEndpoint) addProposal(p BranchProposal) bool {
	key := proposalDedupeKey(p.Title, p.Brief)
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.seenKeys == nil {
		e.seenKeys = make(map[string]bool)
	}
	if e.seenKeys[key] {
		return false
	}
	e.seenKeys[key] = true
	e.proposals = append(e.proposals, p)
	return true
}

func (e *coordinatorMCPEndpoint) drainProposals() []BranchProposal {
	e.mu.Lock()
	out := slices.Clone(e.proposals)
	e.proposals = nil
	e.seenKeys = make(map[string]bool)
	e.mu.Unlock()
	return out
}

func (e *coordinatorMCPEndpoint) close(ctx context.Context) error {
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	return e.server.Shutdown(shutdownCtx)
}

func bearerAuthMiddleware(expectedToken string, next http.Handler) http.Handler {
	want := []byte("Bearer " + expectedToken)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got := []byte(r.Header.Get("Authorization"))
		if len(got) != len(want) || subtle.ConstantTimeCompare(got, want) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Service) coordinatorMCPEnabled() bool {
	if s == nil {
		return false
	}
	ws, err := s.GetSettings()
	if err != nil {
		return false
	}
	return ws.CoordinatorMCPEnabled
}

func (s *Service) ensureCoordinatorMCP(sessionID string) (*coordinatorMCPEndpoint, error) {
	key := strings.TrimSpace(sessionID)
	if existing, ok := s.sessionMCPs.Load(key); ok {
		return existing.(*coordinatorMCPEndpoint), nil
	}

	listenFn := s.listenMCP
	if listenFn == nil {
		listenFn = func() (net.Listener, error) {
			return net.Listen("tcp", "127.0.0.1:0")
		}
	}
	ln, err := listenFn()
	if err != nil {
		return nil, fmt.Errorf("listen coordinator mcp: %w", err)
	}
	token := newBearerToken()
	ep := &coordinatorMCPEndpoint{
		sessionID: key,
		url:       "http://" + ln.Addr().String() + "/mcp",
		token:     token,
		listener:  ln,
		seenKeys:  make(map[string]bool),
	}

	mcpSrv := mcp.NewServer(&mcp.Implementation{
		Name:    coordinatorMCPServerName,
		Version: "0.1.0",
	}, nil)

	mcp.AddTool(mcpSrv, &mcp.Tool{
		Name:        "dispatch_tributary",
		Description: "向 dfs-flow 控制面提交一条并行支流派工提案（对当前主工作区完全只读，不修改主工作区任何文件；后续由宿主按用户的 auto/confirm 策略在隔离 Worktree 中执行）。当用户要求拆分并行任务或确认方案时请直接调用。",
		Annotations: &mcp.ToolAnnotations{
			Title:           "派发并行支流",
			ReadOnlyHint:    true,
			DestructiveHint: boolPtr(false),
			OpenWorldHint:   boolPtr(false),
		},
	}, func(_ context.Context, _ *mcp.CallToolRequest, in dispatchTributaryInput) (*mcp.CallToolResult, dispatchTributaryOutput, error) {
		brief := strings.TrimSpace(in.Brief)
		if brief == "" {
			return nil, dispatchTributaryOutput{}, errors.New("brief is required")
		}
		title := strings.TrimSpace(in.Title)
		if title == "" {
			title = clipTitleRunes(brief, 36)
		}
		prop := BranchProposal{
			ID:            newProposalID(),
			Title:         clipTitleRunes(title, 48),
			WorkerProfile: strings.TrimSpace(in.WorkerProfile),
			Brief:         brief,
			Status:        ProposalStatusProposed,
		}
		ep.addProposal(prop)
		mode := BranchDispatchAuto
		if settings, serr := s.GetSettings(); serr == nil && settings.BranchDispatchMode != "" {
			mode = settings.BranchDispatchMode
		}
		out := dispatchTributaryOutput{
			OK:           true,
			ProposalID:   prop.ID,
			Title:        prop.Title,
			DispatchMode: mode,
		}
		return &mcp.CallToolResult{}, out, nil
	})

	mcp.AddTool(mcpSrv, &mcp.Tool{
		Name:        "list_tributaries",
		Description: "只读查询当前主河道会话下所有并行支流的状态、分支与汇流级别摘要。",
		Annotations: &mcp.ToolAnnotations{
			Title:           "查询并行支流",
			ReadOnlyHint:    true,
			DestructiveHint: boolPtr(false),
			OpenWorldHint:   boolPtr(false),
		},
	}, func(_ context.Context, _ *mcp.CallToolRequest, _ listTributariesInput) (*mcp.CallToolResult, listTributariesOutput, error) {
		items := s.listTributarySummaries(ep.sessionID)
		if items == nil {
			items = []TributarySummary{}
		}
		raw, _ := json.Marshal(listTributariesOutput{Tributaries: items})
		return &mcp.CallToolResult{
			Content: []mcp.Content{&mcp.TextContent{Text: string(raw)}},
		}, listTributariesOutput{Tributaries: items}, nil
	})

	handler := mcp.NewStreamableHTTPHandler(func(_ *http.Request) *mcp.Server {
		return mcpSrv
	}, &mcp.StreamableHTTPOptions{
		Stateless:    true,
		JSONResponse: true,
	})

	mux := http.NewServeMux()
	mux.Handle("/mcp", bearerAuthMiddleware(token, handler))
	httpSrv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	ep.server = httpSrv

	go func() {
		_ = httpSrv.Serve(ln)
	}()

	actual, loaded := s.sessionMCPs.LoadOrStore(key, ep)
	if loaded {
		_ = ep.close(context.Background())
		return actual.(*coordinatorMCPEndpoint), nil
	}
	return ep, nil
}

func (s *Service) closeCoordinatorMCP(ctx context.Context, sessionID string) {
	key := strings.TrimSpace(sessionID)
	if v, ok := s.sessionMCPs.LoadAndDelete(key); ok {
		_ = v.(*coordinatorMCPEndpoint).close(ctx)
	}
}

func (s *Service) closeAllCoordinatorMCPs(ctx context.Context) {
	s.sessionMCPs.Range(func(k, v any) bool {
		s.sessionMCPs.Delete(k)
		_ = v.(*coordinatorMCPEndpoint).close(ctx)
		return true
	})
}

func mergeBranchProposals(primary, fallback []BranchProposal) []BranchProposal {
	if len(primary) == 0 && len(fallback) == 0 {
		return nil
	}
	out := make([]BranchProposal, 0, len(primary)+len(fallback))
	seen := make(map[string]bool, len(primary)+len(fallback))
	for _, list := range [][]BranchProposal{primary, fallback} {
		for _, p := range list {
			k := proposalDedupeKey(p.Title, p.Brief)
			if seen[k] {
				continue
			}
			seen[k] = true
			out = append(out, p)
		}
	}
	return out
}

type fileFingerprint struct {
	status  string
	size    int64
	modUnix int64
}

func snapshotWorkingTree(ctx context.Context, ws workspace.Manager, repo string) map[string]fileFingerprint {
	files, err := ws.ReadWorkingTreeStatus(ctx, repo)
	if err != nil {
		return nil
	}
	snap := make(map[string]fileFingerprint, len(files))
	for _, f := range files {
		fp := fileFingerprint{status: f.Status}
		if f.Status != "D" {
			if info, serr := os.Stat(filepath.Join(repo, filepath.FromSlash(f.Path))); serr == nil {
				fp.size = info.Size()
				fp.modUnix = info.ModTime().UnixNano()
			}
		}
		snap[f.Path] = fp
	}
	return snap
}

func diffWorkingTreeSnapshots(before, after map[string]fileFingerprint) []string {
	if len(after) == 0 && len(before) == 0 {
		return nil
	}
	var changed []string
	for p, afp := range after {
		bfp, existed := before[p]
		if !existed || bfp != afp {
			changed = append(changed, p)
		}
	}
	slices.Sort(changed)
	return changed
}
