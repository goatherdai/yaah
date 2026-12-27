import { memo, useState, type ReactNode } from "react";
import type { ConversationItem } from "../lib/conversation/reducer";
import {
  compactionStartExpandedAtLevel,
  thinkingModeAtLevel,
  toolStartExpandedAtLevel,
  type ZoomLevel,
} from "../lib/transcript-zoom";
import {
  compactionActive,
  itemActive,
  thinkingExpandedAtLevel,
  thinkingToggleLabel,
  toolActive,
} from "../lib/transcript-activity";
import { toolIconFor } from "../lib/tool-icons";
import { assistantActivity, cardDescriptor, cardSummary, toolLabel } from "../lib/transcript-summary";
import { toolColor, userBubbleColors } from "../lib/theme";
import { useThemeInfo } from "../state/theme";
import { DiffView } from "./DiffView";
import { Markdown } from "./Markdown";
import { Icon } from "./Icon";
import { Card as SurfaceCard } from "./ui/Card";
import { listRowHoverClass } from "./ui/ListRow";
import { SectionHeader } from "./ui/SectionHeader";
import { Surface } from "./ui/Surface";

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null;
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
        <Surface
          as="pre"
          tone="conversation-inset"
          className="max-h-64 overflow-auto whitespace-pre-wrap rounded p-2 font-mono text-[11px] text-fg-muted"
        >
          {inner.text}
        </Surface>
      );
    }
  }
  return (
    <Surface
      as="pre"
      tone="conversation-inset"
      className="max-h-64 overflow-auto whitespace-pre-wrap rounded p-2 font-mono text-[11px] text-fg-muted"
    >
      {JSON.stringify(block, null, 2)}
    </Surface>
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

// Shared transcript-card primitives. Tool rows, thinking blocks, and
// compaction cards build on these so a card-surface, header, or status
// tweak lands once instead of drifting between three near-copies.

type StatusTone = "success" | "failure" | "neutral";

// The status cluster every card header carries on its right: a spinner alone
// while a row runs, then a tone glyph (green check / red x-circle) once the
// row settles. No text pill — the glyph is the state, with an accessible
// name on the wrapper.
function CardStatus({
  active,
  label,
  spinnerLabel,
  tone,
}: {
  active: boolean;
  label: string;
  spinnerLabel?: string;
  tone: StatusTone;
}) {
  if (active) {
    return <ActivitySpinner label={spinnerLabel ?? label} />;
  }
  if (tone === "success") {
    return (
      <span className="flex shrink-0 items-center text-status-success" role="img" aria-label={label} title={label}>
        <Icon name="check-circle" size={14} />
      </span>
    );
  }
  if (tone === "failure") {
    return (
      <span className="flex shrink-0 items-center text-status-danger" role="img" aria-label={label} title={label}>
        <Icon name="x-circle" size={14} />
      </span>
    );
  }
  return null;
}

// The shared collapsible card surface and header. The assistant card keeps
// its own (non-collapsible) chrome. CardHeader is the single owner of the dim
// meta styling: callers pass plain text, and the meta truncates before the
// label does when the row is narrow.
function Card({ children, className = "", testId }: { children: ReactNode; className?: string; testId?: string }) {
  return (
    <SurfaceCard
      tone="conversation-surface"
      shade={55}
      radius="xl"
      border="slate-800/90"
      data-testid={testId}
      className={`overflow-hidden text-sm shadow-sm ${className}`}
    >
      {children}
    </SurfaceCard>
  );
}

function CardHeader({
  icon,
  label,
  meta,
  trailing,
  expanded,
  ariaLabel,
  onToggle,
}: {
  icon: ReactNode;
  label: string;
  meta?: ReactNode;
  trailing?: ReactNode;
  expanded?: boolean;
  ariaLabel?: string;
  onToggle?: () => void;
}) {
  return (
    <button
      type="button"
      aria-expanded={expanded}
      aria-label={ariaLabel}
      onClick={onToggle}
      className={`flex w-full items-center justify-between gap-3 px-3.5 py-3 text-left transition-colors ${listRowHoverClass(40)}`}
    >
      <span className="flex min-w-0 items-center gap-2.5">
        {icon}
        <span className="shrink-0 font-mono text-xs text-conversation-fg">{label}</span>
        {meta !== undefined && meta !== null && meta !== "" && (
          <span className="min-w-0 truncate text-[10px] text-fg-faint">{meta}</span>
        )}
      </span>
      <span className="flex shrink-0 items-center gap-2">
        {trailing}
        <Icon name={expanded ? "chevron-down" : "chevron-right"} size={12} className="shrink-0 text-fg-faint" />
      </span>
    </button>
  );
}

function CardBody({ children, className = "", testId }: { children: ReactNode; className?: string; testId?: string }) {
  return (
    <div data-testid={testId} className={`border-t border-slate-800/80 p-3 ${className}`}>
      {children}
    </div>
  );
}

const ToolCard = memo(function ToolCard({
  item,
  startExpanded,
  streaming,
  isLast,
}: {
  item: Extract<ConversationItem, { kind: "tool" }>;
  startExpanded: boolean;
  streaming: boolean;
  isLast: boolean;
}) {
  const [open, setOpen] = useState(startExpanded);
  const theme = useThemeInfo();
  const name = cardDescriptor(item)?.title ?? toolLabel(item);
  const active = itemActive(item, streaming, isLast);
  const iconColor = toolColor(name, theme);
  const locations = item.locations.filter(
    (loc): loc is { path: string; line?: number } => isRecord(loc) && typeof loc.path === "string",
  );
  return (
    <Card>
      <CardHeader
        icon={<Icon name={toolIconFor(item)} size={15} className="shrink-0" style={{ color: iconColor }} />}
        label={name}
        meta={cardSummary(item, toolActive(item.status))}
        expanded={open}
        onToggle={() => setOpen((v) => !v)}
        trailing={
          <CardStatus
            active={active}
            label={item.status}
            spinnerLabel={`${name} running`}
            tone={item.status === "completed" ? "success" : item.status === "failed" ? "failure" : "neutral"}
          />
        }
      />
      {open && (
        <CardBody className="space-y-2">
          {locations.length > 0 && (
            <div className="space-y-0.5 font-mono text-[10px] text-fg-faint">
              {locations.map((loc, i) => (
                <div key={i} className="truncate" title={loc.path}>
                  {loc.path}
                  {loc.line ? `:${loc.line}` : ""}
                </div>
              ))}
            </div>
          )}
          {item.content.length > 0 ? (
            item.content.map((block, i) => <ToolContentBlock key={i} block={block} />)
          ) : item.rawInput !== undefined ? (
            <>
              <div>
                <div className="mb-1 text-[10px] uppercase tracking-wide text-fg-faint">Input</div>
                <Surface
                  as="pre"
                  tone="conversation-inset"
                  className="max-h-64 overflow-auto whitespace-pre-wrap rounded p-2 font-mono text-[11px] text-fg-muted"
                >
                  {JSON.stringify(item.rawInput, null, 2)}
                </Surface>
              </div>
              <p className="text-[10px] text-fg-faint">Tool output is not included when replaying a saved session.</p>
            </>
          ) : (
            <p className="text-xs text-fg-faint">No output recorded.</p>
          )}
        </CardBody>
      )}
    </Card>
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
  const active = assistantActivity(item, streaming, isLast) === "Reasoning";
  const lines = item.thinking.split(/\n/).length;
  return (
    <Card testId="thinking-block">
      <CardHeader
        icon={<Icon name="brain" size={15} className="shrink-0 text-fg-muted" />}
        label="Reasoning"
        meta={!open ? `(${lines} lines)` : undefined}
        expanded={open}
        ariaLabel={thinkingToggleLabel(open)}
        onToggle={() => setOpen((v) => !v)}
        trailing={
          <CardStatus
            active={active}
            label={active ? "reasoning" : "completed"}
            spinnerLabel="Reasoning"
            tone={active ? "neutral" : "success"}
          />
        }
      />
      {open && (
        <CardBody testId="thinking-body">
          <Markdown text={item.thinking} compact />
        </CardBody>
      )}
    </Card>
  );
});

/**
 * One compaction card: a clickable header with an archive glyph, the label,
 * and the same completion badge a tool row uses; the body holds the summary
 * (the compressed earlier conversation) and any error. Collapsible like a
 * tool or thinking row: the zoom rung sets the opened default (opened at
 * Full), and a click overrides it within that rung.
 */
const CompactionCard = memo(function CompactionCard({
  item,
  startExpanded,
  streaming,
  isLast,
}: {
  item: Extract<ConversationItem, { kind: "compaction" }>;
  startExpanded: boolean;
  streaming: boolean;
  isLast: boolean;
}) {
  const [open, setOpen] = useState(startExpanded);
  const active = itemActive(item, streaming, isLast);
  return (
    <Card>
      <CardHeader
        icon={<Icon name="archive" size={15} className="shrink-0 text-fg-muted" />}
        label={cardDescriptor(item)?.title ?? "Context compaction"}
        meta={cardSummary(item, compactionActive(item.status))}
        expanded={open}
        ariaLabel={open ? "Collapse compaction" : "Expand compaction"}
        onToggle={() => setOpen((v) => !v)}
        trailing={
          <CardStatus
            active={active}
            label={item.status}
            spinnerLabel="Compacting"
            tone={item.status === "completed" ? "success" : item.status === "failed" ? "failure" : "neutral"}
          />
        }
      />
      {open && (
        <CardBody className="space-y-2">
          {item.error && <div className="text-status-danger">{item.error}</div>}
          {item.summary.map((text, i) => (
            <Markdown key={i} text={text} />
          ))}
        </CardBody>
      )}
    </Card>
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
        <div className="ml-auto flex max-w-[82%] flex-col items-end gap-1">
          {item.channel && (
            <span className="rounded-full bg-sky-500/15 px-2 py-0.5 text-[10px] font-medium text-status-info">
              {item.channel === "steer" ? "Steer" : "Follow-up"}
            </span>
          )}
          <div
            className="whitespace-pre-wrap rounded-2xl rounded-br-md px-4 py-2.5 text-[13px] leading-6 shadow-sm shadow-black/20"
            style={{ backgroundColor: bubble.backgroundColor, color: bubble.color }}
          >
            {item.text}
          </div>
        </div>
      );
    }
    case "assistant":
      return (
        <>
          {item.thinking && thinking !== "hidden" && (
            <ThinkingBlock
              key={`${item.id}:L${level}`}
              item={item}
              level={level}
              streaming={streaming}
              isLast={isLast}
            />
          )}
          {item.text && (
            <SurfaceCard
              tone="conversation-surface"
              shade={65}
              radius="xl"
              data-testid="assistant-card"
              className="max-w-full px-4 py-3 text-[13px] leading-6 text-conversation-fg shadow-sm"
            >
              <SectionHeader className="mb-2 flex items-center gap-2">
                <span className="flex h-5 w-5 items-center justify-center rounded-md bg-sky-500/10 text-status-info">
                  <Icon name="sparkles" size={13} />
                </span>
                yaah
                {itemActive(item, streaming, isLast) && <ActivitySpinner label="Responding" />}
              </SectionHeader>
              <Markdown text={item.text} />
            </SurfaceCard>
          )}
        </>
      );
    case "tool":
      // The level-suffixed key repaints a card on a zoom step: the ladder
      // sets the opened default, while a click still overrides it within a
      // level (the TUI's unfold-at-any-rung rule).
      return (
        <ToolCard
          key={`${item.id}:L${level}`}
          item={item}
          startExpanded={toolStartExpandedAtLevel(level)}
          streaming={streaming}
          isLast={isLast}
        />
      );
    case "compaction":
      // The level-suffixed key repaints a card on a zoom step, matching the
      // tool and thinking cards: the ladder sets the opened default.
      return (
        <CompactionCard
          key={`${item.id}:L${level}`}
          item={item}
          startExpanded={compactionStartExpandedAtLevel(level)}
          streaming={streaming}
          isLast={isLast}
        />
      );
    case "notice":
      return <p className="max-w-[82%] text-[11px] leading-5 text-fg-faint">{item.text}</p>;
  }
});
