package executor

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/ROM4n2/defensive-flow/internal/proc"
)

const (
	defaultMaxBufferedTextBytes = 2 * 1024 * 1024
	maxReadTextFileBytes        = 2 * 1024 * 1024
	acpStderrTailBytes          = 32 * 1024
	maxStreamErrorBytes         = 1024
	omittedMarkerReserveBytes   = 48
)

// ErrStreamReportedFailure 表示 CLI 子进程虽退出码为 0，但在 JSONL 流中显式报告了失败/错误。
var ErrStreamReportedFailure = errors.New("agent stream reported error")

func resolveRedactor(req InvokeRequest) *proc.SecretRedactor {
	if req.Guard != nil && req.Guard.Redactor != nil {
		return req.Guard.Redactor
	}
	return proc.DefaultEnvRedactor()
}

func truncateUTF8Bytes(s string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

func truncateHeadTailUTF8(s string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(s) <= maxBytes {
		return s
	}
	reserve := len(fmt.Sprintf("\n...[omitted %d bytes]...\n", len(s)))
	if maxBytes <= reserve+2 {
		return truncateUTF8Bytes(s, maxBytes)
	}
	budget := maxBytes - reserve
	headBudget := budget / 2
	tailBudget := budget - headBudget

	headEnd := headBudget
	for headEnd > 0 && !utf8.RuneStart(s[headEnd]) {
		headEnd--
	}
	tailStart := len(s) - tailBudget
	for tailStart < len(s) && !utf8.RuneStart(s[tailStart]) {
		tailStart++
	}
	if tailStart <= headEnd {
		return s
	}
	omitted := tailStart - headEnd
	return fmt.Sprintf("%s\n...[omitted %d bytes]...\n%s", s[:headEnd], omitted, s[tailStart:])
}

func trimTrailingIncompleteUTF8(b []byte) int {
	end := len(b)
	for i := len(b) - 1; i >= 0 && len(b)-i <= utf8.UTFMax; i-- {
		if utf8.RuneStart(b[i]) {
			if utf8.FullRune(b[i:]) {
				return end
			}
			return i
		}
	}
	return end
}

func trimLeadingContinuationUTF8(b []byte) int {
	i := 0
	for i < len(b) && !utf8.RuneStart(b[i]) {
		i++
	}
	return i
}

// byteRing 保存固定容量窗口内的尾部字节，并累计被覆盖丢弃的字节数。
type byteRing struct {
	buf     []byte
	start   int
	count   int
	dropped int
}

func (r *byteRing) setCap(capacity int) {
	if capacity <= 0 {
		r.buf = nil
		r.start = 0
		r.count = 0
		return
	}
	if cap(r.buf) == capacity {
		r.buf = r.buf[:capacity]
		return
	}
	r.buf = make([]byte, capacity)
	r.start = 0
	r.count = 0
}

func (r *byteRing) reset() {
	r.start = 0
	r.count = 0
	r.dropped = 0
}

func (r *byteRing) write(p []byte) {
	if len(p) == 0 {
		return
	}
	capacity := len(r.buf)
	if capacity == 0 {
		r.dropped += len(p)
		return
	}
	if len(p) >= capacity {
		r.dropped += r.count + len(p) - capacity
		copy(r.buf, p[len(p)-capacity:])
		r.start = 0
		r.count = capacity
		return
	}
	end := (r.start + r.count) % capacity
	first := copy(r.buf[end:], p)
	if first < len(p) {
		copy(r.buf, p[first:])
	}
	total := r.count + len(p)
	if total > capacity {
		overflow := total - capacity
		r.start = (r.start + overflow) % capacity
		r.count = capacity
		r.dropped += overflow
		return
	}
	r.count = total
}

func (r *byteRing) bytes() []byte {
	if r.count == 0 {
		return nil
	}
	out := make([]byte, r.count)
	capacity := len(r.buf)
	first := copy(out, r.buf[r.start:min(r.start+r.count, capacity)])
	if first < r.count {
		copy(out[first:], r.buf[:r.count-first])
	}
	return out
}

// boundedTextBuffer 在内存上限内保留 Head+Tail，并在超限时输出 UTF-8 安全的省略标记。
type boundedTextBuffer struct {
	maxBytes int
	head     []byte
	tail     byteRing
	overflow bool
}

func (b *boundedTextBuffer) limit() int {
	if b.maxBytes > 0 {
		return b.maxBytes
	}
	return defaultMaxBufferedTextBytes
}

func (b *boundedTextBuffer) Reset() {
	b.head = b.head[:0]
	b.tail.reset()
	b.overflow = false
}

func (b *boundedTextBuffer) WriteString(s string) {
	if len(s) == 0 {
		return
	}
	b.write([]byte(s))
}

func (b *boundedTextBuffer) write(p []byte) {
	if len(p) == 0 {
		return
	}
	maxBytes := b.limit()
	if b.overflow {
		b.tail.write(p)
		return
	}
	if len(b.head)+len(p) <= maxBytes {
		b.head = append(b.head, p...)
		return
	}
	b.overflow = true
	headCap := maxBytes
	tailCap := 0
	if maxBytes > omittedMarkerReserveBytes+8 {
		headCap = (maxBytes - omittedMarkerReserveBytes) / 2
		tailCap = maxBytes - omittedMarkerReserveBytes - headCap
	}
	b.tail.setCap(tailCap)
	if len(b.head) > headCap {
		b.tail.write(b.head[headCap:])
		b.head = append([]byte(nil), b.head[:headCap]...)
		b.tail.write(p)
		return
	}
	need := headCap - len(b.head)
	if need > len(p) {
		need = len(p)
	}
	b.head = append(b.head, p[:need]...)
	b.tail.write(p[need:])
}

func (b *boundedTextBuffer) String() string {
	if !b.overflow {
		return string(b.head)
	}
	headEnd := trimTrailingIncompleteUTF8(b.head)
	tailRaw := b.tail.bytes()
	tailStart := trimLeadingContinuationUTF8(tailRaw)
	omitted := b.tail.dropped + (len(b.head) - headEnd) + tailStart
	if omitted <= 0 {
		return string(b.head[:headEnd]) + string(tailRaw[tailStart:])
	}
	return fmt.Sprintf("%s\n...[omitted %d bytes]...\n%s", b.head[:headEnd], omitted, tailRaw[tailStart:])
}

// redactedTailBuffer 线程安全地保留脱敏后的有界尾部输出（用于 ACP stderr 诊断）。
type redactedTailBuffer struct {
	mu       sync.Mutex
	ring     byteRing
	redactor *proc.SecretRedactor
}

func newRedactedTailBuffer(capacity int, redactor *proc.SecretRedactor) *redactedTailBuffer {
	r := &redactedTailBuffer{redactor: redactor}
	r.ring.setCap(capacity)
	return r
}

func (r *redactedTailBuffer) Write(p []byte) (int, error) {
	if r == nil || len(p) == 0 {
		return len(p), nil
	}
	r.mu.Lock()
	r.ring.write(p)
	r.mu.Unlock()
	return len(p), nil
}

func (r *redactedTailBuffer) String() string {
	if r == nil {
		return ""
	}
	r.mu.Lock()
	raw := r.ring.bytes()
	dropped := r.ring.dropped
	red := r.redactor
	r.mu.Unlock()
	if len(raw) == 0 {
		return ""
	}
	if dropped > 0 {
		raw = raw[trimLeadingContinuationUTF8(raw):]
	}
	return strings.TrimSpace(red.Redact(string(raw)))
}

func appendStderrTail(err error, tail string) error {
	if err == nil {
		return nil
	}
	t := strings.TrimSpace(tail)
	if t == "" {
		return err
	}
	return fmt.Errorf("%w\nstderr tail:\n%s", err, t)
}

func readTooLargeErr(displayPath string, size int64, maxBytes int) error {
	if size > 0 {
		return fmt.Errorf("read_text_file %s: content size (%d bytes) exceeds %d bytes limit; retry with a smaller line/limit range (e.g. line=1, limit=200)", displayPath, size, maxBytes)
	}
	return fmt.Errorf("read_text_file %s: selected content exceeds %d bytes limit; retry with a smaller line/limit range (e.g. line=1, limit=200)", displayPath, maxBytes)
}

func readBoundedTextFile(safePath, displayPath string, line, limit *int64, maxBytes int) (string, error) {
	f, err := os.Open(safePath)
	if err != nil {
		return "", err
	}
	defer f.Close()

	if line == nil && limit == nil {
		if info, serr := f.Stat(); serr == nil && info.Size() > int64(maxBytes) {
			return "", readTooLargeErr(displayPath, info.Size(), maxBytes)
		}
		data, rerr := io.ReadAll(io.LimitReader(f, int64(maxBytes)+1))
		if rerr != nil {
			return "", rerr
		}
		if len(data) > maxBytes {
			return "", readTooLargeErr(displayPath, int64(len(data)), maxBytes)
		}
		return string(data), nil
	}

	var start int64
	if line != nil && *line > 1 {
		start = *line - 1
	}
	hasLimit := limit != nil && *limit >= 0
	var limitVal int64
	if hasLimit {
		limitVal = *limit
		if limitVal == 0 {
			return "", nil
		}
	}

	br := bufio.NewReaderSize(f, 64*1024)
	var (
		out        strings.Builder
		lineIdx    int64
		collected  int64
		atLineHead = true
		sawNewline bool
	)
	for {
		frag, rerr := br.ReadSlice('\n')
		if rerr != nil && !errors.Is(rerr, bufio.ErrBufferFull) && !errors.Is(rerr, io.EOF) {
			return "", rerr
		}
		fullLineEnd := !errors.Is(rerr, bufio.ErrBufferFull)
		endsWithNL := fullLineEnd && len(frag) > 0 && frag[len(frag)-1] == '\n'

		if errors.Is(rerr, io.EOF) && len(frag) == 0 {
			if sawNewline && lineIdx >= start && (!hasLimit || collected < limitVal) {
				if out.Len()+1 > maxBytes {
					return "", readTooLargeErr(displayPath, -1, maxBytes)
				}
				if collected > 0 {
					out.WriteByte('\n')
				}
			}
			break
		}

		if lineIdx >= start {
			chunk := frag
			if endsWithNL {
				chunk = frag[:len(frag)-1]
			}
			sepLen := 0
			if atLineHead && collected > 0 {
				sepLen = 1
			}
			if out.Len()+sepLen+len(chunk) > maxBytes {
				return "", readTooLargeErr(displayPath, -1, maxBytes)
			}
			if sepLen == 1 {
				out.WriteByte('\n')
			}
			out.Write(chunk)
		}

		sawNewline = endsWithNL
		if fullLineEnd {
			if lineIdx >= start {
				collected++
				if hasLimit && collected >= limitVal {
					break
				}
			}
			lineIdx++
			atLineHead = true
		} else {
			atLineHead = false
		}
		if errors.Is(rerr, io.EOF) {
			break
		}
	}
	return out.String(), nil
}
