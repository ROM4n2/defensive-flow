package app

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/speech"
	"github.com/ROM4n2/defensive-flow/internal/verifier"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/ROM4n2/defensive-flow/internal/workspace"
)

// Service 封装河道工作台全部读写用例，CLI 与桌面端共同调用。
type Service struct {
	workspaces     workspace.Manager
	profiles       *executor.ProfileRegistry
	invoker        executor.Invoker
	sessions       executor.SessionRuntime
	sessionsDir    string
	sessionLocks          sync.Map
	sessionMCPs           sync.Map
	listenMCP             func() (net.Listener, error)
	verifiers             verifier.Verifier
	acceptanceEval *verifier.SuiteEvaluator
	proc             proc.Runner
	starter          proc.Starter
	ptyStarter       proc.PTYStarter
	interactiveTerms *interactiveTerminalManager
	indexStore       RunIndexStore
	agentStore     AgentConfigStore
	diagLog        DiagLogStore
	terminal       TerminalPort
	detectors      []RepoDetector
	extensions     *WorkbenchExtensionRegistry
	hooks                 []LifecycleHook
	stateBus              *stateEventBus
	controlsBus           *controlsEventBus
	permHub               *permissionApprovalHub
	now                   func() time.Time
	diffTimeout           time.Duration
	handoffSaveCheckpoint func(tribDir string, cp workflow.AttemptCheckpoint) error
	handoffSaveLedger     func(tribDir string, ledger workflow.HandoffLedger) error
	handoffSaveTributary  func(tribDir string, rec TributaryRecord) error
	beforeRoleHandoffLock func()
	speechRecorder        speech.Recorder
	speechTranscribers    *speech.Registry
	speechModels          *speech.ModelManager
	speechMu              sync.Mutex
	activeRec             *activeVoiceRecording
	dfsLookPath           func(string) (string, error)
	guardPlatform         string
	quotaCache            *localQuotaCache
}

// NewService 使用默认生产适配器创建共享应用服务。
func NewService() *Service {
	return NewServiceWithDeps(Dependencies{})
}

// NewServiceWithDeps 使用显式注入的 Ports 创建应用服务，未提供的字段回退为默认生产实现。
func NewServiceWithDeps(deps Dependencies) *Service {
	runner := deps.Proc
	if runner == nil {
		runner = proc.NewOSRunner()
	}
	starter := deps.Starter
	if starter == nil {
		starter = proc.NewOSStarter()
	}
	ptyStarter := deps.PTYStarter
	if ptyStarter == nil {
		ptyStarter = proc.NewOSPTYStarter()
	}
	ws := deps.Workspaces
	if ws == nil {
		ws = workspace.NewGitManager(runner)
	}
	profiles := deps.Profiles
	if profiles == nil {
		profiles = executor.DefaultProfileRegistry()
	}
	inv := deps.Invoker
	if inv == nil {
		inv = executor.NewRoleRouter(runner, starter)
	}
	sessRT := deps.Sessions
	if sessRT == nil {
		sessRT = executor.NewSessionPool(runner, starter)
	}
	ver := deps.Verifiers
	if ver == nil {
		ver = verifier.NewRouter(runner)
	}
	accEval := deps.AcceptanceEvaluator
	if accEval == nil {
		accEval = verifier.NewSuiteEvaluator(runner)
	}
	idxStore := deps.IndexStore
	if idxStore == nil {
		idxStore = NewFileRunIndexStore("")
	}
	agentStore := deps.AgentStore
	if agentStore == nil {
		agentStore = NewFileAgentConfigStore("")
	}
	diagLog := deps.DiagLog
	if diagLog == nil {
		diagLog = NewFileDiagLogStore("")
	}
	terminal := deps.Terminal
	if terminal == nil {
		terminal = NewExternalTerminal(nil)
	}
	detectors := deps.RepoDetectors
	if len(detectors) == 0 {
		detectors = DefaultRepoDetectors()
	}
	extensions := deps.Extensions
	if extensions == nil {
		extensions = DefaultWorkbenchExtensionRegistry()
	}
	modelsDir := filepath.Join(os.TempDir(), "dfs-flow-speech-models")
	if p := strings.TrimSpace(idxStore.Path()); p != "" {
		modelsDir = filepath.Join(filepath.Dir(p), "speech-models")
	}
	speechModels := speech.NewModelManager(modelsDir)
	if deps.SpeechRecorder == nil {
		deps.SpeechRecorder = speech.NewDefaultRecorder()
	}
	if deps.SpeechTranscribers == nil {
		deps.SpeechTranscribers = speech.NewRegistry(
			speech.NewLocalWhisperTranscriber(runner, speechModels),
			speech.NewOpenAICompatTranscriber(nil),
			speech.NewLocalCommandTranscriber(runner),
		)
	}
	svc := &Service{
		workspaces:     ws,
		profiles:       profiles,
		invoker:        inv,
		sessions:       sessRT,
		sessionsDir:    strings.TrimSpace(deps.SessionsDir),
		verifiers:      ver,
		acceptanceEval: accEval,
		proc:             runner,
		starter:          starter,
		ptyStarter:       ptyStarter,
		interactiveTerms: newInteractiveTerminalManager(ptyStarter),
		indexStore:       idxStore,
		agentStore:     agentStore,
		diagLog:        diagLog,
		terminal:       terminal,
		detectors:      detectors,
		extensions:     extensions,
		hooks:          deps.Hooks,
		stateBus:       newStateEventBus(),
		controlsBus:    newControlsEventBus(),
		permHub:        newPermissionApprovalHub(),
		now:                func() time.Time { return time.Now().UTC() },
		diffTimeout:        defaultDiffTimeout,
		speechRecorder:     deps.SpeechRecorder,
		speechTranscribers: deps.SpeechTranscribers,
		speechModels:       speechModels,
		guardPlatform:      deps.GuardPlatform,
		quotaCache:         newLocalQuotaCache(),
	}
	svc.hydrateCustomAgents()
	return svc
}

// ProbeAgents 只读探测已注册 AgentProfile 在本机 PATH 上的可用性。
func (s *Service) ProbeAgents(ctx context.Context) []AgentAvailability {
	return s.profiles.Probe(ctx)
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

func (s *Service) resolveDefaultRoles(override *workflow.RoleBindings) workflow.RoleBindings {
	if override != nil && strings.TrimSpace(override.Planner) != "" && strings.TrimSpace(override.Builder) != "" {
		return *override
	}
	if s.hasExplicitAgentConfig() {
		roles := DefaultRoleBindings()
		if cfg, err := s.agentStore.Load(); err == nil {
			if strings.TrimSpace(cfg.DefaultRoles.Planner) != "" {
				roles.Planner = cfg.DefaultRoles.Planner
			}
			if strings.TrimSpace(cfg.DefaultRoles.Builder) != "" {
				roles.Builder = cfg.DefaultRoles.Builder
			}
			roles.Reviewer = cfg.DefaultRoles.Reviewer
		}
		return roles
	}
	return s.resolveSmartDefaultRoles(nil)
}

func classifyStepErr(ctx context.Context, err error, fallback string) string {
	switch {
	case errors.Is(err, context.Canceled), errors.Is(ctx.Err(), context.Canceled):
		return "cancelled"
	case errors.Is(err, proc.ErrIdle):
		return "idle_timeout"
	case errors.Is(err, proc.ErrCeiling):
		return "ceiling_timeout"
	case errors.Is(err, context.DeadlineExceeded), errors.Is(ctx.Err(), context.DeadlineExceeded):
		return "timeout"
	default:
		return fallback
	}
}
