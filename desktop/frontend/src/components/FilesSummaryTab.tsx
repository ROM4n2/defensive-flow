import React, { useCallback, useEffect, useMemo, useState } from "react";
import {
  ChevronDown,
  ChevronRight,
  FileCode,
  FileText,
  Folder,
  FolderOpen,
  Image as ImageIcon,
  X
} from "lucide-react";
import { Highlight, themes, type Language } from "prism-react-renderer";
import { workbenchApi } from "../api";
import type {
  FileContentView,
  FileScope,
  WorkspaceFileEntry
} from "../types";
import { MarkdownViewerEditor } from "./MarkdownViewerEditor";

interface FilesSummaryTabProps {
  repo?: string;
  openFileRequest?: { path: string; nonce: number } | null;
  demoEntries?: WorkspaceFileEntry[];
  demoFiles?: Record<string, FileContentView>;
}

interface OpenFileTab {
  scope: FileScope;
  path: string;
  name: string;
}

interface TreeNode {
  name: string;
  path: string;
  isDir: boolean;
  kind: string;
  children: TreeNode[];
}

function formatBytes(n: number): string {
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`;
  return `${(n / (1024 * 1024)).toFixed(1)} MB`;
}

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

function buildSearchTree(entries: WorkspaceFileEntry[]): TreeNode[] {
  const root: TreeNode = { name: "", path: "", isDir: true, kind: "dir", children: [] };
  const byPath = new Map<string, TreeNode>([["", root]]);
  const ensureDir = (dirPath: string): TreeNode => {
    const existing = byPath.get(dirPath);
    if (existing) return existing;
    const parts = dirPath.split("/").filter(Boolean);
    const parent = ensureDir(parts.slice(0, -1).join("/"));
    const node: TreeNode = { name: parts[parts.length - 1], path: dirPath, isDir: true, kind: "dir", children: [] };
    parent.children.push(node);
    byPath.set(dirPath, node);
    return node;
  };
  for (const e of entries) {
    const norm = e.path.replace(/\\/g, "/").replace(/^\/+|\/+$/g, "");
    if (!norm) continue;
    if (e.is_dir) {
      ensureDir(norm);
      continue;
    }
    if (byPath.has(norm)) continue;
    const parts = norm.split("/");
    const parent = ensureDir(parts.slice(0, -1).join("/"));
    const node: TreeNode = { name: e.name || parts[parts.length - 1], path: norm, isDir: false, kind: e.kind, children: [] };
    parent.children.push(node);
    byPath.set(norm, node);
  }
  const sortNodes = (nodes: TreeNode[]) => {
    nodes.sort((a, b) => (a.isDir !== b.isDir ? (a.isDir ? -1 : 1) : a.name.localeCompare(b.name, "zh-CN", { sensitivity: "base" })));
    for (const n of nodes) if (n.isDir) sortNodes(n.children);
  };
  sortNodes(root.children);
  return root.children;
}

export const FilesSummaryTab: React.FC<FilesSummaryTabProps> = ({
  repo,
  openFileRequest,
  demoEntries,
  demoFiles
}) => {
  const [query, setQuery] = useState("");
  const [dirCache, setDirCache] = useState<Record<string, WorkspaceFileEntry[]>>({});
  const [loadingDirs, setLoadingDirs] = useState<Record<string, boolean>>({});
  const [searchEntries, setSearchEntries] = useState<WorkspaceFileEntry[]>([]);
  const [searchLoading, setSearchLoading] = useState(false);
  const [expandedDirs, setExpandedDirs] = useState<Record<string, boolean>>({});

  const [openTabs, setOpenTabs] = useState<OpenFileTab[]>([]);
  const [activeKey, setActiveKey] = useState<string>("");
  const [fileCache, setFileCache] = useState<Record<string, FileContentView>>({});
  const [fileError, setFileError] = useState("");
  const [savingFile, setSavingFile] = useState(false);

  const repoScopeKey = repo ?? "";

  // 切换项目时重置懒加载目录缓存。
  useEffect(() => {
    setDirCache({});
    setExpandedDirs({});
    setSearchEntries([]);
  }, [repoScopeKey]);

  const loadDir = useCallback(
    async (dirPath: string) => {
      if (demoEntries || !repo) return;
      setLoadingDirs((prev) => ({ ...prev, [dirPath]: true }));
      try {
        const res = await workbenchApi.listWorkspaceFiles({
          repo,
          dir: dirPath || undefined,
          shallow: true
        });
        if (res.result) {
          setDirCache((prev) => ({ ...prev, [dirPath]: res.result!.entries }));
        }
      } finally {
        setLoadingDirs((prev) => ({ ...prev, [dirPath]: false }));
      }
    },
    [demoEntries, repo]
  );

  // 打开仓库文件标签时懒加载根目录直接子项。
  useEffect(() => {
    if (query.trim() || demoEntries) return;
    if (!dirCache[""]) {
      void loadDir("");
    }
  }, [query, demoEntries, dirCache, loadDir]);

  // 搜索时走递归过滤查询。
  useEffect(() => {
    const q = query.trim();
    if (!q) return;
    if (demoEntries) {
      const lower = q.toLowerCase();
      setSearchEntries(demoEntries.filter((e) => e.path.toLowerCase().includes(lower)));
      return;
    }
    if (!repo) return;
    let cancelled = false;
    setSearchLoading(true);
    workbenchApi
      .listWorkspaceFiles({
        repo,
        query: q
      })
      .then((res) => {
        if (!cancelled && res.result) setSearchEntries(res.result.entries);
      })
      .finally(() => {
        if (!cancelled) setSearchLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [query, demoEntries, repo]);

  const openFile = useCallback(
    async (scope: FileScope, path: string, name?: string) => {
      const key = `${scope}:${path}`;
      const label = name || path.split("/").pop() || path;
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
      if (!repo) return;
      const res = await workbenchApi.readWorkspaceFile({
        repo,
        path
      });
      if (res.error) {
        setFileError(res.error.message);
        return;
      }
      if (res.file) {
        setFileCache((prev) => ({ ...prev, [key]: res.file! }));
      }
    },
    [demoFiles, fileCache, repo]
  );

  // 响应 Git Graph「打开文件」联动请求。
  useEffect(() => {
    if (!openFileRequest?.path) return;
    void openFile("repo", openFileRequest.path);
  }, [openFileRequest?.nonce, openFileRequest?.path, openFile]);

  const handleSaveFile = async (file: FileContentView, nextContent: string) => {
    if (!repo) return;
    setSavingFile(true);
    setFileError("");
    try {
      const res = await workbenchApi.writeWorkspaceFile({
        repo,
        path: file.path,
        content: nextContent
      });
      if (res.error) {
        setFileError(res.error.message);
        return;
      }
      if (res.file) {
        setFileCache((prev) => ({ ...prev, [`${file.scope}:${file.path}`]: res.file! }));
      }
    } finally {
      setSavingFile(false);
    }
  };

  const toggleDir = (dirPath: string) => {
    const nextOpen = !expandedDirs[dirPath];
    setExpandedDirs((prev) => ({ ...prev, [dirPath]: nextOpen }));
    if (nextOpen && !demoEntries && !dirCache[dirPath]) {
      void loadDir(dirPath);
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

  const searching = query.trim().length > 0;
  const searchTree = useMemo(() => buildSearchTree(searching ? searchEntries : demoEntries ?? []), [searching, searchEntries, demoEntries]);

  const renderLazyDir = (dirPath: string, depth: number): React.ReactNode => {
    const items = dirCache[dirPath] ?? [];
    if (loadingDirs[dirPath] && items.length === 0) {
      return (
        <div className="muted-sm" style={{ paddingLeft: 14 + depth * 12, paddingTop: 3, paddingBottom: 3 }}>
          加载中…
        </div>
      );
    }
    return items.map((entry) => {
      const padLeft = 8 + depth * 12;
      if (entry.is_dir) {
        const isOpen = Boolean(expandedDirs[entry.path]);
        return (
          <React.Fragment key={`dir:${entry.path}`}>
            <button
              type="button"
              className="tree-item tree-dir"
              style={{ paddingLeft: padLeft }}
              title={entry.path}
              onClick={() => toggleDir(entry.path)}
            >
              {isOpen ? <ChevronDown size={12} /> : <ChevronRight size={12} />}
              {isOpen ? <FolderOpen size={13} className="tree-folder-icon" /> : <Folder size={13} className="tree-folder-icon" />}
              <span className="truncate">{entry.name}</span>
            </button>
            {isOpen && renderLazyDir(entry.path, depth + 1)}
          </React.Fragment>
        );
      }
      const key = `repo:${entry.path}`;
      return (
        <button
          key={key}
          type="button"
          className={`tree-item${activeKey === key ? " active" : ""}`}
          style={{ paddingLeft: padLeft + 14 }}
          title={entry.path}
          onClick={() => void openFile("repo", entry.path, entry.name)}
        >
          {entry.kind === "image" ? <ImageIcon size={12} /> : entry.kind === "markdown" ? <FileText size={12} /> : <FileCode size={12} />}
          <span className="truncate">{entry.name}</span>
        </button>
      );
    });
  };

  const renderTreeNodes = (nodes: TreeNode[], depth: number): React.ReactNode =>
    nodes.map((node) => {
      const padLeft = 8 + depth * 12;
      if (node.isDir) {
        const isOpen = searching || Boolean(expandedDirs[node.path]);
        return (
          <React.Fragment key={`sdir:${node.path}`}>
            <button
              type="button"
              className="tree-item tree-dir"
              style={{ paddingLeft: padLeft }}
              title={node.path}
              onClick={() => toggleDir(node.path)}
            >
              {isOpen ? <ChevronDown size={12} /> : <ChevronRight size={12} />}
              {isOpen ? <FolderOpen size={13} className="tree-folder-icon" /> : <Folder size={13} className="tree-folder-icon" />}
              <span className="truncate">{node.name}</span>
            </button>
            {isOpen && renderTreeNodes(node.children, depth + 1)}
          </React.Fragment>
        );
      }
      const key = `repo:${node.path}`;
      return (
        <button
          key={key}
          type="button"
          className={`tree-item${activeKey === key ? " active" : ""}`}
          style={{ paddingLeft: padLeft + 14 }}
          title={node.path}
          onClick={() => void openFile("repo", node.path, node.name)}
        >
          {node.kind === "image" ? <ImageIcon size={12} /> : node.kind === "markdown" ? <FileText size={12} /> : <FileCode size={12} />}
          <span className="truncate">{node.name}</span>
        </button>
      );
    });

  const currentFile = activeKey ? fileCache[activeKey] : undefined;

  return (
    <div className="tab-pane">
      <div className="files-split">
          <div className="file-tree">
            <div className="tree-search-wrap">
              <input className="tree-search" value={query} onChange={(e) => setQuery(e.target.value)} placeholder="搜索文件名…" />
            </div>
            <div className="tree-list">
              {searching || demoEntries ? (
                searchLoading ? <div className="muted-sm" style={{ padding: 8 }}>搜索中…</div> : renderTreeNodes(searchTree, 0)
              ) : (
                renderLazyDir("", 0)
              )}
            </div>
          </div>

          <div className="file-viewer">
            {openTabs.length > 0 && (
              <div className="open-tabs">
                {openTabs.map((t) => {
                  const key = `${t.scope}:${t.path}`;
                  return (
                    <button key={key} type="button" className={`open-tab${activeKey === key ? " active" : ""}`} onClick={() => setActiveKey(key)}>
                      <span>{t.name}</span>
                      <span className="close-x" onClick={(e) => { e.stopPropagation(); closeTab(key); }}>
                        <X size={11} />
                      </span>
                    </button>
                  );
                })}
              </div>
            )}

            <div className="viewer-content">
              {fileError && <div className="empty-state error-text">{fileError}</div>}
              {!fileError && !currentFile && <div className="empty-state">展开左侧文件夹并选择文件进行查看或编辑。</div>}
              {currentFile && (
                <>
                  <div className="viewer-path mono">
                    {currentFile.scope}:{currentFile.path} · {formatBytes(currentFile.total_bytes)}
                    {currentFile.truncated ? " · 已截断" : ""}
                  </div>
                  {currentFile.kind === "image" && currentFile.data_base64 ? (
                    <div className="img-stage">
                      <img src={`data:${currentFile.mime_type || "image/png"};base64,${currentFile.data_base64}`} alt={currentFile.name} />
                    </div>
                  ) : currentFile.kind === "markdown" ? (
                    <MarkdownViewerEditor
                      fileKey={`${currentFile.scope}:${currentFile.path}`}
                      content={currentFile.content ?? ""}
                      readOnly={currentFile.scope !== "repo" || Boolean(demoFiles) || currentFile.truncated}
                      saving={savingFile}
                      onSave={(next) => handleSaveFile(currentFile, next)}
                    />
                  ) : currentFile.binary ? (
                    <div className="empty-state">二进制文件（暂不支持文本预览）。</div>
                  ) : (
                    <Highlight theme={themes.github} code={currentFile.content ?? ""} language={prismLang(currentFile)}>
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
    </div>
  );
};
