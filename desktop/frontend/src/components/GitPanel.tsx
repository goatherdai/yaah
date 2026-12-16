import { useEffect, useState } from "react";
import {
  GitCommit,
  GitDiff,
  GitLog,
  GitStage,
  GitStatus,
  GitUnstage,
} from "../../bindings/desktopbridge";
import type { GitFile, GitLogEntry, GitStatusResult } from "../types/panels";

export function GitPanel({ cwd }: { cwd: string }) {
  const [status, setStatus] = useState<GitStatusResult | null>(null);
  const [log, setLog] = useState<GitLogEntry[]>([]);
  const [selectedPath, setSelectedPath] = useState("");
  const [diffText, setDiffText] = useState("");
  const [commitMessage, setCommitMessage] = useState("");
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);

  const refresh = async () => {
    setLoading(true);
    try {
      const [st, entries] = await Promise.all([GitStatus(cwd), GitLog(cwd, 10)]);
      setStatus(st);
      setLog(entries ?? []);
      setError("");
    } catch (e) {
      setError(String(e));
      setStatus(null);
      setLog([]);
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    setSelectedPath("");
    setDiffText("");
    setCommitMessage("");
    void refresh();
  }, [cwd]);

  const selectFile = async (file: GitFile) => {
    setSelectedPath(file.path);
    try {
      setDiffText(await GitDiff(cwd, file.path, file.staged));
      setError("");
    } catch (e) {
      setError(String(e));
    }
  };

  const toggleStage = async (file: GitFile) => {
    try {
      if (file.staged) await GitUnstage(cwd, [file.path]);
      else await GitStage(cwd, [file.path]);
      await refresh();
      if (selectedPath === file.path) await selectFile({ ...file, staged: !file.staged });
    } catch (e) {
      setError(String(e));
    }
  };

  const commit = async () => {
    if (!commitMessage.trim()) return;
    try {
      await GitCommit(cwd, commitMessage);
      setCommitMessage("");
      setSelectedPath("");
      setDiffText("");
      await refresh();
    } catch (e) {
      setError(String(e));
    }
  };

  return (
    <div className="flex h-full flex-col overflow-hidden text-xs">
      <div className="flex items-center gap-2 border-b border-slate-800 px-3 py-2">
        <span className="font-mono text-slate-200">{status?.branch || "git"}</span>
        {status && (status.ahead > 0 || status.behind > 0) && (
          <span className="text-[10px] text-slate-500">
            {status.ahead > 0 ? `↑${status.ahead}` : ""}
            {status.behind > 0 ? ` ↓${status.behind}` : ""}
          </span>
        )}
        <button
          className="ml-auto rounded border border-slate-700 px-1.5 py-0.5 text-[10px] text-slate-400 hover:bg-slate-800"
          aria-label="Refresh git status"
          onClick={() => void refresh()}
          disabled={loading}
        >
          Refresh
        </button>
      </div>

      {error && <p className="border-b border-rose-500/30 bg-rose-500/10 px-3 py-1.5 text-rose-300">{error}</p>}

      <div className="border-b border-slate-800 p-2">
        <textarea
          className="w-full resize-none rounded border border-slate-700 bg-slate-950 px-2 py-1 text-xs text-slate-200 placeholder:text-slate-600 focus:border-sky-500 focus:outline-none"
          rows={2}
          placeholder="Commit message"
          aria-label="Commit message"
          value={commitMessage}
          onChange={(e) => setCommitMessage(e.target.value)}
        />
        <button
          className="mt-1 w-full rounded bg-sky-600 px-2 py-1 text-xs font-medium text-white hover:bg-sky-500 disabled:opacity-50"
          onClick={() => void commit()}
          disabled={!commitMessage.trim()}
        >
          Commit
        </button>
      </div>

      <div className="flex-1 space-y-2 overflow-y-auto p-2">
        <div>
          <div className="mb-1 text-[10px] font-semibold uppercase tracking-wide text-slate-500">
            Changes ({status?.files.length ?? 0})
          </div>
          {status?.files.length === 0 ? (
            <p className="text-slate-600">Working tree clean.</p>
          ) : (
            <div className="space-y-1">
              {(status?.files ?? []).map((file) => (
                <div key={file.path} className="flex items-center gap-1 rounded hover:bg-slate-900">
                  <button
                    className="min-w-0 flex-1 truncate px-1 py-1 text-left font-mono text-[11px] text-slate-300"
                    title={file.path}
                    onClick={() => void selectFile(file)}
                  >
                    <span className="mr-1.5 rounded bg-slate-800 px-1 text-[10px] text-slate-400">
                      {file.status}
                    </span>
                    {file.path}
                  </button>
                  <button
                    className="rounded px-1 py-1 text-[10px] text-slate-500 hover:bg-slate-800 hover:text-slate-200"
                    aria-label={file.staged ? `Unstage ${file.path}` : `Stage ${file.path}`}
                    onClick={() => void toggleStage(file)}
                  >
                    {file.staged ? "−" : "+"}
                  </button>
                </div>
              ))}
            </div>
          )}
        </div>

        {selectedPath && (
          <div className="rounded border border-slate-800 bg-slate-950">
            <div className="border-b border-slate-800 px-2 py-1 font-mono text-[10px] text-slate-400">
              Diff: {selectedPath}
            </div>
            <pre className="max-h-64 overflow-auto whitespace-pre p-2 font-mono text-[10px] leading-4 text-slate-300">
              {diffText || "No diff"}
            </pre>
          </div>
        )}

        <div>
          <div className="mb-1 text-[10px] font-semibold uppercase tracking-wide text-slate-500">
            Recent commits
          </div>
          {log.length === 0 ? (
            <p className="text-slate-600">No commits.</p>
          ) : (
            <ul className="space-y-1">
              {log.map((entry) => (
                <li key={entry.hash} className="flex items-baseline gap-2">
                  <span className="font-mono text-[10px] text-sky-400">{entry.hash}</span>
                  <span className="min-w-0 flex-1 truncate text-slate-400" title={entry.subject}>
                    {entry.subject}
                  </span>
                </li>
              ))}
            </ul>
          )}
        </div>
      </div>
    </div>
  );
}
