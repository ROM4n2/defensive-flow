import React, { useState } from "react";
import { workbenchApi } from "./api";
import type { AppError, RepoInfo, RunView, Task } from "./types";

interface NewRunModalProps {
  onClose: () => void;
  onCreated: (view: RunView) => void;
}

export const NewRunModal: React.FC<NewRunModalProps> = ({ onClose, onCreated }) => {
  const [mode, setMode] = useState<"form" | "spec">("form");
  const [repo, setRepo] = useState("");
  const [repoInfo, setRepoInfo] = useState<RepoInfo | null>(null);
  const [outDir, setOutDir] = useState("");
  const [builder, setBuilder] = useState<"claude" | "codex">("claude");

  const [specPath, setSpecPath] = useState("");
  const [specDigest, setSpecDigest] = useState("");
  const [specTask, setSpecTask] = useState<Task | null>(null);

  const [brief, setBrief] = useState("");
  const [acceptance, setAcceptance] = useState("");
  const [adr, setAdr] = useState("");
  const [plan, setPlan] = useState("");
  const [baseSHA, setBaseSHA] = useState("");
  const [seedSHA, setSeedSHA] = useState("");
  const [editPath, setEditPath] = useState("");
  const [pkgPath, setPkgPath] = useState("");
  const [testName, setTestName] = useState("");
  const [formDigest, setFormDigest] = useState("");

  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<AppError | null>(null);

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
      if (!editPath && res.repo.edit_paths && res.repo.edit_paths.length > 0) {
        setEditPath(res.repo.edit_paths[0]);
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
    const res = await workbenchApi.pickSpecFile("选择已准备的 task.json");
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

  const buildFormTask = (): Task => ({
    schema_version: 1,
    revision: "1",
    brief: brief.trim(),
    acceptance: acceptance.trim(),
    adr: adr.trim(),
    plan: plan.trim(),
    base_sha: baseSHA.trim(),
    seed_sha: seedSHA.trim() || undefined,
    edit_path: editPath.trim(),
    package: pkgPath.trim(),
    test: testName.trim()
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
              builder,
              spec_path: specPath.trim()
            }
          : {
              repo: repo.trim(),
              out_dir: outDir.trim(),
              builder,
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

  return (
    <div className="modal-backdrop" role="dialog" aria-modal="true" aria-label="新建工作台运行">
      <div className="modal-card">
        <div className="card-header">
          <h3 className="card-title">新建工作台运行（v3）</h3>
          <button type="button" className="btn" onClick={onClose} disabled={busy}>
            关闭
          </button>
        </div>

        <p className="hint" style={{ marginTop: 0 }}>
          初始化后将停在「需求确认」闸门，不会立即创建工作树或调用执行器。仅对本人授权、可信、单模块 Go 练习仓库使用。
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
                  ) : (
                    <span className="pill danger">缺少 tracked go.mod</span>
                  )}
                </div>
              )}
            </div>

            <div className="form-field">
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

            <div className="form-field">
              <label className="form-label">执行器（单次运行固定不切换）</label>
              <select
                className="select"
                value={builder}
                onChange={(e) => setBuilder(e.target.value as "claude" | "codex")}
              >
                <option value="claude">Claude Code（默认）</option>
                <option value="codex">Codex CLI</option>
              </select>
            </div>
          </div>

          <div className="tabs" style={{ marginTop: 16 }}>
            <button
              type="button"
              className={`tab-btn ${mode === "form" ? "active" : ""}`}
              onClick={() => setMode("form")}
            >
              可视化填写任务
            </button>
            <button
              type="button"
              className={`tab-btn ${mode === "spec" ? "active" : ""}`}
              onClick={() => setMode("spec")}
            >
              导入已有 task.json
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
                    placeholder="选择 UTF-8 无 BOM 的 task.json"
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
                      <div className="kv-label">允许改动文件</div>
                      <div className="kv-value mono">{specTask.edit_path}</div>
                      <div className="kv-label">目标包 / 用例</div>
                      <div className="kv-value mono">
                        {specTask.package} · {specTask.test}
                      </div>
                    </div>
                  </div>
                </div>
              )}
            </div>
          ) : (
            <div className="form-grid">
              <div className="form-field full">
                <label className="form-label">需求简述（brief）</label>
                <input
                  className="input"
                  value={brief}
                  onChange={(e) => setBrief(e.target.value)}
                  placeholder="例如：升序排序副本，保留 nil 与非 nil 空切片区别"
                  required
                />
              </div>
              <div className="form-field full">
                <label className="form-label">验收标准（acceptance）</label>
                <input
                  className="input"
                  value={acceptance}
                  onChange={(e) => setAcceptance(e.target.value)}
                  placeholder="例如：TestEmpty 与全套测试通过，不改动输入"
                  required
                />
              </div>
              <div className="form-field">
                <label className="form-label">架构约束 / ADR</label>
                <input
                  className="input"
                  value={adr}
                  onChange={(e) => setAdr(e.target.value)}
                  placeholder="例如：只使用 Go 标准库"
                  required
                />
              </div>
              <div className="form-field">
                <label className="form-label">实现计划（plan）</label>
                <input
                  className="input"
                  value={plan}
                  onChange={(e) => setPlan(e.target.value)}
                  placeholder="例如：只修改 Sorted 的切片复制逻辑"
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
                <label className="form-label">可选预置失败提交 seed_sha</label>
                <input
                  className="input mono"
                  value={seedSHA}
                  onChange={(e) => setSeedSHA(e.target.value)}
                  placeholder="留空则首轮直接调用 Builder"
                />
              </div>
              <div className="form-field">
                <label className="form-label">允许改动的唯一 .go 文件</label>
                {repoInfo && repoInfo.edit_paths && repoInfo.edit_paths.length > 0 ? (
                  <select
                    className="select mono"
                    value={editPath}
                    onChange={(e) => setEditPath(e.target.value)}
                    required
                  >
                    {repoInfo.edit_paths.map((p) => (
                      <option key={p} value={p}>
                        {p}
                      </option>
                    ))}
                  </select>
                ) : (
                  <input
                    className="input mono"
                    value={editPath}
                    onChange={(e) => setEditPath(e.target.value)}
                    placeholder="例如：sort.go"
                    required
                  />
                )}
              </div>
              <div className="form-field">
                <label className="form-label">目标 Go 包导入路径（package）</label>
                <input
                  className="input mono"
                  value={pkgPath}
                  onChange={(e) => setPkgPath(e.target.value)}
                  placeholder="例如：example.org/sorttrial"
                  required
                />
              </div>
              <div className="form-field">
                <label className="form-label">目标顶层测试名（test）</label>
                <input
                  className="input mono"
                  value={testName}
                  onChange={(e) => setTestName(e.target.value)}
                  placeholder="例如：TestEmpty"
                  required
                />
              </div>
              <div className="form-field">
                <label className="form-label">任务摘要预览（SHA-256）</label>
                <div className="input-inline">
                  <button type="button" className="btn" onClick={handlePreviewDigest}>
                    校验并计算摘要
                  </button>
                  {formDigest && <span className="mono">{formDigest.slice(0, 16)}…</span>}
                </div>
              </div>
            </div>
          )}

          <div className="btn-row" style={{ justifyContent: "flex-end", marginTop: 18 }}>
            <button type="button" className="btn" onClick={onClose} disabled={busy}>
              取消
            </button>
            <button type="submit" className="btn primary" disabled={busy}>
              {busy ? "初始化中…" : "创建运行（进入确认闸门）"}
            </button>
          </div>
        </form>
      </div>
    </div>
  );
};
