import { IconButton, Select, Tooltip } from "@radix-ui/themes";
import { ZOOM_LEVELS, zoomLevelName, type ZoomLevel } from "../lib/transcript-zoom";
import { useActions, useConversation, useWorkbench } from "../state/workbench";
import { Composer } from "./Composer";
import { Icon } from "./Icon";
import { Transcript } from "./Transcript";

export function ChatPane() {
  const { activeWorkspace, activeSessionName, error, panelLayout, sidebarOpen, zoomLevel } = useWorkbench();
  const { conversation, busy } = useConversation();
  const { changeConfig, togglePanel, toggleSidebar, dismissError, setZoom } = useActions();
  const activePanel = panelLayout.activePanel;

  return (
    <main className="order-2 flex min-w-0 flex-1 flex-col bg-canvas">
      <header className="relative flex min-h-16 shrink-0 flex-wrap items-center gap-x-4 gap-y-2 border-b border-slate-800/80 bg-surface/65 px-5 py-2.5">
        <Tooltip content={sidebarOpen ? "Hide sessions sidebar" : "Show sessions sidebar"}>
          <IconButton
            size="2"
            variant="soft"
            color="gray"
            aria-label={sidebarOpen ? "Hide sessions sidebar" : "Show sessions sidebar"}
            aria-expanded={sidebarOpen}
            onClick={toggleSidebar}
          >
            <Icon name={sidebarOpen ? "chevron-right" : "menu"} size={17} />
          </IconButton>
        </Tooltip>
        {/* The title block is pinned to the banner's geometric center,
            independent of how wide either side's controls are. */}
        <div className="pointer-events-none absolute left-1/2 top-1/2 w-max max-w-[50%] -translate-x-1/2 -translate-y-1/2">
          <div className="flex items-center justify-center gap-1.5 text-[10px] font-medium uppercase tracking-[0.12em] text-slate-600">
            <Icon name="folder" size={12} />
            <span className="truncate">{activeWorkspace?.name ?? "Workspace"}</span>
          </div>
          <div className="mt-0.5 flex items-center justify-center gap-2">
            <h2 className="truncate text-sm font-semibold tracking-tight text-slate-200">{activeSessionName}</h2>
            {busy && (
              <span
                className="h-1.5 w-1.5 shrink-0 animate-pulse rounded-full bg-sky-400"
                aria-label="Turn in progress"
              />
            )}
          </div>
        </div>
        <div className="ml-auto flex flex-wrap items-center justify-end gap-2">
          {conversation.configOptions.map((option) => (
            <label key={option.id} className="flex items-center gap-1.5 text-[10px] font-medium text-slate-500">
              {option.name}
              <Select.Root
                size="1"
                value={option.currentValue ?? ""}
                onValueChange={(value) => void changeConfig(option.id, value)}
              >
                <Select.Trigger variant="surface" aria-label={option.name} placeholder="Not set" />
                <Select.Content position="popper">
                  {(option.options ?? []).map((choice) => (
                    <Select.Item key={choice.value} value={choice.value}>
                      {choice.name}
                    </Select.Item>
                  ))}
                </Select.Content>
              </Select.Root>
            </label>
          ))}
          <Tooltip content="Transcript detail — Cmd/Ctrl+Shift+Plus and Minus zoom, Cmd/Ctrl+Shift+0 resets">
            <label className="flex items-center gap-1.5 text-[10px] font-medium text-slate-500">
              Zoom
              <Select.Root
                size="1"
                value={String(zoomLevel)}
                onValueChange={(value) => setZoom(Number(value) as ZoomLevel)}
              >
                <Select.Trigger variant="surface" aria-label="Transcript zoom" />
                <Select.Content position="popper">
                  {ZOOM_LEVELS.map((level) => (
                    <Select.Item key={level} value={String(level)}>
                      {level}: {zoomLevelName(level)}
                    </Select.Item>
                  ))}
                </Select.Content>
              </Select.Root>
            </label>
          </Tooltip>
          {conversation.usage?.used !== undefined && (
            <span className="rounded-full bg-slate-800/70 px-2.5 py-1 text-[10px] tabular-nums text-slate-500">
              Context {conversation.usage.used}
              {conversation.usage.size ? ` / ${conversation.usage.size}` : ""}
            </span>
          )}
          <Tooltip content={activePanel ? "Close workspace tools" : "Open session info and workspace tools"}>
            <IconButton
              size="2"
              variant={activePanel ? "solid" : "soft"}
              color={activePanel ? "sky" : "gray"}
              className="ml-1"
              aria-label={activePanel ? "Close info pane" : "Open info pane"}
              aria-expanded={Boolean(activePanel)}
              onClick={togglePanel}
            >
              <Icon name={activePanel ? "close" : "menu"} size={17} />
            </IconButton>
          </Tooltip>
        </div>
      </header>

      {error && (
        <div className="flex items-start gap-2 border-b border-rose-500/30 bg-rose-500/10 px-5 py-2.5">
          <p role="alert" className="flex-1 text-xs leading-5 text-rose-300">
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
      />
      <Composer />
    </main>
  );
}
