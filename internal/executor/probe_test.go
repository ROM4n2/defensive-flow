package executor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

type fakeProbeRunner struct {
	mu          sync.Mutex
	calls       int
	inFlight    int32
	maxInFlight int32
	handler     func(ctx context.Context, spec proc.Spec) (proc.Result, error)
}

func (f *fakeProbeRunner) Run(ctx context.Context, spec proc.Spec) (proc.Result, error) {
	f.mu.Lock()
	f.calls++
	f.mu.Unlock()

	cur := atomic.AddInt32(&f.inFlight, 1)
	for {
		prev := atomic.LoadInt32(&f.maxInFlight)
		if cur <= prev || atomic.CompareAndSwapInt32(&f.maxInFlight, prev, cur) {
			break
		}
	}
	defer atomic.AddInt32(&f.inFlight, -1)

	return f.handler(ctx, spec)
}

func (f *fakeProbeRunner) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func writeFakeBinary(t *testing.T, dir, name, content string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(content), 0o700); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestProbeDetailedReadinessStates(t *testing.T) {
	dir := t.TempDir()
	codexBin := writeFakeBinary(t, dir, "codex", "v1")
	claudeBin := writeFakeBinary(t, dir, "claude", "v1")

	cases := []struct {
		name      string
		profile   AgentProfile
		builtin   bool
		handler   func(ctx context.Context, spec proc.Spec) (proc.Result, error)
		cancelCtx bool
		wantState ReadinessState
		wantVer   string
		wantAvail bool
		wantCapV  CapabilityState
		wantProcs int
	}{
		{
			name: "missing_binary",
			profile: AgentProfile{
				ID: "codex-cli", Label: "Codex", Protocol: ProtocolCLI, Driver: "codex",
				Command: filepath.Join(dir, "nonexistent-codex"), Roles: []workflow.Role{workflow.RoleBuilder},
			},
			builtin:   true,
			wantState: ReadinessNotInstalled,
			wantAvail: false,
			wantCapV:  CapabilityUnknown,
			wantProcs: 0,
		},
		{
			name: "valid_codex",
			profile: AgentProfile{
				ID: "codex-cli", Label: "Codex", Protocol: ProtocolCLI, Driver: "codex",
				Command: codexBin, Roles: []workflow.Role{workflow.RoleBuilder},
			},
			builtin: true,
			handler: func(_ context.Context, spec proc.Spec) (proc.Result, error) {
				_, _ = fmt.Fprintln(spec.Stdout, "codex-cli 0.42.0")
				return proc.Result{ExitCode: 0}, nil
			},
			wantState: ReadinessProbedReady,
			wantVer:   "codex-cli 0.42.0",
			wantAvail: true,
			wantCapV:  CapabilitySupported,
			wantProcs: 1,
		},
		{
			name: "valid_claude",
			profile: AgentProfile{
				ID: "claude-cli", Label: "Claude", Protocol: ProtocolCLI, Driver: "claude",
				Command: claudeBin, Roles: []workflow.Role{workflow.RolePlanner},
			},
			builtin: true,
			handler: func(_ context.Context, spec proc.Spec) (proc.Result, error) {
				_, _ = fmt.Fprintln(spec.Stdout, "2.1.346 (Claude Code)")
				return proc.Result{ExitCode: 0}, nil
			},
			wantState: ReadinessProbedReady,
			wantVer:   "2.1.346 (Claude Code)",
			wantAvail: true,
			wantCapV:  CapabilitySupported,
			wantProcs: 1,
		},
		{
			name: "incompatible_output",
			profile: AgentProfile{
				ID: "codex-cli", Label: "Codex", Protocol: ProtocolCLI, Driver: "codex",
				Command: codexBin, Roles: []workflow.Role{workflow.RoleBuilder},
			},
			builtin: true,
			handler: func(_ context.Context, spec proc.Spec) (proc.Result, error) {
				_, _ = fmt.Fprintln(spec.Stdout, "garbled-not-codex 9.9.9")
				return proc.Result{ExitCode: 0}, nil
			},
			wantState: ReadinessIncompatible,
			wantAvail: true,
			wantCapV:  CapabilityUnsupported,
			wantProcs: 1,
		},
		{
			name: "probe_timeout",
			profile: AgentProfile{
				ID: "codex-cli", Label: "Codex", Protocol: ProtocolCLI, Driver: "codex",
				Command: codexBin, Roles: []workflow.Role{workflow.RoleBuilder},
			},
			builtin: true,
			handler: func(_ context.Context, _ proc.Spec) (proc.Result, error) {
				return proc.Result{Fault: proc.FaultCeilingTimeout}, proc.ErrCeiling
			},
			wantState: ReadinessProbeError,
			wantAvail: true,
			wantCapV:  CapabilityUnknown,
			wantProcs: 1,
		},
		{
			name: "probe_cancelled",
			profile: AgentProfile{
				ID: "claude-cli", Label: "Claude", Protocol: ProtocolCLI, Driver: "claude",
				Command: claudeBin, Roles: []workflow.Role{workflow.RolePlanner},
			},
			builtin:   true,
			cancelCtx: true,
			handler: func(_ context.Context, _ proc.Spec) (proc.Result, error) {
				return proc.Result{Fault: proc.FaultCancelled}, context.Canceled
			},
			wantState: ReadinessProbeError,
			wantAvail: true,
			wantCapV:  CapabilityUnknown,
			wantProcs: 0,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reg := NewProfileRegistry(tc.profile)
			if tc.builtin {
				reg.mu.Lock()
				reg.builtins[tc.profile.ID] = true
				reg.mu.Unlock()
			}
			runner := &fakeProbeRunner{handler: tc.handler}
			ctx := t.Context()
			if tc.cancelCtx {
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			}
			res := reg.ProbeDetailed(ctx, ProbeOptions{Runner: runner, Platform: "windows"})
			if len(res) != 1 {
				t.Fatalf("expected 1 result, got %d", len(res))
			}
			got := res[0]
			if got.Available != tc.wantAvail {
				t.Fatalf("Available=%v, want %v", got.Available, tc.wantAvail)
			}
			if got.Diagnostic == nil {
				t.Fatalf("expected non-nil Diagnostic")
			}
			d := got.Diagnostic
			if d.State != tc.wantState {
				t.Fatalf("State=%q, want %q (reason=%q)", d.State, tc.wantState, d.ActionableReason)
			}
			if tc.wantVer != "" && d.Version != tc.wantVer {
				t.Fatalf("Version=%q, want %q", d.Version, tc.wantVer)
			}
			if d.Capabilities.Version != tc.wantCapV {
				t.Fatalf("Capabilities.Version=%q, want %q", d.Capabilities.Version, tc.wantCapV)
			}
			if d.Capabilities.Auth != CapabilityUnknown || d.Capabilities.Resume != CapabilityUnknown || d.Capabilities.EphemeralMCP != CapabilityUnknown {
				t.Fatalf("unverified capabilities must stay unknown: %+v", d.Capabilities)
			}
			if d.Metrics.ProcessCount != tc.wantProcs {
				t.Fatalf("ProcessCount=%d, want %d", d.Metrics.ProcessCount, tc.wantProcs)
			}
			if tc.wantState != ReadinessProbedReady && (strings.TrimSpace(d.ActionableReason) == "" || strings.TrimSpace(d.NextStep) == "") {
				t.Fatalf("non-ready state must include ActionableReason and NextStep: %+v", d)
			}
			// Transient timeout/cancel errors must NOT poison the cache for subsequent healthy probes.
			if tc.name == "probe_timeout" || tc.name == "probe_cancelled" {
				okRunner := &fakeProbeRunner{handler: func(_ context.Context, spec proc.Spec) (proc.Result, error) {
					if tc.profile.Driver == "claude" {
						_, _ = fmt.Fprintln(spec.Stdout, "2.1.346 (Claude Code)")
					} else {
						_, _ = fmt.Fprintln(spec.Stdout, "codex-cli 0.42.0")
					}
					return proc.Result{ExitCode: 0}, nil
				}}
				retry := reg.ProbeDetailed(t.Context(), ProbeOptions{Runner: okRunner, Platform: "windows"})
				if len(retry) != 1 || retry[0].Diagnostic == nil {
					t.Fatalf("%s retry returned invalid result: %+v", tc.name, retry)
				}
				rd := retry[0].Diagnostic
				if rd.State != ReadinessProbedReady || rd.Metrics.CacheHit || rd.Metrics.ProcessCount != 1 {
					t.Fatalf("%s poisoned probe cache: %+v", tc.name, rd)
				}
			}
		})
	}
}

func TestProbeDetailedNeverSpawnsForACPOrCustomProfiles(t *testing.T) {
	dir := t.TempDir()
	bin := writeFakeBinary(t, dir, "agent", "bin")

	reg := NewProfileRegistry(
		AgentProfile{
			ID: "agy-acp", Label: "AGY", Protocol: ProtocolACP, Driver: "acp",
			Command: bin, Args: []string{"acp"}, Roles: []workflow.Role{workflow.RolePlanner},
		},
		AgentProfile{
			ID: "opencode-acp", Label: "OpenCode", Protocol: ProtocolACP, Driver: "acp",
			Command: bin, Args: []string{"acp", "--pure"}, Roles: []workflow.Role{workflow.RoleBuilder},
		},
		AgentProfile{
			ID: "custom-codex", Label: "Custom Codex", Protocol: ProtocolCLI, Driver: "codex",
			Command: bin, Roles: []workflow.Role{workflow.RoleBuilder},
		},
		AgentProfile{
			ID: "custom-tmpl", Label: "Custom Template", Protocol: ProtocolCLI, Driver: "cli-template",
			Command: bin, Roles: []workflow.Role{workflow.RoleReviewer},
		},
	)
	reg.mu.Lock()
	reg.builtins["agy-acp"] = true
	reg.builtins["opencode-acp"] = true
	reg.mu.Unlock()

	runner := &fakeProbeRunner{handler: func(_ context.Context, _ proc.Spec) (proc.Result, error) {
		return proc.Result{}, errors.New("must not spawn subprocess")
	}}

	res := reg.ProbeDetailed(t.Context(), ProbeOptions{Runner: runner, Platform: "windows", ConfigPath: "/tmp/agents.json"})
	if runner.callCount() != 0 {
		t.Fatalf("expected 0 subprocess calls, got %d", runner.callCount())
	}
	byID := make(map[string]AgentAvailability, len(res))
	for _, item := range res {
		byID[item.Profile.ID] = item
	}
	for _, id := range []string{"agy-acp", "opencode-acp", "custom-codex", "custom-tmpl"} {
		d := byID[id].Diagnostic
		if d == nil || d.State != ReadinessFoundUnverified {
			t.Fatalf("%s: expected found_unverified, got %+v", id, d)
		}
		if d.Capabilities.Auth != CapabilityUnknown || d.Capabilities.Resume != CapabilityUnknown || d.Capabilities.EphemeralMCP != CapabilityUnknown {
			t.Fatalf("%s: unverified caps must be unknown: %+v", id, d.Capabilities)
		}
	}
	if byID["agy-acp"].Diagnostic.ConfigSource != AgentConfigSourceBuiltin {
		t.Fatalf("agy-acp expected builtin config source, got %q", byID["agy-acp"].Diagnostic.ConfigSource)
	}
	if byID["agy-acp"].Diagnostic.Capabilities.StrictGuard != CapabilitySupported {
		t.Fatalf("agy-acp on windows expected StrictGuard supported, got %q", byID["agy-acp"].Diagnostic.Capabilities.StrictGuard)
	}
	if byID["custom-codex"].Diagnostic.ConfigSource != AgentConfigSourceFlowManaged || byID["custom-codex"].Diagnostic.ConfigPath != "/tmp/agents.json" {
		t.Fatalf("custom-codex expected flow_managed + config path, got %+v", byID["custom-codex"].Diagnostic)
	}

	// On linux, StrictGuard must be unsupported even for ACP.
	linuxRes := reg.ProbeDetailed(t.Context(), ProbeOptions{Runner: runner, Platform: "linux", ForceRefresh: true})
	for _, item := range linuxRes {
		if item.Profile.ID == "agy-acp" && item.Diagnostic.Capabilities.StrictGuard != CapabilityUnsupported {
			t.Fatalf("agy-acp on linux expected StrictGuard unsupported, got %q", item.Diagnostic.Capabilities.StrictGuard)
		}
	}
}

func TestProbeDetailedCacheFingerprintAndConcurrency(t *testing.T) {
	dir := t.TempDir()
	codexBin := writeFakeBinary(t, dir, "codex", "v1")
	claudeBin := writeFakeBinary(t, dir, "claude", "v1")
	extraBin := writeFakeBinary(t, dir, "codex2", "v1")

	reg := NewProfileRegistry(
		AgentProfile{ID: "codex-cli", Label: "Codex", Protocol: ProtocolCLI, Driver: "codex", Command: codexBin, Roles: []workflow.Role{workflow.RoleBuilder}},
		AgentProfile{ID: "claude-cli", Label: "Claude", Protocol: ProtocolCLI, Driver: "claude", Command: claudeBin, Roles: []workflow.Role{workflow.RolePlanner}},
	)
	reg.mu.Lock()
	reg.builtins["codex-cli"] = true
	reg.builtins["claude-cli"] = true
	reg.mu.Unlock()

	now := time.Date(2026, 12, 27, 1, 0, 0, 0, time.UTC)
	runner := &fakeProbeRunner{handler: func(_ context.Context, spec proc.Spec) (proc.Result, error) {
		time.Sleep(25 * time.Millisecond)
		if strings.Contains(spec.Path, "claude") {
			_, _ = fmt.Fprintln(spec.Stdout, "2.1.346 (Claude Code)")
		} else {
			_, _ = fmt.Fprintln(spec.Stdout, "codex-cli 1.0.0")
		}
		return proc.Result{ExitCode: 0}, nil
	}}

	opts := ProbeOptions{Runner: runner, Concurrency: 2, Now: func() time.Time { return now }}
	first := reg.ProbeDetailed(t.Context(), opts)
	if runner.callCount() != 2 {
		t.Fatalf("expected 2 calls on cold probe, got %d", runner.callCount())
	}
	for _, item := range first {
		if item.Diagnostic.Metrics.CacheHit || item.Diagnostic.Metrics.ProcessCount != 1 {
			t.Fatalf("cold probe metrics unexpected: %+v", item.Diagnostic.Metrics)
		}
	}

	// Second call hits cache.
	second := reg.ProbeDetailed(t.Context(), opts)
	if runner.callCount() != 2 {
		t.Fatalf("expected cache hit (still 2 calls), got %d", runner.callCount())
	}
	for _, item := range second {
		if !item.Diagnostic.Metrics.CacheHit || item.Diagnostic.Metrics.ProcessCount != 0 {
			t.Fatalf("warm probe expected cache hit: %+v", item.Diagnostic.Metrics)
		}
	}

	// Changing file size invalidates fingerprint for codex-cli only.
	if err := os.WriteFile(codexBin, []byte("v2-longer-binary"), 0o700); err != nil {
		t.Fatal(err)
	}
	_ = reg.ProbeDetailed(t.Context(), opts)
	if runner.callCount() != 3 {
		t.Fatalf("expected only codex-cli re-probed after size change (3 calls), got %d", runner.callCount())
	}

	// Changing command path invalidates.
	p, _ := reg.Get("codex-cli")
	p.Command = extraBin
	_ = reg.Upsert(p)
	_ = reg.ProbeDetailed(t.Context(), opts)
	if runner.callCount() != 4 {
		t.Fatalf("expected re-probe after path change (4 calls), got %d", runner.callCount())
	}

	// Changing env keys invalidates.
	p.Env = map[string]string{"NEW_KEY": "val"}
	_ = reg.Upsert(p)
	_ = reg.ProbeDetailed(t.Context(), opts)
	if runner.callCount() != 5 {
		t.Fatalf("expected re-probe after env key change (5 calls), got %d", runner.callCount())
	}

	// ForceRefresh bypasses cache.
	refreshOpts := opts
	refreshOpts.ForceRefresh = true
	_ = reg.ProbeDetailed(t.Context(), refreshOpts)
	if runner.callCount() != 7 {
		t.Fatalf("expected ForceRefresh to re-probe both (7 calls), got %d", runner.callCount())
	}

	// TTL expiration invalidates cache.
	now = now.Add(cliProbeCacheTTL + time.Second)
	_ = reg.ProbeDetailed(t.Context(), opts)
	if runner.callCount() != 9 {
		t.Fatalf("expected TTL expiry to re-probe both (9 calls), got %d", runner.callCount())
	}

	// Verify concurrency cap <= 2 with 4 builtin CLI profiles.
	for i := 0; i < 2; i++ {
		id := fmt.Sprintf("codex-extra-%d", i)
		b := writeFakeBinary(t, dir, id, "v1")
		_ = reg.Upsert(AgentProfile{ID: id, Label: id, Protocol: ProtocolCLI, Driver: "codex", Command: b, Roles: []workflow.Role{workflow.RoleBuilder}})
		reg.mu.Lock()
		reg.builtins[id] = true
		reg.mu.Unlock()
	}
	atomic.StoreInt32(&runner.maxInFlight, 0)
	reg.InvalidateProbeCache()
	capOpts := ProbeOptions{Runner: runner, Concurrency: 8, ForceRefresh: true, Now: func() time.Time { return now }}
	_ = reg.ProbeDetailed(t.Context(), capOpts)
	if got := atomic.LoadInt32(&runner.maxInFlight); got > 2 {
		t.Fatalf("maxInFlight=%d exceeded hard cap of 2", got)
	}
}

func TestProbeDetailedRedactsSecretsAndLeavesExternalConfigUntouched(t *testing.T) {
	dir := t.TempDir()
	codexBin := writeFakeBinary(t, dir, "codex", "v1")
	extCfgPath := filepath.Join(dir, "external-agent.toml")
	origCfg := []byte("model = \"gpt-5\"\napi_key = \"super-secret-external\"\n")
	if err := os.WriteFile(extCfgPath, origCfg, 0o600); err != nil {
		t.Fatal(err)
	}

	const (
		envSecret  = "env-secret-value-123456"
		argSecret  = "arg-secret-token-987654"
		outSecret  = "sk-proj-1234567890abcdef1234"
		hostSecret = "host-secret-token-abcdef"
	)
	t.Setenv("MY_TEST_API_KEY", hostSecret)

	reg := NewProfileRegistry(AgentProfile{
		ID:       "codex-cli",
		Label:    "Codex",
		Protocol: ProtocolCLI,
		Driver:   "codex",
		Command:  codexBin,
		Args:     []string{"--api-key", argSecret},
		Env:      map[string]string{"CUSTOM_TOKEN": envSecret},
		Roles:    []workflow.Role{workflow.RoleBuilder},
	})
	reg.mu.Lock()
	reg.builtins["codex-cli"] = true
	reg.mu.Unlock()

	runner := &fakeProbeRunner{handler: func(_ context.Context, spec proc.Spec) (proc.Result, error) {
		_, _ = fmt.Fprintf(spec.Stderr, "failed env=%s arg=%s host=%s tok=%s --token=inline-tok-99999", envSecret, argSecret, hostSecret, outSecret)
		return proc.Result{ExitCode: 2}, fmt.Errorf("exit 2: %s %s %s", envSecret, argSecret, hostSecret)
	}}

	res := reg.ProbeDetailed(t.Context(), ProbeOptions{Runner: runner})
	d := res[0].Diagnostic
	combined := strings.Join([]string{res[0].Error, d.Version, d.ActionableReason, d.NextStep}, " | ")
	for _, secret := range []string{envSecret, argSecret, outSecret, hostSecret, "inline-tok-99999"} {
		if strings.Contains(combined, secret) {
			t.Fatalf("secret %q leaked in diagnostic: %s", secret, combined)
		}
	}
	if !strings.Contains(combined, proc.RedactedPlaceholder) {
		t.Fatalf("expected %s placeholder in diagnostic: %s", proc.RedactedPlaceholder, combined)
	}

	gotCfg, err := os.ReadFile(extCfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(gotCfg) != string(origCfg) {
		t.Fatalf("external config file was mutated: got %q, want %q", gotCfg, origCfg)
	}
}
