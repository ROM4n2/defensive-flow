package speech

import (
	"errors"
	"io"
	"math"

	"github.com/go-audio/audio"
	"github.com/go-audio/wav"
)

type memWriteSeeker struct {
	buf []byte
	pos int
}

func (m *memWriteSeeker) Write(p []byte) (int, error) {
	end := m.pos + len(p)
	if end > len(m.buf) {
		grow := make([]byte, end-len(m.buf))
		m.buf = append(m.buf, grow...)
	}
	copy(m.buf[m.pos:end], p)
	m.pos = end
	return len(p), nil
}

func (m *memWriteSeeker) Seek(offset int64, whence int) (int64, error) {
	var next int64
	switch whence {
	case io.SeekStart:
		next = offset
	case io.SeekCurrent:
		next = int64(m.pos) + offset
	case io.SeekEnd:
		next = int64(len(m.buf)) + offset
	default:
		return 0, errors.New("invalid seek whence")
	}
	if next < 0 {
		return 0, errors.New("negative seek position")
	}
	m.pos = int(next)
	return next, nil
}

// ComputeRMSLevel 计算归一化 float32 采样的 RMS 音量强度（范围 [0, 1]）。
func ComputeRMSLevel(samples []float32) float32 {
	if len(samples) == 0 {
		return 0
	}
	var sum float64
	for _, v := range samples {
		sum += float64(v) * float64(v)
	}
	rms := math.Sqrt(sum / float64(len(samples)))
	// 适度增益便于 UI 5 格音量条反映正常说话强度。
	scaled := rms * 4.0
	if scaled > 1 {
		scaled = 1
	}
	return float32(scaled)
}

// DownsampleMono16k 将交错多声道 float32 采样混音为单声道并线性重采样到 16kHz 16-bit PCM。
func DownsampleMono16k(samples []float32, srcRate, channels int) []int16 {
	if len(samples) == 0 || srcRate <= 0 || channels <= 0 {
		return nil
	}
	frames := len(samples) / channels
	if frames == 0 {
		return nil
	}
	mono := make([]float32, frames)
	for i := range frames {
		var acc float32
		base := i * channels
		for ch := range channels {
			acc += samples[base+ch]
		}
		mono[i] = acc / float32(channels)
	}
	if srcRate == TargetSampleRate {
		return floatToPCM16(mono)
	}
	ratio := float64(srcRate) / float64(TargetSampleRate)
	outLen := int(float64(frames) / ratio)
	if outLen <= 0 {
		return nil
	}
	resampled := make([]float32, outLen)
	for i := range outLen {
		pos := float64(i) * ratio
		idx := int(pos)
		if idx >= frames-1 {
			resampled[i] = mono[frames-1]
			continue
		}
		frac := float32(pos - float64(idx))
		resampled[i] = mono[idx]*(1-frac) + mono[idx+1]*frac
	}
	return floatToPCM16(resampled)
}

func floatToPCM16(mono []float32) []int16 {
	out := make([]int16, len(mono))
	for i, v := range mono {
		if v > 1 {
			v = 1
		} else if v < -1 {
			v = -1
		}
		out[i] = int16(math.Round(float64(v) * 32767.0))
	}
	return out
}

// EncodeWAV16kMono 使用 github.com/go-audio/wav 将 16kHz 单声道 PCM16 编码为内存 WAV 字节流。
func EncodeWAV16kMono(pcm []int16) ([]byte, error) {
	if len(pcm) == 0 {
		return nil, ErrNoAudioCaptured
	}
	var sink memWriteSeeker
	enc := wav.NewEncoder(&sink, TargetSampleRate, 16, 1, 1)
	ints := make([]int, len(pcm))
	for i, v := range pcm {
		ints[i] = int(v)
	}
	buf := &audio.IntBuffer{
		Format:         &audio.Format{NumChannels: 1, SampleRate: TargetSampleRate},
		Data:           ints,
		SourceBitDepth: 16,
	}
	if err := enc.Write(buf); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return sink.buf, nil
}
