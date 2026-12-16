import { useEffect, useState } from "react";
import { ListSupervisionRecords } from "../../bindings/desktopbridge";
import type { TraceRecord } from "../types/panels";

function prettyBody(body: string): string {
  try {
    return JSON.stringify(JSON.parse(body), null, 2);
  } catch {
    return body;
  }
}

export function SupervisionPanel() {
  const [records, setRecords] = useState<TraceRecord[]>([]);
  const [selectedId, setSelectedId] = useState("");
  const [error, setError] = useState("");

  const load = () => {
    setError("");
    void ListSupervisionRecords(100)
      .then((list) => setRecords(list ?? []))
      .catch((e) => {
        setRecords([]);
        setError(String(e));
      });
  };

  useEffect(() => {
    load();
  }, []);

  const selected = records.find((record) => record.recordId === selectedId);

  return (
    <div className="flex h-full flex-col overflow-hidden text-xs">
      <div className="flex items-center justify-between border-b border-slate-800 px-3 py-2">
        <span className="text-slate-300">Supervision</span>
        <button
          className="rounded border border-slate-700 px-1.5 py-0.5 text-[10px] text-slate-400 hover:bg-slate-800"
          aria-label="Refresh supervision records"
          onClick={load}
        >
          Refresh
        </button>
      </div>

      {error && <p className="border-b border-rose-500/30 bg-rose-500/10 px-3 py-1.5 text-rose-300">{error}</p>}

      <div className="max-h-52 overflow-y-auto border-b border-slate-800 p-1">
        {records.length === 0 ? (
          <p className="px-2 py-1 text-slate-600">No supervision firings or interventions recorded.</p>
        ) : (
          records.map((record) => (
            <button
              key={record.recordId}
              title={record.recordId}
              className={`block w-full rounded px-2 py-1.5 text-left ${
                selectedId === record.recordId ? "bg-slate-800 text-slate-100" : "text-slate-400 hover:bg-slate-900"
              }`}
              onClick={() => setSelectedId(record.recordId)}
            >
              <div className="truncate text-slate-200">{record.schemaRef || record.recordId}</div>
              {record.committedAt && (
                <div className="mt-0.5 truncate text-[10px] text-slate-500">{record.committedAt}</div>
              )}
            </button>
          ))
        )}
      </div>

      <div className="min-h-0 flex-1 overflow-y-auto p-2">
        {selected ? (
          <>
            <div className="mb-1 truncate font-mono text-[10px] text-slate-500">{selected.recordId}</div>
            <pre className="overflow-auto whitespace-pre-wrap rounded border border-slate-800 bg-slate-950 p-2 font-mono text-[10px] leading-4 text-slate-300">
              {prettyBody(selected.body)}
            </pre>
          </>
        ) : (
          <p className="text-slate-600">Select a supervision record to inspect its payload.</p>
        )}
      </div>
    </div>
  );
}
