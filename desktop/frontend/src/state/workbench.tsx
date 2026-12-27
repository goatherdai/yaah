import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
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
  SessionList,
  SessionLoad,
  SessionNew,
  SessionPrompt,
  SetConfigOption,
  SetProviderCredential,
} from "../../bindings/github.com/goatherdai/yaah/desktop/desktopbridge.js";
import {
  GetConfigEditor,
  ListProviderCredentials,
  SaveConfigEditor,
  SessionFollowUp,
  SessionMoveQueued,
  SessionSteer,
  SessionUnqueue,
} from "../lib/desktop-bridge";
import type { ACPConfigOption } from "../types/acp";
import type { SessionSummary, QueuedKind } from "../types/session";
import type { WorkspaceInfo } from "../types/workspace";
import type {
  ConfigEditorInput,
  ConfigEditorSaveResult,
  MCPServerInfo,
  ProviderCredentialInfo,
} from "../types/settings";
import type { ConversationState } from "../lib/conversation/reducer";
import {
  conversationFor,
  initialWorkbenchSessions,
  workbenchSessionsReducer,
  type WorkbenchSessionsAction,
} from "../lib/workbench-sessions";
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
import { createQueuedFlow, type QueueTarget } from "../lib/queued-flow";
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
  steer: (text: string) => Promise<boolean>;
  setQueuedKind: (id: string, kind: QueuedKind) => Promise<void>;
  unqueue: (id: string) => Promise<void>;
  sendNow: (id: string) => Promise<void>;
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

// How long a send-now waits for the turn it cancelled to settle. A stop is
// normally a second or two; past this the sidecar is not answering, and the
// flow gives up rather than holding the queue open forever.
const WAIT_IDLE_TIMEOUT_MS = 30_000;

function buildSessionFlags(conversations: Record<string, ConversationState>): Record<string, SessionFlags> {
  const flags: Record<string, SessionFlags> = {};
  for (const [id, state] of Object.entries(conversations)) {
    flags[id] = { running: state.turn === "running", attention: Boolean(state.permission || state.elicitation) };
  }
  return flags;
}

export function WorkbenchProvider({ children }: { children: ReactNode }) {
  // The sessions slice keeps one synchronous mirror beside the React state.
  // Async queue flows need the state a dispatch produced before React
  // re-renders: an awaited RPC resolves first, so a render snapshot read
  // after it would be stale. Every action goes through this one dispatch, so
  // the ref can never drift from what the next render is handed.
  const sessionsRef = useRef(initialWorkbenchSessions);
  const [sessionsState, setSessionsState] = useState(initialWorkbenchSessions);
  const dispatch = useCallback((action: WorkbenchSessionsAction) => {
    const next = workbenchSessionsReducer(sessionsRef.current, action);
    if (next === sessionsRef.current) return;
    sessionsRef.current = next;
    setSessionsState(next);
  }, []);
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

  // Send-now scopes are keyed per session: a second send-now queues behind
  // the first, and the in-flight mark suppresses the auto-send a natural
  // turn end would otherwise trigger.
  const sendNowChains = useRef(new Map<string, Promise<void>>());
  const sendNowInFlight = useRef(new Set<string>());
  const idleWaiters = useRef(new Map<string, Set<() => void>>());

  useEffect(() => {
    for (const [sessionId, state] of Object.entries(sessionsState.conversations)) {
      if (state.turn !== "idle") continue;
      const waiters = idleWaiters.current.get(sessionId);
      if (!waiters) continue;
      idleWaiters.current.delete(sessionId);
      for (const resolve of waiters) resolve();
    }
  }, [sessionsState.conversations]);

  const waitIdle = useCallback((sessionId: string) => {
    if (sessionsRef.current.conversations[sessionId]?.turn !== "running") return Promise.resolve();
    // A waiter is settled by the effect above once the turn goes idle. Should
    // that never happen, the wait rejects instead of leaving the send-now —
    // and the auto-send it suppresses — open forever; the flow then puts the
    // message back in the composer.
    return new Promise<void>((resolve, reject) => {
      const waiters = idleWaiters.current.get(sessionId) ?? new Set<() => void>();
      let settled = false;
      const settle = () => {
        settled = true;
        resolve();
      };
      // A settled waiter's timer fires later and returns at once; an unsettled
      // one leaves the set, rejects, and lets the flow restore the message.
      setTimeout(() => {
        if (settled) return;
        waiters.delete(settle);
        if (waiters.size === 0) idleWaiters.current.delete(sessionId);
        reject(new Error("the running turn did not stop in time"));
      }, WAIT_IDLE_TIMEOUT_MS);
      waiters.add(settle);
      idleWaiters.current.set(sessionId, waiters);
    });
  }, []);

  const isSendNowInFlight = useCallback((sessionId: string) => sendNowInFlight.current.has(sessionId), []);

  const beginSendNow = useCallback((sessionId: string) => {
    sendNowInFlight.current.add(sessionId);
    return () => sendNowInFlight.current.delete(sessionId);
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
  }, [dispatch]);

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

  const activateWorkspace = useCallback(
    async (workspace: WorkspaceInfo) => {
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
    },
    [dispatch],
  );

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
    [activateWorkspace, dispatch],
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
  }, [dispatch, refreshSessions]);

  const openSession = useCallback(
    async (sessionId: string) => {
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
    },
    [dispatch],
  );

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
    [dispatch, refreshSessions],
  );

  // The queue flow is a pure module; these ports bind it to the bridge and to
  // this provider's dispatch/draft/error setters. `getState` reads the
  // synchronous mirror, never a render closure: an awaited RPC resolves before
  // React re-renders, so a captured turn would be stale. The ref lets the
  // prompt completion path reach the flow without a dependency cycle.
  const queuedFlowRef = useRef<ReturnType<typeof createQueuedFlow> | null>(null);

  const activeTarget = useCallback((): QueueTarget | null => {
    const workspace = latest.current.activeWorkspace;
    const sessionId = latest.current.sessionsState.activeSessionId;
    if (!workspace || !sessionId) return null;
    return { workspaceId: workspace.id, sessionId };
  }, []);

  // startSendForTarget is the one way a prompt starts, for the composer and
  // for the queue flows alike. It resolves as soon as the turn is running —
  // false when it could not start — and never waits for the turn: the
  // completion path below reports every settlement, whichever flow started
  // the turn, so this is the single place the queue is offered its next
  // prompt.
  const startSendForTarget = useCallback(
    async (target: QueueTarget, text: string): Promise<boolean> => {
      const trimmed = text.trim();
      // The mirror is the authority: a flow that has just dispatched
      // turn_complete has not re-rendered yet, and a prompt started on a
      // running turn is refused by the server anyway.
      if (!trimmed || sessionsRef.current.conversations[target.sessionId]?.turn === "running") return false;
      setError("");
      dispatch({ type: "prompt", sessionId: target.sessionId, text: trimmed });
      void (async () => {
        try {
          const result = await SessionPrompt(target.workspaceId, target.sessionId, trimmed);
          const stopReason = result.stopReason as string;
          dispatch({ type: "turn_complete", sessionId: target.sessionId, stopReason });
          void queuedFlowRef.current?.autoSend(target, stopReason);
        } catch (e) {
          const message = errorText(e);
          setError(message);
          dispatch({ type: "turn_error", sessionId: target.sessionId, message });
        }
      })();
      return true;
    },
    [dispatch],
  );

  const queuedFlow = useMemo(
    () =>
      createQueuedFlow({
        getState: (sessionId) => {
          const state = sessionsRef.current.conversations[sessionId];
          return {
            turn: state?.turn ?? "idle",
            queued: state?.queued ?? [],
          };
        },
        steer: (target, text) => SessionSteer(target.workspaceId, target.sessionId, text),
        followUp: (target, text) => SessionFollowUp(target.workspaceId, target.sessionId, text),
        moveQueued: (target, id, kind) => SessionMoveQueued(target.workspaceId, target.sessionId, id, kind),
        unqueue: (target, id) => SessionUnqueue(target.workspaceId, target.sessionId, id),
        cancel: (target) => SessionCancel(target.workspaceId, target.sessionId),
        startSend: (target, text) => startSendForTarget(target, text),
        waitIdle,
        queuedAdd: (sessionId, entry) => dispatch({ type: "queued_add", sessionId, entry }),
        queuedRemove: (sessionId, id) => dispatch({ type: "queued_remove", sessionId, id }),
        queuedKind: (sessionId, id, kind) => dispatch({ type: "queued_kind", sessionId, id, kind }),
        setDraft,
        setError,
        isSendNowInFlight,
        beginSendNow,
      }),
    [dispatch, startSendForTarget, waitIdle, isSendNowInFlight, beginSendNow],
  );

  useEffect(() => {
    queuedFlowRef.current = queuedFlow;
  }, [queuedFlow]);

  const followUp = useCallback(
    async (text: string) => {
      const target = activeTarget();
      if (!target || !text.trim()) return false;
      return queuedFlow.followUp(target, text);
    },
    [activeTarget, queuedFlow],
  );

  const send = useCallback(
    async (text: string) => {
      const target = activeTarget();
      if (!target) return;
      if (await startSendForTarget(target, text)) return;
      // A queue flow won the race for the next turn. Keep what the user just
      // submitted as a follow-up on it rather than dropping the text.
      await followUp(text);
    },
    [activeTarget, startSendForTarget, followUp],
  );

  const steer = useCallback(
    async (text: string) => {
      const target = activeTarget();
      if (!target || !text.trim()) return false;
      return queuedFlow.steer(target, text);
    },
    [activeTarget, queuedFlow],
  );

  const setQueuedKind = useCallback(
    async (id: string, kind: QueuedKind) => {
      const target = activeTarget();
      if (target) await queuedFlow.setQueuedKind(target, id, kind);
    },
    [activeTarget, queuedFlow],
  );

  const unqueue = useCallback(
    async (id: string) => {
      const target = activeTarget();
      if (target) await queuedFlow.unqueue(target, id);
    },
    [activeTarget, queuedFlow],
  );

  const sendNow = useCallback(
    (id: string) => {
      const target = activeTarget();
      if (!target) return Promise.resolve();
      // Chain per session so two send-nows never run their cancel/wait/send
      // sequence concurrently.
      const previous = sendNowChains.current.get(target.sessionId) ?? Promise.resolve();
      const next = previous.catch(() => {}).then(() => queuedFlow.sendNow(target, id));
      sendNowChains.current.set(target.sessionId, next);
      return next;
    },
    [activeTarget, queuedFlow],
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

  const choosePermission = useCallback(
    async (optionId: string) => {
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
    },
    [dispatch],
  );

  const answerElicitation = useCallback(
    async (answer: string) => {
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
    },
    [dispatch],
  );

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
  }, [dispatch]);

  const changeConfig = useCallback(
    async (configId: string, value: string) => {
      const { activeWorkspace: workspace } = latest.current;
      const sessionId = latest.current.sessionsState.activeSessionId;
      if (!workspace || !sessionId) return;
      try {
        const options: ACPConfigOption[] = await SetConfigOption(workspace.id, sessionId, configId, value);
        if (options) dispatch({ type: "config_options", sessionId, options });
      } catch (e) {
        setError(errorText(e));
      }
    },
    [dispatch],
  );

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
      steer,
      setQueuedKind,
      unqueue,
      sendNow,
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
      steer,
      setQueuedKind,
      unqueue,
      sendNow,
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
