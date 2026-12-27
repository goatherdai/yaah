import { useCallback, useRef, useState } from "react";
import { IconButton, Select, Tooltip } from "@radix-ui/themes";
import { ZOOM_LEVELS, zoomLevelName, type ZoomLevel } from "../lib/transcript-zoom";
import { useActions, useConversation, useWorkbench } from "../state/workbench";
import { AgentActivityLine } from "./AgentActivityLine";
import { Composer } from "./Composer";
import { QueuedMessages } from "./QueuedMessages";
import { Icon } from "./Icon";
import { Transcript } from "./Transcript";
import { Surface } from "./ui/Surface";

export function ChatPane() {
  const { error, panelLayout, sidebarOpen, zoomLevel } = useWorkbench();
  const { conversation, busy } = useConversation();
  const { togglePanel, toggleSidebar, dismissError, setZoom } = useActions();
  const activePanel = panelLayout.activePanel;
  // With both side panes collapsed the conversation takes the extra room: the
  // transcript widens on wide screens while the composer and activity line
  // keep their fixed measure so prompts stay readable at one width.
  const wideConversation = !sidebarOpen && !activePanel;
  // The zoom hint is a tooltip on the select's own wrapper; left uncontrolled
  // it stays painted over the menu when the select opens and swallows clicks
  // on the first option. Driving both from one state keeps the hint shut while
  // the menu is up.
  const [zoomMenuOpen, setZoomMenuOpen] = useState(false);
  const [zoomHintOpen, setZoomHintOpen] = useState(false);
  const [following, setFollowing] = useState(true);
  const followRef = useRef<(() => void) | null>(null);
  const onFollowChange = useCallback((next: boolean) => setFollowing(next), []);

  return (
    <Surface as="main" tone="conversation" className="order-2 flex min-w-0 flex-1 flex-col">
      <Surface
        as="header"
        tone="pane-header"
        data-testid="chat-header"
        className="relative flex h-16 shrink-0 flex-wrap items-center gap-x-4 gap-y-2 overflow-hidden border-b border-slate-800/70 px-5 py-2.5"
      >
        <Tooltip content={sidebarOpen ? "Hide sessions sidebar" : "Show sessions sidebar"}>
          <IconButton
            size="2"
            variant="soft"
            color="gray"
            aria-label={sidebarOpen ? "Hide sessions sidebar" : "Show sessions sidebar"}
            aria-expanded={sidebarOpen}
            onClick={toggleSidebar}
          >
            <Icon name={sidebarOpen ? "chevron-left" : "menu"} size={17} />
          </IconButton>
        </Tooltip>
        {/* The banner's center holds the zoom select alone: the session title
            lives in the sidebar, and the absolutely-positioned title block
            that used to sit here overlapped the controls on either side.
            Keeping it in flow (rather than absolute) means it folds onto its
            own row with everything else when the banner wraps. */}
        <div className="flex flex-1 justify-center">
          <Select.Root
            size="1"
            value={String(zoomLevel)}
            onValueChange={(value) => setZoom(Number(value) as ZoomLevel)}
            onOpenChange={(open) => {
              setZoomMenuOpen(open);
              if (open) setZoomHintOpen(false);
            }}
          >
            <Tooltip
              content="Transcript detail — Cmd/Ctrl+Shift+Plus and Minus zoom, Cmd/Ctrl+Shift+0 resets"
              open={zoomHintOpen && !zoomMenuOpen}
              onOpenChange={(next) => setZoomHintOpen(next && !zoomMenuOpen)}
            >
              <Select.Trigger
                variant="ghost"
                aria-label="Transcript zoom"
                className="mx-0 h-5 gap-1 px-1.5 text-[10px] font-medium text-surround-fg"
              >
                <span className="text-fg-faint">Zoom</span>{" "}
                <span>
                  {zoomLevel}: {zoomLevelName(zoomLevel)}
                </span>
              </Select.Trigger>
            </Tooltip>
            <Select.Content position="popper">
              {ZOOM_LEVELS.map((level) => (
                <Select.Item key={level} value={String(level)}>
                  {level}: {zoomLevelName(level)}
                </Select.Item>
              ))}
            </Select.Content>
          </Select.Root>
        </div>
        <div className="flex flex-wrap items-center justify-end gap-2">
          <Tooltip content={activePanel ? "Close workspace tools" : "Open session info and workspace tools"}>
            <IconButton
              size="2"
              variant="soft"
              color="gray"
              className="ml-1"
              aria-label={activePanel ? "Close info pane" : "Open info pane"}
              aria-expanded={Boolean(activePanel)}
              onClick={togglePanel}
            >
              <Icon name={activePanel ? "chevron-right" : "menu"} size={17} />
            </IconButton>
          </Tooltip>
        </div>
      </Surface>

      {error && (
        <div className="flex items-start gap-2 border-b border-rose-500/30 bg-rose-500/10 px-5 py-2.5">
          <p role="alert" className="flex-1 text-xs leading-5 text-status-danger">
            {error}
          </p>
          <IconButton size="1" variant="ghost" color="gray" aria-label="Dismiss error" onClick={dismissError}>
            <Icon name="close" size={12} />
          </IconButton>
        </div>
      )}

      <Transcript
        key={conversation.sessionId ?? "empty"}
        items={conversation.items}
        sessionId={conversation.sessionId}
        error={conversation.error}
        stopReason={conversation.stopReason}
        zoomLevel={zoomLevel}
        streaming={busy}
        onFollowChange={onFollowChange}
        followRef={followRef}
        wide={wideConversation}
      />
      <AgentActivityLine following={following} onFollow={() => followRef.current?.()} />
      <QueuedMessages />
      <Composer />
    </Surface>
  );
}
