import { useCallback, useEffect, useState } from "react";
import { Button } from "@radix-ui/themes";
import { ListStoredSessions, StoredSessionMessages } from "../../bindings/desktopbridge";
import type { StoredMessage, StoredSession } from "../types/panels";

function formatTimestamp(ts: number): string {
  if (!ts) return "";
  const ms = ts > 1e12 ? ts : ts * 1000;
  const date = new Date(ms);
  return Number.isNaN(date.getTime()) ? "" : date.toLocaleString();
}

export function SessionsPanel({ cwd }: { cwd: string }) {
  const [sessions, setSessions] = useState<StoredSession[]>([]);
  const [selectedId, setSelectedId] = useState("");
  const [messages, setMessages] = useState<StoredMessage[]>([]);
  const [error, setError] = useState("");

  const load = useCallback(() => {
    setError("");
    void ListStoredSessions(cwd)
      .then((list) => setSessions(list ?? []))
      .catch((e) => {
        setSessions([]);
        setError(String(e));
      });
  }, [cwd]);

  useEffect(() => {
    setSelectedId("");
    setMessages([]);
    load();
  }, [load]);

  const open = async (id: string) => {
    setSelectedId(id);
    try {
      setMessages(await StoredSessionMessages(id));
      setError("");
    } catch (e) {
      setMessages([]);
      setError(String(e));
    }
  };

  return (
    <div className="flex h-full flex-col overflow-hidden text-xs">
      <div className="panel-header">
        <span className="panel-title">Stored sessions</span>
        <Button size="1" variant="soft" color="gray" aria-label="Refresh stored sessions" onClick={load}>
          Refresh
        </Button>
      </div>

      {error && <p className="border-b border-rose-500/30 bg-rose-500/10 px-3 py-1.5 text-status-danger">{error}</p>}

      <div className="max-h-52 overflow-y-auto border-b border-slate-800 p-1">
        {sessions.length === 0 ? (
          <p className="px-2 py-1 text-fg-faint">No persisted sessions for this workspace.</p>
        ) : (
          sessions.map((session) => (
            <button
              key={session.id}
              title={session.title || session.id}
              className={`block w-full rounded px-2 py-1.5 text-left ${
                selectedId === session.id ? "bg-selection text-surround-fg" : "text-fg-muted hover:bg-selection"
              }`}
              onClick={() => void open(session.id)}
            >
              <div className="truncate text-surround-fg">{session.title || session.id}</div>
              <div className="mt-0.5 flex gap-2 text-[10px] text-fg-faint">
                <span>{session.messageCount} msgs</span>
                <span>↑{session.tokensIn}</span>
                <span>↓{session.tokensOut}</span>
                {session.model && <span className="truncate">{session.model}</span>}
              </div>
              {session.updatedAt ? (
                <div className="text-[10px] text-fg-faint">{formatTimestamp(session.updatedAt)}</div>
              ) : null}
            </button>
          ))
        )}
      </div>

      <div className="min-h-0 flex-1 overflow-y-auto p-2">
        {selectedId ? (
          messages.length === 0 ? (
            <p className="text-fg-faint">No messages.</p>
          ) : (
            <div className="space-y-2">
              {messages.map((message, i) => (
                <div key={i} className="rounded border border-slate-800 bg-slate-950 p-2">
                  <div className="mb-1 flex items-center gap-2 text-[10px] uppercase tracking-wide text-fg-faint">
                    <span>{message.role}</span>
                    {message.toolName && (
                      <span className="font-mono normal-case text-slate-400">{message.toolName}</span>
                    )}
                  </div>
                  <pre className="max-h-40 overflow-auto whitespace-pre-wrap font-mono text-[10px] leading-4 text-slate-300">
                    {message.content}
                  </pre>
                </div>
              ))}
            </div>
          )
        ) : (
          <p className="text-fg-faint">Select a session to read its persisted messages.</p>
        )}
      </div>
    </div>
  );
}
