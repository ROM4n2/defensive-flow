package speech

import (
	"context"
	"errors"
	"time"
)

const (
	// TargetSampleRate 统一输出 16kHz 单声道 16-bit PCM WAV（Whisper / SenseVoice / ACP 通用标准）。
	TargetSampleRate = 16000
	// MaxRecordingDuration 单次录音硬上限，防止异常长录音占满内存（180s ≈ 5.76 MB）。
	MaxRecordingDuration = 180 * time.Second
	// SilenceGuardDuration 连续全零静音/停帧超过该阈值即判定麦克风无有效输入。
	SilenceGuardDuration = 1500 * time.Millisecond
	// SilencePeakThreshold 静音检测峰值阈值（约 -74 dBFS）。
	SilencePeakThreshold = float32(2e-4)
)

var (
	// ErrNoAudioCaptured 表示未采集到任何音频样本。
	ErrNoAudioCaptured = errors.New("未采集到任何音频数据，请检查麦克风设备")
	// ErrSilentMicrophone 表示录音全程无有效声音（常见于虚拟麦、静音键或权限拦截）。
	ErrSilentMicrophone = errors.New("麦克风输入持续静音或未输出音频帧，请检查输入设备与权限")
	// ErrUnsupportedPlatform 表示当前操作系统暂不支持内置录音采集。
	ErrUnsupportedPlatform = errors.New("当前平台暂不支持内置录音采集")
)

// RecordingSession 表示一次进行中的麦克风录音会话。
type RecordingSession interface {
	Stop() ([]byte, error)
	Cancel()
}

// Recorder 抽象平台无关的音频采集器，便于单测注入假录音器。
type Recorder interface {
	Start(ctx context.Context, onLevel func(level float32)) (RecordingSession, error)
}

// IsSilentFrames 判断给定归一化采样切片是否全部低于静音阈值。
func IsSilentFrames(samples []float32) bool {
	for _, v := range samples {
		if v > SilencePeakThreshold || v < -SilencePeakThreshold {
			return false
		}
	}
	return true
}
