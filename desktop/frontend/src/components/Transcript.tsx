import { memo, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import type { ConversationItem } from "../lib/conversation/reducer";
import { itemVisibleAtLevel, type ZoomLevel } from "../lib/transcript-zoom";
import { TRANSCRIPT_WINDOW, nextWindow, windowItems } from "../lib/transcript-window";
import { transcriptSignature } from "../lib/stick-to-bottom";
import { useStickToBottom } from "../hooks/use-stick-to-bottom";
import { Icon } from "./Icon";
import { TranscriptItem } from "./TranscriptItem";
import { Card } from "./ui/Card";
import { SectionHeader, sectionHeaderClass } from "./ui/SectionHeader";
import { Surface, surfaceClass } from "./ui/Surface";

interface TranscriptProps {
  items: ConversationItem[];
  sessionId: string | null;
  error: string | null;
  stopReason: string | null;
  zoomLevel: ZoomLevel;
  /** The turn is running: the newest assistant row may still be growing. */
  streaming?: boolean;
  /** Reports whether the transcript is following the streaming tail. */
  onFollowChange?: (following: boolean) => void;
  /** Lets a sibling row re-follow without owning the scroll hook. */
  followRef?: { current: (() => void) | null };
  /**
   * Both side panes are collapsed, so the conversation may use more of the
   * window. The extra measure applies only on wide screens; the composer and
   * activity line keep their own fixed measure.
   */
  wide?: boolean;
}

function StopNote({ stopReason }: { stopReason: string | null }) {
  if (!stopReason || stopReason === "end_turn") return null;
  return (
    <SectionHeader as="p" weight="normal" className="text-center">
      Turn ended: {stopReason}
    </SectionHeader>
  );
}

/**
 * The conversation area. Memoized so a draft keystroke or a sidebar interaction
 * does not re-render the transcript; only a new items array (a streamed chunk)
 * does.
 *
 * Long sessions are windowed to the newest TRANSCRIPT_WINDOW items. The
 * "show earlier" control lives above the scroll area on purpose: inside it, it
 * would scroll the reader's position away. The "jump to latest" control lives
 * in the activity line below, where it stays reachable while the reader is
 * parked mid-history.
 */
export const Transcript = memo(function Transcript({
  items,
  sessionId,
  error,
  stopReason,
  zoomLevel,
  streaming = false,
  onFollowChange,
  followRef,
  wide = false,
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

  useEffect(() => {
    onFollowChange?.(following);
  }, [following, onFollowChange]);

  useEffect(() => {
    if (!followRef) return;
    followRef.current = follow;
    return () => {
      followRef.current = null;
    };
  }, [follow, followRef]);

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
            <Card
              tone="conversation-surface"
              shade={50}
              radius="full"
              border="slate-800"
              className="mt-6 flex items-center gap-2 px-3 py-1.5 text-[10px] text-fg-faint"
            >
              <Icon name="command" size={12} />
              Type : for commands and skills
            </Card>
          )}
        </div>
      </div>
    );
  }

  const lastId = shown.length > 0 ? shown[shown.length - 1].id : null;

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      {hidden > 0 && atTop && (
        <Surface tone="conversation" className="flex shrink-0 justify-center border-b border-slate-800/60 px-4 py-1.5">
          <button
            type="button"
            onClick={showEarlier}
            className={`rounded-full border border-slate-800 px-3 py-1 transition-colors hover:border-slate-700 hover:text-conversation-fg ${sectionHeaderClass({ weight: "normal" })} ${surfaceClass("conversation-surface", 60)}`}
          >
            Show earlier messages ({hidden} hidden)
          </button>
        </Surface>
      )}
      {/* The gutter matches the composer's own px-4 wrapper so a card's outer
          edge lines up with the prompt box, and in the compacted state both
          columns share the same max-w-4xl measure. */}
      <div
        ref={ref}
        data-testid="transcript"
        tabIndex={0}
        aria-label="Conversation"
        className="min-h-0 flex-1 overflow-y-auto px-4 focus-visible:outline-none"
      >
        <div
          data-testid="transcript-list"
          className={`mx-auto flex w-full flex-col gap-4 py-6 ${
            wide ? "max-w-4xl xl:max-w-5xl 2xl:max-w-6xl" : "max-w-4xl"
          }`}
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
    </div>
  );
});
