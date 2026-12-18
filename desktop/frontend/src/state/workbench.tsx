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
  ListProviderCredentials,
  ListWorkflows,
  ListWorkspaces,
  OpenWorkspace,
  PickWorkspaceDirectory,
  RemoveWorkspace,
  RespondElicitation,
  RespondPermission,
  SessionCancel,
  SessionCompact,
  SessionDelete,
  SessionFollowUp,
  SessionList,
  SessionLoad,
  SessionNew,
  SessionPrompt,
  SessionSteer,
  SetConfigOption,
  SetProviderCredential,
} from "../../bindings/desktopbridge";
import type { ACPAvailableCommand, ACPConfigOption, ACPWorkflowInfo } from "../types/acp";
import type { SessionSummary } from "../types/session";
import type { WorkspaceInfo } from "../types/workspace";
import type { MCPServerInfo, ProviderCredentialInfo } from "../types/settings";
import type { ConversationState } from "../lib/conversation/reducer";
import { conversationFor, initialWorkbenchSessions, workbenchSessionsReducer } from "../lib/workbench-sessions";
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
import { useWorkspaceStreams } from "./use-workspace-streams";

export type TextPromptMode = "steer" | "followup";

export interface SessionFlags {
  running: boolean;
  attention: boolean;
}

export interface Overlays {
  palette: boolean;
  workflows: boolean;
  settings: boolean;
  textPrompt: TextPromptMode | null;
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
  workflows: ACPWorkflowInfo[];
  mcpServers: MCPServerInfo[];
  mcpError: string;
  providerCredentials: ProviderCredentialInfo[];
  providerCredentialError: string;
  error: string;
  panelScope: string;
  panelLayout: PanelLayout;
  overlays: Overlays;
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
  cancel: () => Promise<void>;
  choosePermission: (optionId: string) => Promise<void>;
  answerElicitation: (answer: string) => Promise<void>;
  cancelElicitation: () => Promise<void>;
  changeConfig: (configId: string, value: string) => Promise<void>;
  saveProviderCredential: (provider: string, secret: string) => Promise<number>;
  deleteProviderCredential: (provider: string) => Promise<number>;
  compactContext: () => Promise<void>;
  submitTextPrompt: (mode: TextPromptMode, text: string) => Promise<void>;
  applySessionMeta: (sessionId: string, patch: Partial<SessionMeta>) => void;
  openPanel: (panel: PanelId) => void;
  togglePanel: () => void;
  setPanelWidth: (width: number) => void;
  openPalette: () => void;
  closePalette: () => void;
  openWorkflowPicker: () => void;
  closeWorkflowPicker: () => void;
  openSettings: () => void;
  closeSettings: () => void;
  openTextPrompt: (mode: TextPromptMode) => void;
  closeTextPrompt: () => void;
  insertDraft: (text: string) => void;
  selectSkill: (command: ACPAvailableCommand) => void;
  selectWorkflow: (workflow: ACPWorkflowInfo) => void;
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

const CLOSED_OVERLAYS: Overlays = { palette: false, workflows: false, settings: false, textPrompt: null };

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
  const [workflows, setWorkflows] = useState<ACPWorkflowInfo[]>([]);
  const [panelLayouts, setPanelLayouts] = useState<PanelLayoutMap>(() => loadPanelLayouts());
  const [mcpServers, setMcpServers] = useState<MCPServerInfo[]>([]);
  const [mcpError, setMcpError] = useState("");
  const [providerCredentials, setProviderCredentials] = useState<ProviderCredentialInfo[]>([]);
  const [providerCredentialError, setProviderCredentialError] = useState("");
  const [error, setError] = useState("");
  const [overlays, setOverlays] = useState<Overlays>(CLOSED_OVERLAYS);
  const [draft, setDraft] = useState("");
  const overlayTrigger = useRef<HTMLElement | null>(null);
  const invalidatedSessions = useRef(new Set<string>());
  const overlayOpen = Boolean(overlays.palette || overlays.workflows || overlays.settings || overlays.textPrompt);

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

  useEffect(() => {
    savePanelLayouts(panelLayouts);
  }, [panelLayouts]);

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
    return () => {
      cancelled = true;
    };
  }, [overlays.settings, panelLayout.activePanel]);

  const mutateProviderCredential = useCallback(async (mutation: () => Promise<number>) => {
    const restarted = await mutation();
    for (const sessionId of Object.keys(latest.current.sessionsState.conversations)) {
      invalidatedSessions.current.add(sessionId);
    }
    const providers = await ListProviderCredentials();
    setProviderCredentials(providers ?? []);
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
    return restarted;
  }, []);

  const saveProviderCredential = useCallback(
    (provider: string, secret: string) => mutateProviderCredential(() => SetProviderCredential(provider, secret)),
    [mutateProviderCredential],
  );

  const deleteProviderCredential = useCallback(
    (provider: string) => mutateProviderCredential(() => DeleteProviderCredential(provider)),
    [mutateProviderCredential],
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
      const [result, workflowResult] = await Promise.all([
        SessionList(workspace.id, workspace.path, ""),
        ListWorkflows(workspace.id, workspace.path).catch(() => ({ workflows: [] })),
      ]);
      setSessions(result.sessions ?? []);
      setWorkflows(workflowResult.workflows ?? []);
    } catch (e) {
      setError(String(e));
      setSessions([]);
      setWorkflows([]);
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
      setError(String(e));
      dispatch({ type: "turn_error", sessionId, message: String(e) });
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
      setError(String(e));
    }
  }, []);

  const compactContext = useCallback(async () => {
    const { activeWorkspace: workspace } = latest.current;
    const sessionId = latest.current.sessionsState.activeSessionId;
    if (!workspace || !sessionId) return;
    try {
      await SessionCompact(workspace.id, sessionId);
    } catch (e) {
      setError(String(e));
    }
  }, []);

  const submitTextPrompt = useCallback(async (mode: TextPromptMode, text: string) => {
    const { activeWorkspace: workspace } = latest.current;
    const sessionId = latest.current.sessionsState.activeSessionId;
    setOverlays((prev) => ({ ...prev, textPrompt: null }));
    if (!workspace || !sessionId) return;
    try {
      if (mode === "steer") await SessionSteer(workspace.id, sessionId, text);
      else await SessionFollowUp(workspace.id, sessionId, text);
    } catch (e) {
      setError(String(e));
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

  const insertDraft = useCallback((text: string) => setDraft(text), []);

  const selectSkill = useCallback((command: ACPAvailableCommand) => {
    setDraft(`/${command.name}${command.input?.hint ? " " : ""}`);
    setOverlays((prev) => ({ ...prev, palette: false }));
  }, []);

  const selectWorkflow = useCallback((workflow: ACPWorkflowInfo) => {
    setDraft(`Run the workflow "${workflow.name}".`);
    setOverlays(CLOSED_OVERLAYS);
  }, []);

  const actions = useMemo<ActionsValue>(
    () => ({
      activateWorkspace,
      addWorkspace,
      removeWorkspace,
      newSession,
      openSession,
      deleteSession,
      send,
      cancel,
      choosePermission,
      answerElicitation,
      cancelElicitation,
      changeConfig,
      saveProviderCredential,
      deleteProviderCredential,
      compactContext,
      submitTextPrompt,
      applySessionMeta,
      openPanel,
      togglePanel,
      setPanelWidth,
      openPalette: () => {
        rememberOverlayTrigger();
        setOverlays((prev) => ({ ...prev, palette: true }));
      },
      closePalette: () => setOverlays((prev) => ({ ...prev, palette: false })),
      openWorkflowPicker: () => {
        rememberOverlayTrigger();
        setOverlays((prev) => ({ ...prev, palette: false, workflows: true }));
      },
      closeWorkflowPicker: () => setOverlays((prev) => ({ ...prev, workflows: false })),
      openSettings: () => {
        rememberOverlayTrigger();
        setOverlays((prev) => ({ ...prev, settings: true }));
      },
      closeSettings: () => setOverlays((prev) => ({ ...prev, settings: false })),
      openTextPrompt: (mode: TextPromptMode) => {
        rememberOverlayTrigger();
        setOverlays((prev) => ({ ...prev, palette: false, textPrompt: mode }));
      },
      closeTextPrompt: () => setOverlays((prev) => ({ ...prev, textPrompt: null })),
      insertDraft,
      selectSkill,
      selectWorkflow,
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
      cancel,
      choosePermission,
      answerElicitation,
      cancelElicitation,
      changeConfig,
      saveProviderCredential,
      deleteProviderCredential,
      compactContext,
      submitTextPrompt,
      applySessionMeta,
      openPanel,
      togglePanel,
      setPanelWidth,
      insertDraft,
      selectSkill,
      selectWorkflow,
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
      workflows,
      mcpServers,
      mcpError,
      providerCredentials,
      providerCredentialError,
      error,
      panelScope,
      panelLayout,
      overlays,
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
      workflows,
      mcpServers,
      mcpError,
      providerCredentials,
      providerCredentialError,
      error,
      panelScope,
      panelLayout,
      overlays,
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
