import { memo, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { IconButton, Tooltip } from "@radix-ui/themes";
import type { ConversationItem } from "../lib/conversation/reducer";
import { itemVisibleAtLevel, type ZoomLevel } from "../lib/transcript-zoom";
import { TRANSCRIPT_WINDOW, nextWindow, windowItems } from "../lib/transcript-window";
import { transcriptSignature } from "../lib/stick-to-bottom";
import { useStickToBottom } from "../hooks/use-stick-to-bottom";
import { Icon } from "./Icon";
import { TranscriptItem } from "./TranscriptItem";

interface TranscriptProps {
  items: ConversationItem[];
  sessionId: string | null;
  error: string | null;
  stopReason: string | null;
  zoomLevel: ZoomLevel;
  /** The turn is running: the newest assistant row may still be growing. */
  streaming?: boolean;
}

function StopNote({ stopReason }: { stopReason: string | null }) {
  if (!stopReason || stopReason === "end_turn") return null;
  return <p className="text-center text-[10px] uppercase tracking-[0.14em] text-fg-faint">Turn ended: {stopReason}</p>;
}

/**
 * The conversation area. Memoized so a draft keystroke or a sidebar interaction
 * does not re-render the transcript; only a new items array (a streamed chunk)
 * does.
 *
 * Long sessions are windowed to the newest TRANSCRIPT_WINDOW items. The controls
 * that pull older ones in and that jump back to the streaming end live above
 * and below the scroll area on purpose: anywhere inside it they would scroll
 * the reader's position away, and the jump control must stay reachable while
 * the reader is parked mid-history.
 */
export const Transcript = memo(function Transcript({
  items,
  sessionId,
  error,
  stopReason,
  zoomLevel,
  streaming = false,
}: TranscriptProps) {
  // The zoom ladder gates rendering only: hidden rows stay in the reducer,
  // so a level change is an instant repaint with nothing re-fetched. Filter
  // before windowing so "show earlier" counts only what the rung paints.
  const levelItems = useMemo(() => items.filter((item) => itemVisibleAtLevel(item, zoomLevel)), [items, zoomLevel]);
  // The hook follows the rendered output, not the items array identity: a
  // usage or config update replaces the conversation state without adding a
  // line, and that must not scroll the reader.
  const signature = useMemo(() => transcriptSignature(levelItems), [levelItems]);
  const { ref, element: scroller, follow, following } = useStickToBottom<HTMLDivElement>(signature);
  const [visible, setVisible] = useState(TRANSCRIPT_WINDOW);
  const { shown, hidden } = windowItems(levelItems, visible);
  const scrollAnchor = useRef<{ fromBottom: number; viewportTop: number } | null>(null);
  const [atTop, setAtTop] = useState(false);

  // "Show earlier" is only offered at the top of the scroll: mid-history the
  // bar would sit above content the reader already scrolled past. The resize
  // listener catches a layout change that moves scrollTop without a scroll
  // event; the epsilon tolerates fractional scroll positions.
  useEffect(() => {
    if (!scroller) return;
    const update = () => setAtTop(scroller.scrollTop < 1);
    update();
    scroller.addEventListener("scroll", update, { passive: true });
    window.addEventListener("resize", update);
    return () => {
      scroller.removeEventListener("scroll", update);
      window.removeEventListener("resize", update);
    };
  }, [scroller]);

  const showEarlier = () => {
    if (scroller) {
      scrollAnchor.current = {
        fromBottom: scroller.scrollHeight - scroller.scrollTop,
        viewportTop: scroller.getBoundingClientRect().top,
      };
    }
    setVisible((current) => nextWindow(current));
  };

  // Pulling older messages in must not move the line the reader is on: restore
  // the distance from the bottom, corrected for the scroll area itself moving
  // when the "show earlier" bar disappears on the last expansion.
  useLayoutEffect(() => {
    const anchor = scrollAnchor.current;
    if (!scroller || !anchor) return;
    const shifted = scroller.getBoundingClientRect().top - anchor.viewportTop;
    scroller.scrollTop = scroller.scrollHeight - anchor.fromBottom + shifted;
    scrollAnchor.current = null;
  }, [visible, scroller]);

  if (items.length === 0) {
    return (
      <div
        ref={ref}
        data-testid="transcript"
        tabIndex={0}
        aria-label="Conversation"
        className="min-h-0 flex-1 overflow-y-auto focus-visible:outline-none"
      >
        <div className="mx-auto flex h-full max-w-md flex-col items-center justify-center px-6 py-12 text-center">
          <div className="mb-5 flex h-14 w-14 items-center justify-center rounded-2xl border border-sky-400/15 bg-sky-400/[0.07] text-status-info shadow-lg shadow-sky-950/20">
            <Icon name="sparkles" size={27} />
          </div>
          <h2 className="text-xl font-semibold tracking-tight text-conversation-fg">
            {sessionId ? "What should we work on?" : "Build with yaah"}
          </h2>
          <p className="mt-2 text-sm leading-6 text-fg-faint">
            {sessionId
              ? "Ask a question, inspect the workspace, or start a task. Yaah can use tools and show its work here."
              : "Open a workspace and start a session to begin a conversation."}
          </p>
          {sessionId && (
            <div className="mt-6 flex items-center gap-2 rounded-full border border-slate-800 bg-conversation-surface/50 px-3 py-1.5 text-[10px] text-fg-faint">
              <Icon name="command" size={12} />
              Type : for commands and skills
            </div>
          )}
        </div>
      </div>
    );
  }

  const lastId = shown.length > 0 ? shown[shown.length - 1].id : null;

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      {hidden > 0 && atTop && (
        <div className="flex shrink-0 justify-center border-b border-slate-800/60 bg-app-surface/60 px-4 py-1.5">
          <button
            type="button"
            onClick={showEarlier}
            className="rounded-full border border-slate-800 bg-conversation-surface/60 px-3 py-1 text-[10px] uppercase tracking-[0.14em] text-fg-faint transition-colors hover:border-slate-700 hover:text-conversation-fg"
          >
            Show earlier messages ({hidden} hidden)
          </button>
        </div>
      )}
      <div
        ref={ref}
        data-testid="transcript"
        tabIndex={0}
        aria-label="Conversation"
        className="min-h-0 flex-1 overflow-y-auto focus-visible:outline-none"
      >
        <div
          data-testid="transcript-list"
          className="mx-auto flex w-full max-w-4xl flex-col gap-4 px-6 py-6 max-[1100px]:px-4"
        >
          {shown.map((item) => (
            <TranscriptItem
              key={item.id}
              item={item}
              level={zoomLevel}
              streaming={streaming}
              isLast={item.id === lastId}
            />
          ))}
          {error && (
            <p
              role="alert"
              className="rounded-lg border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-xs leading-5 text-status-danger"
            >
              {error}
            </p>
          )}
          <StopNote stopReason={stopReason} />
        </div>
      </div>
      {!following && (
        <div className="flex shrink-0 justify-center border-t border-slate-800/60 bg-app-surface/60 px-4 py-1.5">
          <Tooltip content="New output is arriving below; follow it again">
            <IconButton
              size="2"
              variant="soft"
              color="gray"
              aria-label="Jump to latest"
              onClick={follow}
              className="rounded-full"
            >
              <Icon name="chevron-down" size={16} />
            </IconButton>
          </Tooltip>
        </div>
      )}
    </div>
  );
});
