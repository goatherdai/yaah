import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useReducer,
  useRef,
  useState,
  type Context,
  type ReactNode,
} from "react";
import {
  AddWorkspace,
  DeleteProviderCredential,
  ListMCPServers,
  ListWorkspaces,
  OpenWorkspace,
  PickWorkspaceDirectory,
  RemoveWorkspace,
  RespondElicitation,
  RespondPermission,
  SessionCancel,
  SessionDelete,
  SessionFollowUp,
  SessionList,
  SessionLoad,
  SessionNew,
  SessionPrompt,
  SetConfigOption,
  SetProviderCredential,
} from "../../bindings/github.com/goatherdai/yaah/desktop/desktopbridge.js";
import { GetConfigEditor, ListProviderCredentials, SaveConfigEditor } from "../lib/desktop-bridge";
import type { ACPConfigOption } from "../types/acp";
import type { SessionSummary } from "../types/session";
import type { WorkspaceInfo } from "../types/workspace";
import type {
  ConfigEditorInput,
  ConfigEditorSaveResult,
  MCPServerInfo,
  ProviderCredentialInfo,
} from "../types/settings";
import type { ConversationState } from "../lib/conversation/reducer";
import { conversationFor, initialWorkbenchSessions, workbenchSessionsReducer } from "../lib/workbench-sessions";
import { commandUsage, isBuiltInCommand, parseColonCommand, requiresCommandArgument } from "../lib/commands";
import { errorText } from "../lib/errors";
import {
  clearSessionMeta,
  loadSessionMeta,
  saveSessionMeta,
  sessionDisplayName,
  updateSessionMeta,
  type SessionMeta,
  type SessionMetaMap,
} from "../lib/session-meta";
import {
  getPanelLayout,
  loadPanelLayouts,
  savePanelLayouts,
  setPanelLayout,
  type PanelId,
  type PanelLayout,
  type PanelLayoutMap,
} from "../lib/panel-layout";
import { loadZoomLevel, saveZoomLevel, stepZoomLevel, type ZoomLevel } from "../lib/transcript-zoom";
import {
  clampSidebarWidth,
  loadSidebarOpen,
  loadSidebarWidth,
  saveSidebarOpen,
  saveSidebarWidth,
} from "../lib/sidebar-layout";
import { useWorkspaceStreams } from "./use-workspace-streams";

export interface SessionFlags {
  running: boolean;
  attention: boolean;
}

export interface Overlays {
  settings: boolean;
}

// ---------------------------------------------------------------------------
// Contexts are split by update frequency so a streaming turn only re-renders
// the conversation pane, and typing a draft only re-renders the composer.

interface WorkbenchValue {
  workspaces: WorkspaceInfo[];
  activeWorkspace: WorkspaceInfo | null;
  activeWorkspaceId: string | null;
  sessions: SessionSummary[];
  sessionMeta: SessionMetaMap;
  unread: Record<string, true>;
  /** Per-session activity dots; identity only changes when a flag flips. */
  sessionFlags: Record<string, SessionFlags>;
  /** Follow-ups queued on a running turn, per session. */
  queued: Record<string, number>;
  activeSessionId: string | null;
  activeSessionName: string;
  mcpServers: MCPServerInfo[];
  mcpError: string;
  /** Resolved default sub-agent routing (agents.subagent, inheriting agents.default). */
  subagent: { provider?: string; model?: string } | null;
  providerCredentials: ProviderCredentialInfo[];
  providerCredentialError: string;
  error: string;
  panelScope: string;
  panelLayout: PanelLayout;
  overlays: Overlays;
  zoomLevel: ZoomLevel;
  sidebarOpen: boolean;
  sidebarWidth: number;
}

interface ConversationValue {
  conversation: ConversationState;
  busy: boolean;
}

interface ActionsValue {
  activateWorkspace: (workspace: WorkspaceInfo) => Promise<void>;
  addWorkspace: () => Promise<void>;
  removeWorkspace: (workspace: WorkspaceInfo) => Promise<void>;
  newSession: () => Promise<void>;
  openSession: (sessionId: string) => Promise<void>;
  deleteSession: (sessionId: string) => Promise<void>;
  send: (text: string) => Promise<void>;
  followUp: (text: string) => Promise<boolean>;
  runCommand: (text: string) => Promise<boolean>;
  cancel: () => Promise<void>;
  choosePermission: (optionId: string) => Promise<void>;
  answerElicitation: (answer: string) => Promise<void>;
  cancelElicitation: () => Promise<void>;
  changeConfig: (configId: string, value: string) => Promise<void>;
  saveProviderCredential: (provider: string, secret: string) => Promise<number>;
  deleteProviderCredential: (provider: string) => Promise<number>;
  saveConfigEditor: (input: ConfigEditorInput) => Promise<ConfigEditorSaveResult>;
  applySessionMeta: (sessionId: string, patch: Partial<SessionMeta>) => void;
  openPanel: (panel: PanelId) => void;
  togglePanel: () => void;
  setPanelWidth: (width: number) => void;
  openSettings: () => void;
  closeSettings: () => void;
  setZoom: (level: ZoomLevel) => void;
  stepZoom: (direction: 1 | -1) => void;
  toggleSidebar: () => void;
  setSidebarWidth: (width: number) => void;
  dismissError: () => void;
}

interface DraftValue {
  draft: string;
  setDraft: (text: string) => void;
}

const WorkbenchContext = createContext<WorkbenchValue | null>(null);
const ConversationContext = createContext<ConversationValue | null>(null);
const ActionsContext = createContext<ActionsValue | null>(null);
const DraftContext = createContext<DraftValue | null>(null);

function useRequired<T>(context: Context<T | null>, name: string): T {
  const value = useContext(context);
  if (!value) throw new Error(`${name} used outside WorkbenchProvider`);
  return value;
}

export function useWorkbench(): WorkbenchValue {
  return useRequired(WorkbenchContext, "useWorkbench");
}

export function useConversation(): ConversationValue {
  return useRequired(ConversationContext, "useConversation");
}

export function useActions(): ActionsValue {
  return useRequired(ActionsContext, "useActions");
}

export function useDraft(): DraftValue {
  return useRequired(DraftContext, "useDraft");
}

// ---------------------------------------------------------------------------

const CLOSED_OVERLAYS: Overlays = { settings: false };

function buildSessionFlags(conversations: Record<string, ConversationState>): Record<string, SessionFlags> {
  const flags: Record<string, SessionFlags> = {};
  for (const [id, state] of Object.entries(conversations)) {
    flags[id] = { running: state.turn === "running", attention: Boolean(state.permission || state.elicitation) };
  }
  return flags;
}

export function WorkbenchProvider({ children }: { children: ReactNode }) {
  const [sessionsState, dispatch] = useReducer(workbenchSessionsReducer, initialWorkbenchSessions);
  const [workspaces, setWorkspaces] = useState<WorkspaceInfo[]>([]);
  const [activeWorkspaceId, setActiveWorkspaceId] = useState<string | null>(null);
  const [sessions, setSessions] = useState<SessionSummary[]>([]);
  const [sessionMeta, setSessionMeta] = useState<SessionMetaMap>(() => loadSessionMeta());
  const [panelLayouts, setPanelLayouts] = useState<PanelLayoutMap>(() => loadPanelLayouts());
  const [zoomLevel, setZoomLevel] = useState<ZoomLevel>(() => loadZoomLevel());
  const [sidebarOpen, setSidebarOpen] = useState(() => loadSidebarOpen());
  const [sidebarWidth, setSidebarWidthState] = useState(() => loadSidebarWidth());
  const [mcpServers, setMcpServers] = useState<MCPServerInfo[]>([]);
  const [mcpError, setMcpError] = useState("");
  const [providerCredentials, setProviderCredentials] = useState<ProviderCredentialInfo[]>([]);
  const [providerCredentialError, setProviderCredentialError] = useState("");
  const [subagent, setSubagent] = useState<{ provider?: string; model?: string } | null>(null);
  const [error, setError] = useState("");
  const [overlays, setOverlays] = useState<Overlays>(CLOSED_OVERLAYS);
  const [draft, setDraft] = useState("");
  // Follow-ups accepted by the server for the running turn, keyed by session
  // and dropped when that session's turn settles (see the effect below).
  const [queued, setQueued] = useState<Record<string, number>>({});
  const queuedTimers = useRef(new Map<string, ReturnType<typeof setTimeout>>());
  const overlayTrigger = useRef<HTMLElement | null>(null);
  const invalidatedSessions = useRef(new Set<string>());
  const overlayOpen = overlays.settings;

  const activeWorkspace = workspaces.find((workspace) => workspace.id === activeWorkspaceId) ?? null;
  const panelScope = activeWorkspaceId ?? "";
  const panelLayout = getPanelLayout(panelLayouts, panelScope);
  const activeSessionId = sessionsState.activeSessionId;
  const conversation = conversationFor(sessionsState, activeSessionId);
  const busy = conversation.turn === "running";
  // The sidebar only cares whether a session is running or needs attention, not
  // about the text streaming into it. Key the derived flags on a signature so a
  // streamed chunk keeps the previous object (and the sidebar still).
  const flagsSignature = Object.entries(sessionsState.conversations)
    .map(([id, state]) => `${id}:${state.turn}:${state.permission ? "p" : ""}${state.elicitation ? "e" : ""}`)
    .join("|");
  // Recomputed only when the signature changes: depending on the conversations
  // object would rebuild the flags on every streamed chunk, which is exactly
  // what the signature exists to prevent.
  // eslint-disable-next-line react-hooks/exhaustive-deps -- keyed on flagsSignature
  const sessionFlags = useMemo(() => buildSessionFlags(sessionsState.conversations), [flagsSignature]);

  const activeSession = sessions.find((session) => session.sessionId === activeSessionId);
  const activeSessionName = activeSession ? sessionDisplayName(activeSession, sessionMeta) : "New conversation";

  // Commands are async and outlive the render that started them, so they read
  // one snapshot ref instead of closing over state (that would churn their
  // identity on every streamed chunk and re-render every consumer).
  const latest = useRef({ sessionsState, workspaces, activeWorkspace, sessions, conversation });
  useEffect(() => {
    latest.current = { sessionsState, workspaces, activeWorkspace, sessions, conversation };
  });

  useWorkspaceStreams(
    useMemo(() => workspaces.map((workspace) => workspace.id), [workspaces]),
    dispatch,
  );

  // Live session titles (session_info_update) patch the sessions list so
  // the sidebar and the active header reflect a title set mid-session —
  // e.g. by another ACP client calling session/set_title. Keyed on a
  // signature like sessionFlags so streamed chunks do not churn the list.
  const titleSignature = Object.entries(sessionsState.conversations)
    .filter(([, state]) => state.sessionTitle !== undefined)
    .map(([id, state]) => `${id}:${state.sessionTitle}:${state.sessionUpdatedAt ?? ""}`)
    .join("|");
  useEffect(() => {
    const conversations = latest.current.sessionsState.conversations;
    setSessions((prev) => {
      let next = prev;
      for (const [id, conversation] of Object.entries(conversations)) {
        if (!conversation.sessionTitle) continue;
        const index = prev.findIndex((session) => session.sessionId === id);
        if (index < 0 || prev[index].title === conversation.sessionTitle) continue;
        if (next === prev) next = [...prev];
        next[index] = {
          ...next[index],
          title: conversation.sessionTitle,
          updatedAt: conversation.sessionUpdatedAt ?? next[index].updatedAt,
        };
      }
      return next;
    });
  }, [titleSignature]);

  useEffect(() => {
    savePanelLayouts(panelLayouts);
  }, [panelLayouts]);

  // A queued follow-up notice is transient: it clears itself shortly after the
  // turn settles, or after a while if the turn carries on (the follow-up
  // extends the same turn, so there is no server event for its consumption).
  const clearQueuedLater = useCallback((sessionId: string) => {
    const timers = queuedTimers.current;
    if (timers.has(sessionId)) return;
    timers.set(
      sessionId,
      setTimeout(() => {
        timers.delete(sessionId);
        setQueued((prev) => {
          const next = { ...prev };
          delete next[sessionId];
          return next;
        });
      }, 6000),
    );
  }, []);

  useEffect(() => {
    for (const sessionId of Object.keys(queued)) {
      if (sessionsState.conversations[sessionId]?.turn === "running") continue;
      clearQueuedLater(sessionId);
    }
  }, [queued, sessionsState.conversations, clearQueuedLater]);

  useEffect(() => {
    const timers = queuedTimers.current;
    return () => {
      for (const timer of timers.values()) clearTimeout(timer);
      timers.clear();
    };
  }, []);

  // The transcript zoom level is a display preference shared across
  // workspaces and sessions (unlike panel layout, which is scoped).
  useEffect(() => {
    saveZoomLevel(zoomLevel);
  }, [zoomLevel]);

  // The sessions sidebar collapse is a display preference shared across
  // workspaces and sessions (unlike panel layout, which is scoped).
  useEffect(() => {
    saveSidebarOpen(sidebarOpen);
  }, [sidebarOpen]);

  useEffect(() => {
    saveSidebarWidth(sidebarWidth);
  }, [sidebarWidth]);

  // Return focus to whatever opened the overlay once the last one closes.
  // Captured at open time (before React commits) because by the time an effect
  // runs the dialog has already moved focus inside itself.
  useEffect(() => {
    if (overlayOpen) return;
    const target = overlayTrigger.current;
    overlayTrigger.current = null;
    if (target && document.contains(target)) target.focus();
  }, [overlayOpen]);

  const rememberOverlayTrigger = () => {
    if (overlayTrigger.current) return;
    const active = document.activeElement;
    if (active instanceof HTMLElement) overlayTrigger.current = active;
  };

  useEffect(() => {
    if (!overlays.settings && panelLayout.activePanel !== "info") return;
    let cancelled = false;
    setMcpError("");
    setProviderCredentialError("");
    void ListMCPServers()
      .then((servers) => {
        if (!cancelled) setMcpServers(servers ?? []);
      })
      .catch((e) => {
        if (!cancelled) setMcpError(String(e));
      });
    void ListProviderCredentials()
      .then((providers) => {
        if (!cancelled) setProviderCredentials(providers ?? []);
      })
      .catch((e) => {
        if (!cancelled) setProviderCredentialError(String(e));
      });
    void GetConfigEditor()
      .then((snapshot) => {
        if (cancelled) return;
        setSubagent({
          provider: snapshot.subagent?.provider?.trim() || snapshot.defaults.provider.trim() || "",
          model: snapshot.subagent?.model?.trim() || snapshot.defaults.model.trim() || "",
        });
      })
      .catch(() => {
        if (!cancelled) setSubagent(null);
      });
    return () => {
      cancelled = true;
    };
  }, [overlays.settings, panelLayout.activePanel]);

  // Credential and config changes restart the sidecar, so every live session
  // is detached once and the active one is attached again with fresh options.
  const invalidateActiveSessions = useCallback(async () => {
    for (const sessionId of Object.keys(latest.current.sessionsState.conversations)) {
      invalidatedSessions.current.add(sessionId);
    }
    const workspace = latest.current.activeWorkspace;
    const sessionId = latest.current.sessionsState.activeSessionId;
    if (workspace && sessionId && invalidatedSessions.current.has(sessionId)) {
      dispatch({ type: "conversation_reset", sessionId });
      const result = await SessionLoad(workspace.id, sessionId, workspace.path);
      invalidatedSessions.current.delete(sessionId);
      if (result.configOptions) {
        dispatch({ type: "config_options", sessionId, options: result.configOptions });
      }
    }
  }, []);

  const mutateProviderCredential = useCallback(
    async (mutation: () => Promise<number>) => {
      const restarted = await mutation();
      await invalidateActiveSessions();
      const providers = await ListProviderCredentials();
      setProviderCredentials(providers ?? []);
      return restarted;
    },
    [invalidateActiveSessions],
  );

  const saveProviderCredential = useCallback(
    (provider: string, secret: string) => mutateProviderCredential(() => SetProviderCredential(provider, secret)),
    [mutateProviderCredential],
  );

  const deleteProviderCredential = useCallback(
    (provider: string) => mutateProviderCredential(() => DeleteProviderCredential(provider)),
    [mutateProviderCredential],
  );

  const saveConfigEditor = useCallback(
    async (input: ConfigEditorInput) => {
      // The bridge has already committed the file when it returns. Always
      // deliver that fresh snapshot, even if a follow-up refresh fails, so the
      // editor never retries with the pre-save digest.
      const result = await SaveConfigEditor(input);
      const warnings = [result.warning].filter(Boolean) as string[];
      try {
        const servers = await ListMCPServers();
        setMcpServers(servers ?? []);
        setMcpError("");
      } catch (cause) {
        warnings.push(`Config saved, but the MCP list could not be refreshed: ${errorText(cause)}`);
      }
      try {
        const providers = await ListProviderCredentials();
        setProviderCredentials(providers ?? []);
        setProviderCredentialError("");
      } catch (cause) {
        warnings.push(`Config saved, but provider credentials could not be refreshed: ${errorText(cause)}`);
      }
      try {
        await invalidateActiveSessions();
      } catch (cause) {
        warnings.push(`Config saved, but the active session could not be reloaded: ${errorText(cause)}`);
      }
      return { ...result, warning: warnings.join(" ") || undefined };
    },
    [invalidateActiveSessions],
  );

  const refreshSessions = useCallback(async (workspace: WorkspaceInfo) => {
    const result = await SessionList(workspace.id, workspace.path, "");
    setSessions(result.sessions ?? []);
  }, []);

  const activateWorkspace = useCallback(async (workspace: WorkspaceInfo) => {
    setError("");
    setActiveWorkspaceId(workspace.id);
    dispatch({ type: "activate", sessionId: null });
    try {
      await OpenWorkspace(workspace.id, workspace.path);
      const result = await SessionList(workspace.id, workspace.path, "");
      setSessions(result.sessions ?? []);
    } catch (e) {
      setError(String(e));
      setSessions([]);
    }
  }, []);

  const addWorkspace = useCallback(async () => {
    try {
      const picked = await PickWorkspaceDirectory();
      if (!picked) return;
      const workspace = await AddWorkspace(picked);
      setWorkspaces((prev) => (prev.some((candidate) => candidate.id === workspace.id) ? prev : [...prev, workspace]));
      await activateWorkspace(workspace);
    } catch (e) {
      setError(String(e));
    }
  }, [activateWorkspace]);

  const removeWorkspace = useCallback(
    async (workspace: WorkspaceInfo) => {
      try {
        await RemoveWorkspace(workspace.id);
        const next = latest.current.workspaces.filter((candidate) => candidate.id !== workspace.id);
        setWorkspaces(next);
        if (latest.current.activeWorkspace?.id !== workspace.id) return;
        dispatch({ type: "activate", sessionId: null });
        setSessions([]);
        if (next.length > 0) await activateWorkspace(next[0]);
        else setActiveWorkspaceId(null);
      } catch (e) {
        setError(String(e));
      }
    },
    [activateWorkspace],
  );

  const newSession = useCallback(async () => {
    const workspace = latest.current.activeWorkspace;
    if (!workspace) return;
    setError("");
    try {
      const result = await SessionNew(workspace.id, workspace.path);
      dispatch({
        type: "conversation_reset",
        sessionId: result.sessionId,
        configOptions: result.configOptions ?? [],
      });
      dispatch({ type: "activate", sessionId: result.sessionId });
      await refreshSessions(workspace);
    } catch (e) {
      setError(String(e));
    }
  }, [refreshSessions]);

  const openSession = useCallback(async (sessionId: string) => {
    const workspace = latest.current.activeWorkspace;
    if (!workspace) return;
    setError("");
    dispatch({ type: "activate", sessionId });
    // A session already loaded in this workspace keeps its live state so
    // switching back mid-turn neither loses events nor trips session/load's
    // busy rejection while a prompt is in flight. Credential changes restart
    // the sidecar, so those sessions must be attached again once.
    if (latest.current.sessionsState.conversations[sessionId] && !invalidatedSessions.current.has(sessionId)) return;
    dispatch({ type: "conversation_reset", sessionId });
    try {
      const result = await SessionLoad(workspace.id, sessionId, workspace.path);
      invalidatedSessions.current.delete(sessionId);
      if (result.configOptions) {
        dispatch({ type: "config_options", sessionId, options: result.configOptions });
      }
    } catch (e) {
      setError(String(e));
    }
  }, []);

  const deleteSession = useCallback(
    async (sessionId: string) => {
      const workspace = latest.current.activeWorkspace;
      if (!workspace) return;
      try {
        await SessionDelete(workspace.id, sessionId);
        dispatch({ type: "session_removed", sessionId });
        setSessionMeta((prev) => {
          const next = clearSessionMeta(prev, sessionId);
          saveSessionMeta(next);
          return next;
        });
        await refreshSessions(workspace);
      } catch (e) {
        setError(String(e));
      }
    },
    [refreshSessions],
  );

  const send = useCallback(async (text: string) => {
    const { activeWorkspace: workspace, conversation: current } = latest.current;
    const sessionId = latest.current.sessionsState.activeSessionId;
    const trimmed = text.trim();
    if (!sessionId || !workspace || !trimmed || current.turn === "running") return;
    setError("");
    dispatch({ type: "prompt", sessionId, text: trimmed });
    try {
      const result = await SessionPrompt(workspace.id, sessionId, trimmed);
      dispatch({ type: "turn_complete", sessionId, stopReason: result.stopReason });
    } catch (e) {
      const message = errorText(e);
      setError(message);
      dispatch({ type: "turn_error", sessionId, message });
    }
  }, []);

  const followUp = useCallback(
    async (text: string) => {
      const { activeWorkspace: workspace, conversation: current } = latest.current;
      const sessionId = latest.current.sessionsState.activeSessionId;
      const trimmed = text.trim();
      if (!sessionId || !workspace || !trimmed) return false;
      // A settled turn has nothing to queue onto: the caller sends it as an
      // ordinary prompt instead.
      if (current.turn !== "running") return false;
      setError("");
      try {
        await SessionFollowUp(workspace.id, sessionId, trimmed);
      } catch (e) {
        // The server refused (a turn that just finished, a full queue). The
        // composer still holds the draft, so the text is not lost.
        setError(errorText(e));
        return false;
      }
      setQueued((prev) => ({ ...prev, [sessionId]: (prev[sessionId] ?? 0) + 1 }));
      clearQueuedLater(sessionId);
      return true;
    },
    [clearQueuedLater],
  );

  const runCommand = useCallback(async (text: string) => {
    const { activeWorkspace: workspace } = latest.current;
    const sessionId = latest.current.sessionsState.activeSessionId;
    const command = parseColonCommand(text);
    if (!sessionId || !workspace || !command) return false;
    if (!isBuiltInCommand(command.name)) {
      setError(`unknown command :${command.name}`);
      return false;
    }
    if (requiresCommandArgument(command.name) && !command.args) {
      setError(`usage: ${commandUsage(command.name)}`);
      return false;
    }
    setError("");
    try {
      await SessionPrompt(workspace.id, sessionId, text);
      return true;
    } catch (e) {
      setError(errorText(e));
      return false;
    }
  }, []);

  const cancel = useCallback(async () => {
    const { activeWorkspace: workspace } = latest.current;
    const sessionId = latest.current.sessionsState.activeSessionId;
    if (workspace && sessionId) await SessionCancel(workspace.id, sessionId);
  }, []);

  const choosePermission = useCallback(async (optionId: string) => {
    const { activeWorkspace: workspace, conversation: current } = latest.current;
    const sessionId = latest.current.sessionsState.activeSessionId;
    const pending = current.permission;
    if (!pending || !workspace || !sessionId) return;
    try {
      await RespondPermission(workspace.id, JSON.stringify(pending.requestId), optionId);
    } catch (e) {
      setError(String(e));
    }
    dispatch({ type: "permission_clear", sessionId });
  }, []);

  const answerElicitation = useCallback(async (answer: string) => {
    const { activeWorkspace: workspace, conversation: current } = latest.current;
    const sessionId = latest.current.sessionsState.activeSessionId;
    const pending = current.elicitation;
    if (!pending || !workspace || !sessionId) return;
    try {
      await RespondElicitation(workspace.id, JSON.stringify(pending.requestId), "accept", JSON.stringify({ answer }));
    } catch (e) {
      setError(String(e));
    }
    dispatch({ type: "elicitation_clear", sessionId });
  }, []);

  const cancelElicitation = useCallback(async () => {
    const { activeWorkspace: workspace, conversation: current } = latest.current;
    const sessionId = latest.current.sessionsState.activeSessionId;
    const pending = current.elicitation;
    if (!pending || !workspace || !sessionId) return;
    try {
      await RespondElicitation(workspace.id, JSON.stringify(pending.requestId), "cancel", "");
    } catch (e) {
      setError(String(e));
    }
    dispatch({ type: "elicitation_clear", sessionId });
  }, []);

  const changeConfig = useCallback(async (configId: string, value: string) => {
    const { activeWorkspace: workspace } = latest.current;
    const sessionId = latest.current.sessionsState.activeSessionId;
    if (!workspace || !sessionId) return;
    try {
      const options: ACPConfigOption[] = await SetConfigOption(workspace.id, sessionId, configId, value);
      if (options) dispatch({ type: "config_options", sessionId, options });
    } catch (e) {
      setError(errorText(e));
    }
  }, []);

  const applySessionMeta = useCallback((sessionId: string, patch: Partial<SessionMeta>) => {
    setSessionMeta((prev) => {
      const next = updateSessionMeta(prev, sessionId, patch);
      saveSessionMeta(next);
      return next;
    });
  }, []);

  const updatePanelLayout = useCallback(
    (patch: Partial<PanelLayout>) => {
      setPanelLayouts((prev) => setPanelLayout(prev, panelScope, patch));
    },
    [panelScope],
  );

  const openPanel = useCallback((panel: PanelId) => updatePanelLayout({ activePanel: panel }), [updatePanelLayout]);

  const togglePanel = useCallback(() => {
    updatePanelLayout({ activePanel: panelLayout.activePanel ? null : "info" });
  }, [panelLayout.activePanel, updatePanelLayout]);

  const setPanelWidth = useCallback((width: number) => updatePanelLayout({ width }), [updatePanelLayout]);

  const setZoom = useCallback((level: ZoomLevel) => setZoomLevel(level), []);

  const stepZoom = useCallback((direction: 1 | -1) => {
    setZoomLevel((level) => stepZoomLevel(level, direction));
  }, []);

  const toggleSidebar = useCallback(() => setSidebarOpen((open) => !open), []);

  const setSidebarWidth = useCallback((width: number) => setSidebarWidthState(clampSidebarWidth(width)), []);

  const actions = useMemo<ActionsValue>(
    () => ({
      activateWorkspace,
      addWorkspace,
      removeWorkspace,
      newSession,
      openSession,
      deleteSession,
      send,
      followUp,
      runCommand,
      cancel,
      choosePermission,
      answerElicitation,
      cancelElicitation,
      changeConfig,
      saveProviderCredential,
      deleteProviderCredential,
      saveConfigEditor,
      applySessionMeta,
      openPanel,
      togglePanel,
      setPanelWidth,
      openSettings: () => {
        rememberOverlayTrigger();
        setOverlays((prev) => ({ ...prev, settings: true }));
      },
      closeSettings: () => setOverlays((prev) => ({ ...prev, settings: false })),
      setZoom,
      stepZoom,
      toggleSidebar,
      setSidebarWidth,
      dismissError: () => setError(""),
    }),
    [
      activateWorkspace,
      addWorkspace,
      removeWorkspace,
      newSession,
      openSession,
      deleteSession,
      send,
      followUp,
      runCommand,
      cancel,
      choosePermission,
      answerElicitation,
      cancelElicitation,
      changeConfig,
      saveProviderCredential,
      deleteProviderCredential,
      saveConfigEditor,
      applySessionMeta,
      openPanel,
      togglePanel,
      setPanelWidth,
      setZoom,
      stepZoom,
      toggleSidebar,
      setSidebarWidth,
    ],
  );

  const workbench = useMemo<WorkbenchValue>(
    () => ({
      workspaces,
      activeWorkspace,
      activeWorkspaceId,
      sessions,
      sessionMeta,
      unread: sessionsState.unread,
      sessionFlags,
      queued,
      activeSessionId,
      activeSessionName,
      mcpServers,
      mcpError,
      subagent,
      providerCredentials,
      providerCredentialError,
      error,
      panelScope,
      panelLayout,
      overlays,
      zoomLevel,
      sidebarOpen,
      sidebarWidth,
    }),
    [
      workspaces,
      activeWorkspace,
      activeWorkspaceId,
      sessions,
      sessionMeta,
      sessionsState.unread,
      sessionFlags,
      queued,
      activeSessionId,
      activeSessionName,
      mcpServers,
      mcpError,
      subagent,
      providerCredentials,
      providerCredentialError,
      error,
      panelScope,
      panelLayout,
      overlays,
      zoomLevel,
      sidebarOpen,
      sidebarWidth,
    ],
  );

  const conversationValue = useMemo<ConversationValue>(() => ({ conversation, busy }), [conversation, busy]);

  const draftValue = useMemo<DraftValue>(() => ({ draft, setDraft }), [draft]);

  // Bootstrap: list workspaces and open the first one, once.
  const bootstrapped = useRef(false);
  useEffect(() => {
    if (bootstrapped.current) return;
    bootstrapped.current = true;
    void (async () => {
      try {
        const list = await ListWorkspaces();
        setWorkspaces(list);
        if (list.length > 0) await activateWorkspace(list[0]);
      } catch (e) {
        setError(String(e));
      }
    })();
  }, [activateWorkspace]);

  return (
    <ActionsContext.Provider value={actions}>
      <WorkbenchContext.Provider value={workbench}>
        <ConversationContext.Provider value={conversationValue}>
          <DraftContext.Provider value={draftValue}>{children}</DraftContext.Provider>
        </ConversationContext.Provider>
      </WorkbenchContext.Provider>
    </ActionsContext.Provider>
  );
}
