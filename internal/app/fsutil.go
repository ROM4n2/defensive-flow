package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"unicode/utf8"
)

func appErr(code, message, detail, logPath string, retryable bool) *AppError {
	return &AppError{
		Code:            code,
		Message:         message,
		Detail:          detail,
		LogPath:         logPath,
		Retryable:       retryable,
		SuggestedAction: DefaultSuggestedAction(code),
	}
}

func readRegularFile(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("expected regular file: %s", filepath.Base(path))
	}
	return os.ReadFile(path)
}

func writeAtomicJSON(target string, v any) error {
	payload, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomicBytes(target, payload)
}

func canonicalPath(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}

func truncateUTF8(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

// truncateHeadTailUTF8 按 UTF-8 字符边界保留首尾片段，并在中间插入显式省略字节标记。
func truncateHeadTailUTF8(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	maxMarkerLen := len(fmt.Sprintf("\n...[omitted %d bytes]...\n", len(s)))
	if maxBytes <= maxMarkerLen+2 {
		return truncateUTF8(s, maxBytes)
	}
	budget := maxBytes - maxMarkerLen
	headTarget := budget / 2
	tailTarget := budget - headTarget

	headEnd := headTarget
	for headEnd > 0 && !utf8.RuneStart(s[headEnd]) {
		headEnd--
	}
	tailStart := len(s) - tailTarget
	for tailStart < len(s) && !utf8.RuneStart(s[tailStart]) {
		tailStart++
	}
	if tailStart < headEnd {
		tailStart = headEnd
	}
	omitted := tailStart - headEnd
	if omitted <= 0 {
		return s
	}
	return s[:headEnd] + fmt.Sprintf("\n...[omitted %d bytes]...\n", omitted) + s[tailStart:]
}
