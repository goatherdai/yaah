import { useEffect, useRef, useState, type MouseEvent as ReactMouseEvent } from "react";
import { Events } from "@wailsio/runtime";
import { Button, IconButton, Select, Tabs, TextArea, TextField, Tooltip } from "@radix-ui/themes";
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
import { Icon, type IconName } from "./components/Icon";
import { InfoPanel } from "./components/InfoPanel";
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

const TOOL_PANELS: Array<{ id: PanelId; label: string; icon: IconName }> = [
  { id: "info", label: "Info", icon: "info" },
  { id: "git", label: "Git", icon: "branch" },
  { id: "files", label: "Files", icon: "files" },
  { id: "terminal", label: "Terminal", icon: "terminal" },
  { id: "browser", label: "Browser", icon: "globe" },
  { id: "sessions", label: "History", icon: "history" },
  { id: "traces", label: "Traces", icon: "trace" },
  { id: "workflows", label: "DAG", icon: "workflow" },
  { id: "supervision", label: "Supervision", icon: "shield" },
];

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
    <div className="overflow-hidden rounded-xl border border-slate-800/90 bg-slate-900/55 text-sm shadow-sm">
      <button
        className="flex w-full items-center justify-between gap-3 px-3.5 py-3 text-left transition-colors hover:bg-slate-800/40"
        onClick={() => setOpen((v) => !v)}
      >
        <span className="flex min-w-0 items-center gap-2.5">
          <Icon name="terminal" size={15} className="shrink-0 text-slate-500" />
          <span className="truncate font-mono text-xs text-slate-200">{item.title}</span>
        </span>
        <span className={`shrink-0 rounded-full px-2 py-0.5 text-[10px] font-medium ${
          item.status === "completed" ? "bg-emerald-500/10 text-emerald-300" : "bg-slate-800 text-slate-400"
        }`}>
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
          {item.thinking && <div className="mb-2 text-xs italic leading-5 text-slate-500">{item.thinking}</div>}
          {item.text && <Markdown text={item.text} />}
        </div>
      );
    case "tool":
      return <ToolCard item={item} />;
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
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/75 p-4 backdrop-blur-sm">
      <div role="dialog" aria-label="Permission requested" className="w-full max-w-lg rounded-xl border border-amber-500/30 bg-[#0d1424] p-5 shadow-2xl">
        <div className="flex items-center gap-2">
          <Icon name="shield" size={17} className="text-amber-300" />
          <h2 className="text-sm font-semibold text-amber-200">Permission requested</h2>
        </div>
        {toolTitle && <p className="mt-1 font-mono text-xs text-slate-400">{toolTitle}</p>}
        <div className="mt-4 flex flex-wrap gap-2">
          {options.map((option) => (
            <Button
              key={option.optionId}
              size="2"
              variant={option.kind.startsWith("allow") ? "solid" : "soft"}
              color={option.kind.startsWith("allow") ? "green" : "gray"}
              onClick={() => onChoose(option.optionId)}
            >
              {option.name}
            </Button>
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
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/75 p-4 backdrop-blur-sm">
      <div role="dialog" aria-label="Question from yaah" className="w-full max-w-lg rounded-xl border border-sky-500/30 bg-[#0d1424] p-5 shadow-2xl">
        <div className="flex items-center gap-2">
          <Icon name="sparkles" size={17} className="text-sky-300" />
          <h2 className="text-sm font-semibold text-sky-200">Question from yaah</h2>
        </div>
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
            <TextField.Root
              size="2"
              value={value}
              onChange={(e) => setValue(e.target.value)}
              aria-label="answer"
            />
          )}
        </div>
        <div className="mt-4 flex justify-end gap-2">
          <Button size="2" variant="soft" color="gray" onClick={onCancel}>Cancel</Button>
          <Button size="2" onClick={() => onAnswer(value)}>Answer</Button>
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
  const updatePanelLayout = (patch: Partial<PanelLayout>) => {
    setPanelLayouts((prev) => setPanelLayout(prev, panelScope, patch));
  };
  const openPanel = (id: PanelId) => updatePanelLayout({ activePanel: id });
  const toggleInfoPanel = () => updatePanelLayout({ activePanel: activePanel ? null : "info" });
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
    if (!settingsOpen && activePanel !== "info") return;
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
  }, [settingsOpen, activePanel]);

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
      const delta = startX - ev.clientX;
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
      id: "open-git",
      title: "Open Git panel",
      onSelect: () => {
        setPaletteOpen(false);
        openPanel("git");
      },
    },
    {
      id: "open-files",
      title: "Open Files panel",
      onSelect: () => {
        setPaletteOpen(false);
        openPanel("files");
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
  const activeSession = sessions.find((session) => session.sessionId === activeSessionId);
  const activeSessionName = activeSession ? sessionDisplayName(activeSession, sessionMeta) : "New conversation";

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
        className={`group relative flex items-center rounded-lg border text-xs transition-colors ${
          session.sessionId === activeSessionId
            ? "border-sky-400/20 bg-sky-400/10 text-slate-100"
            : "border-transparent text-slate-400 hover:bg-slate-800/60 hover:text-slate-300"
        }`}
      >
        {isRenaming ? (
          <TextField.Root
            autoFocus
            size="1"
            className="min-w-0 flex-1"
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
            className="min-w-0 flex-1 px-2.5 py-2 text-left"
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
        {!isRenaming && (
          <div className={`flex shrink-0 items-center pr-1 transition-opacity ${
            session.sessionId === activeSessionId || meta.pinned
              ? "opacity-70"
              : "opacity-0 group-hover:opacity-100 group-focus-within:opacity-100"
          }`}>
            <button
              className="rounded p-1 text-slate-500 transition-colors hover:bg-slate-700/60 hover:text-amber-300"
              aria-label={meta.pinned ? `Unpin session ${name}` : `Pin session ${name}`}
              title={meta.pinned ? "Unpin" : "Pin"}
              onClick={() => applySessionMeta(session.sessionId, { pinned: !meta.pinned })}
            >
              <Icon name="pin" size={12} className={meta.pinned ? "fill-current text-amber-300" : ""} />
            </button>
            <button
              className="rounded p-1 text-slate-500 transition-colors hover:bg-slate-700/60 hover:text-sky-300"
              aria-label={`Rename session ${name}`}
              title="Rename"
              onClick={() => startRename(session)}
            >
              <Icon name="edit" size={12} />
            </button>
            <button
              className="rounded p-1 text-slate-500 transition-colors hover:bg-slate-700/60 hover:text-slate-200"
              aria-label={meta.archived ? `Unarchive session ${name}` : `Archive session ${name}`}
              title={meta.archived ? "Unarchive" : "Archive"}
              onClick={() => applySessionMeta(session.sessionId, { archived: !meta.archived })}
            >
              <Icon name="archive" size={12} />
            </button>
            <button
              className="rounded p-1 text-slate-500 transition-colors hover:bg-rose-500/15 hover:text-rose-300"
              aria-label={`Delete session ${name}`}
              title="Delete"
              onClick={() => void deleteSession(session.sessionId)}
            >
              <Icon name="close" size={12} />
            </button>
          </div>
        )}
      </div>
    );
  };

  return (
    <div className="flex h-screen overflow-hidden bg-[#080d18] text-slate-200 antialiased">
      <aside className="order-1 flex w-72 shrink-0 flex-col border-r border-slate-800/80 bg-[#0b1120] max-[1100px]:w-64">
        <header className="flex h-16 shrink-0 items-center gap-3 border-b border-slate-800/70 px-4">
          <div className="flex h-9 w-9 items-center justify-center rounded-xl border border-sky-400/20 bg-sky-500/10 text-sky-300 shadow-sm shadow-sky-950/30">
            <Icon name="sparkles" size={20} />
          </div>
          <div>
            <h1 className="text-[15px] font-semibold tracking-tight text-slate-100">yaah</h1>
            <p className="text-[9px] font-medium uppercase tracking-[0.18em] text-slate-500">Agent workspace</p>
          </div>
        </header>

        <div className="shrink-0 p-3 pb-2">
          <div className="mb-2 flex items-center justify-between px-1">
            <span className="text-[10px] font-semibold uppercase tracking-[0.14em] text-slate-500">Workspaces</span>
            <span className="text-[10px] tabular-nums text-slate-600">{workspaces.length}</span>
          </div>
          <div className="space-y-1">
            {workspaces.map((ws) => (
              <div
                key={ws.id}
                className={`group flex items-center rounded-lg border text-xs transition-colors ${
                  ws.id === activeWorkspaceId
                    ? "border-slate-700/80 bg-slate-800/80 text-slate-100 shadow-sm"
                    : "border-transparent text-slate-400 hover:bg-slate-800/45 hover:text-slate-300"
                }`}
              >
                <button
                  className="flex min-w-0 flex-1 items-center gap-2 px-2.5 py-2 text-left"
                  onClick={() => void activateWorkspace(ws)}
                  title={ws.path}
                >
                  <Icon name="folder" size={14} className={ws.id === activeWorkspaceId ? "shrink-0 text-sky-400" : "shrink-0 text-slate-600"} />
                  <span className="truncate font-medium">{ws.name}</span>
                </button>
                <button
                  className="mr-1 rounded p-1 text-slate-600 opacity-0 transition-opacity hover:bg-rose-500/10 hover:text-rose-300 group-hover:opacity-100 group-focus-within:opacity-100"
                  aria-label={`Remove workspace ${ws.name}`}
                  onClick={() => void removeWorkspace(ws)}
                >
                  <Icon name="close" size={12} />
                </button>
              </div>
            ))}
          </div>
          <Button size="1" variant="soft" color="gray" className="mt-2 !w-full" onClick={() => void addWorkspace()}>
            <Icon name="plus" size={13} />
            Add workspace…
          </Button>
        </div>

        {activeWorkspace ? (
          <div className="flex min-h-0 flex-1 flex-col">
            <div className="shrink-0 px-3 pb-3">
              <p className="mb-3 truncate px-1 font-mono text-[10px] text-slate-600" title={activeWorkspace.path}>
                {activeWorkspace.path}
              </p>
              <Button size="2" className="!w-full" onClick={() => void newSession()}>
                <Icon name="plus" size={14} />
                New session
              </Button>
              <div className="mt-2 grid grid-cols-2 gap-2">
                <Button
                  size="1"
                  variant="soft"
                  color="gray"
                  onClick={openPalette}
                  aria-label="Open command palette"
                  title="Command palette (⌘K)"
                >
                  <Icon name="command" size={13} />
                  Commands
                </Button>
                <Button size="1" variant="soft" color="gray" onClick={openWorkflowPicker} aria-label="Open workflows">
                  <Icon name="workflow" size={13} />
                  Workflows
                </Button>
              </div>
            </div>

            <div className="shrink-0 px-3 pb-2">
              <div className="mb-2 flex items-center justify-between px-1">
                <span className="text-[10px] font-semibold uppercase tracking-[0.14em] text-slate-500">Sessions</span>
                <span className="text-[10px] tabular-nums text-slate-600">{sessions.length}</span>
              </div>
              <div className="relative">
                <Icon name="search" size={13} className="pointer-events-none absolute left-2.5 top-2.5 text-slate-600" />
                <TextField.Root
                  size="1"
                  className="w-full !pl-7"
                  placeholder="Search sessions…"
                  aria-label="search sessions"
                  value={sessionQuery}
                  onChange={(e) => setSessionQuery(e.target.value)}
                />
              </div>
            </div>
            <div className="min-h-0 flex-1 space-y-1 overflow-y-auto px-2 pb-3 pt-1">
              {groupedSessions.pinned.length > 0 && (
                <div>
                  <div className="px-2 pb-1.5 pt-1 text-[9px] font-semibold uppercase tracking-[0.14em] text-slate-600">
                    Pinned
                  </div>
                  <div className="space-y-1">{groupedSessions.pinned.map(renderSessionRow)}</div>
                </div>
              )}
              {groupedSessions.active.map(renderSessionRow)}
              {groupedSessions.archived.length > 0 && (
                <div className="pt-2">
                  <div className="px-2 pb-1.5 text-[9px] font-semibold uppercase tracking-[0.14em] text-slate-600">
                    Archived
                  </div>
                  <div className="space-y-1">{groupedSessions.archived.map(renderSessionRow)}</div>
                </div>
              )}
            </div>
          </div>
        ) : (
          <div className="flex flex-1 items-center justify-center p-6 text-center">
            <p className="max-w-40 text-xs leading-5 text-slate-600">Add a workspace folder to start a conversation.</p>
          </div>
        )}

        <div className="shrink-0 border-t border-slate-800/70 p-2">
          <Button
            size="2"
            variant="ghost"
            color="gray"
            className="!w-full !justify-start"
            onClick={() => setSettingsOpen(true)}
            aria-label="Open settings"
          >
            <Icon name="settings" size={15} />
            Settings
            <kbd className="ml-auto font-mono text-[9px] text-slate-600">⌘,</kbd>
          </Button>
        </div>
      </aside>

      <main className="order-2 flex min-w-0 flex-1 flex-col bg-[#080d18]">
        <header className="flex min-h-16 shrink-0 flex-wrap items-center gap-x-4 gap-y-2 border-b border-slate-800/80 bg-[#0b1120]/65 px-5 py-2.5">
          <div className="min-w-0 flex-1">
            <div className="flex items-center gap-1.5 text-[10px] font-medium uppercase tracking-[0.12em] text-slate-600">
              <Icon name="folder" size={12} />
              <span className="truncate">{activeWorkspace?.name ?? "Workspace"}</span>
            </div>
            <div className="mt-0.5 flex items-center gap-2">
              <h2 className="truncate text-sm font-semibold tracking-tight text-slate-200">{activeSessionName}</h2>
              {busy && <span className="h-1.5 w-1.5 shrink-0 animate-pulse rounded-full bg-sky-400" aria-label="Turn in progress" />}
            </div>
          </div>
          <div className="flex flex-wrap items-center justify-end gap-2">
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
                      <Select.Item key={choice.value} value={choice.value}>{choice.name}</Select.Item>
                    ))}
                  </Select.Content>
                </Select.Root>
              </label>
            ))}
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
                onClick={toggleInfoPanel}
              >
                <Icon name={activePanel ? "close" : "menu"} size={17} />
              </IconButton>
            </Tooltip>
          </div>
        </header>

        {error && (
          <p className="border-b border-rose-500/30 bg-rose-500/10 px-5 py-2.5 text-xs leading-5 text-rose-300">{error}</p>
        )}

        <div ref={scrollRef} className="min-h-0 flex-1 overflow-y-auto">
          {conversation.items.length === 0 ? (
            <div className="mx-auto flex h-full max-w-md flex-col items-center justify-center px-6 py-12 text-center">
              <div className="mb-5 flex h-14 w-14 items-center justify-center rounded-2xl border border-sky-400/15 bg-sky-400/[0.07] text-sky-400 shadow-lg shadow-sky-950/20">
                <Icon name="sparkles" size={27} />
              </div>
              <h2 className="text-xl font-semibold tracking-tight text-slate-200">
                {conversation.sessionId ? "What should we work on?" : "Build with yaah"}
              </h2>
              <p className="mt-2 text-sm leading-6 text-slate-500">
                {conversation.sessionId
                  ? "Ask a question, inspect the workspace, or start a task. Yaah can use tools and show its work here."
                  : "Open a workspace and start a session to begin a conversation."}
              </p>
              {conversation.sessionId && (
                <div className="mt-6 flex items-center gap-2 rounded-full border border-slate-800 bg-slate-900/50 px-3 py-1.5 text-[10px] text-slate-600">
                  <Icon name="command" size={12} />
                  Explore commands and skills with ⌘K
                </div>
              )}
            </div>
          ) : (
            <div className="mx-auto flex w-full max-w-4xl flex-col gap-4 px-6 py-6 max-[1100px]:px-4">
              {conversation.items.map((item) => <ConversationItemView key={item.id} item={item} />)}
            </div>
          )}
        </div>

        <div className="shrink-0 border-t border-slate-800/80 bg-[#0b1120]/80 px-4 py-3">
          <div data-testid="composer" className="mx-auto w-full max-w-4xl overflow-hidden rounded-xl border border-slate-700/80 bg-slate-900/75 shadow-lg shadow-black/10 transition-colors focus-within:border-sky-500/70 focus-within:ring-2 focus-within:ring-sky-500/10">
            <TextArea
              size="2"
              className="min-h-16 resize-none !rounded-b-none !border-0 !bg-transparent !shadow-none"
              rows={2}
              placeholder={conversation.sessionId ? "Ask yaah anything…" : "Start a session first"}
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
            <div className="flex items-center justify-between gap-3 px-2.5 pb-2.5 pt-1">
              <span className="pl-1 text-[9px] text-slate-600">
                {busy ? "Yaah is working…" : "Enter to send · Shift+Enter for a new line"}
              </span>
              {busy ? (
                <Button size="1" variant="soft" color="gray" onClick={() => void cancel()}>
                  Stop
                </Button>
              ) : (
                <Button
                  size="1"
                  onClick={() => void send()}
                  disabled={!conversation.sessionId || !input.trim()}
                >
                  <Icon name="send" size={12} />
                  Send
                </Button>
              )}
            </div>
          </div>
        </div>
      </main>

      {activePanel && (
        <aside className="order-3 flex shrink-0 border-l border-slate-800/80 bg-[#0d1424]" aria-label="Workspace tools">
          <div
            role="separator"
            aria-label="Resize panel"
            aria-orientation="vertical"
            title="Drag to resize"
            className="w-1 cursor-col-resize bg-slate-900 transition-colors hover:bg-sky-500/60"
            onMouseDown={startPanelResize}
          />
          <Tabs.Root
            value={activePanel}
            onValueChange={(value) => openPanel(value as PanelId)}
            className="flex h-full min-w-0 flex-col overflow-hidden"
            style={{ width: `${panelWidth}px` }}
          >
            <Tabs.List size="1" className="shrink-0 flex-wrap" aria-label="Workspace tool views">
              {TOOL_PANELS.map((panel) => (
                <Tabs.Trigger key={panel.id} value={panel.id} className="gap-1.5" aria-label={`${panel.label} view`}>
                  <Icon name={panel.icon} size={13} />
                  {panel.label}
                </Tabs.Trigger>
              ))}
            </Tabs.List>
            <div className="min-h-0 flex-1" data-testid="tool-panel">
              <Tabs.Content value="info" className="flex h-full flex-col overflow-hidden outline-none">
                <InfoPanel
                  workspace={activeWorkspace}
                  sessionName={activeSessionName}
                  busy={busy}
                  configOptions={conversation.configOptions}
                  usage={conversation.usage}
                  mcpServers={mcpServers}
                  mcpError={mcpError}
                />
              </Tabs.Content>
              {activeWorkspace && (
                <>
                  <Tabs.Content value="git" className="h-full overflow-hidden outline-none"><GitPanel cwd={activeWorkspace.path} /></Tabs.Content>
                  <Tabs.Content value="files" className="h-full overflow-hidden outline-none"><FilesPanel root={activeWorkspace.path} /></Tabs.Content>
                  <Tabs.Content value="terminal" className="h-full overflow-hidden outline-none"><TerminalPanel cwd={activeWorkspace.path} /></Tabs.Content>
                  <Tabs.Content value="browser" className="h-full overflow-hidden outline-none"><BrowserPanel /></Tabs.Content>
                  <Tabs.Content value="sessions" className="h-full overflow-hidden outline-none"><SessionsPanel cwd={activeWorkspace.path} /></Tabs.Content>
                  <Tabs.Content value="traces" className="h-full overflow-hidden outline-none"><TracesPanel /></Tabs.Content>
                  <Tabs.Content value="workflows" className="h-full overflow-hidden outline-none"><WorkflowPanel workflows={workflows} /></Tabs.Content>
                  <Tabs.Content value="supervision" className="h-full overflow-hidden outline-none"><SupervisionPanel /></Tabs.Content>
                </>
              )}
              {!activeWorkspace && activePanel !== "info" && (
                <p className="p-4 text-xs text-slate-500">Open a workspace to use tools.</p>
              )}
            </div>
          </Tabs.Root>
        </aside>
      )}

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
