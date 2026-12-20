import ReactMarkdown from "react-markdown";
import remarkGfm from "remark-gfm";
import rehypeHighlight from "rehype-highlight";
import "highlight.js/styles/github-dark.css";

/**
 * Markdown as the transcript paints it. `compact` is the reasoning body's
 * register: the same parser and plugins (a thought list is a list, a thought
 * code span is code) at a smaller size and muted colour, so reasoning reads as
 * one step quieter than the answer rather than as a different renderer.
 */
export function Markdown({ text, compact = false }: { text: string; compact?: boolean }) {
  return (
    <div
      className={compact ? "markdown-body text-xs leading-5 text-slate-500" : "markdown-body text-sm text-slate-200"}
    >
      <ReactMarkdown
        remarkPlugins={[remarkGfm]}
        rehypePlugins={[[rehypeHighlight, { detect: false, ignoreMissing: true }]]}
      >
        {text}
      </ReactMarkdown>
    </div>
  );
}
