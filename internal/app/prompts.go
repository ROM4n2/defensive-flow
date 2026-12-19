package app

import (
	"fmt"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func buildPlannerPrompt(task workflow.Task, feedback string) string {
	var b strings.Builder
	b.WriteString("你是 Planner（严格只读角色）。请先只读检索并阅读仓库相关源码与测试，严禁修改文件、提交代码或执行写操作/构建测试。\n")
	b.WriteString("请输出一份简洁、可执行的 Markdown 实现方案，包含：\n")
	b.WriteString("1. 目标与边界\n2. 具体文件改动清单\n3. 边界条件与风险\n4. 验证点\n\n")
	fmt.Fprintf(&b, "任务简述：%s\n验收标准：%s\n", task.Brief, task.Acceptance)
	if len(task.Scope) > 0 {
		fmt.Fprintf(&b, "允许修改范围（Scope）：%s\n", strings.Join(task.Scope, ", "))
	}
	if task.EffectiveVerifyKind() == workflow.VerifyKindCommand {
		fmt.Fprintf(&b, "独立验收命令：%s\n", strings.Join(task.Verify.Command, " "))
	} else {
		fmt.Fprintf(&b, "独立验收测试：%s / %s\n", task.Verify.Package, task.Verify.Test)
	}
	if strings.TrimSpace(feedback) != "" {
		fmt.Fprintf(&b, "\n上一版方案打回意见（请针对性修订）：\n%s\n", feedback)
	}
	return b.String()
}

func buildBuilderPrompt(task workflow.Task, planMarkdown, feedback string) string {
	var b strings.Builder
	b.WriteString("你是 Builder（编码实现角色）。请在当前隔离工作树中直接编辑代码完成任务。\n")
	b.WriteString("约束：不要执行 git commit、不要修改无关文件、不要改动外部配置。\n")
	b.WriteString("完成后由独立 Verifier 自动执行验收，无需自行伪造结果。\n\n")
	fmt.Fprintf(&b, "任务简述：%s\n验收标准：%s\n", task.Brief, task.Acceptance)
	if len(task.Scope) > 0 {
		fmt.Fprintf(&b, "严格允许修改范围（越界会被拒绝）：%s\n", strings.Join(task.Scope, ", "))
	}
	if strings.TrimSpace(planMarkdown) != "" {
		fmt.Fprintf(&b, "\n已确认方案：\n%s\n", planMarkdown)
	}
	if strings.TrimSpace(feedback) != "" {
		fmt.Fprintf(&b, "\n上一轮失败/审查/人工反馈（请优先修复）：\n%s\n", feedback)
	}
	return b.String()
}

func buildReviewerPrompt(task workflow.Task, candidateSHA, verifyEvidence, diffPatch string) string {
	var b strings.Builder
	b.WriteString("你是 Reviewer（严格只读代码审查角色）。请勿修改任何文件或执行写操作。\n")
	b.WriteString("请结合任务需求、独立验收结果和下方 git diff，输出严格 JSON 对象（不要附加多余字段）：\n")
	b.WriteString("{\"verdict\":\"approve\"|\"reject\",\"summary\":\"简明结论\",\"issues\":[{\"severity\":\"high|medium|low\",\"file\":\"路径\",\"message\":\"问题与修改建议\"}]}\n\n")
	fmt.Fprintf(&b, "任务简述：%s\n验收标准：%s\n候选提交：%s\n验收证据：%s\n", task.Brief, task.Acceptance, candidateSHA, verifyEvidence)
	if len(task.Scope) > 0 {
		fmt.Fprintf(&b, "允许修改范围：%s\n", strings.Join(task.Scope, ", "))
	}
	b.WriteString("\ngit diff:\n```diff\n")
	b.WriteString(diffPatch)
	if !strings.HasSuffix(diffPatch, "\n") {
		b.WriteByte('\n')
	}
	b.WriteString("```\n")
	return b.String()
}
