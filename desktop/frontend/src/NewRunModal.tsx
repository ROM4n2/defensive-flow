import React, { useCallback, useEffect, useMemo, useState } from "react";
import { ChevronDown, ChevronRight, FolderOpen, RefreshCw, X } from "lucide-react";
import { workbenchApi } from "./api";
import type {
  AgentEntry,
  AppError,
  RepoInfo,
  Role,
  RunView,
  Task,
  VerifyKind
} from "./types";

interface NewRunModalProps {
  onClose: () => void;
  onCreated: (view: RunView) => void;
  demoAgents?: AgentEntry[];
}

/** 将命令行文本按空白拆分为显式 argv 数组（支持引号包裹含空格参数，不做 Shell 展开）。 */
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

function parseScopeLines(raw: string): string[] | undefined {
  const items = raw
    .split(/\r?\n/)
    .map((line) => line.trim())
    .filter(Boolean);
  return items.length > 0 ? items : undefined;
}

export const NewRunModal: React.FC<NewRunModalProps> = ({
  onClose,
  onCreated,
  demoAgents
}) => {
  const [mode, setMode] = useState<"form" | "spec">("form");
  const [showAdvanced, setShowAdvanced] = useState(false);

  const [repo, setRepo] = useState("");
  const [repoInfo, setRepoInfo] = useState<RepoInfo | null>(null);
  const [outDir, setOutDir] = useState("");
  const [suggestedOutDir, setSuggestedOutDir] = useState("");

  const [agents, setAgents] = useState<AgentEntry[]>(demoAgents ?? []);
  const [agentsLoading, setAgentsLoading] = useState(false);
  const [planner, setPlanner] = useState("claude-cli");
  const [builder, setBuilder] = useState("codex-cli");
  const [reviewer, setReviewer] = useState("claude-cli");

  const [brief, setBrief] = useState("");
  const [acceptance, setAcceptance] = useState("全部相关测试通过且不破坏既有公共接口");
  const [baseSHA, setBaseSHA] = useState("");
  const [scopeText, setScopeText] = useState("");
  const [maxAttempts, setMaxAttempts] = useState(3);
  const [verifyKind, setVerifyKind] = useState<VerifyKind>("command");
  const [verifyCommandText, setVerifyCommandText] = useState("go test ./...");
  const [pkgPath, setPkgPath] = useState("");
  const [testName, setTestName] = useState("");

  const [specPath, setSpecPath] = useState("");
  const [specTask, setSpecTask] = useState<Task | null>(null);
  const [specDigest, setSpecDigest] = useState("");

  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<AppError | null>(null);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape" && !busy) onClose();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [busy, onClose]);

  const loadAgents = useCallback(async () => {
    setAgentsLoading(true);
    try {
      const cat = await workbenchApi.listAgents();
      if (cat.error) {
        setError(cat.error);
        return;
      }
      const list = cat.result?.agents ?? [];
      if (list.length > 0) {
        setAgents(list);
        const defs = cat.result?.default_roles;
        if (defs?.planner) setPlanner(defs.planner);
        if (defs?.builder) setBuilder(defs.builder);
        if (defs?.reviewer !== undefined) setReviewer(defs.reviewer);
      }
    } finally {
      setAgentsLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadAgents();
  }, [loadAgents]);

  const profilesForRole = useCallback(
    (role: Role) => agents.filter((a) => a.profile.roles.includes(role)),
    [agents]
  );

  const plannerOptions = useMemo(() => profilesForRole("planner"), [profilesForRole]);
  const builderOptions = useMemo(() => profilesForRole("builder"), [profilesForRole]);
  const reviewerOptions = useMemo(() => profilesForRole("reviewer"), [profilesForRole]);
  const parsedArgv = useMemo(() => tokenizeArgv(verifyCommandText), [verifyCommandText]);

  const inspectRepoPath = async (targetRepo: string) => {
    if (!targetRepo.trim()) return;
    setError(null);
    const res = await workbenchApi.inspectRepo(targetRepo.trim());
    if (res.error) {
      setRepoInfo(null);
      setError(res.error);
      return;
    }
    if (res.repo) {
      setRepoInfo(res.repo);
      setBaseSHA(res.repo.head_sha);
      if (!outDir.trim()) {
        const sugg = await workbenchApi.suggestRunDir({ repo: targetRepo.trim() });
        if (sugg.suggestion?.run_dir) setSuggestedOutDir(sugg.suggestion.run_dir);
      }
    }
  };

  const handlePickRepo = async () => {
    const res = await workbenchApi.pickDirectory("选择本地 Git 仓库目录");
    if (res.error) {
      setError(res.error);
      return;
    }
    if (res.path) {
      setRepo(res.path);
      await inspectRepoPath(res.path);
    }
  };

  const handlePickOutParent = async () => {
    const res = await workbenchApi.pickDirectory("选择运行输出父目录");
    if (res.path) {
      const sugg = await workbenchApi.suggestRunDir({
        repo: repo.trim() || res.path,
        parent_dir: res.path
      });
      if (sugg.suggestion?.run_dir) {
        setOutDir(sugg.suggestion.run_dir);
      } else {
        const sep = res.path.includes("\\") ? "\\" : "/";
        const stamp = new Date().toISOString().replace(/[-:T]/g, "").slice(0, 14);
        setOutDir(`${res.path.replace(/[\\/]+$/, "")}${sep}wb-${stamp}`);
      }
    }
  };

  const handlePickSpec = async () => {
    const res = await workbenchApi.pickSpecFile("选择 task.json（v4）");
    if (res.path) {
      setSpecPath(res.path);
      const pv = await workbenchApi.previewSpecFile(res.path);
      if (pv.error) {
        setError(pv.error);
        setSpecTask(null);
        return;
      }
      setSpecTask(pv.task ?? null);
      setSpecDigest(pv.spec_sha256 ?? "");
    }
  };

  const buildFormTask = (): Task => ({
    schema_version: 4,
    revision: "1",
    brief: brief.trim(),
    acceptance: acceptance.trim(),
    base_sha: baseSHA.trim(),
    scope: parseScopeLines(scopeText),
    max_attempts: maxAttempts,
    roles: {
      planner,
      builder,
      reviewer: reviewer || undefined
    },
    verify:
      verifyKind === "command"
        ? { kind: "command", command: parsedArgv }
        : { kind: "go-test", package: pkgPath.trim(), test: testName.trim() }
  });

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);
    setBusy(true);
    try {
      const req =
        mode === "spec"
          ? { repo: repo.trim(), out_dir: outDir.trim() || undefined, spec_path: specPath.trim() }
          : { repo: repo.trim(), out_dir: outDir.trim() || undefined, task: buildFormTask() };
      const res = await workbenchApi.init(req);
      if (res.error) {
        setError(res.error);
        return;
      }
      if (res.view) {
        onCreated(res.view);
      } else {
        setError({
          code: "environment",
          message: "当前处于纯浏览器预览模式，无法写入本地运行目录",
          retryable: false
        });
      }
    } finally {
      setBusy(false);
    }
  };

  const renderRoleHint = (id: string) => {
    const item = agents.find((a) => a.profile.id === id);
    if (!item) return null;
    if (item.available) {
      return <span className="hint-ok">可用 · {item.profile.protocol.toUpperCase()}</span>;
    }
    return <span className="hint-warn">{item.error || `未找到 ${item.profile.command}`}</span>;
  };

  return (
    <div
      className="modal-mask"
      role="dialog"
      aria-modal="true"
      aria-label="新建任务"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget && !busy) onClose();
      }}
    >
      <div className="modal modal-lg">
        <div className="modal-head">
          <div>
            <h3>新建任务</h3>
            <div className="field-hint" style={{ marginTop: 2 }}>
              创建后先进入只读规划，不会立即改动仓库文件。
            </div>
          </div>
          <button className="icon-btn" type="button" onClick={onClose} disabled={busy} title="关闭">
            <X size={16} />
          </button>
        </div>

        {error && (
          <div className="banner-error" style={{ marginBottom: 12 }}>
            <strong>[{error.code}] {error.message}</strong>
            {error.detail ? <div className="mono" style={{ marginTop: 2 }}>{error.detail}</div> : null}
          </div>
        )}

        <form onSubmit={handleSubmit} className="modal-body">
          {/* 核心 3 项（渐进式披露，默认简洁直观） */}
          <div className="field">
            <label>1. 本地 Git 仓库</label>
            <div className="input-row">
              <input
                className="mono"
                value={repo}
                onChange={(e) => setRepo(e.target.value)}
                placeholder="选择或粘贴本地 Git 仓库路径"
                required
              />
              <button className="btn sm" type="button" onClick={() => void handlePickRepo()}>
                <FolderOpen size={13} />
                <span>浏览</span>
              </button>
              <button className="btn sm" type="button" onClick={() => void inspectRepoPath(repo)}>
                探测
              </button>
            </div>
            {repoInfo && (
              <div className="chip-inline-row">
                <span className="pill jade">{repoInfo.branch}</span>
                <span className="pill mono">{repoInfo.head_sha.slice(0, 8)}</span>
                <span className={`pill${repoInfo.clean ? " jade" : " amber"}`}>
                  {repoInfo.clean ? "工作树干净" : "存在未提交改动"}
                </span>
              </div>
            )}
          </div>

          {mode === "form" ? (
            <>
              <div className="field">
                <label>2. 需求描述</label>
                <textarea
                  className="modal-textarea"
                  rows={2}
                  value={brief}
                  onChange={(e) => setBrief(e.target.value)}
                  placeholder="描述你希望完成的功能、修复或重构目标…"
                  required
                />
              </div>

              <div className="form-grid">
                <div className="field">
                  <label>3. 验收标准</label>
                  <input
                    value={acceptance}
                    onChange={(e) => setAcceptance(e.target.value)}
                    placeholder="例如：单元测试全部通过且不破坏既有接口"
                    required
                  />
                </div>
                <div className="field">
                  <label>验证命令（独立执行）</label>
                  <input
                    className="mono"
                    value={verifyCommandText}
                    onChange={(e) => setVerifyCommandText(e.target.value)}
                    placeholder="go test ./..."
                    required={verifyKind === "command"}
                  />
                </div>
              </div>
            </>
          ) : (
            <div className="field">
              <label>导入已有 task.json（schema v4）</label>
              <div className="input-row">
                <input
                  className="mono"
                  value={specPath}
                  onChange={(e) => setSpecPath(e.target.value)}
                  placeholder="选择 UTF-8 无 BOM 的 task.json"
                  required
                />
                <button className="btn sm" type="button" onClick={() => void handlePickSpec()}>
                  选择文件
                </button>
              </div>
              {specTask && (
                <div className="field-hint">
                  已校验：{specTask.brief} · SHA-256 <code className="mono">{specDigest.slice(0, 12)}</code>
                </div>
              )}
            </div>
          )}

          {/* 可折叠高级设置 */}
          <div className="collapsible-section">
            <button
              type="button"
              className="collapsible-head"
              onClick={() => setShowAdvanced((v) => !v)}
            >
              <span className="collapsible-title">
                {showAdvanced ? <ChevronDown size={14} /> : <ChevronRight size={14} />}
                <span>高级设置（角色绑定、输出目录、范围与模式）</span>
              </span>
              <span className="muted-sm mono">
                {planner} / {builder} / {reviewer || "跳过"}
              </span>
            </button>

            {showAdvanced && (
              <div className="collapsible-body">
                <div className="field-label-row" style={{ marginBottom: 8 }}>
                  <div className="seg-group">
                    <button
                      type="button"
                      className={`seg-btn${mode === "form" ? " active" : ""}`}
                      onClick={() => setMode("form")}
                    >
                      可视化填写
                    </button>
                    <button
                      type="button"
                      className={`seg-btn${mode === "spec" ? " active" : ""}`}
                      onClick={() => setMode("spec")}
                    >
                      导入 task.json
                    </button>
                  </div>
                  <button
                    className="btn sm"
                    type="button"
                    onClick={() => void loadAgents()}
                    disabled={agentsLoading}
                  >
                    <RefreshCw size={12} className={agentsLoading ? "spin" : ""} />
                    <span>重新探测 Agent</span>
                  </button>
                </div>

                <div className="form-grid-3">
                  <div className="field">
                    <label>规划（Planner）</label>
                    <select value={planner} onChange={(e) => setPlanner(e.target.value)}>
                      {plannerOptions.map((a) => (
                        <option key={a.profile.id} value={a.profile.id}>
                          {a.profile.label}{a.available ? "" : " · 不可用"}
                        </option>
                      ))}
                    </select>
                    {renderRoleHint(planner)}
                  </div>
                  <div className="field">
                    <label>实现（Builder）</label>
                    <select value={builder} onChange={(e) => setBuilder(e.target.value)}>
                      {builderOptions.map((a) => (
                        <option key={a.profile.id} value={a.profile.id}>
                          {a.profile.label}{a.available ? "" : " · 不可用"}
                        </option>
                      ))}
                    </select>
                    {renderRoleHint(builder)}
                  </div>
                  <div className="field">
                    <label>审查（Reviewer）</label>
                    <select value={reviewer} onChange={(e) => setReviewer(e.target.value)}>
                      <option value="">跳过独立审查</option>
                      {reviewerOptions.map((a) => (
                        <option key={a.profile.id} value={a.profile.id}>
                          {a.profile.label}{a.available ? "" : " · 不可用"}
                        </option>
                      ))}
                    </select>
                    {renderRoleHint(reviewer)}
                  </div>
                </div>

                <div className="form-grid" style={{ marginTop: 10 }}>
                  <div className="field">
                    <label>运行输出目录（留空则自动创建在默认目录）</label>
                    <div className="input-row">
                      <input
                        className="mono"
                        value={outDir}
                        onChange={(e) => setOutDir(e.target.value)}
                        placeholder={suggestedOutDir || "自动生成（位于仓库外）"}
                      />
                      <button className="btn sm" type="button" onClick={() => void handlePickOutParent()}>
                        选父目录
                      </button>
                    </div>
                    {suggestedOutDir && !outDir.trim() && (
                      <div className="field-hint">
                        默认自动创建在：<code className="mono">{suggestedOutDir}</code>
                      </div>
                    )}
                  </div>
                  <div className="field">
                    <label>最大编码轮次（1–10）</label>
                    <input
                      type="number"
                      min={1}
                      max={10}
                      value={maxAttempts}
                      onChange={(e) =>
                        setMaxAttempts(Math.max(1, Math.min(10, Number(e.target.value) || 3)))
                      }
                    />
                  </div>
                </div>

                {mode === "form" && (
                  <>
                    <div className="form-grid" style={{ marginTop: 10 }}>
                      <div className="field">
                        <label>允许修改范围 scope（可选，每行一个相对路径前缀）</label>
                        <textarea
                          className="modal-textarea mono"
                          rows={2}
                          value={scopeText}
                          onChange={(e) => setScopeText(e.target.value)}
                          placeholder={"internal/app\ndesktop/bridge"}
                        />
                      </div>
                      <div className="field">
                        <label>验收模式（verify.kind）</label>
                        <select
                          value={verifyKind}
                          onChange={(e) => setVerifyKind(e.target.value as VerifyKind)}
                        >
                          <option value="command">command（通用命令）</option>
                          <option value="go-test">go-test（Go 定向测试）</option>
                        </select>
                        {verifyKind === "go-test" && (
                          <div className="input-row" style={{ marginTop: 6 }}>
                            <input
                              className="mono"
                              value={pkgPath}
                              onChange={(e) => setPkgPath(e.target.value)}
                              placeholder="包路径"
                            />
                            <input
                              className="mono"
                              value={testName}
                              onChange={(e) => setTestName(e.target.value)}
                              placeholder="测试名"
                            />
                          </div>
                        )}
                      </div>
                    </div>
                    <div className="field-hint">
                      argv 预览：<code className="mono">{JSON.stringify(parsedArgv)}</code>
                    </div>
                  </>
                )}
              </div>
            )}
          </div>

          <div className="modal-foot">
            <button className="btn" type="button" onClick={onClose} disabled={busy}>
              取消
            </button>
            <button className="btn primary" type="submit" disabled={busy}>
              {busy ? "创建中…" : "创建任务"}
            </button>
          </div>
        </form>
      </div>
    </div>
  );
};
