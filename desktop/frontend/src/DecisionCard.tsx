import React from "react";
import type {
  AgentAvailability,
  AttemptView,
  Gate,
  PlanRevision,
  Role,
  RunView,
  Stage
} from "./types";

interface DecisionCardProps {
  view: RunView;
  stages: { id: Stage; label: string }[];
  gateLabels: Record<Gate, string>;
  stopLabels: Record<string, string>;
  latestPlan?: PlanRevision;
  latestAttempt?: AttemptView;
  profilesForRole: (role: Role) => AgentAvailability[];
  formatAgentOption: (item: AgentAvailability) => string;
  overridePlanner: string;
  onChangeOverridePlanner: (val: string) => void;
  overrideBuilder: string;
  onChangeOverrideBuilder: (val: string) => void;
  overrideReviewer: string;
  onChangeOverrideReviewer: (val: string) => void;
  skipReviewer: boolean;
  onChangeSkipReviewer: (val: boolean) => void;
  planNote: string;
  onChangePlanNote: (val: string) => void;
  busyAction: boolean;
  stepRunning: boolean;
  onRunPlan: () => void;
  onConfirmPlan: () => void;
  onExecuteStep: () => void;
  onConfirmDelivery: () => void;
  onOpenPlanTab: () => void;
  onOpenDiffTab: () => void;
  onOpenReturnModal: (kind: "plan" | "candidate", allowContinue: boolean) => void;
}

function shortSHA(sha?: string): string {
  if (!sha) return "—";
  return sha.length > 12 ? sha.slice(0, 12) : sha;
}

export const DecisionCard: React.FC<DecisionCardProps> = ({
  view,
  stages,
  gateLabels,
  stopLabels,
  latestPlan,
  latestAttempt,
  profilesForRole,
  formatAgentOption,
  overridePlanner,
  onChangeOverridePlanner,
  overrideBuilder,
  onChangeOverrideBuilder,
  overrideReviewer,
  onChangeOverrideReviewer,
  skipReviewer,
  onChangeSkipReviewer,
  planNote,
  onChangePlanNote,
  busyAction,
  stepRunning,
  onRunPlan,
  onConfirmPlan,
  onExecuteStep,
  onConfirmDelivery,
  onOpenPlanTab,
  onOpenDiffTab,
  onOpenReturnModal
}) => {
  if (view.read_only) {
    return (
      <section className="card">
        <div className="card-header">
          <h2 className="card-title">只读回放模式</h2>
          <span className="pill warn">只读</span>
        </div>
        <p className="hint" style={{ margin: 0 }}>
          当前运行记录为只读状态，不能在桌面端修改或派发新步骤。
        </p>
      </section>
    );
  }

  if (view.stage === "complete") {
    return (
      <section className="card complete">
        <div className="card-header">
          <h2 className="card-title">已完成证据交付</h2>
          <span className="pill success">已交付（未自动合并）</span>
        </div>
        <div className="kv-grid">
          <div className="kv-label">通过候选 SHA</div>
          <div className="kv-value mono">{view.candidate}</div>
          <div className="kv-label">运行目录</div>
          <div className="kv-value mono">{view.run_dir}</div>
          <div className="kv-label">交付说明</div>
          <div className="kv-value">
            请人工核验候选 Diff 与测试证据后自行决定是否合并或清理。
          </div>
        </div>
      </section>
    );
  }

  const plannerOptions = profilesForRole("planner");
  const builderOptions = profilesForRole("builder");
  const reviewerOptions = profilesForRole("reviewer");

  return (
    <section className="card highlight">
      <div className="card-header">
        <h2 className="card-title">
          当前决策：
          {view.gate
            ? gateLabels[view.gate]
            : view.stop_reason
              ? "运行已停止"
              : "等待执行"}
        </h2>
        <span className="pill primary">
          阶段：{stages.find((s) => s.id === view.stage)?.label ?? view.stage}
        </span>
      </div>

      {view.actions.can_run_plan && (
        <>
          <p className="hint" style={{ marginTop: 0 }}>
            {latestPlan?.feedback
              ? `上版方案已打回（意见：${latestPlan.feedback}），可切换 Planner 重新规划。`
              : "点击下方按钮调用只读 Planner 勘查仓库并生成方案修订。"}
          </p>
          <div className="form-field" style={{ maxWidth: 360 }}>
            <label className="form-label">本轮 Planner（支持临时覆盖）</label>
            <select
              className="select"
              value={overridePlanner}
              onChange={(e) => onChangeOverridePlanner(e.target.value)}
            >
              {!plannerOptions.some((a) => a.profile.id === view.roles.planner) && (
                <option value={view.roles.planner}>{view.roles.planner}（默认）</option>
              )}
              {plannerOptions.map((item) => (
                <option key={item.profile.id} value={item.profile.id}>
                  {formatAgentOption(item)}
                </option>
              ))}
            </select>
          </div>
          <div className="btn-row">
            <button
              type="button"
              className="btn primary"
              disabled={busyAction || stepRunning}
              onClick={onRunPlan}
            >
              {view.progress.plan_revision > 0
                ? `按意见生成第 ${view.progress.plan_revision + 1} 版方案`
                : "生成第 1 版方案"}
            </button>
          </div>
        </>
      )}

      {view.actions.can_confirm_plan && latestPlan && (
        <>
          <p className="hint" style={{ marginTop: 0 }}>
            Planner <span className="mono">{latestPlan.planner_profile}</span> 已产出{" "}
            <span className="mono">{latestPlan.artifact}</span>。请在右侧「方案修订」审阅正文后确认放行或打回。
          </p>
          <div className="form-field">
            <label className="form-label">确认备注（可选，写入审计事件）</label>
            <input
              className="input"
              value={planNote}
              onChange={(e) => onChangePlanNote(e.target.value)}
              placeholder="例如：同意分两个文件改动"
            />
          </div>
          <div className="btn-row">
            <button
              type="button"
              className="btn primary"
              disabled={busyAction || stepRunning}
              onClick={onConfirmPlan}
            >
              确认方案并进入实现
            </button>
            <button type="button" className="btn" onClick={onOpenPlanTab}>
              在右侧查看完整方案
            </button>
            <button
              type="button"
              className="btn danger-outline"
              disabled={!view.actions.can_return_plan || busyAction || stepRunning}
              onClick={() => onOpenReturnModal("plan", false)}
            >
              打回方案
            </button>
          </div>
        </>
      )}

      {view.actions.can_execute_step && (
        <>
          <p className="hint" style={{ marginTop: 0 }}>
            {view.gate === "review_rejection"
              ? `第 ${view.progress.attempt_count} 轮未交付，核对右侧失败日志、Diff 或审查报告后，可直接执行第 ${view.progress.attempt_count + 1} 轮修复或显式切换 Agent 接管。`
              : `方案已确认，可触发受控第 ${view.progress.attempt_count + 1} 轮（独立工作树编码 → 提交 → 独立验收 → 可选审查）。`}
          </p>

          {view.gate === "review_rejection" && (view.human_feedback || latestAttempt?.review) && (
            <div className="kv-grid" style={{ marginBottom: 10 }}>
              {view.human_feedback && (
                <>
                  <div className="kv-label">人工退回意见</div>
                  <div className="kv-value">{view.human_feedback}</div>
                </>
              )}
              {latestAttempt?.review && latestAttempt.review.verdict === "reject" && (
                <>
                  <div className="kv-label">Reviewer 结论</div>
                  <div className="kv-value">
                    {latestAttempt.review.summary}
                    {latestAttempt.review.issues && latestAttempt.review.issues.length > 0
                      ? `（${latestAttempt.review.issues.length} 条问题）`
                      : ""}
                  </div>
                </>
              )}
            </div>
          )}

          <div className="form-grid">
            <div className="form-field">
              <label className="form-label">本轮 Builder（支持跨轮换手）</label>
              <select
                className="select"
                value={overrideBuilder}
                onChange={(e) => onChangeOverrideBuilder(e.target.value)}
              >
                {!builderOptions.some((a) => a.profile.id === view.roles.builder) && (
                  <option value={view.roles.builder}>{view.roles.builder}（默认）</option>
                )}
                {builderOptions.map((item) => (
                  <option key={item.profile.id} value={item.profile.id}>
                    {formatAgentOption(item)}
                  </option>
                ))}
              </select>
            </div>

            <div className="form-field">
              <label className="form-label">本轮 Reviewer</label>
              <select
                className="select"
                value={overrideReviewer}
                disabled={skipReviewer}
                onChange={(e) => onChangeOverrideReviewer(e.target.value)}
              >
                <option value="">（无默认审查者 / 跳过）</option>
                {reviewerOptions.map((item) => (
                  <option key={item.profile.id} value={item.profile.id}>
                    {formatAgentOption(item)}
                  </option>
                ))}
              </select>
            </div>
          </div>

          <label
            style={{
              display: "flex",
              alignItems: "center",
              gap: 8,
              marginTop: 8,
              fontSize: 13
            }}
          >
            <input
              type="checkbox"
              checked={skipReviewer}
              onChange={(e) => onChangeSkipReviewer(e.target.checked)}
            />
            <span>本轮跳过独立 Reviewer（验收通过后直通交付确认）</span>
          </label>

          <div className="btn-row">
            <button
              type="button"
              className="btn primary"
              disabled={busyAction || stepRunning}
              onClick={onExecuteStep}
            >
              执行第 {view.progress.attempt_count + 1} 轮
            </button>
            {view.actions.can_return_candidate && (
              <button
                type="button"
                className="btn danger-outline"
                disabled={busyAction || stepRunning}
                onClick={() => onOpenReturnModal("candidate", false)}
              >
                退回并停止
              </button>
            )}
          </div>
        </>
      )}

      {view.actions.can_confirm_delivery && (
        <>
          <p className="hint" style={{ marginTop: 0 }}>
            独立 Verifier 已对候选 <span className="mono">{shortSHA(view.candidate)}</span>{" "}
            验收通过
            {latestAttempt?.review
              ? `，且 Reviewer（${latestAttempt.review.reviewer_profile}）已审查通过`
              : "（已跳过 Reviewer 审查）"}
            。核对右侧证据与 Diff 后确认交付（绝不自动合并）。
          </p>
          <div className="btn-row">
            <button
              type="button"
              className="btn success"
              disabled={busyAction || stepRunning}
              onClick={onConfirmDelivery}
            >
              确认交付该候选
            </button>
            <button type="button" className="btn" onClick={onOpenDiffTab}>
              查看候选 Diff
            </button>
            <button
              type="button"
              className="btn danger-outline"
              disabled={!view.actions.can_return_candidate || busyAction || stepRunning}
              onClick={() =>
                onOpenReturnModal(
                  "candidate",
                  view.progress.attempt_count < view.progress.attempt_limit
                )
              }
            >
              退回该候选
            </button>
          </div>
        </>
      )}

      {view.stop_reason && (
        <p className="hint" style={{ margin: 0 }}>
          本次运行已停止（原因：{stopLabels[view.stop_reason] ?? view.stop_reason}）。现场工作树与证据文件均已保留，不自动清理或重试。
        </p>
      )}

      {!view.stop_reason &&
        !view.actions.can_run_plan &&
        !view.actions.can_confirm_plan &&
        !view.actions.can_execute_step &&
        !view.actions.can_confirm_delivery &&
        view.lock.held && (
          <p className="hint" style={{ margin: 0 }}>
            当前运行目录处于锁定状态，决策按钮已禁用。请等待持有进程结束，或在残留锁确认后点击上方「清理残留锁（Unlock）」。
          </p>
        )}
    </section>
  );
};
