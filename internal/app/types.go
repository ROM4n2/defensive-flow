// Package app 提供 CLI 与桌面端共享的异构多 Agent 河道工作台应用服务、原子持久化与视图模型。
package app

import (
	"fmt"

	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/speech"
	"github.com/ROM4n2/defensive-flow/internal/verifier"
	"github.com/ROM4n2/defensive-flow/internal/workspace"
)

// AppError 表示面向 CLI 与桌面端的统一结构化错误。
type AppError struct {
	Code            string          `json:"code"`
	Message         string          `json:"message"`
	Detail          string          `json:"detail,omitempty"`
	LogPath         string          `json:"log_path,omitempty"`
	Retryable       bool            `json:"retryable"`
	SuggestedAction SuggestedAction `json:"suggested_action,omitempty"`
}

func (e *AppError) Error() string {
	if e == nil {
		return ""
	}
	if e.Detail != "" {
		return fmt.Sprintf("[%s] %s: %s", e.Code, e.Message, e.Detail)
	}
	return fmt.Sprintf("[%s] %s", e.Code, e.Message)
}

// RepoInfo 对入口层重导出只读 Git 仓库探测信息，避免入口穿透引用 internal/workspace。
type RepoInfo = workspace.RepoHead

// AgentProfile 与 AgentAvailability 对入口层重导出执行器类型。
type Protocol = executor.Protocol
type AgentProfile = executor.AgentProfile
type AgentAvailability = executor.AgentAvailability
type AgentDiagnostic = executor.AgentDiagnostic
type ReadinessState = executor.ReadinessState
type CapabilityState = executor.CapabilityState
type AgentCapabilities = executor.AgentCapabilities
type AgentConfigSource = executor.AgentConfigSource
type ProbeMetrics = executor.ProbeMetrics

// 重导出执行器诊断状态枚举常量，避免上层入口穿透引用 L1 internal/executor。
const (
	ReadinessNotInstalled           = executor.ReadinessNotInstalled
	ReadinessFoundUnverified        = executor.ReadinessFoundUnverified
	ReadinessProbedReady            = executor.ReadinessProbedReady
	ReadinessIncompatible           = executor.ReadinessIncompatible
	ReadinessProbeError             = executor.ReadinessProbeError
	CapabilityUnknown               = executor.CapabilityUnknown
	CapabilitySupported             = executor.CapabilitySupported
	CapabilityUnsupported           = executor.CapabilityUnsupported
	AgentConfigSourceBuiltin        = executor.AgentConfigSourceBuiltin
	AgentConfigSourceFlowManaged    = executor.AgentConfigSourceFlowManaged
	AgentConfigSourceNativeReadonly = executor.AgentConfigSourceNativeReadonly
)

// DiffFileStat 描述单个受影响文件的变更类型与行数统计。
type DiffFileStat = workspace.DiffFileStat

// DiffView 描述提交对比或支流差异的只读变更视图。
type DiffView struct {
	RunDir     string         `json:"run_dir,omitempty"`
	Attempt    int            `json:"attempt,omitempty"`
	Against    string         `json:"against"`
	FromSHA    string         `json:"from_sha"`
	ToSHA      string         `json:"to_sha"`
	Files      []DiffFileStat `json:"files"`
	Patch      string         `json:"patch,omitempty"`
	Truncated  bool           `json:"truncated"`
	TotalBytes int64          `json:"total_bytes"`
}

// Dependencies 定义 app.Service 可注入的底层插槽依赖。
type Dependencies struct {
	Workspaces          workspace.Manager
	Profiles            *executor.ProfileRegistry
	Invoker             executor.Invoker
	Sessions            executor.SessionRuntime
	SessionsDir         string
	Verifiers           verifier.Verifier
	AcceptanceEvaluator *verifier.SuiteEvaluator
	Proc                proc.Runner
	Starter             proc.Starter
	PTYStarter          proc.PTYStarter
	IndexStore          RunIndexStore
	AgentStore          AgentConfigStore
	DiagLog             DiagLogStore
	Terminal            TerminalPort
	RepoDetectors       []RepoDetector
	Extensions          *WorkbenchExtensionRegistry
	Hooks               []LifecycleHook
	SpeechRecorder      speech.Recorder
	SpeechTranscribers  *speech.Registry
	GuardPlatform       string
}
