import { useEffect, useRef, useState, type MouseEvent as ReactMouseEvent } from "react";
import { Events } from "@wailsio/runtime";
import {
  AddWorkspace,
  ListMCPServers,
  ListWorkflows,
  ListWorkspaces,
  OpenWorkspace,
  PickWorkspaceDirectory,
  RemoveWorkspace,
  SessionCancel,
  SessionCompact,
  SessionDelete,
  SessionFollowUp,
  SessionSteer,
  SessionList,
  SessionLoad,
  SessionNew,
  SessionPrompt,
  SetConfigOption,
  RespondElicitation,
  RespondPermission,
} from "../bindings/desktopbridge";
import type {
  ACPAvailableCommand,
  ACPConfigOption,
  ACPUIEvent,
  ACPWorkflowInfo,
} from "./types/acp";
import type { PermissionOption, SessionSummary } from "./types/session";
import type { WorkspaceInfo } from "./types/workspace";
import {
  conversationReducer,
  initialConversationState,
  type ConversationItem,
  type ConversationState,
} from "./lib/conversation/reducer";
import { applyUIEvent } from "./lib/conversation/event-router";
import { DiffView } from "./components/DiffView";
import { CommandPalette } from "./components/CommandPalette";
import type { PaletteCommand } from "./components/CommandPalette";
import { SettingsPanel } from "./components/SettingsPanel";
import { GitPanel } from "./components/GitPanel";
import { FilesPanel } from "./components/FilesPanel";
import { TerminalPanel } from "./components/TerminalPanel";
import { BrowserPanel } from "./components/BrowserPanel";
import { SessionsPanel } from "./components/SessionsPanel";
import { Markdown } from "./components/Markdown";
import { TracesPanel } from "./components/TracesPanel";
import { WorkflowPanel } from "./components/WorkflowPanel";
import { SupervisionPanel } from "./components/SupervisionPanel";
import { WorkflowPicker } from "./components/WorkflowPicker";
import { TextPromptDialog } from "./components/TextPromptDialog";
import {
  clampPanelWidth,
  getPanelLayout,
  loadPanelLayouts,
  savePanelLayouts,
  setPanelLayout,
  type PanelId,
  type PanelLayout,
  type PanelLayoutMap,
} from "./lib/panel-layout";
import type { MCPServerInfo } from "./types/settings";
import {
  clearSessionMeta,
  groupSessions,
  loadSessionMeta,
  saveSessionMeta,
  sessionDisplayName,
  updateSessionMeta,
  type SessionMeta,
  type SessionMetaMap,
} from "./lib/session-meta";

const EVENT_PREFIX = "yaah:stream:";

function elicitationOptions(schema: unknown): string[] {
  if (typeof schema !== "object" || schema === null) return [];
  const props = (schema as { properties?: unknown }).properties;
  if (typeof props !== "object" || props === null) return [];
  const answer = (props as { answer?: unknown }).answer;
  if (typeof answer !== "object" || answer === null) return [];
  const values = (answer as { enum?: unknown }).enum;
  if (!Array.isArray(values)) return [];
  return values.filter((value): value is string => typeof value === "string");
}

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

function ToolCard({ item }: { item: Extract<ConversationItem, { kind: "tool" }> }) {
  const [open, setOpen] = useState(() => hasDiffContent(item.content));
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
    <div className="rounded-md border border-slate-800 bg-slate-900/60 p-3 text-sm">
      <button className="flex w-full items-center justify-between gap-2 text-left" onClick={() => setOpen((v) => !v)}>
        <span className="font-mono text-xs text-slate-200">{item.title}</span>
        <span className="rounded bg-slate-800 px-2 py-0.5 text-[11px] text-slate-400">{item.status}</span>
      </button>
      {locations.length > 0 && (
        <div className="mt-1 space-y-0.5 font-mono text-[10px] text-slate-500">
          {locations.map((loc, i) => (
            <div key={i} className="truncate" title={loc.path}>
              {loc.path}
              {loc.line ? `:${loc.line}` : ""}
            </div>
          ))}
        </div>
      )}
      {open && (
        <div className="mt-2 space-y-2">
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
              <p className="text-[10px] text-slate-600">
                Tool output is not included when replaying a saved session.
              </p>
            </>
          ) : (
            <p className="text-xs text-slate-600">No output recorded.</p>
          )}
        </div>
      )}
    </div>
  );
}

function ConversationItemView({ item }: { item: ConversationItem }) {
  switch (item.kind) {
    case "user":
      return (
        <div className="ml-auto max-w-[85%] rounded-lg bg-sky-600/80 px-3 py-2 text-sm text-white">
          {item.text}
        </div>
      );
    case "assistant":
      return (
        <div className="max-w-[90%] rounded-lg bg-slate-900 px-3 py-2 text-sm text-slate-200">
          {item.thinking && <div className="mb-1 text-xs italic text-slate-500">{item.thinking}</div>}
          {item.text && <Markdown text={item.text} />}
        </div>
      );
    case "tool":
      return <ToolCard item={item} />;
    case "plan":
      return (
        <div className="rounded-md border border-slate-800 bg-slate-900/40 p-2 text-xs text-slate-300">
          <div className="mb-1 font-semibold text-slate-400">Plan</div>
          {item.entries.map((entry, i) => (
            <div key={i}>
              {entry.status === "completed" ? "✓" : "○"} {entry.content}
            </div>
          ))}
        </div>
      );
  }
}

function PermissionModal({
  options,
  toolTitle,
  onChoose,
}: {
  options: PermissionOption[];
  toolTitle?: string;
  onChoose: (optionId: string) => void;
}) {
  return (
    <div className="fixed inset-0 flex items-center justify-center bg-black/60 p-4">
      <div className="w-full max-w-lg rounded-lg border border-amber-500/40 bg-slate-900 p-4">
        <h2 className="text-sm font-semibold text-amber-300">Permission requested</h2>
        {toolTitle && <p className="mt-1 font-mono text-xs text-slate-400">{toolTitle}</p>}
        <div className="mt-4 flex flex-wrap gap-2">
          {options.map((option) => (
            <button
              key={option.optionId}
              className={`rounded-md px-3 py-1.5 text-sm font-medium ${
                option.kind.startsWith("allow")
                  ? "bg-emerald-600 text-white hover:bg-emerald-500"
                  : "border border-slate-700 text-slate-200 hover:bg-slate-800"
              }`}
              onClick={() => onChoose(option.optionId)}
            >
              {option.name}
            </button>
          ))}
        </div>
      </div>
    </div>
  );
}

function ElicitationModal({
  message,
  options,
  onAnswer,
  onCancel,
}: {
  message: string;
  options: string[];
  onAnswer: (answer: string) => void;
  onCancel: () => void;
}) {
  const [value, setValue] = useState(options[0] ?? "");
  return (
    <div className="fixed inset-0 flex items-center justify-center bg-black/60 p-4">
      <div className="w-full max-w-lg rounded-lg border border-sky-500/40 bg-slate-900 p-4">
        <h2 className="text-sm font-semibold text-sky-300">Question from yaah</h2>
        <p className="mt-1 text-sm text-slate-200">{message}</p>
        <div className="mt-3 space-y-2">
          {options.length > 0 ? (
            options.map((option) => (
              <label key={option} className="flex items-center gap-2 text-sm text-slate-200">
                <input
                  type="radio"
                  name="elicitation-answer"
                  checked={value === option}
                  onChange={() => setValue(option)}
                />
                {option}
              </label>
            ))
          ) : (
            <input
              className="w-full rounded-md border border-slate-700 bg-slate-950 px-2 py-1.5 text-sm text-slate-200"
              value={value}
              onChange={(e) => setValue(e.target.value)}
              aria-label="answer"
            />
          )}
        </div>
        <div className="mt-4 flex justify-end gap-2">
          <button className="rounded-md border border-slate-700 px-3 py-1.5 text-sm" onClick={onCancel}>
            Cancel
          </button>
          <button
            className="rounded-md bg-sky-600 px-3 py-1.5 text-sm font-medium text-white hover:bg-sky-500"
            onClick={() => onAnswer(value)}
          >
            Answer
          </button>
        </div>
      </div>
    </div>
  );
}

function App() {
  const [workspaces, setWorkspaces] = useState<WorkspaceInfo[]>([]);
  const [activeWorkspaceId, setActiveWorkspaceId] = useState<string | null>(null);
  const [sessions, setSessions] = useState<SessionSummary[]>([]);
  const [sessionQuery, setSessionQuery] = useState("");
  const [sessionMeta, setSessionMeta] = useState<SessionMetaMap>(() => loadSessionMeta());
  const [renamingId, setRenamingId] = useState<string | null>(null);
  const [renameValue, setRenameValue] = useState("");
  const [conversations, setConversations] = useState<Record<string, ConversationState>>({});
  const [activeSessionId, setActiveSessionId] = useState<string | null>(null);
  const [busySessions, setBusySessions] = useState<Record<string, boolean>>({});
  const [unreadSessions, setUnreadSessions] = useState<Record<string, boolean>>({});
  const [input, setInput] = useState("");
  const [workflows, setWorkflows] = useState<ACPWorkflowInfo[]>([]);
  const [paletteOpen, setPaletteOpen] = useState(false);
  const [paletteQuery, setPaletteQuery] = useState("");
  const [workflowPickerOpen, setWorkflowPickerOpen] = useState(false);
  const [workflowQuery, setWorkflowQuery] = useState("");
  const [textPromptMode, setTextPromptMode] = useState<"steer" | "followup" | null>(null);
  const [settingsOpen, setSettingsOpen] = useState(false);
  const [panelLayouts, setPanelLayouts] = useState<PanelLayoutMap>(() => loadPanelLayouts());
  const [mcpServers, setMcpServers] = useState<MCPServerInfo[]>([]);
  const [mcpError, setMcpError] = useState("");
  const [error, setError] = useState("");
  const activeSessionRef = useRef<string | null>(null);
  const activeWorkspaceRef = useRef<string | null>(null);
  const bootstrappedRef = useRef(false);
  const scrollRef = useRef<HTMLDivElement | null>(null);

  const activeWorkspace = workspaces.find((ws) => ws.id === activeWorkspaceId) ?? null;
  const panelScope = activeWorkspaceId ?? "";
  const panelLayout = getPanelLayout(panelLayouts, panelScope);
  const activePanel = panelLayout.activePanel;
  const panelWidth = panelLayout.width;
  const panelSide = panelLayout.side;
  const updatePanelLayout = (patch: Partial<PanelLayout>) => {
    setPanelLayouts((prev) => setPanelLayout(prev, panelScope, patch));
  };
  const togglePanel = (id: PanelId) => {
    updatePanelLayout({ activePanel: activePanel === id ? null : id });
  };
  const conversation = activeSessionId
    ? (conversations[activeSessionId] ?? { ...initialConversationState, sessionId: activeSessionId })
    : initialConversationState;
  const busy = activeSessionId ? Boolean(busySessions[activeSessionId]) : false;

  const updateConversation = (sessionId: string, updater: (prev: ConversationState) => ConversationState) => {
    setConversations((prev) => {
      const current = prev[sessionId] ?? { ...initialConversationState, sessionId };
      return { ...prev, [sessionId]: updater(current) };
    });
  };

  const markRead = (sessionId: string) => {
    setUnreadSessions((prev) => {
      if (!prev[sessionId]) return prev;
      const next = { ...prev };
      delete next[sessionId];
      return next;
    });
  };

  const activateWorkspace = async (ws: WorkspaceInfo) => {
    setError("");
    activeWorkspaceRef.current = ws.id;
    setActiveWorkspaceId(ws.id);
    activeSessionRef.current = null;
    setActiveSessionId(null);
    setSessionQuery("");
    setRenamingId(null);
    try {
      await OpenWorkspace(ws.id, ws.path);
      const [result, workflowResult] = await Promise.all([
        SessionList(ws.id, ws.path, ""),
        ListWorkflows(ws.id, ws.path).catch(() => ({ workflows: [] })),
      ]);
      setSessions(result.sessions ?? []);
      setWorkflows(workflowResult.workflows ?? []);
    } catch (e) {
      setError(String(e));
      setSessions([]);
      setWorkflows([]);
    }
  };

  useEffect(() => {
    const offs = workspaces.map((ws) =>
      Events.On(`${EVENT_PREFIX}${ws.id}`, (ev: any) => {
        const event = ev?.data as ACPUIEvent | undefined;
        if (!event?.type) return;
        if (event.workspaceId && event.workspaceId !== ws.id) return;
        const sessionId = event.sessionId;
        if (!sessionId) return;
        setConversations((prev) => {
          const base = prev[sessionId] ?? { ...initialConversationState, sessionId };
          return { ...prev, [sessionId]: applyUIEvent({ ...base, sessionId }, event) };
        });
        if (sessionId !== activeSessionRef.current && event.type === "session_update") {
          setUnreadSessions((prev) => (prev[sessionId] ? prev : { ...prev, [sessionId]: true }));
        }
      }),
    );
    return () => {
      for (const off of offs) off();
    };
  }, [workspaces]);

  useEffect(() => {
    scrollRef.current?.scrollTo({ top: scrollRef.current.scrollHeight });
  }, [conversation.items]);

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        setPaletteQuery("");
        setPaletteOpen((open) => !open);
      } else if ((e.metaKey || e.ctrlKey) && e.key === ",") {
        e.preventDefault();
        setSettingsOpen((open) => !open);
      } else if (e.key === "Escape") {
        setPaletteOpen(false);
        setWorkflowPickerOpen(false);
        setSettingsOpen(false);
        setTextPromptMode(null);
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, []);

  useEffect(() => {
    savePanelLayouts(panelLayouts);
  }, [panelLayouts]);

  useEffect(() => {
    if (!settingsOpen) return;
    let cancelled = false;
    setMcpError("");
    void ListMCPServers()
      .then((servers) => {
        if (!cancelled) setMcpServers(servers ?? []);
      })
      .catch((e) => {
        if (!cancelled) setMcpError(String(e));
      });
    return () => {
      cancelled = true;
    };
  }, [settingsOpen]);

  useEffect(() => {
    if (bootstrappedRef.current) return;
    bootstrappedRef.current = true;
    void (async () => {
      try {
        const list = await ListWorkspaces();
        setWorkspaces(list);
        if (list.length > 0) await activateWorkspace(list[0]);
      } catch (e) {
        setError(String(e));
      }
    })();
  }, []);

  const refreshSessions = async (workspaceID: string, cwd: string) => {
    try {
      const result = await SessionList(workspaceID, cwd, "");
      setSessions(result.sessions ?? []);
    } catch (e) {
      setError(String(e));
    }
  };

  const addWorkspace = async () => {
    try {
      const picked = await PickWorkspaceDirectory();
      if (!picked) return;
      const ws = await AddWorkspace(picked);
      setWorkspaces((prev) => (prev.some((w) => w.id === ws.id) ? prev : [...prev, ws]));
      await activateWorkspace(ws);
    } catch (e) {
      setError(String(e));
    }
  };

  const removeWorkspace = async (ws: WorkspaceInfo) => {
    try {
      await RemoveWorkspace(ws.id);
      const next = workspaces.filter((w) => w.id !== ws.id);
      setWorkspaces(next);
      if (activeWorkspaceId === ws.id) {
        activeWorkspaceRef.current = null;
        setActiveWorkspaceId(null);
        activeSessionRef.current = null;
        setActiveSessionId(null);
        setSessions([]);
        if (next.length > 0) await activateWorkspace(next[0]);
      }
    } catch (e) {
      setError(String(e));
    }
  };

  const newSession = async () => {
    if (!activeWorkspace) return;
    setError("");
    try {
      const result = await SessionNew(activeWorkspace.id, activeWorkspace.path);
      activeSessionRef.current = result.sessionId;
      setActiveSessionId(result.sessionId);
      markRead(result.sessionId);
      setConversations((prev) => ({
        ...prev,
        [result.sessionId]: {
          ...initialConversationState,
          sessionId: result.sessionId,
          configOptions: result.configOptions ?? [],
        },
      }));
      await refreshSessions(activeWorkspace.id, activeWorkspace.path);
    } catch (e) {
      setError(String(e));
    }
  };

  const openSession = async (sessionId: string) => {
    if (!activeWorkspace) return;
    setError("");
    activeSessionRef.current = sessionId;
    setActiveSessionId(sessionId);
    markRead(sessionId);
    // A session already loaded in this workspace keeps its live state so
    // switching back mid-turn neither loses events nor trips session/load's
    // busy rejection while a prompt is in flight.
    if (conversations[sessionId]) return;
    updateConversation(sessionId, () => ({ ...initialConversationState, sessionId }));
    try {
      const result = await SessionLoad(activeWorkspace.id, sessionId, activeWorkspace.path);
      updateConversation(sessionId, (prev) => ({
        ...prev,
        configOptions: result.configOptions ?? prev.configOptions,
      }));
    } catch (e) {
      setError(String(e));
    }
  };

  const deleteSession = async (sessionId: string) => {
    if (!activeWorkspace) return;
    try {
      await SessionDelete(activeWorkspace.id, sessionId);
      setConversations((prev) => {
        if (!(sessionId in prev)) return prev;
        const next = { ...prev };
        delete next[sessionId];
        return next;
      });
      setBusySessions((prev) => {
        if (!(sessionId in prev)) return prev;
        const next = { ...prev };
        delete next[sessionId];
        return next;
      });
      markRead(sessionId);
      setSessionMeta((prev) => {
        const next = clearSessionMeta(prev, sessionId);
        saveSessionMeta(next);
        return next;
      });
      if (renamingId === sessionId) setRenamingId(null);
      if (activeSessionRef.current === sessionId) {
        activeSessionRef.current = null;
        setActiveSessionId(null);
      }
      await refreshSessions(activeWorkspace.id, activeWorkspace.path);
    } catch (e) {
      setError(String(e));
    }
  };

  const send = async () => {
    const sessionId = activeSessionId;
    const workspaceID = activeWorkspace?.id;
    const text = input.trim();
    if (!sessionId || !text || busySessions[sessionId] || !workspaceID) return;
    setError("");
    setInput("");
    setBusySessions((prev) => ({ ...prev, [sessionId]: true }));
    updateConversation(sessionId, (prev) => conversationReducer(prev, { type: "user_prompt", text }));
    try {
      const result = await SessionPrompt(workspaceID, sessionId, text);
      updateConversation(sessionId, (prev) =>
        conversationReducer(prev, { type: "turn_complete", stopReason: result.stopReason }),
      );
    } catch (e) {
      setError(String(e));
      updateConversation(sessionId, (prev) =>
        conversationReducer(prev, { type: "error", message: String(e) }),
      );
    } finally {
      setBusySessions((prev) => {
        const next = { ...prev };
        delete next[sessionId];
        return next;
      });
    }
  };

  const cancel = async () => {
    if (activeSessionId && activeWorkspace) {
      await SessionCancel(activeWorkspace.id, activeSessionId);
    }
  };

  const choosePermission = async (optionId: string) => {
    const pending = conversation.permission;
    if (!pending || !activeWorkspace || !activeSessionId) return;
    try {
      await RespondPermission(activeWorkspace.id, JSON.stringify(pending.requestId), optionId);
    } catch (e) {
      setError(String(e));
    }
    updateConversation(activeSessionId, (prev) => conversationReducer(prev, { type: "permission_clear" }));
  };

  const answerElicitation = async (answer: string) => {
    const pending = conversation.elicitation;
    if (!pending || !activeWorkspace || !activeSessionId) return;
    try {
      await RespondElicitation(
        activeWorkspace.id,
        JSON.stringify(pending.requestId),
        "accept",
        JSON.stringify({ answer }),
      );
    } catch (e) {
      setError(String(e));
    }
    updateConversation(activeSessionId, (prev) => conversationReducer(prev, { type: "elicitation_clear" }));
  };

  const cancelElicitation = async () => {
    const pending = conversation.elicitation;
    if (!pending || !activeWorkspace || !activeSessionId) return;
    try {
      await RespondElicitation(activeWorkspace.id, JSON.stringify(pending.requestId), "cancel", "");
    } catch (e) {
      setError(String(e));
    }
    updateConversation(activeSessionId, (prev) => conversationReducer(prev, { type: "elicitation_clear" }));
  };

  const changeConfig = async (configId: string, value: string) => {
    if (!activeSessionId || !activeWorkspace) return;
    try {
      const options: ACPConfigOption[] = await SetConfigOption(
        activeWorkspace.id,
        activeSessionId,
        configId,
        value,
      );
      updateConversation(activeSessionId, (prev) => ({ ...prev, configOptions: options ?? prev.configOptions }));
    } catch (e) {
      setError(String(e));
    }
  };

  const startPanelResize = (e: ReactMouseEvent) => {
    e.preventDefault();
    const startX = e.clientX;
    const startWidth = panelWidth;
    const onMove = (ev: MouseEvent) => {
      const delta = panelSide === "left" ? ev.clientX - startX : startX - ev.clientX;
      updatePanelLayout({ width: clampPanelWidth(startWidth + delta) });
    };
    const onUp = () => {
      window.removeEventListener("mousemove", onMove);
      window.removeEventListener("mouseup", onUp);
    };
    window.addEventListener("mousemove", onMove);
    window.addEventListener("mouseup", onUp);
  };

  const openPalette = () => {
    setPaletteQuery("");
    setPaletteOpen(true);
  };

  const selectSkill = (command: ACPAvailableCommand) => {
    setInput(`/${command.name}${command.input?.hint ? " " : ""}`);
    setPaletteOpen(false);
  };

  const selectWorkflow = (workflow: ACPWorkflowInfo) => {
    setInput(`Run the workflow "${workflow.name}".`);
    setWorkflowPickerOpen(false);
    setPaletteOpen(false);
  };

  const openWorkflowPicker = () => {
    setWorkflowQuery("");
    setWorkflowPickerOpen(true);
    setPaletteOpen(false);
  };

  const submitTextPrompt = async (text: string) => {
    const mode = textPromptMode;
    setTextPromptMode(null);
    if (!mode || !activeWorkspace || !activeSessionId) return;
    try {
      if (mode === "steer") await SessionSteer(activeWorkspace.id, activeSessionId, text);
      else await SessionFollowUp(activeWorkspace.id, activeSessionId, text);
    } catch (e) {
      setError(String(e));
    }
  };

  const compactContext = async () => {
    if (!activeWorkspace || !activeSessionId) return;
    try {
      await SessionCompact(activeWorkspace.id, activeSessionId);
    } catch (e) {
      setError(String(e));
    }
  };

  const paletteCommands: PaletteCommand[] = [
    ...(activeWorkspace
      ? [
          {
            id: "new-session",
            title: "New session",
            onSelect: () => {
              setPaletteOpen(false);
              void newSession();
            },
          },
        ]
      : []),
    ...(activeWorkspace && activeSessionId
      ? [
          {
            id: "compact",
            title: "Compact context",
            hint: "TUI :compact",
            onSelect: () => {
              setPaletteOpen(false);
              void compactContext();
            },
          },
        ]
      : []),
    ...(busy && activeSessionId
      ? [
          {
            id: "steer",
            title: "Steer current turn…",
            hint: "TUI :steer",
            onSelect: () => {
              setPaletteOpen(false);
              setTextPromptMode("steer");
            },
          },
          {
            id: "followup",
            title: "Queue follow-up…",
            hint: "TUI :followup",
            onSelect: () => {
              setPaletteOpen(false);
              setTextPromptMode("followup");
            },
          },
          {
            id: "stop-turn",
            title: "Stop current turn",
            hint: "TUI :stop",
            onSelect: () => {
              setPaletteOpen(false);
              void cancel();
            },
          },
        ]
      : []),
    ...(activeWorkspace
      ? [{ id: "workflows", title: "Run workflow…", onSelect: openWorkflowPicker }]
      : []),
    {
      id: "settings",
      title: "Open settings",
      hint: "⌘,",
      onSelect: () => {
        setPaletteOpen(false);
        setSettingsOpen(true);
      },
    },
    {
      id: "toggle-git",
      title: "Toggle Git panel",
      onSelect: () => {
        setPaletteOpen(false);
        togglePanel("git");
      },
    },
    {
      id: "toggle-files",
      title: "Toggle Files panel",
      onSelect: () => {
        setPaletteOpen(false);
        togglePanel("files");
      },
    },
    ...workspaces
      .filter((ws) => ws.id !== activeWorkspaceId)
      .map((ws) => ({
        id: `switch-${ws.id}`,
        title: `Switch workspace: ${ws.name}`,
        hint: ws.path,
        onSelect: () => {
          setPaletteOpen(false);
          void activateWorkspace(ws);
        },
      })),
  ];

  const applySessionMeta = (sessionId: string, patch: Partial<SessionMeta>) => {
    setSessionMeta((prev) => {
      const next = updateSessionMeta(prev, sessionId, patch);
      saveSessionMeta(next);
      return next;
    });
  };

  const startRename = (session: SessionSummary) => {
    setRenamingId(session.sessionId);
    setRenameValue(sessionDisplayName(session, sessionMeta));
  };

  const commitRename = (session: SessionSummary) => {
    const label = renameValue.trim();
    applySessionMeta(session.sessionId, { label: label || undefined });
    setRenamingId(null);
  };

  const groupedSessions = groupSessions(sessions, sessionMeta, sessionQuery);

  const renderSessionRow = (session: SessionSummary) => {
    const meta = sessionMeta[session.sessionId] ?? {};
    const name = sessionDisplayName(session, sessionMeta);
    const sessionState = conversations[session.sessionId];
    const running = Boolean(busySessions[session.sessionId]);
    const attention = Boolean(sessionState?.permission || sessionState?.elicitation);
    const unread = Boolean(unreadSessions[session.sessionId]);
    const isRenaming = renamingId === session.sessionId;
    return (
      <div
        key={session.sessionId}
        className={`flex items-center rounded text-xs ${
          session.sessionId === activeSessionId
            ? "bg-slate-800 text-slate-100"
            : "text-slate-400 hover:bg-slate-900"
        }`}
      >
        {isRenaming ? (
          <input
            autoFocus
            className="min-w-0 flex-1 rounded border border-sky-500 bg-slate-950 px-1 py-1 text-xs text-slate-100 focus:outline-none"
            aria-label={`Rename ${name}`}
            value={renameValue}
            onChange={(e) => setRenameValue(e.target.value)}
            onBlur={() => commitRename(session)}
            onKeyDown={(e) => {
              if (e.key === "Enter") commitRename(session);
              if (e.key === "Escape") setRenamingId(null);
            }}
          />
        ) : (
          <button
            className="min-w-0 flex-1 px-2 py-1.5 text-left"
            onClick={() => openSession(session.sessionId)}
            onDoubleClick={() => startRename(session)}
            title={session.title ?? session.sessionId}
          >
            <span className="flex min-w-0 items-center gap-1.5">
              {running && (
                <span
                  aria-label="running"
                  className="h-1.5 w-1.5 shrink-0 animate-pulse rounded-full bg-sky-400"
                />
              )}
              {attention && (
                <span
                  aria-label="needs attention"
                  className="h-1.5 w-1.5 shrink-0 rounded-full bg-amber-400"
                />
              )}
              {!running && !attention && unread && (
                <span
                  aria-label="new activity"
                  className="h-1.5 w-1.5 shrink-0 rounded-full bg-emerald-400"
                />
              )}
              <span className="truncate">{name}</span>
            </span>
          </button>
        )}
        <button
          className="px-1 py-1.5 text-[11px] text-slate-500 hover:text-amber-300"
          aria-label={meta.pinned ? `Unpin session ${name}` : `Pin session ${name}`}
          title={meta.pinned ? "Unpin" : "Pin"}
          onClick={() => applySessionMeta(session.sessionId, { pinned: !meta.pinned })}
        >
          {meta.pinned ? "★" : "☆"}
        </button>
        <button
          className="px-1 py-1.5 text-[11px] text-slate-500 hover:text-sky-300"
          aria-label={`Rename session ${name}`}
          title="Rename"
          onClick={() => startRename(session)}
        >
          ✎
        </button>
        <button
          className="px-1 py-1.5 text-[11px] text-slate-500 hover:text-slate-200"
          aria-label={meta.archived ? `Unarchive session ${name}` : `Archive session ${name}`}
          title={meta.archived ? "Unarchive" : "Archive"}
          onClick={() => applySessionMeta(session.sessionId, { archived: !meta.archived })}
        >
          {meta.archived ? "↥" : "▣"}
        </button>
        <button
          className="px-1 py-1.5 text-[11px] text-slate-500 hover:text-rose-300"
          aria-label={`Delete session ${name}`}
          title="Delete"
          onClick={() => void deleteSession(session.sessionId)}
        >
          ×
        </button>
      </div>
    );
  };

  return (
    <div className="flex h-screen bg-slate-950 text-slate-200">
      <aside className="order-1 flex w-64 flex-col border-r border-slate-800 p-3">
        <h1 className="text-lg font-semibold tracking-tight">yaah</h1>

        <div className="mt-3 space-y-1">
          {workspaces.map((ws) => (
            <div
              key={ws.id}
              className={`flex items-center rounded text-xs ${
                ws.id === activeWorkspaceId
                  ? "bg-slate-800 text-slate-100"
                  : "text-slate-400 hover:bg-slate-900"
              }`}
            >
              <button
                className="min-w-0 flex-1 truncate px-2 py-1.5 text-left"
                onClick={() => void activateWorkspace(ws)}
                title={ws.path}
              >
                {ws.name}
              </button>
              <button
                className="px-2 py-1.5 text-slate-500 hover:text-rose-300"
                aria-label={`Remove workspace ${ws.name}`}
                onClick={() => void removeWorkspace(ws)}
              >
                ×
              </button>
            </div>
          ))}
        </div>

        <button
          className="mt-2 w-full rounded-md border border-slate-700 px-2 py-1.5 text-xs font-medium hover:bg-slate-800"
          onClick={addWorkspace}
        >
          Add workspace…
        </button>

        {activeWorkspace ? (
          <>
            <p className="mt-2 truncate text-xs text-slate-500" title={activeWorkspace.path}>
              {activeWorkspace.path}
            </p>
            <button
              className="mt-3 w-full rounded-md bg-sky-600 px-3 py-1.5 text-sm font-medium text-white hover:bg-sky-500"
              onClick={newSession}
            >
              New session
            </button>
            <button
              className="mt-1 w-full rounded-md border border-slate-700 px-3 py-1.5 text-xs font-medium hover:bg-slate-800"
              onClick={openPalette}
              aria-label="Open command palette"
            >
              Commands ⌘K
            </button>
            <button
              className="mt-1 w-full rounded-md border border-slate-700 px-3 py-1.5 text-xs font-medium hover:bg-slate-800"
              onClick={openWorkflowPicker}
              aria-label="Open workflows"
            >
              Workflows
            </button>
            <button
              className="mt-1 w-full rounded-md border border-slate-700 px-3 py-1.5 text-xs font-medium hover:bg-slate-800"
              onClick={() => setSettingsOpen(true)}
              aria-label="Open settings"
            >
              Settings
            </button>
            <input
              className="mt-3 w-full rounded-md border border-slate-700 bg-slate-900 px-2 py-1 text-xs placeholder:text-slate-600 focus:border-sky-500 focus:outline-none"
              placeholder="Search sessions…"
              aria-label="search sessions"
              value={sessionQuery}
              onChange={(e) => setSessionQuery(e.target.value)}
            />
            <div className="mt-2 flex-1 space-y-1 overflow-y-auto">
              {groupedSessions.pinned.length > 0 && (
                <div>
                  <div className="px-1 pb-1 text-[10px] font-semibold uppercase tracking-wide text-slate-500">
                    Pinned
                  </div>
                  <div className="space-y-1">{groupedSessions.pinned.map(renderSessionRow)}</div>
                </div>
              )}
              {groupedSessions.active.map(renderSessionRow)}
              {groupedSessions.archived.length > 0 && (
                <div className="pt-2">
                  <div className="px-1 pb-1 text-[10px] font-semibold uppercase tracking-wide text-slate-500">
                    Archived
                  </div>
                  <div className="space-y-1">{groupedSessions.archived.map(renderSessionRow)}</div>
                </div>
              )}
            </div>
          </>
        ) : (
          <p className="mt-3 text-xs text-slate-500">Add a workspace folder to start.</p>
        )}
      </aside>

      <main className={`flex min-w-0 flex-1 flex-col ${panelSide === "left" ? "order-3" : "order-2"}`}>
        {conversation.configOptions.length > 0 && (
          <div className="flex flex-wrap gap-2 border-b border-slate-800 px-4 py-2">
            {conversation.configOptions.map((option) => (
              <label key={option.id} className="flex items-center gap-1 text-xs text-slate-400">
                {option.name}
                <select
                  className="rounded border border-slate-700 bg-slate-900 px-1 py-0.5 text-xs text-slate-200"
                  value={option.currentValue ?? ""}
                  onChange={(e) => changeConfig(option.id, e.target.value)}
                >
                  {(option.options ?? []).map((choice) => (
                    <option key={choice.value} value={choice.value}>
                      {choice.name}
                    </option>
                  ))}
                </select>
              </label>
            ))}
            {conversation.usage?.used !== undefined && (
              <span className="ml-auto text-xs text-slate-500">
                context {conversation.usage.used}
                {conversation.usage.size ? ` / ${conversation.usage.size}` : ""}
              </span>
            )}
          </div>
        )}

        {error && (
          <p className="border-b border-rose-500/40 bg-rose-500/10 px-4 py-2 text-sm text-rose-300">{error}</p>
        )}

        <div ref={scrollRef} className="flex-1 space-y-3 overflow-y-auto p-4">
          {conversation.items.length === 0 ? (
            <p className="text-sm text-slate-600">
              {conversation.sessionId ? "Send a prompt to begin." : "Open a workspace and start a session."}
            </p>
          ) : (
            conversation.items.map((item) => <ConversationItemView key={item.id} item={item} />)
          )}
        </div>

        <div className="flex gap-2 border-t border-slate-800 p-3">
          <textarea
            className="flex-1 resize-none rounded-md border border-slate-700 bg-slate-900 px-3 py-2 text-sm placeholder:text-slate-600 focus:border-sky-500 focus:outline-none"
            rows={2}
            placeholder={conversation.sessionId ? "Ask yaah…" : "Start a session first"}
            value={input}
            onChange={(e) => setInput(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter" && !e.shiftKey) {
                e.preventDefault();
                void send();
              }
            }}
            disabled={!conversation.sessionId}
          />
          {busy ? (
            <button
              className="rounded-md border border-slate-700 px-4 py-2 text-sm font-medium hover:bg-slate-800"
              onClick={cancel}
            >
              Stop
            </button>
          ) : (
            <button
              className="rounded-md bg-sky-600 px-4 py-2 text-sm font-medium text-white hover:bg-sky-500 disabled:opacity-50"
              onClick={send}
              disabled={!conversation.sessionId || !input.trim()}
            >
              Send
            </button>
          )}
        </div>
      </main>

      <aside
        className={`flex ${panelSide === "left" ? "order-2 flex-row-reverse border-r" : "order-3 border-l"} border-slate-800`}
      >
        {activePanel && (
          <div
            role="separator"
            aria-label="Resize panel"
            title="Drag to resize"
            className="w-1 cursor-col-resize bg-slate-900 hover:bg-sky-500/40"
            onMouseDown={startPanelResize}
          />
        )}
        <div
          className={`flex w-11 flex-col items-center gap-1 p-1 ${
            panelSide === "left" ? "border-l border-slate-800" : "border-r border-slate-800"
          }`}
        >
          <button
            className={`w-full rounded py-1.5 text-[10px] ${
              activePanel === "git" ? "bg-slate-800 text-slate-100" : "text-slate-500 hover:bg-slate-900"
            }`}
            aria-label="Toggle git panel"
            onClick={() => togglePanel("git")}
          >
            Git
          </button>
          <button
            className={`w-full rounded py-1.5 text-[10px] ${
              activePanel === "files" ? "bg-slate-800 text-slate-100" : "text-slate-500 hover:bg-slate-900"
            }`}
            aria-label="Toggle files panel"
            onClick={() => togglePanel("files")}
          >
            Files
          </button>
          <button
            className={`w-full rounded py-1.5 text-[10px] ${
              activePanel === "terminal" ? "bg-slate-800 text-slate-100" : "text-slate-500 hover:bg-slate-900"
            }`}
            aria-label="Toggle terminal panel"
            onClick={() => togglePanel("terminal")}
          >
            Term
          </button>
          <button
            className={`w-full rounded py-1.5 text-[10px] ${
              activePanel === "browser" ? "bg-slate-800 text-slate-100" : "text-slate-500 hover:bg-slate-900"
            }`}
            aria-label="Toggle browser panel"
            onClick={() => togglePanel("browser")}
          >
            Web
          </button>
          <button
            className={`w-full rounded py-1.5 text-[10px] ${
              activePanel === "sessions" ? "bg-slate-800 text-slate-100" : "text-slate-500 hover:bg-slate-900"
            }`}
            aria-label="Toggle sessions panel"
            onClick={() => togglePanel("sessions")}
          >
            Hist
          </button>
          <button
            className={`w-full rounded py-1.5 text-[10px] ${
              activePanel === "traces" ? "bg-slate-800 text-slate-100" : "text-slate-500 hover:bg-slate-900"
            }`}
            aria-label="Toggle traces panel"
            onClick={() => togglePanel("traces")}
          >
            Trace
          </button>
          <button
            className={`w-full rounded py-1.5 text-[10px] ${
              activePanel === "workflows" ? "bg-slate-800 text-slate-100" : "text-slate-500 hover:bg-slate-900"
            }`}
            aria-label="Toggle workflow graph panel"
            onClick={() => togglePanel("workflows")}
          >
            DAG
          </button>
          <button
            className={`w-full rounded py-1.5 text-[10px] ${
              activePanel === "supervision" ? "bg-slate-800 text-slate-100" : "text-slate-500 hover:bg-slate-900"
            }`}
            aria-label="Toggle supervision panel"
            onClick={() => togglePanel("supervision")}
          >
            Sup
          </button>
          <button
            className="mt-auto w-full rounded py-1.5 text-[10px] text-slate-500 hover:bg-slate-900"
            aria-label={panelSide === "left" ? "Dock panel right" : "Dock panel left"}
            title={panelSide === "left" ? "Dock panel on right" : "Dock panel on left"}
            onClick={() => updatePanelLayout({ side: panelSide === "left" ? "right" : "left" })}
          >
            {panelSide === "left" ? "⇥" : "⇤"}
          </button>
        </div>
        {activePanel && (
          <div className="overflow-hidden" style={{ width: `${panelWidth}px` }} data-testid="tool-panel">
            {!activeWorkspace ? (
              <p className="p-3 text-xs text-slate-500">Open a workspace to use panels.</p>
            ) : activePanel === "git" ? (
              <GitPanel cwd={activeWorkspace.path} />
            ) : activePanel === "files" ? (
              <FilesPanel root={activeWorkspace.path} />
            ) : activePanel === "terminal" ? (
              <TerminalPanel cwd={activeWorkspace.path} />
            ) : activePanel === "browser" ? (
              <BrowserPanel />
            ) : activePanel === "sessions" ? (
              <SessionsPanel cwd={activeWorkspace.path} />
            ) : activePanel === "traces" ? (
              <TracesPanel />
            ) : activePanel === "workflows" ? (
              <WorkflowPanel workflows={workflows} />
            ) : (
              <SupervisionPanel />
            )}
          </div>
        )}
      </aside>

      {conversation.permission && (
        <PermissionModal
          options={conversation.permission.options}
          toolTitle={conversation.permission.toolCall?.title}
          onChoose={choosePermission}
        />
      )}
      {conversation.elicitation && (
        <ElicitationModal
          message={conversation.elicitation.message}
          options={elicitationOptions(conversation.elicitation.schema)}
          onAnswer={answerElicitation}
          onCancel={cancelElicitation}
        />
      )}
      {paletteOpen && (
        <CommandPalette
          commands={paletteCommands}
          skills={conversation.availableCommands ?? []}
          query={paletteQuery}
          onQueryChange={setPaletteQuery}
          onSelectSkill={selectSkill}
          onClose={() => setPaletteOpen(false)}
        />
      )}
      {workflowPickerOpen && (
        <WorkflowPicker
          workflows={workflows}
          query={workflowQuery}
          onQueryChange={setWorkflowQuery}
          onSelect={selectWorkflow}
          onClose={() => setWorkflowPickerOpen(false)}
        />
      )}
      {textPromptMode && (
        <TextPromptDialog
          title={textPromptMode === "steer" ? "Steer current turn" : "Queue follow-up"}
          placeholder={
            textPromptMode === "steer"
              ? "Guidance injected into the running turn…"
              : "Message to run after the current turn…"
          }
          onSubmit={(text) => void submitTextPrompt(text)}
          onClose={() => setTextPromptMode(null)}
        />
      )}
      {settingsOpen && (
        <SettingsPanel
          workspaces={workspaces}
          activeWorkspace={activeWorkspace}
          hasSession={Boolean(activeSessionId)}
          configOptions={conversation.configOptions}
          mcpServers={mcpServers}
          mcpError={mcpError}
          onConfigChange={changeConfig}
          onClose={() => setSettingsOpen(false)}
        />
      )}
    </div>
  );
}

export default App;
