import { useState } from "react";
import { OpenExternalURL } from "../../bindings/desktopbridge";
import { normalizeBrowserUrl } from "../lib/browser-url";

export function BrowserPanel() {
  const [input, setInput] = useState("");
  const [history, setHistory] = useState<string[]>([]);
  const [index, setIndex] = useState(-1);
  const [reloadKey, setReloadKey] = useState(0);
  const [error, setError] = useState("");

  const current = index >= 0 && index < history.length ? history[index] : "";

  const go = () => {
    const url = normalizeBrowserUrl(input);
    if (!url) {
      setError("Enter an http(s) URL");
      return;
    }
    setError("");
    const next = [...history.slice(0, index + 1), url];
    setHistory(next);
    setIndex(next.length - 1);
    setInput(url);
  };

  const back = () => {
    if (index > 0) {
      setIndex(index - 1);
      setInput(history[index - 1]);
    }
  };

  const forward = () => {
    if (index >= 0 && index < history.length - 1) {
      setIndex(index + 1);
      setInput(history[index + 1]);
    }
  };

  const openExternal = async () => {
    if (!current) return;
    try {
      await OpenExternalURL(current);
      setError("");
    } catch (e) {
      setError(String(e));
    }
  };

  const navButton = "rounded border border-slate-700 px-1.5 py-0.5 text-[10px] text-slate-300 hover:bg-slate-800 disabled:opacity-40";

  return (
    <div className="flex h-full flex-col overflow-hidden text-xs">
      <div className="flex items-center gap-1 border-b border-slate-800 px-2 py-1.5">
        <button className={navButton} aria-label="Back" disabled={index <= 0} onClick={back}>
          ←
        </button>
        <button
          className={navButton}
          aria-label="Forward"
          disabled={index < 0 || index >= history.length - 1}
          onClick={forward}
        >
          →
        </button>
        <button
          className={navButton}
          aria-label="Reload page"
          disabled={!current}
          onClick={() => setReloadKey((k) => k + 1)}
        >
          ↻
        </button>
        <input
          aria-label="Browser URL"
          className="min-w-0 flex-1 rounded border border-slate-700 bg-slate-950 px-2 py-1 text-xs text-slate-200 placeholder:text-slate-600 focus:border-sky-500 focus:outline-none"
          placeholder="https://… or search"
          value={input}
          onChange={(e) => setInput(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter") {
              e.preventDefault();
              go();
            }
          }}
        />
        <button className={navButton} aria-label="Go" onClick={go}>
          Go
        </button>
        <button
          className={navButton}
          aria-label="Open in system browser"
          disabled={!current}
          onClick={() => void openExternal()}
        >
          ↗
        </button>
      </div>

      {error && <p className="border-b border-rose-500/30 bg-rose-500/10 px-2 py-1 text-rose-300">{error}</p>}

      <div className="min-h-0 flex-1 bg-slate-950">
        {current ? (
          <iframe
            key={`${current}:${reloadKey}`}
            title="Browser"
            src={current}
            className="h-full w-full border-0 bg-white"
            sandbox="allow-scripts allow-same-origin allow-forms allow-popups"
            referrerPolicy="no-referrer"
          />
        ) : (
          <div className="flex h-full items-center justify-center p-4 text-center text-slate-600">
            Enter a URL or search term to preview a page.
          </div>
        )}
      </div>
      <p className="border-t border-slate-800 px-2 py-1 text-[10px] text-slate-600">
        Some sites block embedding; use ↗ to open in your browser.
      </p>
    </div>
  );
}
