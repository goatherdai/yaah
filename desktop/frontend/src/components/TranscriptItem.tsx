import { memo, useEffect, useRef, useState } from "react";
import type { ConversationItem } from "../lib/conversation/reducer";
import { thinkingModeAtLevel, toolStartExpandedAtLevel, type ZoomLevel } from "../lib/transcript-zoom";
import { DiffView } from "./DiffView";
import { Markdown } from "./Markdown";
import { Icon } from "./Icon";

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null;
}

function hasDiffContent(content: unknown[]): boolean {
  return content.some((block) => isRecord(block) && block.type === "diff" && typeof block.path === "string");
}

function ToolContentBlock({ block }: { block: unknown }) {
  if (isRecord(block) && block.type === "diff" && typeof block.path === "string") {
    return (
      <DiffView
        path={block.path}
        oldText={typeof block.oldText === "string" ? block.oldText : null}
        newText={typeof block.newText === "string" ? block.newText : ""}
      />
    );
  }
  if (isRecord(block) && block.type === "content") {
    const inner = block.content;
    if (isRecord(inner) && inner.type === "text" && typeof inner.text === "string") {
      return (
        <pre className="max-h-64 overflow-auto whitespace-pre-wrap rounded bg-slate-950 p-2 font-mono text-[11px] text-slate-400">
          {inner.text}
        </pre>
      );
    }
  }
  return (
    <pre className="max-h-64 overflow-auto whitespace-pre-wrap rounded bg-slate-950 p-2 font-mono text-[11px] text-slate-400">
      {JSON.stringify(block, null, 2)}
    </pre>
  );
}

const ToolCard = memo(function ToolCard({
  item,
  startExpanded,
}: {
  item: Extract<ConversationItem, { kind: "tool" }>;
  startExpanded: boolean;
}) {
  const [open, setOpen] = useState(() => startExpanded || hasDiffContent(item.content));
  const autoOpened = useRef(false);
  useEffect(() => {
    if (!autoOpened.current && hasDiffContent(item.content)) {
      autoOpened.current = true;
      setOpen(true);
    }
  }, [item.content]);
  const locations = item.locations.filter(
    (loc): loc is { path: string; line?: number } => isRecord(loc) && typeof loc.path === "string",
  );
  return (
    <div className="overflow-hidden rounded-xl border border-slate-800/90 bg-slate-900/55 text-sm shadow-sm">
      <button
        className="flex w-full items-center justify-between gap-3 px-3.5 py-3 text-left transition-colors hover:bg-slate-800/40"
        onClick={() => setOpen((v) => !v)}
      >
        <span className="flex min-w-0 items-center gap-2.5">
          <Icon name="terminal" size={15} className="shrink-0 text-slate-500" />
          <span className="truncate font-mono text-xs text-slate-200">{item.title}</span>
        </span>
        <span
          className={`shrink-0 rounded-full px-2 py-0.5 text-[10px] font-medium ${
            item.status === "completed" ? "bg-emerald-500/10 text-emerald-300" : "bg-slate-800 text-slate-400"
          }`}
        >
          {item.status}
        </span>
      </button>
      {locations.length > 0 && (
        <div className="-mt-1 space-y-0.5 px-3.5 pb-2 pl-10 font-mono text-[10px] text-slate-500">
          {locations.map((loc, i) => (
            <div key={i} className="truncate" title={loc.path}>
              {loc.path}
              {loc.line ? `:${loc.line}` : ""}
            </div>
          ))}
        </div>
      )}
      {open && (
        <div className="space-y-2 border-t border-slate-800/80 p-3">
          {item.content.length > 0 ? (
            item.content.map((block, i) => <ToolContentBlock key={i} block={block} />)
          ) : item.rawInput !== undefined ? (
            <>
              <div>
                <div className="mb-1 text-[10px] uppercase tracking-wide text-slate-500">Input</div>
                <pre className="max-h-64 overflow-auto whitespace-pre-wrap rounded bg-slate-950 p-2 font-mono text-[11px] text-slate-400">
                  {JSON.stringify(item.rawInput, null, 2)}
                </pre>
              </div>
              <p className="text-[10px] text-slate-600">Tool output is not included when replaying a saved session.</p>
            </>
          ) : (
            <p className="text-xs text-slate-600">No output recorded.</p>
          )}
        </div>
      )}
    </div>
  );
});

/**
 * One transcript row. Memoized on item identity: the reducer keeps untouched
 * items referentially stable, so streaming a chunk only re-renders the row that
 * changed instead of re-parsing every markdown block in the conversation.
 */
export const TranscriptItem = memo(function TranscriptItem({
  item,
  level,
}: {
  item: ConversationItem;
  level: ZoomLevel;
}) {
  const thinking = thinkingModeAtLevel(level);
  switch (item.kind) {
    case "user":
      return (
        <div className="ml-auto max-w-[82%] whitespace-pre-wrap rounded-2xl rounded-br-md bg-sky-600 px-4 py-2.5 text-[13px] leading-6 text-white shadow-sm shadow-sky-950/30">
          {item.text}
        </div>
      );
    case "assistant":
      return (
        <div className="max-w-full rounded-xl border border-slate-800/80 bg-slate-900/65 px-4 py-3 text-[13px] leading-6 text-slate-200 shadow-sm">
          <div className="mb-2 flex items-center gap-2 text-[10px] font-semibold uppercase tracking-[0.14em] text-slate-500">
            <span className="flex h-5 w-5 items-center justify-center rounded-md bg-sky-500/10 text-sky-400">
              <Icon name="sparkles" size={13} />
            </span>
            yaah
          </div>
          {item.thinking && thinking === "full" && (
            <div className="mb-2 text-xs italic leading-5 text-slate-500">{item.thinking}</div>
          )}
          {item.thinking && thinking === "stub" && (
            <div
              className="mb-2 truncate text-xs italic leading-5 text-slate-600"
              title="Zoom to Detail to read the reasoning"
            >
              Thinking… ({item.thinking.split(/\n/).length} lines)
            </div>
          )}
          {item.text && <Markdown text={item.text} />}
        </div>
      );
    case "tool":
      // The level-suffixed key repaints a card on a zoom step: the ladder
      // sets the opened default, while a click still overrides it within a
      // level (the TUI's unfold-at-any-rung rule).
      return <ToolCard key={`${item.id}:L${level}`} item={item} startExpanded={toolStartExpandedAtLevel(level)} />;
    case "compaction":
      return (
        <div className="rounded-xl border border-slate-800/80 bg-slate-900/45 px-3.5 py-3 text-xs leading-6 text-slate-300 shadow-sm">
          <div className="mb-1.5 flex items-center justify-between gap-3">
            <span className="flex min-w-0 items-center gap-2.5 text-[10px] font-semibold uppercase tracking-[0.14em] text-slate-500">
              <Icon name="sparkles" size={13} className="shrink-0 text-slate-500" />
              Context compaction
            </span>
            <span
              className={`shrink-0 rounded-full px-2 py-0.5 text-[10px] font-medium ${
                item.status === "completed"
                  ? "bg-emerald-500/10 text-emerald-300"
                  : item.status === "failed"
                    ? "bg-rose-500/10 text-rose-300"
                    : "bg-slate-800 text-slate-400"
              }`}
            >
              {item.status}
            </span>
          </div>
          {item.error && <div className="text-rose-300">{item.error}</div>}
          {item.summary.length > 0 && (
            <div className="space-y-2">
              {item.summary.map((text, i) => (
                <Markdown key={i} text={text} />
              ))}
            </div>
          )}
        </div>
      );
    case "notice":
      return <p className="max-w-[82%] text-[11px] leading-5 text-slate-500">{item.text}</p>;
    case "plan":
      return (
        <div className="rounded-xl border border-slate-800/80 bg-slate-900/45 p-3.5 text-xs leading-6 text-slate-300">
          <div className="mb-1 text-[10px] font-semibold uppercase tracking-[0.14em] text-slate-500">Plan</div>
          {item.entries.map((entry, i) => (
            <div key={i}>
              {entry.status === "completed" ? "✓" : "○"} {entry.content}
            </div>
          ))}
        </div>
      );
  }
});
