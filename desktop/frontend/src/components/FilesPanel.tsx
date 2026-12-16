import { useEffect, useState } from "react";
import { ListFiles, ReadWorkspaceFile } from "../../bindings/desktopbridge";
import { buildFileTree, filterFileTree, flattenFileTree } from "../lib/file-tree";
import type { FileContent } from "../types/panels";

export function FilesPanel({ root }: { root: string }) {
  const [files, setFiles] = useState<string[]>([]);
  const [truncated, setTruncated] = useState(false);
  const [query, setQuery] = useState("");
  const [collapsed, setCollapsed] = useState<Set<string>>(new Set());
  const [selectedPath, setSelectedPath] = useState("");
  const [preview, setPreview] = useState<FileContent | null>(null);
  const [error, setError] = useState("");

  const refresh = () => {
    setError("");
    void ListFiles(root)
      .then((list) => {
        setFiles(list?.files ?? []);
        setTruncated(Boolean(list?.truncated));
      })
      .catch((e) => {
        setFiles([]);
        setTruncated(false);
        setError(String(e));
      });
  };

  useEffect(() => {
    setSelectedPath("");
    setPreview(null);
    setQuery("");
    setCollapsed(new Set());
    refresh();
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

  const toggleDir = (path: string) => {
    setCollapsed((prev) => {
      const next = new Set(prev);
      if (next.has(path)) next.delete(path);
      else next.add(path);
      return next;
    });
  };

  const filtering = query.trim().length > 0;
  const tree = buildFileTree(files);
  const filtered = filterFileTree(tree, query);
  const rows = flattenFileTree(filtered, filtering ? new Set<string>() : collapsed);

  return (
    <div className="flex h-full flex-col overflow-hidden text-xs">
      <div className="flex items-center justify-between border-b border-slate-800 px-3 py-2">
        <span className="text-slate-300">Files</span>
        <button
          className="rounded border border-slate-700 px-1.5 py-0.5 text-[10px] text-slate-400 hover:bg-slate-800"
          aria-label="Refresh files"
          onClick={refresh}
        >
          Refresh
        </button>
      </div>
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
      {truncated && (
        <p className="border-b border-amber-500/30 bg-amber-500/10 px-3 py-1.5 text-[10px] text-amber-300">
          File list truncated — showing the first 5000 entries.
        </p>
      )}

      <div className="max-h-56 overflow-y-auto p-1">
        {rows.length === 0 ? (
          <p className="px-2 py-1 text-slate-600">No files.</p>
        ) : (
          rows.map(({ node, depth }) => {
            const isSelected = !node.isDir && node.path === selectedPath;
            const isCollapsed = collapsed.has(node.path);
            return (
              <button
                key={node.path}
                title={node.path}
                style={{ paddingLeft: `${8 + depth * 12}px` }}
                className={`flex w-full items-center gap-1 truncate rounded py-1 pr-2 text-left font-mono text-[11px] ${
                  isSelected ? "bg-slate-800 text-slate-100" : "text-slate-400 hover:bg-slate-900"
                }`}
                onClick={() => (node.isDir ? toggleDir(node.path) : void openFile(node.path))}
              >
                <span className="inline-block w-2 shrink-0 text-slate-500">
                  {node.isDir ? (isCollapsed && !filtering ? "▸" : "▾") : ""}
                </span>
                <span className="truncate">{node.name}</span>
              </button>
            );
          })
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
