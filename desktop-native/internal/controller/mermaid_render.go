package controller

import (
	"errors"
	"fmt"
	"strings"
	"sync"

	mermaid "github.com/xmengnet/go-mermaid"
)

const (
	// maxMermaidSourceBytes 限制单张 Mermaid 源文本体积，防止超大图拖慢 UI 或耗尽内存。
	maxMermaidSourceBytes = 128 * 1024
	maxMermaidSVGCache    = 64
)

type mermaidCacheEntry struct {
	key string
	svg string
}

var mermaidSVGCache = struct {
	mu      sync.Mutex
	entries map[string]string
	order   []string
}{
	entries: make(map[string]string, maxMermaidSVGCache),
}

// RenderMermaidSVG 将 Mermaid 源文本在进程内渲染为纯矢量 SVG 字符串（零 JS、零 CGO、零网络）。
// 该文件作为第三方渲染库的唯一隔离适配层，便于未来平替。
func RenderMermaidSVG(source string, dark bool) (svg string, err error) {
	trimmed := strings.TrimSpace(source)
	if trimmed == "" {
		return "", errors.New("mermaid 源文本为空")
	}
	if len(trimmed) > maxMermaidSourceBytes {
		return "", fmt.Errorf("mermaid 源文本超过上限（%d 字节）", maxMermaidSourceBytes)
	}

	prefix := "0\x00"
	if dark {
		prefix = "1\x00"
	}
	key := prefix + trimmed

	mermaidSVGCache.mu.Lock()
	if cached, ok := mermaidSVGCache.entries[key]; ok {
		mermaidSVGCache.mu.Unlock()
		return cached, nil
	}
	mermaidSVGCache.mu.Unlock()

	defer func() {
		if r := recover(); r != nil {
			svg = ""
			err = fmt.Errorf("mermaid 渲染异常：%v", r)
		}
	}()

	rendered, rerr := mermaid.Render(trimmed, mermaid.DefaultThemeOptions(dark))
	if rerr != nil {
		return "", rerr
	}
	if strings.TrimSpace(rendered) == "" {
		return "", errors.New("mermaid 渲染返回空 SVG")
	}

	mermaidSVGCache.mu.Lock()
	if _, exists := mermaidSVGCache.entries[key]; !exists {
		if len(mermaidSVGCache.order) >= maxMermaidSVGCache {
			evict := mermaidSVGCache.order[0]
			mermaidSVGCache.order = mermaidSVGCache.order[1:]
			delete(mermaidSVGCache.entries, evict)
		}
		mermaidSVGCache.order = append(mermaidSVGCache.order, key)
	}
	mermaidSVGCache.entries[key] = rendered
	mermaidSVGCache.mu.Unlock()
	return rendered, nil
}
