package speech

import (
	"bytes"
	"encoding/binary"
	"math"
	"testing"
)

func TestDownsampleMono16kAndEncodeWAV(t *testing.T) {
	// 48kHz stereo 0.5s 440Hz sine wave -> 16kHz mono 8000 frames.
	srcRate := 48000
	channels := 2
	frames := srcRate / 2
	samples := make([]float32, frames*channels)
	for i := range frames {
		v := float32(0.5 * math.Sin(2*math.Pi*440*float64(i)/float64(srcRate)))
		samples[i*2] = v
		samples[i*2+1] = v
	}

	if IsSilentFrames(samples) {
		t.Fatal("expected sine wave frames not to be silent")
	}
	lvl := ComputeRMSLevel(samples)
	if lvl <= 0.1 || lvl > 1 {
		t.Fatalf("unexpected RMS level: %v", lvl)
	}

	pcm := DownsampleMono16k(samples, srcRate, channels)
	if len(pcm) != 8000 {
		t.Fatalf("expected 8000 downsampled frames, got %d", len(pcm))
	}

	data, err := EncodeWAV16kMono(pcm)
	if err != nil {
		t.Fatalf("EncodeWAV16kMono failed: %v", err)
	}
	if len(data) < 44+len(pcm)*2 || !bytes.Equal(data[0:4], []byte("RIFF")) || !bytes.Equal(data[8:12], []byte("WAVE")) {
		t.Fatalf("unexpected WAV header/size: len=%d", len(data))
	}
	gotRate := binary.LittleEndian.Uint32(data[24:28])
	gotChans := binary.LittleEndian.Uint16(data[22:24])
	gotBits := binary.LittleEndian.Uint16(data[34:36])
	if gotRate != TargetSampleRate || gotChans != 1 || gotBits != 16 {
		t.Fatalf("unexpected WAV format: rate=%d chans=%d bits=%d", gotRate, gotChans, gotBits)
	}
}

func TestIsSilentFramesAndEmptyWAV(t *testing.T) {
	if !IsSilentFrames(make([]float32, 1600)) {
		t.Fatal("expected zero buffer to be detected as silent")
	}
	if _, err := EncodeWAV16kMono(nil); err != ErrNoAudioCaptured {
		t.Fatalf("expected ErrNoAudioCaptured, got %v", err)
	}
}
