package controller

import (
	"math"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// ZoomStep 定义单次快捷键全局字号缩放步长。
const ZoomStep float32 = 0.05

// StepFontScale 在安全边界 [0.85, 1.40] 内按步长调整全局字号缩放系数。
func StepFontScale(cur float32, delta int) float32 {
	base := workflow.ClampFontScale(cur)
	raw := float64(base) + float64(delta)*float64(ZoomStep)
	rounded := float32(math.Round(raw*100) / 100)
	return workflow.ClampFontScale(rounded)
}

// ResetFontScale 返回默认全局字号缩放系数 1.0。
func ResetFontScale() float32 {
	return workflow.DefaultFontScale
}
