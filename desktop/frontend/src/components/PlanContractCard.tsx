import React, { useEffect, useState } from "react";
import { CheckCircle2, ChevronDown, ChevronRight, RotateCcw, Save, ShieldCheck } from "lucide-react";
import type { ConfirmPlanRequest, RunView, UpdateDraftRequest } from "../types";

interface PlanContractCardProps {
  view: RunView;
  busy: boolean;
  onSaveDraft: (req: UpdateDraftRequest) => Promise<void>;
  onConfirmPlan: (overrides?: Partial<ConfirmPlanRequest>) => void;
  onReturnPlan: () => void;
}

function tokenizeArgv(raw: string): string[] {
  const args: string[] = [];
  let current = "";
  let quote: '"' | "'" | null = null;
  let inToken = false;
  for (let i = 0; i < raw.length; i++) {
    const ch = raw[i];
    if (quote) {
      if (ch === quote) quote = null;
      else current += ch;
      continue;
    }
    if (ch === '"' || ch === "'") {
      quote = ch;
      inToken = true;
      continue;
    }
    if (/\s/.test(ch)) {
      if (inToken) {
        args.push(current);
        current = "";
        inToken = false;
      }
      continue;
    }
    current += ch;
    inToken = true;
  }
  if (inToken) args.push(current);
  return args;
}

export const PlanContractCard: React.FC<PlanContractCardProps> = ({
  view,
  busy,
  onSaveDraft,
  onConfirmPlan,
  onReturnPlan
}) => {
  const isDraft = !view.contract_frozen && !!view.draft;
  const [brief, setBrief] = useState(view.draft?.brief ?? view.task?.brief ?? "");
  const [acceptance, setAcceptance] = useState(view.draft?.acceptance ?? view.task?.acceptance ?? "");
  const [verifyCmd, setVerifyCmd] = useState(
    (view.draft?.verify?.command ?? view.task?.verify?.command ?? []).join(" ")
  );
  const [scopeText, setScopeText] = useState(
    (view.draft?.scope ?? view.task?.scope ?? []).join("\n")
  );
  const [showScope, setShowScope] = useState(false);

  useEffect(() => {
    setBrief(view.draft?.brief ?? view.task?.brief ?? "");
    setAcceptance(view.draft?.acceptance ?? view.task?.acceptance ?? "");
    setVerifyCmd((view.draft?.verify?.command ?? view.task?.verify?.command ?? []).join(" "));
    setScopeText((view.draft?.scope ?? view.task?.scope ?? []).join("\n"));
  }, [view.run_dir, view.draft?.updated_at, view.plan_revisions?.length, view.contract_frozen]);

  const parsedScope = scopeText
    .split(/\r?\n/)
    .map((s) => s.trim())
    .filter(Boolean);
  const parsedVerify = tokenizeArgv(verifyCmd);
  const missing = view.draft?.missing ?? [];
  const canConfirm =
    !isDraft || (brief.trim().length > 0 && acceptance.trim().length > 0 && parsedVerify.length > 0);

  const handleSave = async () => {
    await onSaveDraft({
      run_dir: view.run_dir,
      brief: brief.trim(),
      acceptance: acceptance.trim(),
      scope: parsedScope,
      verify: { kind: "command", command: parsedVerify }
    });
  };

  const handleFreezeConfirm = () => {
    if (!isDraft) {
      onConfirmPlan();
      return;
    }
    onConfirmPlan({
      brief: brief.trim(),
      acceptance: acceptance.trim(),
      scope: parsedScope,
      verify: { kind: "command", command: parsedVerify }
    });
  };

  return (
    <div className="contract-card">
      <div className="contract-card-head">
        <div className="contract-title">
          <ShieldCheck size={15} style={{ color: "var(--jade)" }} />
          <span>{isDraft ? "方案与契约确认（确认后冻结进入隔离 Worktree）" : "已冻结契约摘要"}</span>
        </div>
        {isDraft && missing.length > 0 ? (
          <span className="pill amber">待补全：{missing.join(" / ")}</span>
        ) : isDraft ? (
          <span className="pill jade">草稿就绪</span>
        ) : (
          <span className="pill jade mono">SHA {view.spec_sha256?.slice(0, 8)}</span>
        )}
      </div>

      {isDraft ? (
        <div className="contract-fields">
          <div className="field">
            <label>需求摘要</label>
            <input
              value={brief}
              onChange={(e) => setBrief(e.target.value)}
              placeholder="Planner 起草后自动填充，也可直接修改"
            />
          </div>
          <div className="form-grid">
            <div className="field">
              <label>验收标准</label>
              <input
                value={acceptance}
                onChange={(e) => setAcceptance(e.target.value)}
                placeholder="例如：全部相关测试通过且不破坏既有接口"
              />
            </div>
            <div className="field">
              <label>独立验证命令</label>
              <input
                className="mono"
                value={verifyCmd}
                onChange={(e) => setVerifyCmd(e.target.value)}
                placeholder="go test ./..."
              />
            </div>
          </div>
          <button
            type="button"
            className="contract-scope-toggle"
            onClick={() => setShowScope((v) => !v)}
          >
            {showScope ? <ChevronDown size={13} /> : <ChevronRight size={13} />}
            <span>允许修改范围 scope（可选，当前 {parsedScope.length} 项）</span>
          </button>
          {showScope && (
            <textarea
              className="modal-textarea mono"
              rows={2}
              value={scopeText}
              onChange={(e) => setScopeText(e.target.value)}
              placeholder={"每行一个相对路径前缀，留空表示不限制"}
            />
          )}
        </div>
      ) : (
        <div className="contract-readonly">
          <div><strong>目标：</strong>{view.task?.brief || view.run_dir}</div>
          <div><strong>验收：</strong>{view.task?.acceptance}</div>
        </div>
      )}

      <div className="contract-actions">
        <button className="btn sm" type="button" disabled={busy} onClick={onReturnPlan}>
          <RotateCcw size={13} />
          <span>打回修订</span>
        </button>
        {isDraft && (
          <button className="btn sm" type="button" disabled={busy} onClick={() => void handleSave()}>
            <Save size={13} />
            <span>暂存草稿</span>
          </button>
        )}
        <button
          className="btn primary sm"
          type="button"
          disabled={busy || !canConfirm}
          onClick={handleFreezeConfirm}
        >
          <CheckCircle2 size={13} />
          <span>确认方案并进入隔离实现</span>
        </button>
      </div>
    </div>
  );
};
