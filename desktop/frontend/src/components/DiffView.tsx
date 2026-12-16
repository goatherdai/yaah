import { diffLines } from "../lib/diff";

export interface DiffViewProps {
  path?: string;
  oldText?: string | null;
  newText?: string;
}

export function DiffView({ path, oldText, newText }: DiffViewProps) {
  const lines = diffLines(oldText, newText);
  const added = lines.filter((line) => line.kind === "add").length;
  const removed = lines.filter((line) => line.kind === "remove").length;
  return (
    <div className="overflow-hidden rounded border border-slate-800 bg-slate-950" data-testid="diff-view">
      <div className="flex items-center gap-2 border-b border-slate-800 bg-slate-900 px-2 py-1 font-mono text-[11px] text-slate-300">
        <span className="min-w-0 flex-1 truncate" title={path}>
          {path ?? "diff"}
        </span>
        <span className="text-emerald-400">+{added}</span>
        <span className="text-rose-400">-{removed}</span>
      </div>
      <div className="max-h-80 overflow-auto font-mono text-[11px] leading-5">
        {lines.length === 0 ? (
          <div className="px-2 py-1 text-slate-600">No textual changes</div>
        ) : (
          lines.map((line, i) => (
            <div
              key={i}
              className={
                line.kind === "add"
                  ? "bg-emerald-500/10 text-emerald-200"
                  : line.kind === "remove"
                    ? "bg-rose-500/10 text-rose-200"
                    : "text-slate-400"
              }
            >
              <span className="inline-block w-5 select-none text-center text-slate-600">
                {line.kind === "add" ? "+" : line.kind === "remove" ? "-" : " "}
              </span>
              <span className="whitespace-pre">{line.text}</span>
            </div>
          ))
        )}
      </div>
    </div>
  );
}
