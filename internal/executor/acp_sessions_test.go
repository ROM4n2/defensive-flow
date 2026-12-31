package executor

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	acp "github.com/coder/acp-go-sdk"

	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

type fakeACPSessionServer struct {
	listSupported bool
	forkSupported bool
	sessions      []acp.SessionInfo
	forkedID      string
	pageCalls     int
}

func (f *fakeACPSessionServer) handleLine(line string, w io.Writer) {
	var msg struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Params json.RawMessage `json:"params"`
	}
	if json.Unmarshal([]byte(line), &msg) != nil || msg.Method == "" {
		return
	}
	reply := func(res any) {
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": res})
		_, _ = io.WriteString(w, string(b)+"\n")
	}
	switch msg.Method {
	case "initialize":
		sessCaps := map[string]any{}
		if f.listSupported {
			sessCaps["list"] = map[string]any{}
		}
		if f.forkSupported {
			sessCaps["fork"] = map[string]any{}
		}
		reply(map[string]any{
			"protocolVersion": acp.ProtocolVersionNumber,
			"agentCapabilities": map[string]any{
				"sessionCapabilities": sessCaps,
			},
			"agentInfo": map[string]any{"name": "fake-acp", "version": "1.0.0"},
		})
	case "session/new":
		reply(map[string]any{"sessionId": "sess-live-1"})
	case "session/list":
		f.pageCalls++
		if f.pageCalls == 1 && len(f.sessions) > 1 {
			next := "p2"
			reply(map[string]any{
				"sessions":   f.sessions[:1],
				"nextCursor": next,
			})
			return
		}
		var slice []acp.SessionInfo
		if len(f.sessions) > 1 {
			slice = f.sessions[1:]
		} else {
			slice = f.sessions
		}
		reply(map[string]any{"sessions": slice})
	case "session/fork":
		reply(map[string]any{"sessionId": f.forkedID})
	case "session/close":
		reply(map[string]any{})
	}
}

func TestACPSessionHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_ACP_SESSION_HELPER") != "1" {
		return
	}
	title1 := "First remote"
	title2 := "Second remote"
	upd := "2026-12-31T10:00:00Z"
	srv := &fakeACPSessionServer{
		listSupported: os.Getenv("ACP_CAP_LIST") == "1",
		forkSupported: os.Getenv("ACP_CAP_FORK") == "1",
		sessions: []acp.SessionInfo{
			{SessionId: "rem-1", Cwd: os.Getenv("ACP_CWD"), Title: &title1, UpdatedAt: &upd},
			{SessionId: "rem-2", Cwd: os.Getenv("ACP_CWD"), Title: &title2},
		},
		forkedID: "forked-99",
	}
	buf := make([]byte, 0, 4096)
	tmp := make([]byte, 4096)
	for {
		n, err := os.Stdin.Read(tmp)
		if n > 0 {
			buf = append(buf, tmp[:n]...)
			for {
				idx := strings.IndexByte(string(buf), '\n')
				if idx < 0 {
					break
				}
				line := string(buf[:idx])
				buf = buf[idx+1:]
				srv.handleLine(line, os.Stdout)
			}
		}
		if err != nil {
			break
		}
	}
	os.Exit(0)
}

type testHelperStarter struct {
	extraEnv []string
}

func (s testHelperStarter) Start(ctx context.Context, spec proc.Spec) (proc.Process, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	next := spec
	next.Path = exe
	next.Args = []string{"-test.run=TestACPSessionHelperProcess"}
	next.Env = append(append([]string{}, spec.Env...), "GO_WANT_ACP_SESSION_HELPER=1")
	next.Env = append(next.Env, s.extraEnv...)
	return proc.NewOSStarter().Start(ctx, next)
}

func TestListACPSessionsPaginationAndUnsupported(t *testing.T) {
	dir := t.TempDir()
	// Verify helper executable resolves cleanly via PATH lookup substitute.
	prof := AgentProfile{
		ID:       "fake-acp",
		Protocol: ProtocolACP,
		Driver:   "acp",
		Command:  execPathForSelf(t),
		Roles:    []workflow.Role{workflow.RolePlanner},
	}

	pool := NewSessionPool(proc.NewOSRunner(), testHelperStarter{extraEnv: []string{"ACP_CAP_LIST=1", "ACP_CWD=" + dir}})
	defer pool.CloseAll(context.Background())

	list, err := pool.ListACPSessions(context.Background(), prof, dir)
	if err != nil {
		t.Fatalf("ListACPSessions failed: %v", err)
	}
	if len(list) != 2 || list[0].SessionID != "rem-1" || list[0].Title != "First remote" || list[1].SessionID != "rem-2" {
		t.Fatalf("unexpected sessions: %+v", list)
	}

	poolNoList := NewSessionPool(proc.NewOSRunner(), testHelperStarter{extraEnv: []string{"ACP_CAP_LIST=0"}})
	defer poolNoList.CloseAll(context.Background())
	_, err = poolNoList.ListACPSessions(context.Background(), prof, dir)
	if !errors.Is(err, ErrACPListUnsupported) {
		t.Fatalf("expected ErrACPListUnsupported, got %v", err)
	}
}

func TestForkACPSessionColdAndUnsupported(t *testing.T) {
	dir := t.TempDir()
	prof := AgentProfile{
		ID:       "fake-acp",
		Protocol: ProtocolACP,
		Driver:   "acp",
		Command:  execPathForSelf(t),
		Roles:    []workflow.Role{workflow.RolePlanner},
	}
	pool := NewSessionPool(proc.NewOSRunner(), testHelperStarter{extraEnv: []string{"ACP_CAP_FORK=1"}})
	defer pool.CloseAll(context.Background())

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	forked, err := pool.ForkACPSession(ctx, "src-key", SessionTurnRequest{
		SessionKey: "src-key",
		Role:       workflow.RolePlanner,
		Profile:    prof,
		WorkDir:    dir,
		ResumeID:   "rem-1",
	})
	if err != nil {
		t.Fatalf("ForkACPSession failed: %v", err)
	}
	if forked != "forked-99" {
		t.Fatalf("expected forked-99, got %q", forked)
	}

	poolNoFork := NewSessionPool(proc.NewOSRunner(), testHelperStarter{extraEnv: []string{"ACP_CAP_FORK=0"}})
	defer poolNoFork.CloseAll(context.Background())
	_, err = poolNoFork.ForkACPSession(ctx, "src-key", SessionTurnRequest{
		SessionKey: "src-key",
		Role:       workflow.RolePlanner,
		Profile:    prof,
		WorkDir:    dir,
		ResumeID:   "rem-1",
	})
	if !errors.Is(err, ErrACPForkUnsupported) {
		t.Fatalf("expected ErrACPForkUnsupported, got %v", err)
	}
}

func execPathForSelf(t *testing.T) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := exec.LookPath(exe); err != nil {
		t.Fatalf("self exe not executable: %v", err)
	}
	return exe
}
