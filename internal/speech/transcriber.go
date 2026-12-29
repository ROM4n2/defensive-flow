package speech

import (
	"context"
	"sync"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// TranscribeRequest 描述一次语音转写请求载荷。
type TranscribeRequest struct {
	Audio    []byte
	MimeType string
	Language string
	Config   workflow.SpeechConfig
}

// Transcriber 定义可插拔语音转写后端插槽（本地 Whisper/Sherpa、OpenAI 兼容 API、自定义命令）。
type Transcriber interface {
	ID() workflow.SpeechProviderMode
	Label() string
	Ready(cfg workflow.SpeechConfig) (bool, string)
	Transcribe(ctx context.Context, req TranscribeRequest) (string, error)
}

// Registry 维护已注册的独立语音转写后端插槽。
type Registry struct {
	mu    sync.RWMutex
	order []workflow.SpeechProviderMode
	items map[workflow.SpeechProviderMode]Transcriber
}

// NewRegistry 创建空的转写后端注册表。
func NewRegistry(items ...Transcriber) *Registry {
	r := &Registry{items: make(map[workflow.SpeechProviderMode]Transcriber)}
	for _, t := range items {
		r.Register(t)
	}
	return r
}

// Register 注册或替换一个转写后端。
func (r *Registry) Register(t Transcriber) {
	if r == nil || t == nil {
		return
	}
	id := t.ID()
	r.mu.Lock()
	if _, exists := r.items[id]; !exists {
		r.order = append(r.order, id)
	}
	r.items[id] = t
	r.mu.Unlock()
}

// Get 按模式 ID 查询转写后端。
func (r *Registry) Get(id workflow.SpeechProviderMode) (Transcriber, bool) {
	if r == nil {
		return nil, false
	}
	r.mu.RLock()
	t, ok := r.items[id]
	r.mu.RUnlock()
	return t, ok
}

// List 按注册顺序返回全部转写后端。
func (r *Registry) List() []Transcriber {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	out := make([]Transcriber, 0, len(r.order))
	for _, id := range r.order {
		if t, ok := r.items[id]; ok {
			out = append(out, t)
		}
	}
	r.mu.RUnlock()
	return out
}
