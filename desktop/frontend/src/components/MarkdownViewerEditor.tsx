import React, { useEffect, useMemo, useState } from "react";
import { Code2, Columns2, Eye, Save } from "lucide-react";
import ReactMarkdown from "react-markdown";
import remarkGfm from "remark-gfm";

type MdMode = "preview" | "split" | "source";

interface MarkdownViewerEditorProps {
  fileKey: string;
  content: string;
  readOnly?: boolean;
  saving?: boolean;
  onSave?: (nextContent: string) => Promise<void>;
}

function splitFrontmatter(raw: string): { frontmatter: string; body: string } {
  const m = raw.match(/^---\r?\n([\s\S]*?)\r?\n---\r?\n?([\s\S]*)$/);
  if (!m) return { frontmatter: "", body: raw };
  return { frontmatter: m[1].trim(), body: m[2] };
}

export const MarkdownViewerEditor: React.FC<MarkdownViewerEditorProps> = ({
  fileKey,
  content,
  readOnly = false,
  saving = false,
  onSave
}) => {
  const [mode, setMode] = useState<MdMode>("preview");
  const [draft, setDraft] = useState(content);

  useEffect(() => {
    setDraft(content);
  }, [fileKey, content]);

  const dirty = draft !== content;
  const { frontmatter, body } = useMemo(() => splitFrontmatter(draft), [draft]);

  const handleSave = async () => {
    if (!onSave || readOnly || !dirty || saving) return;
    await onSave(draft);
  };

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "s" && dirty && !readOnly) {
        e.preventDefault();
        void handleSave();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  });

  const handleTextareaKeyDown = (e: React.KeyboardEvent<HTMLTextAreaElement>) => {
    if (e.key === "Tab") {
      e.preventDefault();
      const el = e.currentTarget;
      const start = el.selectionStart;
      const end = el.selectionEnd;
      const next = `${draft.slice(0, start)}  ${draft.slice(end)}`;
      setDraft(next);
      requestAnimationFrame(() => {
        el.selectionStart = el.selectionEnd = start + 2;
      });
    }
  };

  const renderPreview = () => (
    <div className="md-preview-wrap">
      {frontmatter && (
        <details className="md-frontmatter">
          <summary>文档元信息（YAML Frontmatter）</summary>
          <pre className="mono">{frontmatter}</pre>
        </details>
      )}
      <div className="md-doc">
        <ReactMarkdown remarkPlugins={[remarkGfm]}>{body}</ReactMarkdown>
      </div>
    </div>
  );

  return (
    <div className="md-editor-shell">
      <div className="md-mode-bar">
        <div className="seg-group">
          <button
            type="button"
            className={`seg-btn${mode === "preview" ? " active" : ""}`}
            onClick={() => setMode("preview")}
          >
            <Eye size={12} style={{ marginRight: 4, verticalAlign: "-1px" }} />
            预览
          </button>
          {!readOnly && (
            <>
              <button
                type="button"
                className={`seg-btn${mode === "split" ? " active" : ""}`}
                onClick={() => setMode("split")}
              >
                <Columns2 size={12} style={{ marginRight: 4, verticalAlign: "-1px" }} />
                分屏
              </button>
              <button
                type="button"
                className={`seg-btn${mode === "source" ? " active" : ""}`}
                onClick={() => setMode("source")}
              >
                <Code2 size={12} style={{ marginRight: 4, verticalAlign: "-1px" }} />
                源码
              </button>
            </>
          )}
        </div>

        {!readOnly && (dirty || mode !== "preview") && (
          <button
            type="button"
            className={`btn sm${dirty ? " primary" : ""}`}
            disabled={!dirty || saving}
            onClick={() => void handleSave()}
          >
            <Save size={12} />
            <span>{saving ? "保存中…" : dirty ? "保存 (Ctrl+S)" : "已保存"}</span>
          </button>
        )}
      </div>

      <div className="md-editor-body">
        {mode === "preview" && renderPreview()}

        {mode === "split" && !readOnly && (
          <div className="md-split">
            <textarea
              className="md-source-area md-split-pane mono"
              value={draft}
              onChange={(e) => setDraft(e.target.value)}
              onKeyDown={handleTextareaKeyDown}
              spellCheck={false}
            />
            <div className="md-split-pane md-split-preview">{renderPreview()}</div>
          </div>
        )}

        {mode === "source" && !readOnly && (
          <textarea
            className="md-source-area mono"
            value={draft}
            onChange={(e) => setDraft(e.target.value)}
            onKeyDown={handleTextareaKeyDown}
            spellCheck={false}
          />
        )}
      </div>
    </div>
  );
};
