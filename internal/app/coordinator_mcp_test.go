package app

import (
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ROM4n2/defensive-flow/internal/executor"
)

type memAddr string

func (a memAddr) Network() string { return "tcp" }
func (a memAddr) String() string  { return string(a) }

// memListener 基于 net.Pipe 的进程内监听器，避免单测绑定 OS 端口触发防火墙弹窗。
type memListener struct {
	addr   memAddr
	conns  chan net.Conn
	done   chan struct{}
	once   sync.Once
}

func newMemListener() *memListener {
	return &memListener{
		addr:  memAddr("127.0.0.1:0"),
		conns: make(chan net.Conn),
		done:  make(chan struct{}),
	}
}

func (l *memListener) Accept() (net.Conn, error) {
	select {
	case <-l.done:
		return nil, net.ErrClosed
	default:
	}
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}

func (l *memListener) Close() error {
	l.once.Do(func() { close(l.done) })
	return nil
}

func (l *memListener) Addr() net.Addr { return l.addr }

func (l *memListener) dial(ctx context.Context, _, _ string) (net.Conn, error) {
	select {
	case <-l.done:
		return nil, net.ErrClosed
	default:
	}
	server, client := net.Pipe()
	select {
	case l.conns <- server:
		return client, nil
	case <-l.done:
		_ = server.Close()
		_ = client.Close()
		return nil, net.ErrClosed
	case <-ctx.Done():
		_ = server.Close()
		_ = client.Close()
		return nil, ctx.Err()
	}
}

type bearerRoundTripper struct {
	token string
	base  http.RoundTripper
}

func (b bearerRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	clone.Header.Set("Authorization", "Bearer "+b.token)
	base := b.base
	if base == nil {
		base = http.DefaultTransport
	}
	return base.RoundTrip(clone)
}

func TestCoordinatorMCPEndpointAuthToolsAndShutdown(t *testing.T) {
	runParallel(t)
	repo, _, _ := makeRepoFixture(t)
	rt := newFakeSessionRuntime(func(_ context.Context, _ executor.SessionTurnRequest) (executor.InvokeResult, error) {
		return executor.InvokeResult{Text: "ok"}, nil
	})
	svc, _ := newSessionTestService(t, rt)
	memLn := newMemListener()
	svc.listenMCP = func() (net.Listener, error) { return memLn, nil }
	httpTransport := &http.Transport{
		DialContext:       memLn.dial,
		DisableKeepAlives: true,
	}
	t.Cleanup(httpTransport.CloseIdleConnections)
	httpClient := &http.Client{Transport: httpTransport}

	created, err := svc.CreateSession(t.Context(), CreateSessionRequest{Repo: repo, ProfileID: "opencode-acp"})
	if err != nil {
		t.Fatalf("CreateSession failed: %v", err)
	}

	ep, err := svc.ensureCoordinatorMCP(created.Session.ID)
	if err != nil {
		t.Fatalf("ensureCoordinatorMCP failed: %v", err)
	}
	t.Cleanup(func() { svc.closeAllCoordinatorMCPs(context.Background()) })

	// 1. 缺少或错误 Bearer Token 必须返回 401。
	reqNoAuth, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, ep.url, strings.NewReader(`{}`))
	respNoAuth, err := httpClient.Do(reqNoAuth)
	if err != nil {
		t.Fatalf("request without auth failed: %v", err)
	}
	_ = respNoAuth.Body.Close()
	if respNoAuth.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without bearer token, got %d", respNoAuth.StatusCode)
	}

	// 2. 通过官方 MCP Client 连接临时 Streamable HTTP 端点并调用工具。
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0.1.0"}, nil)
	session, err := client.Connect(t.Context(), &mcp.StreamableClientTransport{
		Endpoint: ep.url,
		HTTPClient: &http.Client{
			Transport: bearerRoundTripper{token: ep.token, base: httpTransport},
		},
	}, nil)
	if err != nil {
		t.Fatalf("mcp client connect failed: %v", err)
	}
	defer func() { _ = session.Close() }()

	toolsResp, err := session.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatalf("ListTools failed: %v", err)
	}
	if len(toolsResp.Tools) != 2 {
		t.Fatalf("expected 2 MCP tools, got %d", len(toolsResp.Tools))
	}

	// 空 brief 返回错误。
	badRes, err := session.CallTool(t.Context(), &mcp.CallToolParams{
		Name:      "dispatch_tributary",
		Arguments: map[string]any{"title": "empty", "brief": "  "},
	})
	if err == nil && (badRes == nil || !badRes.IsError) {
		t.Fatalf("expected error for empty brief, got res=%+v err=%v", badRes, err)
	}

	// 合法派工写入提案队列，且重复内容自动去重。
	for range 2 {
		callRes, cErr := session.CallTool(t.Context(), &mcp.CallToolParams{
			Name: "dispatch_tributary",
			Arguments: map[string]any{
				"title":          "补齐单测",
				"brief":          "为 storage/file.go 增加表驱动测试",
				"worker_profile": "codex-cli",
			},
		})
		if cErr != nil || callRes.IsError {
			t.Fatalf("dispatch_tributary failed: res=%+v err=%v", callRes, cErr)
		}
	}

	listRes, err := session.CallTool(t.Context(), &mcp.CallToolParams{
		Name:      "list_tributaries",
		Arguments: map[string]any{},
	})
	if err != nil || listRes.IsError {
		t.Fatalf("list_tributaries failed: res=%+v err=%v", listRes, err)
	}

	proposals := ep.drainProposals()
	if len(proposals) != 1 || proposals[0].Title != "补齐单测" || proposals[0].WorkerProfile != "codex-cli" {
		t.Fatalf("unexpected deduped proposals: %+v", proposals)
	}

	// 3. 关闭后端口不再接受请求。
	svc.closeCoordinatorMCP(t.Context(), created.Session.ID)
	reqAfter, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, ep.url, strings.NewReader(`{}`))
	reqAfter.Header.Set("Authorization", "Bearer "+ep.token)
	if _, err := httpClient.Do(reqAfter); err == nil {
		t.Fatal("expected connection error after MCP server shutdown")
	}
}

func TestSendSessionMessagePassesMCPAndDetectsUnexpectedDirtyFiles(t *testing.T) {
	runParallel(t)
	repo, _, _ := makeRepoFixture(t)
	rt := newFakeSessionRuntime(func(_ context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
		if len(req.MCPServers) != 0 {
			t.Fatalf("expected 0 MCP servers by default (no listener/firewall), got %+v", req.MCPServers)
		}
		// 模拟越界写盘：直接改动主仓库文件。
		if err := os.WriteFile(filepath.Join(repo, "unexpected.txt"), []byte("oops\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		return executor.InvokeResult{Text: "done"}, nil
	})
	svc, _ := newSessionTestService(t, rt)
	t.Cleanup(func() { svc.CloseSessions(context.Background()) })

	created, err := svc.CreateSession(t.Context(), CreateSessionRequest{Repo: repo, ProfileID: "opencode-acp"})
	if err != nil {
		t.Fatalf("CreateSession failed: %v", err)
	}
	res, err := svc.SendSessionMessage(t.Context(), SendSessionMessageRequest{
		SessionID: created.Session.ID,
		Message:   "帮我看看仓库",
	})
	if err != nil {
		t.Fatalf("SendSessionMessage failed: %v", err)
	}
	if len(res.Message.UnexpectedDirtyFiles) != 1 || res.Message.UnexpectedDirtyFiles[0] != "unexpected.txt" {
		t.Fatalf("expected unexpected.txt flagged, got %+v", res.Message.UnexpectedDirtyFiles)
	}
}

func TestSendSessionMessageAttachesMCPWhenOptedIn(t *testing.T) {
	runParallel(t)
	repo, _, _ := makeRepoFixture(t)
	rt := newFakeSessionRuntime(func(_ context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
		if len(req.MCPServers) != 1 || !strings.HasPrefix(req.MCPServers[0].URL, "http://127.0.0.1:") {
			t.Fatalf("expected 1 loopback MCP server when opted in, got %+v", req.MCPServers)
		}
		return executor.InvokeResult{Text: "done"}, nil
	})
	svc, _ := newSessionTestService(t, rt)
	svc.listenMCP = func() (net.Listener, error) { return newMemListener(), nil }
	t.Cleanup(func() { svc.CloseSessions(context.Background()) })

	enabled := true
	if _, err := svc.UpdateSettings(UpdateSettingsRequest{CoordinatorMCPEnabled: &enabled}); err != nil {
		t.Fatalf("UpdateSettings failed: %v", err)
	}
	created, err := svc.CreateSession(t.Context(), CreateSessionRequest{Repo: repo, ProfileID: "opencode-acp"})
	if err != nil {
		t.Fatalf("CreateSession failed: %v", err)
	}
	if _, err := svc.SendSessionMessage(t.Context(), SendSessionMessageRequest{
		SessionID: created.Session.ID,
		Message:   "帮我看看仓库",
	}); err != nil {
		t.Fatalf("SendSessionMessage failed: %v", err)
	}
}

func TestMergeBranchProposalsDeduplicates(t *testing.T) {
	runParallel(t)
	p1 := []BranchProposal{{ID: "1", Title: "补齐单测", Brief: "add unit tests"}}
	p2 := []BranchProposal{
		{ID: "2", Title: "补齐单测", Brief: "add  unit  tests"},
		{ID: "3", Title: "语言检测", Brief: "implement detectLanguage"},
	}
	merged := mergeBranchProposals(p1, p2)
	if len(merged) != 2 || merged[0].ID != "1" || merged[1].ID != "3" {
		t.Fatalf("unexpected merged proposals: %+v", merged)
	}
}
