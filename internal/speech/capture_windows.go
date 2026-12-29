//go:build windows

package speech

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"runtime"
	"sync"
	"time"
	"unsafe"

	"github.com/go-ole/go-ole"
	"github.com/moutend/go-wca/pkg/wca"
)

const (
	waveFormatPCM        = 0x0001
	waveFormatIEEEFloat  = 0x0003
	waveFormatExtensible = 0xFFFE
)

var subFormatIEEEFloat = [16]byte{0x03, 0x00, 0x00, 0x00, 0x00, 0x00, 0x10, 0x00, 0x80, 0x00, 0x00, 0xaa, 0x00, 0x38, 0x9b, 0x71}

type wasapiRecorder struct{}

// NewDefaultRecorder 返回基于纯 Go Windows WASAPI（go-wca）的零 CGO 默认录音器。
func NewDefaultRecorder() Recorder { return wasapiRecorder{} }

func (wasapiRecorder) Start(ctx context.Context, onLevel func(level float32)) (RecordingSession, error) {
	s := &wasapiSession{
		stopCh:  make(chan struct{}),
		doneCh:  make(chan struct{}),
		onLevel: onLevel,
		maxSamples: int(MaxRecordingDuration/time.Second) * TargetSampleRate,
	}
	initCh := make(chan error, 1)
	go s.run(ctx, initCh)
	if err := <-initCh; err != nil {
		return nil, err
	}
	return s, nil
}

type wasapiSession struct {
	stopOnce   sync.Once
	stopCh     chan struct{}
	doneCh     chan struct{}
	onLevel    func(float32)
	maxSamples int

	mu       sync.Mutex
	canceled bool
	pcm      []int16
	err      error
	hasSound bool
	started  time.Time
}

func (s *wasapiSession) Stop() ([]byte, error) {
	s.stopOnce.Do(func() { close(s.stopCh) })
	<-s.doneCh

	s.mu.Lock()
	pcm := s.pcm
	err := s.err
	hasSound := s.hasSound
	elapsed := time.Since(s.started)
	s.mu.Unlock()

	if err != nil {
		return nil, err
	}
	if len(pcm) == 0 {
		return nil, ErrNoAudioCaptured
	}
	if !hasSound && elapsed >= SilenceGuardDuration {
		return nil, ErrSilentMicrophone
	}
	return EncodeWAV16kMono(pcm)
}

func (s *wasapiSession) Cancel() {
	s.mu.Lock()
	s.canceled = true
	s.mu.Unlock()
	s.stopOnce.Do(func() { close(s.stopCh) })
	<-s.doneCh
}

func (s *wasapiSession) run(ctx context.Context, initCh chan<- error) {
	defer close(s.doneCh)
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	if err := ole.CoInitializeEx(0, ole.COINIT_MULTITHREADED); err != nil {
		var oleErr *ole.OleError
		// RPC_E_CHANGED_MODE (0x80010106) means COM already initialized on this thread.
		if !errors.As(err, &oleErr) || oleErr.Code() != 0x80010106 {
			initCh <- fmt.Errorf("初始化音频组件失败: %w", err)
			return
		}
	} else {
		defer ole.CoUninitialize()
	}

	var mmde *wca.IMMDeviceEnumerator
	if err := wca.CoCreateInstance(wca.CLSID_MMDeviceEnumerator, 0, wca.CLSCTX_ALL, wca.IID_IMMDeviceEnumerator, &mmde); err != nil {
		initCh <- fmt.Errorf("枚举音频设备失败: %w", err)
		return
	}
	defer mmde.Release()

	var mmd *wca.IMMDevice
	if err := mmde.GetDefaultAudioEndpoint(wca.ECapture, wca.EConsole, &mmd); err != nil {
		initCh <- fmt.Errorf("未找到默认麦克风设备: %w", err)
		return
	}
	defer mmd.Release()

	var ac *wca.IAudioClient
	if err := mmd.Activate(wca.IID_IAudioClient, wca.CLSCTX_ALL, nil, &ac); err != nil {
		initCh <- fmt.Errorf("打开麦克风音频流失败: %w", err)
		return
	}
	defer ac.Release()

	var wfx *wca.WAVEFORMATEX
	if err := ac.GetMixFormat(&wfx); err != nil {
		initCh <- fmt.Errorf("读取麦克风采样格式失败: %w", err)
		return
	}
	defer ole.CoTaskMemFree(uintptr(unsafe.Pointer(wfx)))

	isFloat := isIEEEFloatFormat(wfx)
	srcRate := int(wfx.NSamplesPerSec)
	channels := int(wfx.NChannels)
	bits := int(wfx.WBitsPerSample)
	blockAlign := int(wfx.NBlockAlign)
	if srcRate <= 0 || channels <= 0 || blockAlign <= 0 {
		initCh <- errors.New("麦克风返回了无效的采样参数")
		return
	}

	var defaultPeriod, minimumPeriod wca.REFERENCE_TIME
	if err := ac.GetDevicePeriod(&defaultPeriod, &minimumPeriod); err != nil {
		defaultPeriod = 100000 // 10ms fallback
	}
	if err := ac.Initialize(wca.AUDCLNT_SHAREMODE_SHARED, 0, defaultPeriod*5, 0, wfx, nil); err != nil {
		initCh <- fmt.Errorf("初始化录音缓冲区失败: %w", err)
		return
	}

	var acc *wca.IAudioCaptureClient
	if err := ac.GetService(wca.IID_IAudioCaptureClient, &acc); err != nil {
		initCh <- fmt.Errorf("获取录音采集接口失败: %w", err)
		return
	}
	defer acc.Release()

	if err := ac.Start(); err != nil {
		initCh <- fmt.Errorf("启动麦克风录音失败: %w", err)
		return
	}
	defer func() { _ = ac.Stop() }()

	s.mu.Lock()
	s.started = time.Now()
	s.mu.Unlock()
	initCh <- nil

	ticker := time.NewTicker(15 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-s.stopCh:
			return
		case <-ctx.Done():
			return
		case <-ticker.C:
			if done := s.drainPackets(acc, isFloat, srcRate, channels, bits, blockAlign); done {
				return
			}
		}
	}
}

func (s *wasapiSession) drainPackets(acc *wca.IAudioCaptureClient, isFloat bool, srcRate, channels, bits, blockAlign int) bool {
	for {
		var pktSize uint32
		if err := acc.GetNextPacketSize(&pktSize); err != nil {
			s.setErr(fmt.Errorf("读取音频包失败: %w", err))
			return true
		}
		if pktSize == 0 {
			return false
		}
		var data *byte
		var frames, flags uint32
		var devPos, qpcPos uint64
		if err := acc.GetBuffer(&data, &frames, &flags, &devPos, &qpcPos); err != nil {
			s.setErr(fmt.Errorf("获取音频缓冲失败: %w", err))
			return true
		}
		var floats []float32
		if flags&wca.AUDCLNT_BUFFERFLAGS_SILENT != 0 || data == nil {
			floats = make([]float32, int(frames)*channels)
		} else {
			byteLen := int(frames) * blockAlign
			raw := unsafe.Slice(data, byteLen)
			floats = decodeToFloat32(raw, isFloat, bits)
		}
		_ = acc.ReleaseBuffer(frames)

		if len(floats) == 0 {
			continue
		}
		lvl := ComputeRMSLevel(floats)
		if s.onLevel != nil {
			s.onLevel(lvl)
		}
		chunkPCM := DownsampleMono16k(floats, srcRate, channels)
		silent := IsSilentFrames(floats)

		s.mu.Lock()
		if s.canceled {
			s.mu.Unlock()
			return true
		}
		if !silent {
			s.hasSound = true
		}
		if len(chunkPCM) > 0 {
			rem := s.maxSamples - len(s.pcm)
			if rem <= 0 {
				s.mu.Unlock()
				return true
			}
			if len(chunkPCM) > rem {
				chunkPCM = chunkPCM[:rem]
			}
			s.pcm = append(s.pcm, chunkPCM...)
		}
		s.mu.Unlock()
	}
}

func (s *wasapiSession) setErr(err error) {
	s.mu.Lock()
	if s.err == nil && !s.canceled {
		s.err = err
	}
	s.mu.Unlock()
}

func isIEEEFloatFormat(wfx *wca.WAVEFORMATEX) bool {
	if wfx.WFormatTag == waveFormatIEEEFloat {
		return true
	}
	if wfx.WFormatTag == waveFormatPCM {
		return false
	}
	if wfx.WFormatTag == waveFormatExtensible && wfx.CbSize >= 22 {
		base := unsafe.Slice((*byte)(unsafe.Pointer(wfx)), 40)
		var sub [16]byte
		copy(sub[:], base[24:40])
		return sub == subFormatIEEEFloat
	}
	return wfx.WBitsPerSample == 32
}

func decodeToFloat32(raw []byte, isFloat bool, bits int) []float32 {
	switch {
	case isFloat && bits == 32:
		n := len(raw) / 4
		out := make([]float32, n)
		for i := range n {
			out[i] = math.Float32frombits(binary.LittleEndian.Uint32(raw[i*4:]))
		}
		return out
	case !isFloat && bits == 16:
		n := len(raw) / 2
		out := make([]float32, n)
		for i := range n {
			out[i] = float32(int16(binary.LittleEndian.Uint16(raw[i*2:]))) / 32768.0
		}
		return out
	case !isFloat && bits == 32:
		n := len(raw) / 4
		out := make([]float32, n)
		for i := range n {
			out[i] = float32(int32(binary.LittleEndian.Uint32(raw[i*4:]))) / 2147483648.0
		}
		return out
	default:
		return nil
	}
}
