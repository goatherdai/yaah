import { useEffect, useRef, useState } from "react";
import { Events } from "@wailsio/runtime";
import {
  OpenWorkspace,
  PickWorkspaceDirectory,
  SessionCancel,
  SessionList,
  SessionLoad,
  SessionNew,
  SessionPrompt,
  SetConfigOption,
  RespondElicitation,
  RespondPermission,
} from "../bindings/desktopbridge";
import type { ACPConfigOption, ACPUIEvent } from "./types/acp";
import type { PermissionOption, SessionSummary } from "./types/session";
import {
  conversationReducer,
  initialConversationState,
  type ConversationItem,
  type ConversationState,
} from "./lib/conversation/reducer";
import { applyUIEvent } from "./lib/conversation/event-router";

const WORKSPACE_ID = "primary";
const EVENT_NAME = `yaah:stream:${WORKSPACE_ID}`;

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

function ToolCard({ item }: { item: Extract<ConversationItem, { kind: "tool" }> }) {
  const [open, setOpen] = useState(false);
  return (
    <div className="rounded-md border border-slate-800 bg-slate-900/60 p-3 text-sm">
      <button className="flex w-full items-center justify-between gap-2 text-left" onClick={() => setOpen((v) => !v)}>
        <span className="font-mono text-xs text-slate-200">{item.title}</span>
        <span className="rounded bg-slate-800 px-2 py-0.5 text-[11px] text-slate-400">{item.status}</span>
      </button>
      {open && (
        <pre className="mt-2 overflow-x-auto rounded bg-slate-950 p-2 font-mono text-[11px] text-slate-400">
          {JSON.stringify(item.content, null, 2)}
        </pre>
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
        <div className="max-w-[90%] whitespace-pre-wrap rounded-lg bg-slate-900 px-3 py-2 text-sm text-slate-200">
          {item.thinking && <div className="mb-1 text-xs italic text-slate-500">{item.thinking}</div>}
          {item.text}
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
  const [dir, setDir] = useState("");
  const [workspacePath, setWorkspacePath] = useState("");
  const [running, setRunning] = useState(false);
  const [sessions, setSessions] = useState<SessionSummary[]>([]);
  const [conversation, setConversation] = useState<ConversationState>(initialConversationState);
  const [input, setInput] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const activeSessionRef = useRef<string | null>(null);
  const scrollRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    const off = Events.On(EVENT_NAME, (ev: any) => {
      const event = ev?.data as ACPUIEvent | undefined;
      if (!event?.type) return;
      if (event.sessionId && activeSessionRef.current && event.sessionId !== activeSessionRef.current) return;
      setConversation((prev) => applyUIEvent(prev, event));
    });
    return () => {
      off();
    };
  }, []);

  useEffect(() => {
    scrollRef.current?.scrollTo({ top: scrollRef.current.scrollHeight });
  }, [conversation.items]);

  const refreshSessions = async (cwd: string) => {
    try {
      const result = await SessionList(WORKSPACE_ID, cwd, "");
      setSessions(result.sessions ?? []);
    } catch (e) {
      setError(String(e));
    }
  };

  const openWorkspacePath = async (path: string) => {
    setError("");
    try {
      await OpenWorkspace(WORKSPACE_ID, path);
      setWorkspacePath(path);
      setRunning(true);
      await refreshSessions(path);
    } catch (e) {
      setError(String(e));
    }
  };

  const browse = async () => {
    try {
      const picked = await PickWorkspaceDirectory();
      if (picked) {
        setDir(picked);
        await openWorkspacePath(picked);
      }
    } catch (e) {
      setError(String(e));
    }
  };

  const openWorkspace = () => openWorkspacePath(dir);

  const newSession = async () => {
    if (!workspacePath) return;
    setError("");
    try {
      const result = await SessionNew(WORKSPACE_ID, workspacePath);
      activeSessionRef.current = result.sessionId;
      setConversation({
        ...initialConversationState,
        sessionId: result.sessionId,
        configOptions: result.configOptions ?? [],
      });
      await refreshSessions(workspacePath);
    } catch (e) {
      setError(String(e));
    }
  };

  const openSession = async (sessionId: string) => {
    if (!workspacePath) return;
    setError("");
    activeSessionRef.current = sessionId;
    setConversation({ ...initialConversationState, sessionId });
    try {
      const result = await SessionLoad(WORKSPACE_ID, sessionId, workspacePath);
      setConversation((prev) => ({
        ...prev,
        configOptions: result.configOptions ?? prev.configOptions,
      }));
    } catch (e) {
      setError(String(e));
    }
  };

  const send = async () => {
    const sessionId = conversation.sessionId;
    const text = input.trim();
    if (!sessionId || !text || busy) return;
    setError("");
    setInput("");
    setBusy(true);
    setConversation((prev) => conversationReducer(prev, { type: "user_prompt", text }));
    try {
      const result = await SessionPrompt(WORKSPACE_ID, sessionId, text);
      setConversation((prev) => conversationReducer(prev, { type: "turn_complete", stopReason: result.stopReason }));
    } catch (e) {
      setError(String(e));
      setConversation((prev) => conversationReducer(prev, { type: "error", message: String(e) }));
    } finally {
      setBusy(false);
    }
  };

  const cancel = async () => {
    if (conversation.sessionId) await SessionCancel(WORKSPACE_ID, conversation.sessionId);
  };

  const choosePermission = async (optionId: string) => {
    const pending = conversation.permission;
    if (!pending) return;
    try {
      await RespondPermission(WORKSPACE_ID, JSON.stringify(pending.requestId), optionId);
    } catch (e) {
      setError(String(e));
    }
    setConversation((prev) => conversationReducer(prev, { type: "permission_clear" }));
  };

  const answerElicitation = async (answer: string) => {
    const pending = conversation.elicitation;
    if (!pending) return;
    try {
      await RespondElicitation(
        WORKSPACE_ID,
        JSON.stringify(pending.requestId),
        "accept",
        JSON.stringify({ answer }),
      );
    } catch (e) {
      setError(String(e));
    }
    setConversation((prev) => conversationReducer(prev, { type: "elicitation_clear" }));
  };

  const cancelElicitation = async () => {
    const pending = conversation.elicitation;
    if (!pending) return;
    try {
      await RespondElicitation(WORKSPACE_ID, JSON.stringify(pending.requestId), "cancel", "");
    } catch (e) {
      setError(String(e));
    }
    setConversation((prev) => conversationReducer(prev, { type: "elicitation_clear" }));
  };

  const changeConfig = async (configId: string, value: string) => {
    if (!conversation.sessionId) return;
    try {
      const options: ACPConfigOption[] = await SetConfigOption(
        WORKSPACE_ID,
        conversation.sessionId,
        configId,
        value,
      );
      setConversation((prev) => ({ ...prev, configOptions: options ?? prev.configOptions }));
    } catch (e) {
      setError(String(e));
    }
  };

  return (
    <div className="flex h-screen bg-slate-950 text-slate-200">
      <aside className="flex w-64 flex-col border-r border-slate-800 p-3">
        <h1 className="text-lg font-semibold tracking-tight">yaah</h1>
        {!running ? (
          <div className="mt-3 space-y-2">
            <div className="flex gap-2">
              <input
                className="min-w-0 flex-1 rounded-md border border-slate-700 bg-slate-900 px-2 py-1.5 text-sm"
                placeholder="/path/to/project"
                value={dir}
                onChange={(e) => setDir(e.target.value)}
                aria-label="workspace directory"
              />
              <button
                className="shrink-0 rounded-md border border-slate-700 px-2 py-1.5 text-xs font-medium hover:bg-slate-800"
                onClick={browse}
              >
                Browse…
              </button>
            </div>
            <button
              className="w-full rounded-md bg-sky-600 px-3 py-1.5 text-sm font-medium text-white hover:bg-sky-500 disabled:opacity-50"
              onClick={openWorkspace}
              disabled={!dir}
            >
              Open workspace
            </button>
          </div>
        ) : (
          <>
            <p className="mt-2 truncate text-xs text-slate-500" title={workspacePath}>
              {workspacePath}
            </p>
            <button
              className="mt-3 rounded-md bg-sky-600 px-3 py-1.5 text-sm font-medium text-white hover:bg-sky-500"
              onClick={newSession}
            >
              New session
            </button>
            <div className="mt-3 flex-1 space-y-1 overflow-y-auto">
              {sessions.map((session) => (
                <button
                  key={session.sessionId}
                  className={`block w-full truncate rounded px-2 py-1.5 text-left text-xs ${
                    session.sessionId === conversation.sessionId
                      ? "bg-slate-800 text-slate-100"
                      : "text-slate-400 hover:bg-slate-900"
                  }`}
                  onClick={() => openSession(session.sessionId)}
                  title={session.title ?? session.sessionId}
                >
                  {session.title || session.sessionId}
                </button>
              ))}
            </div>
          </>
        )}
      </aside>

      <main className="flex min-w-0 flex-1 flex-col">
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
    </div>
  );
}

export default App;
