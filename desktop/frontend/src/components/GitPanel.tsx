import { useCallback, useEffect, useState } from "react";
import { Button, TextArea } from "@radix-ui/themes";
import {
  GitCommit,
  GitDiff,
  GitLog,
  GitStage,
  GitStatus,
  GitUnstage,
} from "../../bindings/github.com/goatherdai/yaah/desktop/desktopbridge.js";
import type { GitFile, GitLogEntry, GitStatusResult } from "../types/panels";
import { Icon } from "./Icon";
import { listRowClass } from "./ui/ListRow";
import { Surface } from "./ui/Surface";

export function GitPanel({ cwd }: { cwd: string }) {
  const [status, setStatus] = useState<GitStatusResult | null>(null);
  const [log, setLog] = useState<GitLogEntry[]>([]);
  const [selectedPath, setSelectedPath] = useState("");
  const [diffText, setDiffText] = useState("");
  const [commitMessage, setCommitMessage] = useState("");
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);

  const refresh = useCallback(async () => {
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
  }, [cwd]);

  useEffect(() => {
    setSelectedPath("");
    setDiffText("");
    setCommitMessage("");
    void refresh();
  }, [refresh]);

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
      <div className="panel-header justify-start">
        <span className="truncate font-mono text-[11px] font-medium text-surround-fg">{status?.branch || "git"}</span>
        {status && (status.ahead > 0 || status.behind > 0) && (
          <span className="text-[10px] text-fg-faint">
            {status.ahead > 0 ? `↑${status.ahead}` : ""}
            {status.behind > 0 ? ` ↓${status.behind}` : ""}
          </span>
        )}
        <Button
          size="1"
          variant="soft"
          color="gray"
          className="ml-auto"
          aria-label="Refresh git status"
          onClick={() => void refresh()}
          disabled={loading}
        >
          Refresh
        </Button>
      </div>

      {error && <p className="border-b border-rose-500/30 bg-rose-500/10 px-3 py-1.5 text-status-danger">{error}</p>}

      <Surface tone="panel" shade={40} className="shrink-0 border-b border-slate-800/80 p-3">
        <TextArea
          size="1"
          className="resize-none"
          rows={2}
          placeholder="Commit message"
          aria-label="Commit message"
          value={commitMessage}
          onChange={(e) => setCommitMessage(e.target.value)}
        />
        <Button size="1" className="mt-2 w-full" onClick={() => void commit()} disabled={!commitMessage.trim()}>
          Commit
        </Button>
      </Surface>

      <div className="flex-1 space-y-5 overflow-y-auto p-3">
        <div>
          <div className="panel-section-label">Changes ({status?.files.length ?? 0})</div>
          {status?.files.length === 0 ? (
            <p className="text-fg-faint">Working tree clean.</p>
          ) : (
            <div className="space-y-1">
              {(status?.files ?? []).map((file) => (
                <div
                  key={file.path}
                  className={`flex items-center gap-1 rounded-md ${listRowClass(selectedPath === file.path, "git")}`}
                >
                  <button
                    className="min-w-0 flex-1 truncate px-1 py-1 text-left font-mono text-[11px] text-surround-fg"
                    title={file.path}
                    onClick={() => void selectFile(file)}
                  >
                    <span className="mr-1.5 rounded bg-slate-800 px-1 text-[10px] text-slate-400">{file.status}</span>
                    {file.path}
                  </button>
                  <Button
                    size="1"
                    variant="ghost"
                    color="gray"
                    aria-label={file.staged ? `Unstage ${file.path}` : `Stage ${file.path}`}
                    onClick={() => void toggleStage(file)}
                  >
                    <Icon name={file.staged ? "minus" : "plus"} size={13} />
                  </Button>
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
          <div className="panel-section-label">Recent commits</div>
          {log.length === 0 ? (
            <p className="text-fg-faint">No commits.</p>
          ) : (
            <ul className="space-y-1">
              {log.map((entry) => (
                <li key={entry.hash} className="flex items-baseline gap-2">
                  <span className="font-mono text-[10px] text-status-info">{entry.hash}</span>
                  <span className="min-w-0 flex-1 truncate text-fg-muted" title={entry.subject}>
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
