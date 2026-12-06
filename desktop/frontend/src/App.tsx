import { useEffect, useRef, useState } from "react";
import { Events } from "@wailsio/runtime";
import { CloseWorkspace, OpenWorkspace, WorkspaceRunning } from "../bindings/desktopbridge";

const WORKSPACE_ID = "primary";
const EVENT_NAME = `yaah:stream:${WORKSPACE_ID}`;

interface StreamEvent {
  method: string;
  params: string;
}

function App() {
  const [dir, setDir] = useState("");
  const [running, setRunning] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [log, setLog] = useState<string[]>([]);
  const logRef = useRef<HTMLDivElement | null>(null);

  const append = (line: string) =>
    setLog((prev) => [...prev.slice(-199), line]);

  useEffect(() => {
    const off = Events.On(EVENT_NAME, (ev: any) => {
      const data = ev?.data as StreamEvent | undefined;
      if (data?.method) {
        append(`${data.method} ${data.params ?? ""}`.trimEnd());
      }
    });
    return () => {
      off();
    };
  }, []);

  useEffect(() => {
    logRef.current?.scrollTo({ top: logRef.current.scrollHeight });
  }, [log]);

  const refresh = async () => {
    try {
      setRunning(await WorkspaceRunning(WORKSPACE_ID));
    } catch (e) {
      setError(String(e));
    }
  };

  useEffect(() => {
    void refresh();
  }, []);

  const open = async () => {
    setBusy(true);
    setError("");
    try {
      await OpenWorkspace(WORKSPACE_ID, dir);
      append(`workspace opened: ${dir}`);
    } catch (e) {
      setError(String(e));
    } finally {
      setBusy(false);
      void refresh();
    }
  };

  const close = async () => {
    setBusy(true);
    setError("");
    try {
      await CloseWorkspace(WORKSPACE_ID);
      append("workspace closed");
    } catch (e) {
      setError(String(e));
    } finally {
      setBusy(false);
      void refresh();
    }
  };

  return (
    <main className="mx-auto flex min-h-screen max-w-3xl flex-col gap-6 p-8 text-slate-200">
      <header className="flex items-baseline justify-between">
        <h1 className="text-2xl font-semibold tracking-tight">yaah</h1>
        <span
          className={`rounded-full px-3 py-1 text-xs font-medium ${
            running ? "bg-emerald-500/15 text-emerald-300" : "bg-slate-500/15 text-slate-400"
          }`}
        >
          {running ? "workspace live" : "no sidecar"}
        </span>
      </header>

      <section className="flex gap-2">
        <input
          className="flex-1 rounded-md border border-slate-700 bg-slate-900 px-3 py-2 text-sm placeholder:text-slate-500 focus:border-sky-500 focus:outline-none"
          type="text"
          placeholder="/path/to/project"
          value={dir}
          onChange={(e) => setDir(e.target.value)}
          aria-label="workspace directory"
        />
        <button
          className="rounded-md bg-sky-600 px-4 py-2 text-sm font-medium text-white hover:bg-sky-500 disabled:opacity-50"
          onClick={open}
          disabled={busy || !dir || running}
        >
          Open workspace
        </button>
        <button
          className="rounded-md border border-slate-700 px-4 py-2 text-sm font-medium hover:bg-slate-800 disabled:opacity-50"
          onClick={close}
          disabled={busy || !running}
        >
          Close
        </button>
      </section>

      {error && (
        <p className="rounded-md border border-rose-500/40 bg-rose-500/10 px-3 py-2 text-sm text-rose-300">
          {error}
        </p>
      )}

      <div
        ref={logRef}
        className="flex-1 overflow-y-auto rounded-md border border-slate-800 bg-slate-950 p-3 font-mono text-xs leading-5 text-slate-400"
        aria-label="sidecar event log"
      >
        {log.length === 0 ? (
          <span className="text-slate-600">sidecar notifications appear here…</span>
        ) : (
          log.map((line, i) => <div key={i}>{line}</div>)
        )}
      </div>
    </main>
  );
}

export default App;
