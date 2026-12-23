import { lazy, Suspense, type MouseEvent as ReactMouseEvent } from "react";
import { Tabs } from "@radix-ui/themes";
import { useActions, useConversation, useWorkbench } from "../state/workbench";
import { clampPanelWidth, type PanelId } from "../lib/panel-layout";
import { BrowserPanel } from "./BrowserPanel";
import { Icon, type IconName } from "./Icon";
import { InfoPanel } from "./InfoPanel";
import { TasksPanel } from "./TasksPanel";
import { Surface, surfaceClass } from "./ui/Surface";

// xterm is ~300 kB of the bundle and only matters once the terminal is opened.
const TerminalPanel = lazy(() => import("./TerminalPanel").then((module) => ({ default: module.TerminalPanel })));

const TOOL_PANELS: Array<{ id: PanelId; label: string; icon: IconName }> = [
  { id: "info", label: "Info", icon: "info" },
  { id: "tasks", label: "Tasks", icon: "list-checks" },
  { id: "browser", label: "Browser", icon: "globe" },
  { id: "terminal", label: "Terminal", icon: "terminal" },
];

const TAB_CONTENT = "flex h-full flex-col overflow-hidden outline-none";

export function PanelHost() {
  const { activeWorkspace, activeSessionName, mcpServers, mcpError, panelLayout, subagent } = useWorkbench();
  const { conversation, busy } = useConversation();
  const { openPanel, setPanelWidth, changeConfig } = useActions();
  const activePanel = panelLayout.activePanel;
  const panelWidth = panelLayout.width;
  // Open matches the server's CountOpen definition (pending/in_progress);
  // completed and cancelled are terminal. Zero hides the badge entirely.
  const openTodoCount = conversation.todos.filter(
    (entry) => entry.status === "pending" || entry.status === "in_progress",
  ).length;

  const startResize = (e: ReactMouseEvent) => {
    e.preventDefault();
    const startX = e.clientX;
    const startWidth = panelWidth;
    const onMove = (ev: MouseEvent) => setPanelWidth(clampPanelWidth(startWidth + (startX - ev.clientX)));
    const onUp = () => {
      window.removeEventListener("mousemove", onMove);
      window.removeEventListener("mouseup", onUp);
    };
    window.addEventListener("mousemove", onMove);
    window.addEventListener("mouseup", onUp);
  };

  if (!activePanel) return null;

  return (
    <Surface
      as="aside"
      tone="conversation"
      className="order-3 flex shrink-0 border-l border-slate-800/80"
      aria-label="Workspace tools"
    >
      <div
        role="separator"
        aria-label="Resize panel"
        aria-orientation="vertical"
        title="Drag to resize"
        tabIndex={0}
        onKeyDown={(e) => {
          if (e.key === "ArrowLeft") setPanelWidth(clampPanelWidth(panelWidth + 24));
          if (e.key === "ArrowRight") setPanelWidth(clampPanelWidth(panelWidth - 24));
        }}
        className="w-1 cursor-col-resize bg-slate-900 transition-colors hover:bg-sky-500/60 focus-visible:bg-sky-500/60 focus-visible:outline-none"
        onMouseDown={startResize}
      />
      <Tabs.Root
        value={activePanel}
        onValueChange={(value) => openPanel(value as PanelId)}
        className="flex h-full min-w-0 flex-col overflow-hidden"
        style={{ width: `${panelWidth}px` }}
      >
        <Tabs.List
          size="1"
          className={`flex h-16 shrink-0 items-center gap-1 overflow-x-auto border-b border-slate-800/70 ${surfaceClass("pane-header")} px-3`}
          aria-label="Workspace tool views"
          data-testid="panel-header"
        >
          {TOOL_PANELS.map((panel) => (
            <Tabs.Trigger key={panel.id} value={panel.id} className="gap-1.5" aria-label={`${panel.label} view`}>
              <Icon name={panel.icon} size={13} />
              {panel.label}
              {panel.id === "tasks" && openTodoCount > 0 && (
                <span
                  className="ml-0.5 rounded-full bg-amber-500/25 px-1.5 text-[10px] font-semibold leading-4 text-amber-300"
                  aria-label={`${openTodoCount} open tasks`}
                  data-testid="tasks-badge"
                >
                  {openTodoCount}
                </span>
              )}
            </Tabs.Trigger>
          ))}
        </Tabs.List>
        <div className="min-h-0 flex-1" data-testid="tool-panel">
          <Tabs.Content value="info" className={TAB_CONTENT}>
            <InfoPanel
              workspace={activeWorkspace}
              sessionName={activeSessionName}
              busy={busy}
              configOptions={conversation.configOptions}
              onConfigChange={(configId, value) => void changeConfig(configId, value)}
              usage={conversation.usage}
              mcpServers={mcpServers}
              mcpError={mcpError}
              subagent={subagent}
            />
          </Tabs.Content>
          <Tabs.Content value="tasks" className={TAB_CONTENT}>
            <TasksPanel todos={conversation.todos} />
          </Tabs.Content>
          {activeWorkspace ? (
            <>
              <Tabs.Content value="browser" className={TAB_CONTENT}>
                <BrowserPanel />
              </Tabs.Content>
              <Tabs.Content value="terminal" className={TAB_CONTENT}>
                <Suspense fallback={<p className="p-4 text-xs text-fg-faint">Loading terminal…</p>}>
                  <TerminalPanel cwd={activeWorkspace.path} />
                </Suspense>
              </Tabs.Content>
            </>
          ) : (
            (activePanel === "browser" || activePanel === "terminal") && (
              <p className="p-4 text-xs text-fg-faint">Open a workspace to use tools.</p>
            )
          )}
        </div>
      </Tabs.Root>
    </Surface>
  );
}
