import React, { useEffect, useState } from "react";
import { workbenchApi } from "./api";
import type { AppError, AttemptView, DiffView, RunView } from "./types";

interface DiffTabProps {
  view: RunView;
  currentAttempt?: AttemptView;
  onError: (err: AppError) => void;
}

function shortSHA(sha?: string): string {
  if (!sha) return "—";
  return sha.length > 12 ? sha.slice(0, 12) : sha;
}

function statusPillClass(status: string): string {
  switch (status.toUpperCase()) {
    case "A":
      return "pill success";
    case "D":
      return "pill danger";
    case "R":
      return "pill warn";
    default:
      return "pill primary";
  }
}

export const DiffTab: React.FC<DiffTabProps> = ({ view, currentAttempt, onError }) => {
  const [against, setAgainst] = useState<"base" | "prev">("base");
  const [filterPath, setFilterPath] = useState<string>("");
  const [diff, setDiff] = useState<DiffView | null>(null);
  const [loading, setLoading] = useState(false);

  const canComparePrev = (currentAttempt?.attempt ?? 0) > 1;
  const effectiveAgainst: "base" | "prev" = canComparePrev ? against : "base";

  useEffect(() => {
    if (!currentAttempt || view.mode !== "workbench") {
      setDiff(null);
      return;
    }
    let cancelled = false;
    setLoading(true);
    void workbenchApi
      .readCandidateDiff({
        run_dir: view.run_dir,
        attempt: currentAttempt.attempt,
        against: effectiveAgainst,
        path: filterPath || undefined
      })
      .then((res) => {
        if (cancelled) return;
        if (res.error) {
          setDiff(null);
          onError(res.error);
          return;
        }
        setDiff(res.diff ?? null);
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [view.run_dir, view.mode, currentAttempt?.attempt, currentAttempt?.candidate, effectiveAgainst, filterPath, onError]);

  if (!currentAttempt) {
    return <p className="hint" style={{ margin: 0 }}>尚无候选提交可供对比 Diff。</p>;
  }

  return (
    <div>
      <div className="log-controls" style={{ marginTop: 0 }}>
        <div className="tabs" style={{ marginBottom: 0 }}>
          <button
            type="button"
            className={`tab-btn ${effectiveAgainst === "base" ? "active" : ""}`}
            onClick={() => setAgainst("base")}
          >
            对比 Base
          </button>
          <button
            type="button"
            className={`tab-btn ${effectiveAgainst === "prev" ? "active" : ""}`}
            disabled={!canComparePrev}
            onClick={() => setAgainst("prev")}
          >
            对比上一轮 (prev)
          </button>
        </div>

        {filterPath && (
          <button type="button" className="btn" onClick={() => setFilterPath("")}>
            显示全部文件
          </button>
        )}
      </div>

      {diff && (
        <>
          <div className="hint mono" style={{ marginBottom: 8 }}>
            第 {diff.attempt} 轮 · {diff.against}: {shortSHA(diff.from_sha)} → {shortSHA(diff.to_sha)} · 共{" "}
            {diff.files.length} 个文件 · {diff.total_bytes} B
          </div>

          {diff.truncated && (
            <div className="banner warn" style={{ margin: "0 0 10px" }}>
              <div className="banner-body">
                <div className="banner-title">Diff 内容已截断</div>
                <div className="banner-detail">
                  总计 {diff.total_bytes} 字节，可点击下方单个文件缩小查看范围。
                </div>
              </div>
            </div>
          )}

          {diff.files.length > 0 && (
            <ul className="diff-file-list">
              {diff.files.map((file) => {
                const active = filterPath === file.path;
                return (
                  <li key={file.path}>
                    <button
                      type="button"
                      className={`diff-file-item ${active ? "active" : ""}`}
                      onClick={() => setFilterPath(active ? "" : file.path)}
                    >
                      <span className={statusPillClass(file.status)}>{file.status}</span>
                      <span className="mono diff-file-path" title={file.path}>
                        {file.path}
                      </span>
                      <span className="mono diff-stat">
                        {file.binary ? (
                          "binary"
                        ) : (
                          <>
                            <span className="stat-add">+{file.additions}</span>{" "}
                            <span className="stat-del">-{file.deletions}</span>
                          </>
                        )}
                      </span>
                    </button>
                  </li>
                );
              })}
            </ul>
          )}

          <pre className="log-box diff-box">
            {loading
              ? "加载 Diff 中…"
              : diff.patch
                ? diff.patch.split("\n").map((line, idx) => {
                    let cls = "diff-line";
                    if (line.startsWith("+") && !line.startsWith("+++")) cls += " add";
                    else if (line.startsWith("-") && !line.startsWith("---")) cls += " del";
                    else if (line.startsWith("@@")) cls += " hunk";
                    else if (line.startsWith("diff --git") || line.startsWith("index ")) cls += " meta";
                    return (
                      <div key={idx} className={cls}>
                        {line || " "}
                      </div>
                    );
                  })
                : "（无文本 Patch 内容）"}
          </pre>
        </>
      )}

      {!diff && loading && <p className="hint">加载候选 Diff 中…</p>}
      {!diff && !loading && <p className="hint">未能读取候选 Diff。</p>}
    </div>
  );
};
