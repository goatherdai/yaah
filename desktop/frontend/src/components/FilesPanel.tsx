import { useEffect, useState } from "react";
import { ListFiles, ReadWorkspaceFile } from "../../bindings/desktopbridge";
import type { FileContent } from "../types/panels";

export function FilesPanel({ root }: { root: string }) {
  const [files, setFiles] = useState<string[]>([]);
  const [query, setQuery] = useState("");
  const [selectedPath, setSelectedPath] = useState("");
  const [preview, setPreview] = useState<FileContent | null>(null);
  const [error, setError] = useState("");

  useEffect(() => {
    setSelectedPath("");
    setPreview(null);
    setQuery("");
    setError("");
    void ListFiles(root)
      .then((list) => setFiles(list ?? []))
      .catch((e) => {
        setFiles([]);
        setError(String(e));
      });
  }, [root]);

  const openFile = async (path: string) => {
    setSelectedPath(path);
    try {
      setPreview(await ReadWorkspaceFile(root, path));
      setError("");
    } catch (e) {
      setPreview(null);
      setError(String(e));
    }
  };

  const q = query.trim().toLowerCase();
  const visibleFiles = files.filter((path) => !q || path.toLowerCase().includes(q));

  return (
    <div className="flex h-full flex-col overflow-hidden text-xs">
      <div className="border-b border-slate-800 p-2">
        <input
          className="w-full rounded border border-slate-700 bg-slate-950 px-2 py-1 text-xs text-slate-200 placeholder:text-slate-600 focus:border-sky-500 focus:outline-none"
          placeholder="Filter files…"
          aria-label="Filter files"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
        />
      </div>

      {error && <p className="border-b border-rose-500/30 bg-rose-500/10 px-3 py-1.5 text-rose-300">{error}</p>}

      <div className="max-h-56 overflow-y-auto p-1">
        {visibleFiles.length === 0 ? (
          <p className="px-2 py-1 text-slate-600">No files.</p>
        ) : (
          visibleFiles.map((path) => (
            <button
              key={path}
              className={`block w-full truncate rounded px-2 py-1 text-left font-mono text-[11px] ${
                path === selectedPath ? "bg-slate-800 text-slate-100" : "text-slate-400 hover:bg-slate-900"
              }`}
              title={path}
              onClick={() => void openFile(path)}
            >
              {path}
            </button>
          ))
        )}
      </div>

      <div className="min-h-0 flex-1 border-t border-slate-800">
        {selectedPath && (
          <>
            <div className="border-b border-slate-800 px-3 py-1 font-mono text-[10px] text-slate-400">
              {selectedPath}
            </div>
            {preview?.binary ? (
              <p className="p-3 text-slate-500">Binary file — preview unavailable.</p>
            ) : preview ? (
              <>
                {preview.truncated && (
                  <p className="px-3 pt-2 text-[10px] text-amber-300">Preview truncated.</p>
                )}
                <pre className="max-h-[40vh] overflow-auto whitespace-pre-wrap p-3 font-mono text-[10px] leading-4 text-slate-300">
                  {preview.content}
                </pre>
              </>
            ) : null}
          </>
        )}
      </div>
    </div>
  );
}
