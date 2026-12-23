import { useEffect, useMemo, useState, type MouseEvent as ReactMouseEvent } from "react";
import { Button, IconButton, TextField, Tooltip } from "@radix-ui/themes";
import { useActions, useWorkbench } from "../state/workbench";
import { clampSidebarWidth } from "../lib/sidebar-layout";
import { groupSessions, sessionDisplayName } from "../lib/session-meta";
import { Icon } from "./Icon";
import { SessionRow } from "./SessionRow";
import { listRowClass } from "./ui/ListRow";
import { SectionHeader } from "./ui/SectionHeader";
import { Surface } from "./ui/Surface";

export function WorkspaceSidebar() {
  const {
    workspaces,
    activeWorkspace,
    activeWorkspaceId,
    sessions,
    sessionMeta,
    unread,
    sessionFlags,
    activeSessionId,
    sidebarOpen,
    sidebarWidth,
  } = useWorkbench();
  const { activateWorkspace, addWorkspace, removeWorkspace, newSession, openSettings, setSidebarWidth } = useActions();
  const [query, setQuery] = useState("");

  // A workspace switch starts a fresh session search, as it did when the query
  // lived in the shell.
  useEffect(() => setQuery(""), [activeWorkspaceId]);

  const grouped = useMemo(() => groupSessions(sessions, sessionMeta, query), [sessions, sessionMeta, query]);

  // Collapsed renders nothing at all: the toggle lives in the chat header,
  // the same way the right-hand tool pane collapses behind its own toggle.
  if (!sidebarOpen) return null;

  const renderRow = (session: (typeof sessions)[number]) => {
    const meta = sessionMeta[session.sessionId] ?? {};
    const flags = sessionFlags[session.sessionId];
    return (
      <SessionRow
        key={session.sessionId}
        session={session}
        name={sessionDisplayName(session, sessionMeta)}
        active={session.sessionId === activeSessionId}
        pinned={Boolean(meta.pinned)}
        archived={Boolean(meta.archived)}
        running={Boolean(flags?.running)}
        attention={Boolean(flags?.attention)}
        unread={Boolean(unread[session.sessionId])}
      />
    );
  };

  // Mirrored from the right-hand pane's separator: the handle sits on the
  // sidebar's right edge, so dragging right widens and left narrows.
  const startResize = (e: ReactMouseEvent) => {
    e.preventDefault();
    const startX = e.clientX;
    const startWidth = sidebarWidth;
    const onMove = (ev: MouseEvent) => setSidebarWidth(clampSidebarWidth(startWidth + (ev.clientX - startX)));
    const onUp = () => {
      window.removeEventListener("mousemove", onMove);
      window.removeEventListener("mouseup", onUp);
    };
    window.addEventListener("mousemove", onMove);
    window.addEventListener("mouseup", onUp);
  };

  return (
    <Surface
      as="aside"
      tone="conversation"
      className="order-1 flex shrink-0 flex-row border-r border-slate-800/80"
      style={{ width: `${sidebarWidth}px` }}
    >
      <div className="flex h-full min-w-0 flex-1 flex-col">
        <Surface
          as="header"
          tone="pane-header"
          data-testid="sidebar-header"
          className="flex h-16 shrink-0 items-center gap-3 border-b border-slate-800/70 px-4"
        >
          <div className="flex h-9 w-9 items-center justify-center rounded-xl border border-sky-400/20 bg-sky-500/10 text-status-info shadow-sm shadow-sky-950/30">
            <Icon name="sparkles" size={20} />
          </div>
          <div>
            <h1 className="text-[15px] font-semibold tracking-tight text-surround-fg">yaah desktop</h1>
            <p className="text-[9px] font-medium uppercase tracking-[0.18em] text-fg-faint">Agent workspace</p>
          </div>
        </Surface>

        <div className="shrink-0 p-3 pb-2">
          <div className="-mx-3 mb-2 flex items-center justify-between bg-pane-header px-3 py-1.5">
            <SectionHeader as="span">Workspaces</SectionHeader>
            <Tooltip content="Add workspace">
              <IconButton
                size="1"
                variant="ghost"
                color="gray"
                aria-label="Add workspace"
                onClick={() => void addWorkspace()}
              >
                <Icon name="plus" size={13} />
              </IconButton>
            </Tooltip>
          </div>
          <div className="space-y-1">
            {workspaces.map((workspace) => (
              <div
                key={workspace.id}
                className={`group relative flex items-center rounded-lg text-xs ${listRowClass(workspace.id === activeWorkspaceId, "bordered")}`}
              >
                <button
                  className="flex min-w-0 flex-1 items-center gap-2 px-2.5 py-2 text-left"
                  onClick={() => void activateWorkspace(workspace)}
                  title={workspace.path}
                >
                  <Icon
                    name="folder"
                    size={14}
                    className={
                      workspace.id === activeWorkspaceId ? "shrink-0 text-status-info" : "shrink-0 text-fg-faint"
                    }
                  />
                  <span className="truncate font-medium">{workspace.name}</span>
                </button>
                {/* Revealed on hover, so it overlays the row rather than
                    reserving a right-hand column the name can never use. The
                    gradient fades the name's tail under the clear button
                    instead of cutting it at the button's edge. */}
                <button
                  className="pointer-events-none absolute right-1 top-1/2 -translate-y-1/2 rounded bg-linear-to-l from-selection from-60% to-transparent py-1 pl-4 pr-1 text-surround-fg opacity-0 transition-opacity hover:text-status-danger group-hover:pointer-events-auto group-hover:opacity-100 group-focus-within:pointer-events-auto group-focus-within:opacity-100"
                  aria-label={`Remove workspace ${workspace.name}`}
                  onClick={() => void removeWorkspace(workspace)}
                >
                  <Icon name="close" size={12} />
                </button>
              </div>
            ))}
          </div>
        </div>

        {activeWorkspace ? (
          <div className="flex min-h-0 flex-1 flex-col">
            <div className="shrink-0 px-3 pb-2">
              <p className="mb-3 truncate px-1 font-mono text-[10px] text-fg-faint" title={activeWorkspace.path}>
                {activeWorkspace.path}
              </p>
              <div className="-mx-3 mb-2 flex items-center justify-between bg-pane-header px-3 py-1.5">
                <SectionHeader as="span">Sessions</SectionHeader>
                <Tooltip content="New session">
                  <IconButton
                    size="1"
                    variant="ghost"
                    color="gray"
                    aria-label="New session"
                    onClick={() => void newSession()}
                  >
                    <Icon name="plus" size={13} />
                  </IconButton>
                </Tooltip>
              </div>
              <TextField.Root
                size="1"
                className="w-full"
                placeholder="Search sessions…"
                aria-label="search sessions"
                value={query}
                onChange={(e) => setQuery(e.target.value)}
              >
                <TextField.Slot>
                  <Icon name="search" size={13} className="text-fg-faint" />
                </TextField.Slot>
              </TextField.Root>
            </div>
            <div className="min-h-0 flex-1 space-y-1 overflow-y-auto px-2 pb-3 pt-1">
              {grouped.pinned.length > 0 && (
                <div>
                  <SectionHeader size={9} className="px-2 pb-1.5 pt-1">
                    Pinned
                  </SectionHeader>
                  <div className="space-y-1">{grouped.pinned.map(renderRow)}</div>
                </div>
              )}
              {grouped.active.map(renderRow)}
              {grouped.archived.length > 0 && (
                <div className="pt-2">
                  <SectionHeader size={9} className="px-2 pb-1.5">
                    Archived
                  </SectionHeader>
                  <div className="space-y-1">{grouped.archived.map(renderRow)}</div>
                </div>
              )}
            </div>
          </div>
        ) : (
          <div className="flex flex-1 items-center justify-center p-6 text-center">
            <p className="max-w-40 text-xs leading-5 text-fg-faint">Add a workspace folder to start a conversation.</p>
          </div>
        )}

        <div className="shrink-0 border-t border-slate-800/70 p-2">
          <Button
            size="2"
            variant="ghost"
            color="gray"
            className="w-full justify-start"
            onClick={openSettings}
            aria-label="Open settings"
          >
            <Icon name="settings" size={15} />
            Settings
            <kbd className="ml-auto font-mono text-[9px] text-fg-faint">⌘,</kbd>
          </Button>
        </div>
      </div>
      <div
        role="separator"
        aria-label="Resize sidebar"
        aria-orientation="vertical"
        title="Drag to resize"
        tabIndex={0}
        onKeyDown={(e) => {
          if (e.key === "ArrowRight") setSidebarWidth(clampSidebarWidth(sidebarWidth + 24));
          if (e.key === "ArrowLeft") setSidebarWidth(clampSidebarWidth(sidebarWidth - 24));
        }}
        className="w-1 shrink-0 cursor-col-resize bg-slate-900 transition-colors hover:bg-sky-500/60 focus-visible:bg-sky-500/60 focus-visible:outline-none"
        onMouseDown={startResize}
      />
    </Surface>
  );
}
