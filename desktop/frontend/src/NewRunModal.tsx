import React, { useCallback, useEffect, useMemo, useState } from "react";
import { workbenchApi } from "./api";
import type {
  AgentAvailability,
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
}

/** 将命令行文本按空白拆分为显式 argv 数组，支持单/双引号包裹含空格参数（不做 Shell 展开）。 */
function tokenizeArgv(raw: string): string[] {
  const args: string[] = [];
  let current = "";
  let quote: '"' | "'" | null = null;
  let inToken = false;

  for (let i = 0; i < raw.length; i++) {
    const ch = raw[i];
    if (quote) {
      if (ch === quote) {
        quote = null;
      } else {
        current += ch;
      }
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
  if (inToken) {
    args.push(current);
  }
  return args;
}

function parseScopeLines(raw: string): string[] | undefined {
  const items = raw
    .split(/\r?\n/)
    .map((line) => line.trim())
    .filter(Boolean);
  return items.length > 0 ? items : undefined;
}

function formatRoleOption(item: AgentAvailability): string {
  const proto = item.profile.protocol.toUpperCase();
  const suffix = item.available ? "" : " · 本机不可用";
  return `${item.profile.label} [${proto}] (${item.profile.id})${suffix}`;
}

export const NewRunModal: React.FC<NewRunModalProps> = ({ onClose, onCreated }) => {
  const [mode, setMode] = useState<"form" | "spec">("form");
  const [repo, setRepo] = useState("");
  const [repoInfo, setRepoInfo] = useState<RepoInfo | null>(null);
  const [outDir, setOutDir] = useState("");

  const [agents, setAgents] = useState<AgentAvailability[]>([]);
  const [agentsLoading, setAgentsLoading] = useState(false);
  const [planner, setPlanner] = useState("");
  const [builder, setBuilder] = useState("");
  const [reviewer, setReviewer] = useState("");

  const [specPath, setSpecPath] = useState("");
  const [specDigest, setSpecDigest] = useState("");
  const [specTask, setSpecTask] = useState<Task | null>(null);

  const [brief, setBrief] = useState("");
  const [acceptance, setAcceptance] = useState("");
  const [baseSHA, setBaseSHA] = useState("");
  const [scopeText, setScopeText] = useState("");
  const [maxAttempts, setMaxAttempts] = useState(3);
  const [verifyKind, setVerifyKind] = useState<VerifyKind>("command");
  const [verifyCommandText, setVerifyCommandText] = useState("go test ./...");
  const [pkgPath, setPkgPath] = useState("");
  const [testName, setTestName] = useState("");
  const [formDigest, setFormDigest] = useState("");

  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<AppError | null>(null);

  const profilesForRole = useCallback(
    (role: Role) => agents.filter((a) => a.profile.roles.includes(role)),
    [agents]
  );

  const plannerOptions = useMemo(() => profilesForRole("planner"), [profilesForRole]);
  const builderOptions = useMemo(() => profilesForRole("builder"), [profilesForRole]);
  const reviewerOptions = useMemo(() => profilesForRole("reviewer"), [profilesForRole]);

  const pickDefault = (options: AgentAvailability[], preferAvailableOnly = false): string => {
    const avail = options.find((o) => o.available);
    if (avail) return avail.profile.id;
    if (preferAvailableOnly) return "";
    return options[0]?.profile.id ?? "";
  };

  const loadAgents = useCallback(async () => {
    setAgentsLoading(true);
    try {
      const res = await workbenchApi.probeAgents();
      if (res.error) {
        setError(res.error);
        return;
      }
      const list = res.agents ?? [];
      setAgents(list);
      const pOpts = list.filter((a) => a.profile.roles.includes("planner"));
      const bOpts = list.filter((a) => a.profile.roles.includes("builder"));
      const rOpts = list.filter((a) => a.profile.roles.includes("reviewer"));
      setPlanner((curr) => curr || pickDefault(pOpts));
      setBuilder((curr) => curr || pickDefault(bOpts));
      setReviewer((curr) => {
        if (curr !== "") return curr;
        // 若存在与默认 Builder 不同的可用 Reviewer，则优先选中异构审查者；否则默认跳过审查。
        const defBuilder = pickDefault(bOpts);
        const diffAvail = rOpts.find((o) => o.available && o.profile.id !== defBuilder);
        return diffAvail ? diffAvail.profile.id : pickDefault(rOpts, true);
      });
    } finally {
      setAgentsLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadAgents();
  }, [loadAgents]);

  const parsedArgv = useMemo(() => tokenizeArgv(verifyCommandText), [verifyCommandText]);

  const findAgent = (id: string) => agents.find((a) => a.profile.id === id);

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
    const res = await workbenchApi.pickDirectory("选择输出父目录（随后补充新目录名）");
    if (res.error) {
      setError(res.error);
      return;
    }
    if (res.path) {
      const sep = res.path.includes("\\") ? "\\" : "/";
      const stamp = new Date().toISOString().replace(/[-:T]/g, "").slice(0, 14);
      setOutDir(`${res.path.replace(/[\\/]+$/, "")}${sep}wb-${stamp}`);
    }
  };

  const handlePickSpec = async () => {
    const res = await workbenchApi.pickSpecFile("选择已准备的 v4 task.json");
    if (res.error) {
      setError(res.error);
      return;
    }
    if (res.path) {
      setSpecPath(res.path);
      await previewSpec(res.path);
    }
  };

  const previewSpec = async (path: string) => {
    if (!path.trim()) return;
    setError(null);
    const res = await workbenchApi.previewSpecFile(path.trim());
    if (res.error) {
      setSpecTask(null);
      setSpecDigest("");
      setError(res.error);
      return;
    }
    setSpecTask(res.task ?? null);
    setSpecDigest(res.spec_sha256 ?? "");
  };

  const appendScopePath = (path: string) => {
    const existing = parseScopeLines(scopeText) ?? [];
    if (existing.includes(path)) return;
    setScopeText([...existing, path].join("\n"));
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
      planner: planner.trim(),
      builder: builder.trim(),
      reviewer: reviewer.trim() || undefined
    },
    verify:
      verifyKind === "command"
        ? {
            kind: "command",
            command: parsedArgv
          }
        : {
            kind: "go-test",
            package: pkgPath.trim(),
            test: testName.trim()
          }
  });

  const handlePreviewDigest = async () => {
    setError(null);
    const res = await workbenchApi.computeTaskDigest(buildFormTask());
    if (res.error) {
      setFormDigest("");
      setError(res.error);
      return;
    }
    setFormDigest(res.spec_sha256 ?? "");
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);
    setBusy(true);
    try {
      const req =
        mode === "spec"
          ? {
              repo: repo.trim(),
              out_dir: outDir.trim(),
              spec_path: specPath.trim()
            }
          : {
              repo: repo.trim(),
              out_dir: outDir.trim(),
              task: buildFormTask()
            };
      const res = await workbenchApi.init(req);
      if (res.error) {
        setError(res.error);
        return;
      }
      if (res.view) {
        onCreated(res.view);
      }
    } finally {
      setBusy(false);
    }
  };

  const renderAvailabilityHint = (id: string) => {
    if (!id) return null;
    const item = findAgent(id);
    if (!item) return null;
    if (item.available) {
      return (
        <span className="hint mono" title={item.resolved_path}>
          可用：{item.resolved_path || item.profile.command}
        </span>
      );
    }
    return (
      <span className="hint-warn">
        不可用：{item.error || `未找到命令 ${item.profile.command}`}
      </span>
    );
  };

  return (
    <div className="modal-backdrop" role="dialog" aria-modal="true" aria-label="新建工作台运行">
      <div className="modal-card">
        <div className="card-header">
          <h3 className="card-title">新建异构工作台运行（v4）</h3>
          <button type="button" className="btn" onClick={onClose} disabled={busy}>
            关闭
          </button>
        </div>

        <p className="hint" style={{ marginTop: 0 }}>
          初始化后停在 <span className="mono">intake</span> 阶段，等待触发只读 Planner 生成方案，不会立即修改仓库或创建工作树。
        </p>

        {error && (
          <div className="banner danger" style={{ margin: "0 0 14px" }}>
            <div className="banner-body">
              <div className="banner-title">
                [{error.code}] {error.message}
              </div>
              {error.detail && <div className="banner-detail">{error.detail}</div>}
            </div>
          </div>
        )}

        <form onSubmit={handleSubmit}>
          <div className="form-grid">
            <div className="form-field full">
              <label className="form-label">本地 Git 仓库目录</label>
              <div className="input-inline">
                <input
                  className="input mono"
                  value={repo}
                  onChange={(e) => setRepo(e.target.value)}
                  placeholder="点击右侧「浏览」选择本地 Git 仓库路径"
                  required
                />
                <button type="button" className="btn" onClick={handlePickRepo}>
                  浏览
                </button>
                <button type="button" className="btn" onClick={() => inspectRepoPath(repo)}>
                  探测 HEAD
                </button>
              </div>
              {repoInfo && (
                <div className="hint" style={{ marginTop: 4 }}>
                  分支：<span className="mono">{repoInfo.branch}</span> | HEAD：
                  <span className="mono">{repoInfo.head_sha.slice(0, 12)}</span> |{" "}
                  {repoInfo.clean ? (
                    <span className="pill success">工作树干净</span>
                  ) : (
                    <span className="pill danger">工作树有未提交改动（执行前需保持干净）</span>
                  )}{" "}
                  {repoInfo.has_go_mod ? (
                    <span className="pill primary">含 go.mod</span>
                  ) : verifyKind === "go-test" && mode === "form" ? (
                    <span className="pill warn">缺少 go.mod（go-test 模式需要 Go 模块）</span>
                  ) : (
                    <span className="pill">通用 Git 仓库</span>
                  )}
                </div>
              )}
            </div>

            <div className="form-field full">
              <label className="form-label">新建输出目录（须尚不存在且位于仓库外）</label>
              <div className="input-inline">
                <input
                  className="input mono"
                  value={outDir}
                  onChange={(e) => setOutDir(e.target.value)}
                  placeholder="点击「选父目录」生成尚不存在的新运行目录"
                  required
                />
                <button type="button" className="btn" onClick={handlePickOutParent}>
                  选父目录
                </button>
              </div>
            </div>
          </div>

          <div className="tabs" style={{ marginTop: 16 }}>
            <button
              type="button"
              className={`tab-btn ${mode === "form" ? "active" : ""}`}
              onClick={() => setMode("form")}
            >
              可视化填写任务（v4）
            </button>
            <button
              type="button"
              className={`tab-btn ${mode === "spec" ? "active" : ""}`}
              onClick={() => setMode("spec")}
            >
              导入已有 task.json（v4）
            </button>
          </div>

          {mode === "spec" ? (
            <div className="form-grid">
              <div className="form-field full">
                <label className="form-label">task.json 文件路径</label>
                <div className="input-inline">
                  <input
                    className="input mono"
                    value={specPath}
                    onChange={(e) => setSpecPath(e.target.value)}
                    placeholder="选择 UTF-8 无 BOM 的 schema_version=4 task.json"
                    required
                  />
                  <button type="button" className="btn" onClick={handlePickSpec}>
                    选择文件
                  </button>
                  <button type="button" className="btn" onClick={() => previewSpec(specPath)}>
                    校验预览
                  </button>
                </div>
              </div>
              {specTask && (
                <div className="form-field full">
                  <div className="card" style={{ background: "var(--surface-subtle)" }}>
                    <div className="kv-grid">
                      <div className="kv-label">任务 SHA-256</div>
                      <div className="kv-value mono">{specDigest}</div>
                      <div className="kv-label">需求简述</div>
                      <div className="kv-value">{specTask.brief}</div>
                      <div className="kv-label">验收标准</div>
                      <div className="kv-value">{specTask.acceptance}</div>
                      <div className="kv-label">角色绑定</div>
                      <div className="kv-value mono">
                        P: {specTask.roles.planner} · B: {specTask.roles.builder} · R:{" "}
                        {specTask.roles.reviewer || "跳过审查"}
                      </div>
                      <div className="kv-label">允许范围</div>
                      <div className="kv-value mono">
                        {specTask.scope && specTask.scope.length > 0
                          ? specTask.scope.join(", ")
                          : "（全仓库）"}
                      </div>
                      <div className="kv-label">验收方式</div>
                      <div className="kv-value mono">
                        {specTask.verify.kind === "go-test"
                          ? `go-test: ${specTask.verify.package} · ${specTask.verify.test}`
                          : `command: ${(specTask.verify.command ?? []).join(" ")}`}
                      </div>
                      <div className="kv-label">最大轮次</div>
                      <div className="kv-value mono">{specTask.max_attempts || 3}</div>
                    </div>
                  </div>
                </div>
              )}
            </div>
          ) : (
            <div className="form-grid">
              <div className="form-field full">
                <div className="card-header" style={{ marginBottom: 6 }}>
                  <label className="form-label">异构角色默认绑定（来自本机 ProbeAgents）</label>
                  <button
                    type="button"
                    className="btn"
                    style={{ padding: "3px 10px", fontSize: 12 }}
                    onClick={() => void loadAgents()}
                    disabled={agentsLoading}
                  >
                    {agentsLoading ? "探测中…" : "重新探测"}
                  </button>
                </div>
                <div className="role-grid">
                  <div className="form-field">
                    <label className="form-label">Planner（规划，只读）</label>
                    <select
                      className="select"
                      value={planner}
                      onChange={(e) => setPlanner(e.target.value)}
                      required
                    >
                      {plannerOptions.length === 0 && (
                        <option value="">（未探测到 Planner）</option>
                      )}
                      {plannerOptions.map((item) => (
                        <option key={item.profile.id} value={item.profile.id}>
                          {formatRoleOption(item)}
                        </option>
                      ))}
                    </select>
                    {renderAvailabilityHint(planner)}
                  </div>
                  <div className="form-field">
                    <label className="form-label">Builder（编码，Worktree 写入）</label>
                    <select
                      className="select"
                      value={builder}
                      onChange={(e) => setBuilder(e.target.value)}
                      required
                    >
                      {builderOptions.length === 0 && (
                        <option value="">（未探测到 Builder）</option>
                      )}
                      {builderOptions.map((item) => (
                        <option key={item.profile.id} value={item.profile.id}>
                          {formatRoleOption(item)}
                        </option>
                      ))}
                    </select>
                    {renderAvailabilityHint(builder)}
                  </div>
                  <div className="form-field">
                    <label className="form-label">Reviewer（审查，可选）</label>
                    <select
                      className="select"
                      value={reviewer}
                      onChange={(e) => setReviewer(e.target.value)}
                    >
                      <option value="">（跳过独立审查）</option>
                      {reviewerOptions.map((item) => (
                        <option key={item.profile.id} value={item.profile.id}>
                          {formatRoleOption(item)}
                        </option>
                      ))}
                    </select>
                    {renderAvailabilityHint(reviewer)}
                  </div>
                </div>
              </div>

              <div className="form-field full">
                <label className="form-label">需求简述（brief）</label>
                <input
                  className="input"
                  value={brief}
                  onChange={(e) => setBrief(e.target.value)}
                  placeholder="例如：为 calc 与 format 包补充边界处理与单元测试"
                  required
                />
              </div>

              <div className="form-field full">
                <label className="form-label">验收标准（acceptance）</label>
                <input
                  className="input"
                  value={acceptance}
                  onChange={(e) => setAcceptance(e.target.value)}
                  placeholder="例如：全部单元测试通过且不破坏现有公共 API"
                  required
                />
              </div>

              <div className="form-field">
                <label className="form-label">基准提交 SHA（40 位小写）</label>
                <input
                  className="input mono"
                  value={baseSHA}
                  onChange={(e) => setBaseSHA(e.target.value)}
                  placeholder="探测仓库 HEAD 后自动填充"
                  required
                />
              </div>

              <div className="form-field">
                <label className="form-label">最大编码轮次（1–10）</label>
                <input
                  className="input mono"
                  type="number"
                  min={1}
                  max={10}
                  value={maxAttempts}
                  onChange={(e) => setMaxAttempts(Math.max(1, Math.min(10, Number(e.target.value) || 3)))}
                />
              </div>

              <div className="form-field full">
                <label className="form-label">
                  允许改动路径前缀 scope（可选，每行一个 POSIX 相对路径；留空则允许全仓库）
                </label>
                <textarea
                  className="textarea mono"
                  style={{ minHeight: 58 }}
                  value={scopeText}
                  onChange={(e) => setScopeText(e.target.value)}
                  placeholder={"例如：\ninternal/calc\ninternal/format"}
                />
                {repoInfo && repoInfo.edit_paths && repoInfo.edit_paths.length > 0 && (
                  <div className="chip-row">
                    <span className="hint">快速添加：</span>
                    {repoInfo.edit_paths.slice(0, 8).map((p) => (
                      <button
                        key={p}
                        type="button"
                        className="chip mono"
                        onClick={() => appendScopePath(p)}
                      >
                        + {p}
                      </button>
                    ))}
                  </div>
                )}
              </div>

              <div className="form-field full">
                <label className="form-label">独立验收模式（verify.kind）</label>
                <div className="tabs" style={{ marginBottom: 6 }}>
                  <button
                    type="button"
                    className={`tab-btn ${verifyKind === "command" ? "active" : ""}`}
                    onClick={() => setVerifyKind("command")}
                  >
                    command（通用命令 argv）
                  </button>
                  <button
                    type="button"
                    className={`tab-btn ${verifyKind === "go-test" ? "active" : ""}`}
                    onClick={() => setVerifyKind("go-test")}
                  >
                    go-test（Go 定向测试）
                  </button>
                </div>

                {verifyKind === "command" ? (
                  <div>
                    <input
                      className="input mono"
                      value={verifyCommandText}
                      onChange={(e) => setVerifyCommandText(e.target.value)}
                      placeholder="例如：go test -count=1 ./..."
                      required
                    />
                    <div className="hint mono" style={{ marginTop: 4 }}>
                      argv 预览：{JSON.stringify(parsedArgv)}
                    </div>
                  </div>
                ) : (
                  <div className="form-grid">
                    <div className="form-field">
                      <label className="form-label">目标 Go 包（package）</label>
                      <input
                        className="input mono"
                        value={pkgPath}
                        onChange={(e) => setPkgPath(e.target.value)}
                        placeholder="例如：example.org/app/calc"
                        required
                      />
                    </div>
                    <div className="form-field">
                      <label className="form-label">目标顶层测试名（test）</label>
                      <input
                        className="input mono"
                        value={testName}
                        onChange={(e) => setTestName(e.target.value)}
                        placeholder="例如：TestAdd"
                        required
                      />
                    </div>
                  </div>
                )}
              </div>

              <div className="form-field full">
                <label className="form-label">任务摘要预览（SHA-256）</label>
                <div className="input-inline">
                  <button type="button" className="btn" onClick={handlePreviewDigest}>
                    校验并计算摘要
                  </button>
                  {formDigest && <span className="mono">{formDigest}</span>}
                </div>
              </div>
            </div>
          )}

          <div className="btn-row" style={{ justifyContent: "flex-end", marginTop: 18 }}>
            <button type="button" className="btn" onClick={onClose} disabled={busy}>
              取消
            </button>
            <button type="submit" className="btn primary" disabled={busy}>
              {busy ? "初始化中…" : "创建运行（进入 intake）"}
            </button>
          </div>
        </form>
      </div>
    </div>
  );
};
