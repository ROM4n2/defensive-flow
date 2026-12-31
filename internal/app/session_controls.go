package app

import (
	"context"
	"strings"
	"sync"

	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

const controlsBufferCap = 8

type controlsEventBus struct {
	mu      sync.Mutex
	nextSub uint64
	latest  map[string]workflow.SessionControlsSnapshot
	subs    map[string]map[uint64]chan workflow.SessionControlsSnapshot
}

func newControlsEventBus() *controlsEventBus {
	return &controlsEventBus{
		latest: make(map[string]workflow.SessionControlsSnapshot),
		subs:   make(map[string]map[uint64]chan workflow.SessionControlsSnapshot),
	}
}

func normalizeLaneID(laneID string) string {
	id := strings.TrimSpace(laneID)
	if id == "" {
		return "main"
	}
	return id
}

func sessionControlsKey(sessionID, laneID string) string {
	sid := strings.TrimSpace(sessionID)
	lane := normalizeLaneID(laneID)
	if lane == "main" {
		return sid
	}
	return tributaryRuntimeKey(sid, lane)
}

func (b *controlsEventBus) publish(key string, snap workflow.SessionControlsSnapshot) {
	if b == nil || strings.TrimSpace(key) == "" {
		return
	}
	cp := workflow.CloneSessionControls(snap)
	b.mu.Lock()
	b.latest[key] = cp
	m := b.subs[key]
	targets := make([]chan workflow.SessionControlsSnapshot, 0, len(m))
	for _, ch := range m {
		targets = append(targets, ch)
	}
	b.mu.Unlock()

	for _, ch := range targets {
		item := workflow.CloneSessionControls(cp)
		select {
		case ch <- item:
		default:
			select {
			case <-ch:
			default:
			}
			select {
			case ch <- item:
			default:
			}
		}
	}
}

func (b *controlsEventBus) get(key string) (workflow.SessionControlsSnapshot, bool) {
	if b == nil || strings.TrimSpace(key) == "" {
		return workflow.SessionControlsSnapshot{}, false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	snap, ok := b.latest[key]
	if !ok {
		return workflow.SessionControlsSnapshot{}, false
	}
	return workflow.CloneSessionControls(snap), true
}

func (s *Service) controlsCallback(sessionID, laneID string) func(workflow.SessionControlsSnapshot) {
	if s == nil || s.controlsBus == nil {
		return nil
	}
	sid := strings.TrimSpace(sessionID)
	lane := normalizeLaneID(laneID)
	key := sessionControlsKey(sid, lane)
	return func(snap workflow.SessionControlsSnapshot) {
		snap.SessionKey = key
		snap.LaneID = lane
		s.controlsBus.publish(key, snap)
	}
}

func (s *Service) buildControlsTurnRequest(sessionID, laneID, profileOverride string) (executor.SessionTurnRequest, string, string, error) {
	sid := strings.TrimSpace(sessionID)
	lane := normalizeLaneID(laneID)
	sessionDir, err := s.sessionDirPath(sid)
	if err != nil {
		return executor.SessionTurnRequest{}, "", "", err
	}
	rec, err := loadSessionRecord(sessionDir)
	if err != nil {
		return executor.SessionTurnRequest{}, "", "", err
	}

	if lane == "main" {
		profileID := rec.ProfileID
		if ov := strings.TrimSpace(profileOverride); ov != "" {
			profileID = ov
		}
		if profileID == "" {
			profileID = s.resolveCoordinatorProfileID("")
		}
		prof, pErr := s.validateRoleProfile(profileID, workflow.RolePlanner)
		if pErr != nil {
			return executor.SessionTurnRequest{}, "", "", pErr
		}
		var mcpServers []executor.MCPServerEndpoint
		if prof.Protocol == executor.ProtocolACP || prof.Driver == "acp" {
			if s.coordinatorMCPEnabled() {
				if ep, mErr := s.ensureCoordinatorMCP(rec.ID); mErr == nil {
					mcpServers = append(mcpServers, ep.endpoint())
				}
			}
			mcpServers = append(mcpServers, s.resolveSessionExternalMCPs(rec.Repo)...)
		}
		resumeID := rec.ProviderSessionID
		if rec.ProfileID != "" && rec.ProfileID != profileID {
			resumeID = ""
		}
		return executor.SessionTurnRequest{
			SessionKey: rec.ID,
			Role:       workflow.RolePlanner,
			Profile:    prof,
			WorkDir:    rec.Repo,
			Permission: s.mainRiverPermission(),
			ResumeID:   resumeID,
			MCPServers: mcpServers,
		}, rec.ID, lane, nil
	}

	tribDir, err := s.tributaryDirPath(rec.ID, lane)
	if err != nil {
		return executor.SessionTurnRequest{}, "", "", err
	}
	trib, err := loadTributaryRecord(tribDir)
	if err != nil {
		return executor.SessionTurnRequest{}, "", "", err
	}
	profileID := trib.WorkerProfile
	if ov := strings.TrimSpace(profileOverride); ov != "" {
		profileID = ov
	}
	prof, err := s.validateRoleProfile(profileID, workflow.RoleBuilder)
	if err != nil {
		return executor.SessionTurnRequest{}, "", "", err
	}
	workDir := strings.TrimSpace(trib.WorktreePath)
	if workDir == "" {
		workDir = rec.Repo
	}
	guardCfg, allowedScope, gErr := s.resolveTributaryGuard(context.Background(), rec.ID, trib.ID, tribDir, trib.CurrentAttemptID)
	if gErr != nil {
		return executor.SessionTurnRequest{}, "", "", gErr
	}
	key := tributaryRuntimeKey(rec.ID, trib.ID)
	return executor.SessionTurnRequest{
		SessionKey:   key,
		TributaryID:  trib.ID,
		AttemptID:    trib.CurrentAttemptID,
		Role:         workflow.RoleBuilder,
		Profile:      prof,
		WorkDir:      workDir,
		Permission:   executor.PermWorktreeWrite,
		AllowedScope: allowedScope,
		Guard:        guardCfg,
	}, key, lane, nil
}

// WarmSessionControls 在打开 ACP 会话或切换泳道/Profile 时后台静默建立长连接（不发 prompt）并缓存能力快照。
func (s *Service) WarmSessionControls(ctx context.Context, sessionID, laneID, profileOverride string) (workflow.SessionControlsSnapshot, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	req, key, lane, err := s.buildControlsTurnRequest(sessionID, laneID, profileOverride)
	if err != nil {
		return workflow.SessionControlsSnapshot{}, err
	}
	rt, ok := s.sessions.(executor.SessionControlsRuntime)
	if !ok {
		snap := workflow.SessionControlsSnapshot{
			SessionKey: key,
			LaneID:     lane,
			ProfileID:  req.Profile.ID,
			Connected:  false,
			UpdatedAt:  s.now(),
		}
		s.controlsBus.publish(key, snap)
		return snap, nil
	}
	cb := s.controlsCallback(sessionID, lane)
	req.OnControls = cb
	snap, err := rt.EnsureSession(ctx, req, cb)
	if err != nil {
		return workflow.SessionControlsSnapshot{}, appErr("executor", "连接会话原生控制失败", err.Error(), "", true)
	}
	snap.SessionKey = key
	snap.LaneID = lane
	s.controlsBus.publish(key, snap)
	return workflow.CloneSessionControls(snap), nil
}

// GetSessionControls 返回指定会话/泳道最近缓存的原生控制能力快照。
func (s *Service) GetSessionControls(sessionID, laneID string) workflow.SessionControlsSnapshot {
	lane := normalizeLaneID(laneID)
	key := sessionControlsKey(sessionID, lane)
	if snap, ok := s.controlsBus.get(key); ok {
		return snap
	}
	if rt, ok := s.sessions.(executor.SessionControlsRuntime); ok {
		if snap, exists := rt.SessionControls(key); exists {
			snap.SessionKey = key
			snap.LaneID = lane
			return snap
		}
	}
	return workflow.SessionControlsSnapshot{SessionKey: key, LaneID: lane}
}

// SetSessionConfigOption 在当前会话/泳道动态切换配置项（如 model / thought_level / mode）。
func (s *Service) SetSessionConfigOption(ctx context.Context, sessionID, laneID, configID, value string) (workflow.SessionControlsSnapshot, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	lane := normalizeLaneID(laneID)
	key := sessionControlsKey(sessionID, lane)
	rt, ok := s.sessions.(executor.SessionControlsRuntime)
	if !ok {
		return s.GetSessionControls(sessionID, lane), appErr("executor", "当前运行时不支持动态配置切换", "", "", false)
	}
	if _, connected := rt.SessionControls(key); !connected {
		if _, err := s.WarmSessionControls(ctx, sessionID, lane, ""); err != nil {
			return s.GetSessionControls(sessionID, lane), err
		}
	}
	snap, err := rt.SetSessionConfigOption(ctx, key, configID, value)
	if err != nil {
		return s.GetSessionControls(sessionID, lane), appErr("executor", "切换会话配置失败", err.Error(), "", true)
	}
	snap.SessionKey = key
	snap.LaneID = lane
	s.controlsBus.publish(key, snap)
	return workflow.CloneSessionControls(snap), nil
}

// SetSessionMode 在当前会话/泳道动态切换会话模式（优先走 configOption，否则回退 legacy set_mode）。
func (s *Service) SetSessionMode(ctx context.Context, sessionID, laneID, modeID string) (workflow.SessionControlsSnapshot, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	lane := normalizeLaneID(laneID)
	key := sessionControlsKey(sessionID, lane)
	rt, ok := s.sessions.(executor.SessionControlsRuntime)
	if !ok {
		return s.GetSessionControls(sessionID, lane), appErr("executor", "当前运行时不支持模式切换", "", "", false)
	}
	if _, connected := rt.SessionControls(key); !connected {
		if _, err := s.WarmSessionControls(ctx, sessionID, lane, ""); err != nil {
			return s.GetSessionControls(sessionID, lane), err
		}
	}
	snap, err := rt.SetSessionMode(ctx, key, modeID)
	if err != nil {
		return s.GetSessionControls(sessionID, lane), appErr("executor", "切换会话模式失败", err.Error(), "", true)
	}
	snap.SessionKey = key
	snap.LaneID = lane
	s.controlsBus.publish(key, snap)
	return workflow.CloneSessionControls(snap), nil
}

// SubscribeSessionControls 订阅指定会话/泳道的原生控制快照更新。
func (s *Service) SubscribeSessionControls(sessionID, laneID string) (<-chan workflow.SessionControlsSnapshot, func()) {
	ch := make(chan workflow.SessionControlsSnapshot, controlsBufferCap)
	if s == nil || s.controlsBus == nil || !validSessionID(strings.TrimSpace(sessionID)) {
		close(ch)
		return ch, func() {}
	}
	key := sessionControlsKey(sessionID, laneID)
	s.controlsBus.mu.Lock()
	s.controlsBus.nextSub++
	subID := s.controlsBus.nextSub
	if s.controlsBus.subs[key] == nil {
		s.controlsBus.subs[key] = make(map[uint64]chan workflow.SessionControlsSnapshot)
	}
	s.controlsBus.subs[key][subID] = ch
	s.controlsBus.mu.Unlock()

	var once sync.Once
	return ch, func() {
		once.Do(func() {
			s.controlsBus.mu.Lock()
			if m := s.controlsBus.subs[key]; m != nil {
				delete(m, subID)
				if len(m) == 0 {
					delete(s.controlsBus.subs, key)
				}
			}
			s.controlsBus.mu.Unlock()
		})
	}
}
