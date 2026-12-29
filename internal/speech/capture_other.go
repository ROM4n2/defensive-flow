//go:build !windows

package speech

import "context"

type unsupportedRecorder struct{}

// NewDefaultRecorder 在非 Windows 平台返回编译占位实现，保持跨平台 CI 通过。
func NewDefaultRecorder() Recorder { return unsupportedRecorder{} }

func (unsupportedRecorder) Start(_ context.Context, _ func(float32)) (RecordingSession, error) {
	return nil, ErrUnsupportedPlatform
}
