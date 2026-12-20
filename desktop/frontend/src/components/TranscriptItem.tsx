import { memo, useEffect, useRef, useState } from "react";
import type { ConversationItem } from "../lib/conversation/reducer";
import { thinkingModeAtLevel, toolStartExpandedAtLevel, type ZoomLevel } from "../lib/transcript-zoom";
import { thinkingActive, thinkingExpandedAtLevel, thinkingToggleLabel } from "../lib/transcript-activity";
import { toolIconFor, toolNameOf } from "../lib/tool-icons";
import { toolColor, userBubbleColors } from "../lib/theme";
import { useThemeInfo } from "../state/theme";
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
        <pre className="max-h-64 overflow-auto whitespace-pre-wrap rounded bg-conversation-inset p-2 font-mono text-[11px] text-fg-muted">
          {inner.text}
        </pre>
      );
    }
  }
  return (
    <pre className="max-h-64 overflow-auto whitespace-pre-wrap rounded bg-conversation-inset p-2 font-mono text-[11px] text-fg-muted">
      {JSON.stringify(block, null, 2)}
    </pre>
  );
}

/**
 * The activity spinner: the same 1.5px pulse the header's busy dot uses, in
 * the muted palette, with a static ring instead of motion when the reader
 * asked for reduced motion (Tailwind's `motion-reduce:` variant, not a
 * media-query override in CSS).
 */
export function ActivitySpinner({ label = "working" }: { label?: string }) {
  return (
    <span
      role="status"
      aria-label={label}
      data-testid="activity-spinner"
      className="inline-block h-1.5 w-1.5 shrink-0 animate-pulse rounded-full bg-fg-muted motion-reduce:animate-none motion-reduce:bg-fg-faint"
    />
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
  const theme = useThemeInfo();
  const iconColor = toolColor(toolNameOf(item.title), theme);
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
    <div className="overflow-hidden rounded-xl border border-slate-800/90 bg-conversation-surface/55 text-sm shadow-sm">
      <button
        className="flex w-full items-center justify-between gap-3 px-3.5 py-3 text-left transition-colors hover:bg-slate-800/40"
        onClick={() => setOpen((v) => !v)}
      >
        <span className="flex min-w-0 items-center gap-2.5">
          <Icon name={toolIconFor(item)} size={15} className="shrink-0" style={{ color: iconColor }} />
          <span className="truncate font-mono text-xs text-conversation-fg">{item.title}</span>
        </span>
        <span className="flex shrink-0 items-center gap-2">
          {item.status !== "completed" && item.status !== "failed" && (
            <ActivitySpinner label={`${item.title} running`} />
          )}
          <span
            className={`rounded-full px-2 py-0.5 text-[10px] font-medium ${
              item.status === "completed"
                ? "bg-emerald-500/10 text-status-success"
                : "bg-conversation-inset text-fg-muted"
            }`}
          >
            {item.status}
          </span>
        </span>
      </button>
      {locations.length > 0 && (
        <div className="-mt-1 space-y-0.5 px-3.5 pb-2 pl-10 font-mono text-[10px] text-fg-faint">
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
                <div className="mb-1 text-[10px] uppercase tracking-wide text-fg-faint">Input</div>
                <pre className="max-h-64 overflow-auto whitespace-pre-wrap rounded bg-conversation-inset p-2 font-mono text-[11px] text-fg-muted">
                  {JSON.stringify(item.rawInput, null, 2)}
                </pre>
              </div>
              <p className="text-[10px] text-fg-faint">Tool output is not included when replaying a saved session.</p>
            </>
          ) : (
            <p className="text-xs text-fg-faint">No output recorded.</p>
          )}
        </div>
      )}
    </div>
  );
});

/**
 * One thinking block, drawn as a tool row's sibling (the TUI's reasoning
 * block): a clickable header with a brain glyph, the label, a completion
 * badge that tracks the same states a tool row's badge does, and the body.
 *
 * Collapse state is local to the block, which React keys by item id — a new
 * chunk re-renders the row with a new item object but the same id, so the
 * mount survives and the reader's toggle is never lost mid-stream. The zoom
 * rung sets the default and a level change repaints the default (the
 * level-keyed card idiom the tool card already uses); a click overrides it
 * within that rung.
 */
const ThinkingBlock = memo(function ThinkingBlock({
  item,
  level,
  streaming,
  isLast,
}: {
  item: Extract<ConversationItem, { kind: "assistant" }>;
  level: ZoomLevel;
  streaming: boolean;
  isLast: boolean;
}) {
  const [open, setOpen] = useState(() => thinkingExpandedAtLevel(level));
  const active = thinkingActive(item, streaming, isLast);
  const lines = item.thinking.split(/\n/).length;
  return (
    <div
      data-testid="thinking-block"
      className="mb-2 overflow-hidden rounded-lg border border-slate-800/70 bg-conversation-inset/40"
    >
      <button
        type="button"
        aria-expanded={open}
        aria-label={thinkingToggleLabel(open)}
        onClick={() => setOpen((v) => !v)}
        className="flex w-full items-center justify-between gap-3 px-3 py-1.5 text-left transition-colors hover:bg-slate-800/30"
      >
        <span className="flex min-w-0 items-center gap-2">
          <Icon name="brain" size={13} className="shrink-0 text-fg-faint" />
          <span className="truncate text-[10px] font-semibold uppercase tracking-[0.14em] text-fg-faint">Thinking</span>
          {!open && <span className="truncate text-[10px] text-fg-faint">({lines} lines)</span>}
        </span>
        <span className="flex shrink-0 items-center gap-2">
          {active && <ActivitySpinner label="Thinking" />}
          <span
            className={`rounded-full px-2 py-0.5 text-[10px] font-medium ${
              active ? "bg-conversation-inset text-fg-muted" : "bg-emerald-500/10 text-status-success"
            }`}
          >
            {active ? "thinking" : "completed"}
          </span>
          <Icon name={open ? "chevron-down" : "chevron-right"} size={12} className="shrink-0 text-fg-faint" />
        </span>
      </button>
      {open && (
        <div className="border-t border-slate-800/70 px-3 py-2" data-testid="thinking-body">
          <Markdown text={item.thinking} compact />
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
  streaming = false,
  isLast = false,
}: {
  item: ConversationItem;
  level: ZoomLevel;
  /** The conversation's turn is running: an assistant row may still grow. */
  streaming?: boolean;
  /** This is the conversation's newest row (the only one that can be live). */
  isLast?: boolean;
}) {
  const thinking = thinkingModeAtLevel(level);
  const theme = useThemeInfo();
  switch (item.kind) {
    case "user": {
      const bubble = userBubbleColors(theme.user);
      return (
        <div
          className="ml-auto max-w-[82%] whitespace-pre-wrap rounded-2xl rounded-br-md px-4 py-2.5 text-[13px] leading-6 shadow-sm shadow-black/20"
          style={{ backgroundColor: bubble.backgroundColor, color: bubble.color }}
        >
          {item.text}
        </div>
      );
    }
    case "assistant":
      return (
        <div className="max-w-full rounded-xl border border-slate-800/80 bg-conversation-surface/65 px-4 py-3 text-[13px] leading-6 text-conversation-fg shadow-sm">
          <div className="mb-2 flex items-center gap-2 text-[10px] font-semibold uppercase tracking-[0.14em] text-fg-faint">
            <span className="flex h-5 w-5 items-center justify-center rounded-md bg-sky-500/10 text-status-info">
              <Icon name="sparkles" size={13} />
            </span>
            yaah
            {streaming && isLast && <ActivitySpinner label="Responding" />}
          </div>
          {item.thinking && thinking !== "hidden" && (
            <ThinkingBlock
              key={`${item.id}:L${level}`}
              item={item}
              level={level}
              streaming={streaming}
              isLast={isLast}
            />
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
        <div className="rounded-xl border border-slate-800/80 bg-conversation-surface/45 px-3.5 py-3 text-xs leading-6 text-conversation-fg shadow-sm">
          <div className="mb-1.5 flex items-center justify-between gap-3">
            <span className="flex min-w-0 items-center gap-2.5 text-[10px] font-semibold uppercase tracking-[0.14em] text-fg-faint">
              <Icon name="sparkles" size={13} className="shrink-0 text-fg-faint" />
              Context compaction
            </span>
            <span className="flex shrink-0 items-center gap-2">
              {item.status !== "completed" && item.status !== "failed" && <ActivitySpinner label="Compacting" />}
              <span
                className={`rounded-full px-2 py-0.5 text-[10px] font-medium ${
                  item.status === "completed"
                    ? "bg-emerald-500/10 text-status-success"
                    : item.status === "failed"
                      ? "bg-rose-500/10 text-status-danger"
                      : "bg-conversation-inset text-fg-muted"
                }`}
              >
                {item.status}
              </span>
            </span>
          </div>
          {item.error && <div className="text-status-danger">{item.error}</div>}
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
      return <p className="max-w-[82%] text-[11px] leading-5 text-fg-faint">{item.text}</p>;
    case "plan":
      return (
        <div className="rounded-xl border border-slate-800/80 bg-conversation-surface/45 p-3.5 text-xs leading-6 text-conversation-fg">
          <div className="mb-1 text-[10px] font-semibold uppercase tracking-[0.14em] text-fg-faint">Plan</div>
          {item.entries.map((entry, i) => (
            <div key={i}>
              {entry.status === "completed" ? "✓" : "○"} {entry.content}
            </div>
          ))}
        </div>
      );
  }
});
