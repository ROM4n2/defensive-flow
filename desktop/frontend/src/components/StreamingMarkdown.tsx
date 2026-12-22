import React, { useMemo } from "react";
import { marked } from "marked";
import ReactMarkdown from "react-markdown";
import remarkGfm from "remark-gfm";
import remend from "remend";

const REMARK_PLUGINS = [remarkGfm];

const MarkdownBlock = React.memo<{ raw: string }>(({ raw }) => (
  <ReactMarkdown remarkPlugins={REMARK_PLUGINS}>{raw}</ReactMarkdown>
));
MarkdownBlock.displayName = "MarkdownBlock";

function splitTopLevelBlocks(text: string): string[] {
  if (!text) return [];
  try {
    const tokens = marked.lexer(text);
    const out: string[] = [];
    for (const tok of tokens) {
      if (tok.raw) {
        out.push(tok.raw);
      }
    }
    return out.length > 0 ? out : [text];
  } catch {
    return [text];
  }
}

export interface StreamingMarkdownProps {
  content: string;
  streaming?: boolean;
  className?: string;
}

/**
 * 流式 Markdown 渲染引擎（ADR-0011）：
 * - 已完成的顶层块由 marked.lexer 切分并经 React.memo 缓存，避免随新 token 全文重渲染。
 * - 仅在流式输出期间，对末尾活跃块调用 remend() 自愈未闭合代码块/加粗/链接语法，消除闪烁。
 */
export const StreamingMarkdown: React.FC<StreamingMarkdownProps> = ({
  content,
  streaming = false,
  className = "qa-body md-doc"
}) => {
  const blocks = useMemo(() => splitTopLevelBlocks(content), [content]);

  if (blocks.length === 0) {
    return null;
  }

  return (
    <div className={className}>
      {blocks.map((raw, idx) => {
        const isTail = idx === blocks.length - 1;
        const rendered = streaming && isTail ? remend(raw) : raw;
        return <MarkdownBlock key={idx} raw={rendered} />;
      })}
    </div>
  );
};
