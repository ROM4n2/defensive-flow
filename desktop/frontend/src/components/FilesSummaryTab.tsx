import React, { useEffect, useState } from "react";
import { FileCode, FileText, Image as ImageIcon, X } from "lucide-react";
import { Highlight, themes, type Language } from "prism-react-renderer";
import ReactMarkdown from "react-markdown";
import remarkGfm from "remark-gfm";
import { workbenchApi } from "../api";
import type {
  ArtifactCategory,
  FileContentView,
  FileScope,
  RunArtifactsResult,
  WorkspaceFileEntry
} from "../types";

interface FilesSummaryTabProps {
  runDir: string;
  artifacts: RunArtifactsResult | null;
  artifactsLoading: boolean;
  onRefreshArtifacts: () => void;
  demoEntries?: WorkspaceFileEntry[];
  demoFiles?: Record<string, FileContentView>;
}

interface OpenFileTab {
  scope: FileScope;
  path: string;
  name: string;
}

const CAT_META: Record<ArtifactCategory, { label: string; cls: string }> = {
  plan: { label: "计划", cls: "jade" },
  doc: { label: "文档", cls: "" },
  image: { label: "图片", cls: "amber" },
  review: { label: "审查", cls: "red" },
  contract: { label: "清单", cls: "" },
  output: { label: "输出", cls: "" }
};

function prismLang(file: FileContentView): Language {
  const l = (file.language ?? "").toLowerCase();
  if (l === "go") return "go";
  if (l === "typescript") return "tsx";
  if (l === "javascript") return "jsx";
  if (l === "json") return "json";
  if (l === "css") return "css";
  if (l === "yaml") return "yaml";
  if (l === "python") return "python";
  if (l === "shell") return "bash";
  return "typescript";
}

function formatBytes(n: number): string {
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`;
  return `${(n / (1024 * 1024)).toFixed(1)} MB`;
}

export const FilesSummaryTab: React.FC<FilesSummaryTabProps> = ({
  runDir,
  artifacts,
  artifactsLoading,
  demoEntries,
  demoFiles
}) => {
  const [subTab, setSubTab] = useState<"summary" | "files">("summary");
  const [query, setQuery] = useState("");
  const [entries, setEntries] = useState<WorkspaceFileEntry[]>([]);
  const [filesLoading, setFilesLoading] = useState(false);

  const [openTabs, setOpenTabs] = useState<OpenFileTab[]>([]);
  const [activeKey, setActiveKey] = useState<string>("");
  const [fileCache, setFileCache] = useState<Record<string, FileContentView>>({});
  const [fileError, setFileError] = useState("");

  useEffect(() => {
    if (!runDir || subTab !== "files") return;
    if (demoEntries) {
      const q = query.trim().toLowerCase();
      setEntries(q ? demoEntries.filter((e) => e.path.toLowerCase().includes(q)) : demoEntries);
      return;
    }
    let cancelled = false;
    setFilesLoading(true);
    workbenchApi
      .listWorkspaceFiles({ run_dir: runDir, query: query.trim() || undefined })
      .then((res) => {
        if (!cancelled && res.result) {
          setEntries(res.result.entries.filter((e) => !e.is_dir));
        }
      })
      .finally(() => {
        if (!cancelled) setFilesLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [runDir, query, subTab, demoEntries]);

  const openFile = async (scope: FileScope, path: string, name?: string) => {
    const key = `${scope}:${path}`;
    const label = name || path.split("/").pop() || path;
    setSubTab("files");
    setFileError("");
    setOpenTabs((prev) =>
      prev.some((t) => `${t.scope}:${t.path}` === key) ? prev : [...prev, { scope, path, name: label }]
    );
    setActiveKey(key);
    if (fileCache[key]) return;
    if (demoFiles && demoFiles[key]) {
      setFileCache((prev) => ({ ...prev, [key]: demoFiles[key] }));
      return;
    }
    const res = await workbenchApi.readWorkspaceFile({ scope, run_dir: runDir, path });
    if (res.error) {
      setFileError(res.error.message);
      return;
    }
    if (res.file) {
      setFileCache((prev) => ({ ...prev, [key]: res.file! }));
    }
  };

  const closeTab = (key: string) => {
    setOpenTabs((prev) => {
      const next = prev.filter((t) => `${t.scope}:${t.path}` !== key);
      if (activeKey === key) {
        setActiveKey(next.length ? `${next[next.length - 1].scope}:${next[next.length - 1].path}` : "");
      }
      return next;
    });
  };

  const currentFile = activeKey ? fileCache[activeKey] : undefined;
  const summary = artifacts?.summary;

  return (
    <div className="tab-pane">
      <div className="sub-toolbar">
        <div className="seg-group">
          <button
            className={`seg-btn${subTab === "summary" ? " active" : ""}`}
            type="button"
            onClick={() => setSubTab("summary")}
          >
            摘要与产物
          </button>
          <button
            className={`seg-btn${subTab === "files" ? " active" : ""}`}
            type="button"
            onClick={() => setSubTab("files")}
          >
            仓库文件
          </button>
        </div>
        {artifacts && (
          <span className="muted-sm">{artifacts.artifacts.length} 项产物</span>
        )}
      </div>

      {subTab === "summary" ? (
        <div className="rt-scroll">
          {artifactsLoading && !artifacts && <div className="empty-state">正在汇总运行摘要…</div>}
          {summary && (
            <>
              <div className="digest-grid">
                <div className="digest-card">
                  <div className="digest-label">当前阶段</div>
                  <div className="digest-value">{summary.stage}</div>
                </div>
                <div className="digest-card">
                  <div className="digest-label">方案版本</div>
                  <div className="digest-value">第 {summary.plan_revision || 0} 版</div>
                </div>
                <div className="digest-card">
                  <div className="digest-label">实现轮次</div>
                  <div className="digest-value">{summary.attempt_count || 0} 轮</div>
                </div>
                <div className="digest-card">
                  <div className="digest-label">验收 / 审查</div>
                  <div
                    className={`digest-value${summary.latest_verify_passed === true ? " jade" : summary.latest_verify_passed === false ? " red" : ""}`}
                  >
                    {summary.latest_verify_passed === undefined
                      ? "未执行"
                      : summary.latest_verify_passed
                        ? summary.latest_review_verdict === "approve"
                          ? "全绿 · 审查通过"
                          : "验收通过"
                        : "验收未通过"}
                  </div>
                </div>
              </div>

              <div className="digest-card" style={{ marginBottom: 14 }}>
                <div className="digest-label">验收标准</div>
                <div className="digest-text">{summary.acceptance || "—"}</div>
              </div>
            </>
          )}

          <div className="sec-title">输出内容与关联文档（点击直接预览）</div>
          <div className="artifact-list">
            {(artifacts?.artifacts ?? []).map((item) => {
              const meta = CAT_META[item.category] ?? CAT_META.output;
              return (
                <button
                  key={`${item.scope}:${item.path}`}
                  className="artifact-row"
                  type="button"
                  onClick={() => openFile(item.scope, item.path, item.title)}
                >
                  <div className="artifact-left">
                    <span className={`pill${meta.cls ? " " + meta.cls : ""}`}>{meta.label}</span>
                    <div className="min-w-0">
                      <div className="artifact-name">{item.title}</div>
                      <div className="artifact-path mono">{item.path}</div>
                    </div>
                  </div>
                  <span className="muted-sm">{formatBytes(item.size)}</span>
                </button>
              );
            })}
            {!artifactsLoading && (artifacts?.artifacts?.length ?? 0) === 0 && (
              <div className="empty-state">暂无可预览的产物文件。</div>
            )}
          </div>
        </div>
      ) : (
        <div className="files-split">
          <div className="file-tree">
            <div className="tree-search-wrap">
              <input
                className="tree-search"
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                placeholder="过滤文件名…"
              />
            </div>
            <div className="tree-list">
              {filesLoading && entries.length === 0 && (
                <div className="muted-sm" style={{ padding: 8 }}>加载中…</div>
              )}
              {entries.map((entry) => {
                const key = `repo:${entry.path}`;
                return (
                  <button
                    key={key}
                    type="button"
                    className={`tree-item${activeKey === key ? " active" : ""}`}
                    title={entry.path}
                    onClick={() => openFile("repo", entry.path, entry.name)}
                  >
                    {entry.kind === "image" ? (
                      <ImageIcon size={12} />
                    ) : entry.kind === "markdown" ? (
                      <FileText size={12} />
                    ) : (
                      <FileCode size={12} />
                    )}
                    <span className="truncate">{entry.path}</span>
                  </button>
                );
              })}
            </div>
          </div>

          <div className="file-viewer">
            {openTabs.length > 0 && (
              <div className="open-tabs">
                {openTabs.map((t) => {
                  const key = `${t.scope}:${t.path}`;
                  return (
                    <button
                      key={key}
                      type="button"
                      className={`open-tab${activeKey === key ? " active" : ""}`}
                      onClick={() => setActiveKey(key)}
                    >
                      <span>{t.name}</span>
                      <span
                        className="close-x"
                        onClick={(e) => {
                          e.stopPropagation();
                          closeTab(key);
                        }}
                      >
                        <X size={11} />
                      </span>
                    </button>
                  );
                })}
              </div>
            )}

            <div className="viewer-content">
              {fileError && <div className="empty-state error-text">{fileError}</div>}
              {!fileError && !currentFile && (
                <div className="empty-state">从左侧选择文件，或从「摘要与产物」点击文档预览。</div>
              )}
              {currentFile && (
                <>
                  <div className="viewer-path mono">
                    {currentFile.scope}:{currentFile.path} · {formatBytes(currentFile.total_bytes)}
                    {currentFile.truncated ? " · 已截断" : ""}
                  </div>
                  {currentFile.kind === "image" && currentFile.data_base64 ? (
                    <div className="img-stage">
                      <img
                        src={`data:${currentFile.mime_type || "image/png"};base64,${currentFile.data_base64}`}
                        alt={currentFile.name}
                      />
                    </div>
                  ) : currentFile.kind === "markdown" ? (
                    <div className="md-doc">
                      <ReactMarkdown remarkPlugins={[remarkGfm]}>
                        {currentFile.content ?? ""}
                      </ReactMarkdown>
                    </div>
                  ) : currentFile.binary ? (
                    <div className="empty-state">二进制文件（暂不支持文本预览）。</div>
                  ) : (
                    <Highlight
                      theme={themes.github}
                      code={currentFile.content ?? ""}
                      language={prismLang(currentFile)}
                    >
                      {({ className, style, tokens, getLineProps, getTokenProps }) => (
                        <pre className={`${className} code-block`} style={{ ...style, background: "transparent" }}>
                          {tokens.map((line, i) => (
                            <div key={i} {...getLineProps({ line })}>
                              <span className="code-ln">{i + 1}</span>
                              {line.map((token, key) => (
                                <span key={key} {...getTokenProps({ token })} />
                              ))}
                            </div>
                          ))}
                        </pre>
                      )}
                    </Highlight>
                  )}
                </>
              )}
            </div>
          </div>
        </div>
      )}
    </div>
  );
};
