import React, { useMemo, useState } from "react";
import { ChevronDown, ChevronRight } from "lucide-react";
import { Highlight, themes, type Language } from "prism-react-renderer";
import type { AttemptView, DiffView } from "../types";

interface DiffViewerTabProps {
  attempts: AttemptView[];
  selectedAttempt: number;
  against: "base" | "prev";
  diff: DiffView | null;
  loading: boolean;
  error?: string;
  onChangeAttempt: (attempt: number) => void;
  onChangeAgainst: (against: "base" | "prev") => void;
}

interface ParsedHunkLine {
  kind: "hunk" | "add" | "del" | "ctx";
  oldLine?: number;
  newLine?: number;
  text: string;
}

interface ParsedFilePatch {
  path: string;
  lines: ParsedHunkLine[];
}

function guessLanguage(filePath: string): Language {
  const lower = filePath.toLowerCase();
  if (lower.endsWith(".go")) return "go";
  if (lower.endsWith(".ts") || lower.endsWith(".tsx")) return "tsx";
  if (lower.endsWith(".js") || lower.endsWith(".jsx")) return "jsx";
  if (lower.endsWith(".json")) return "json";
  if (lower.endsWith(".css")) return "css";
  if (lower.endsWith(".md")) return "markdown";
  if (lower.endsWith(".yml") || lower.endsWith(".yaml")) return "yaml";
  if (lower.endsWith(".py")) return "python";
  if (lower.endsWith(".sh")) return "bash";
  return "typescript";
}

function parseUnifiedDiff(patch: string): Map<string, ParsedFilePatch> {
  const map = new Map<string, ParsedFilePatch>();
  if (!patch) return map;
  const rows = patch.split(/\r?\n/);
  let current: ParsedFilePatch | null = null;
  let oldNo = 0;
  let newNo = 0;

  for (const row of rows) {
    if (row.startsWith("diff --git ")) {
      const m = row.match(/ b\/(.+)$/);
      const filePath = m ? m[1] : row;
      current = { path: filePath, lines: [] };
      map.set(filePath, current);
      continue;
    }
    if (!current) continue;
    if (row.startsWith("+++ b/")) {
      const renamed = row.slice(6);
      if (renamed && renamed !== current.path) {
        map.delete(current.path);
        current.path = renamed;
        map.set(renamed, current);
      }
      continue;
    }
    if (row.startsWith("--- ") || row.startsWith("index ") || row.startsWith("new file ") || row.startsWith("deleted file ")) {
      continue;
    }
    if (row.startsWith("@@ ")) {
      const m = row.match(/@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@/);
      if (m) {
        oldNo = Number(m[1]);
        newNo = Number(m[2]);
      }
      current.lines.push({ kind: "hunk", text: row });
      continue;
    }
    if (row.startsWith("+")) {
      current.lines.push({ kind: "add", newLine: newNo++, text: row.slice(1) });
    } else if (row.startsWith("-")) {
      current.lines.push({ kind: "del", oldLine: oldNo++, text: row.slice(1) });
    } else if (row.startsWith(" ")) {
      current.lines.push({
        kind: "ctx",
        oldLine: oldNo++,
        newLine: newNo++,
        text: row.slice(1)
      });
    }
  }
  return map;
}

export const DiffViewerTab: React.FC<DiffViewerTabProps> = ({
  attempts,
  selectedAttempt,
  against,
  diff,
  loading,
  error,
  onChangeAttempt,
  onChangeAgainst
}) => {
  const [closedFiles, setClosedFiles] = useState<Record<string, boolean>>({});

  const parsedMap = useMemo(() => parseUnifiedDiff(diff?.patch ?? ""), [diff?.patch]);

  const totals = useMemo(() => {
    let add = 0;
    let del = 0;
    for (const f of diff?.files ?? []) {
      add += f.additions;
      del += f.deletions;
    }
    return { add, del };
  }, [diff?.files]);

  return (
    <div className="tab-pane">
      <div className="sub-toolbar">
        <div className="seg-group">
          <button
            className={`seg-btn${against === "base" ? " active" : ""}`}
            type="button"
            onClick={() => onChangeAgainst("base")}
          >
            对比基准 (base)
          </button>
          <button
            className={`seg-btn${against === "prev" ? " active" : ""}`}
            type="button"
            onClick={() => onChangeAgainst("prev")}
          >
            对比上一轮 (prev)
          </button>
        </div>

        <div className="sub-toolbar-right">
          {attempts.length > 0 && (
            <select
              className="compact-select"
              value={selectedAttempt}
              onChange={(e) => onChangeAttempt(Number(e.target.value))}
            >
              {attempts.map((a) => (
                <option key={a.attempt} value={a.attempt}>
                  第 {a.attempt} 轮 · {a.candidate.slice(0, 7)}
                </option>
              ))}
            </select>
          )}
          {diff && (
            <span className="diff-summary">
              {diff.files.length} 文件 · <span className="add-num">+{totals.add}</span>{" "}
              <span className="del-num">-{totals.del}</span>
            </span>
          )}
        </div>
      </div>

      <div className="rt-scroll">
        {loading && !diff && <div className="empty-state">正在读取提交差异…</div>}
        {error && <div className="empty-state error-text">{error}</div>}
        {!loading && !error && (!diff || diff.files.length === 0) && (
          <div className="empty-state">当前轮次尚无候选提交差异可展示。</div>
        )}
        {diff?.truncated && (
          <div className="notice-bar">补丁超过单次上限，已按安全边界截断显示。</div>
        )}

        {diff?.files.map((file, idx) => {
          const isOpen = !(closedFiles[file.path] ?? idx > 0);
          const parsed = parsedMap.get(file.path);
          const lang = guessLanguage(file.path);
          return (
            <div className="diff-file" key={file.path}>
              <button
                className="diff-file-head"
                type="button"
                onClick={() =>
                  setClosedFiles((prev) => ({ ...prev, [file.path]: isOpen }))
                }
              >
                <span className="diff-file-name mono">
                  {isOpen ? <ChevronDown size={13} /> : <ChevronRight size={13} />}
                  <span>{file.path}</span>
                  {file.binary && <span className="pill">二进制</span>}
                </span>
                <span>
                  <span className="add-num">+{file.additions}</span>{" "}
                  <span className="del-num">-{file.deletions}</span>
                </span>
              </button>

              {isOpen && parsed && parsed.lines.length > 0 && (
                <div className="diff-table-wrap">
                  <table className="diff-table">
                    <tbody>
                      {parsed.lines.map((line, lineIdx) => {
                        if (line.kind === "hunk") {
                          return (
                            <tr className="diff-row-hunk" key={lineIdx}>
                              <td className="ln" />
                              <td className="ln" />
                              <td className="code-cell">{line.text}</td>
                            </tr>
                          );
                        }
                        return (
                          <tr className={`diff-row-${line.kind}`} key={lineIdx}>
                            <td className="ln">{line.oldLine ?? ""}</td>
                            <td className="ln">{line.newLine ?? ""}</td>
                            <td className="code-cell">
                              <span className="diff-sign">
                                {line.kind === "add" ? "+" : line.kind === "del" ? "-" : " "}
                              </span>
                              <Highlight
                                theme={themes.github}
                                code={line.text || " "}
                                language={lang}
                              >
                                {({ tokens, getTokenProps }) => (
                                  <>
                                    {tokens[0]?.map((token, ti) => (
                                      <span key={ti} {...getTokenProps({ token })} />
                                    ))}
                                  </>
                                )}
                              </Highlight>
                            </td>
                          </tr>
                        );
                      })}
                    </tbody>
                  </table>
                </div>
              )}
            </div>
          );
        })}
      </div>
    </div>
  );
};
