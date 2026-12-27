import ReactMarkdown from "react-markdown";
import remarkGfm from "remark-gfm";
import rehypeHighlight from "rehype-highlight";
import "highlight.js/styles/github-dark.css";
import { OpenExternalURL } from "../../bindings/github.com/goatherdai/yaah/desktop/desktopbridge.js";

const EXTERNAL_LINK = /^https?:\/\//i;

/**
 * Markdown as the transcript paints it. `compact` is the reasoning body's
 * register: the same parser and plugins (a thought list is a list, a thought
 * code span is code) at a smaller size and muted colour, so reasoning reads as
 * one step quieter than the answer rather than as a different renderer.
 */
export function Markdown({ text, compact = false }: { text: string; compact?: boolean }) {
  return (
    <div
      className={
        compact
          ? "markdown-body text-xs leading-5 text-fg-faint"
          : "markdown-body markdown-themed text-sm text-conversation-fg"
      }
    >
      <ReactMarkdown
        remarkPlugins={[remarkGfm]}
        rehypePlugins={[[rehypeHighlight, { detect: false, ignoreMissing: true }]]}
        components={{
          // Links leave the shell: an http(s) link opens in the system browser
          // instead of navigating the embedded webview. Non-http(s) hrefs are
          // swallowed (never navigated) rather than handed to the bridge.
          a: ({ node: _node, href, children, ...props }) => {
            const url = href ?? "";
            return (
              <a
                {...props}
                href={url}
                target="_blank"
                rel="noreferrer noopener"
                onClick={(event) => {
                  event.preventDefault();
                  if (EXTERNAL_LINK.test(url)) {
                    void OpenExternalURL(url).catch(() => {});
                  }
                }}
              >
                {children}
              </a>
            );
          },
        }}
      >
        {text}
      </ReactMarkdown>
    </div>
  );
}
