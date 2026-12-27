import { useState } from "react";
import { Button, TextField } from "@radix-ui/themes";
import { OpenExternalURL } from "../../bindings/github.com/goatherdai/yaah/desktop/desktopbridge.js";
import { normalizeBrowserUrl } from "../lib/browser-url";
import { Icon } from "./Icon";
import { Surface } from "./ui/Surface";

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

  return (
    <div className="flex h-full flex-col overflow-hidden text-xs">
      <Surface
        tone="panel"
        shade={65}
        className="flex min-h-12 shrink-0 flex-wrap items-center gap-1.5 border-b border-slate-800/80 px-2 py-1.5"
      >
        <Button size="1" variant="soft" color="gray" aria-label="Back" disabled={index <= 0} onClick={back}>
          <Icon name="chevron-left" size={14} />
        </Button>
        <Button
          size="1"
          variant="soft"
          color="gray"
          aria-label="Forward"
          disabled={index < 0 || index >= history.length - 1}
          onClick={forward}
        >
          <Icon name="chevron-right" size={14} />
        </Button>
        <Button
          size="1"
          variant="soft"
          color="gray"
          aria-label="Reload page"
          disabled={!current}
          onClick={() => setReloadKey((k) => k + 1)}
        >
          <Icon name="reload" size={14} />
        </Button>
        <TextField.Root
          size="1"
          aria-label="Browser URL"
          className="min-w-32 flex-1"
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
        <Button size="1" aria-label="Go" onClick={go}>
          Go
        </Button>
        <Button
          size="1"
          variant="soft"
          color="gray"
          aria-label="Open in system browser"
          disabled={!current}
          onClick={() => void openExternal()}
        >
          <Icon name="external-link" size={14} />
        </Button>
      </Surface>

      {error && <p className="border-b border-rose-500/30 bg-rose-500/10 px-2 py-1 text-status-danger">{error}</p>}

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
          <div className="flex h-full items-center justify-center p-4 text-center text-fg-faint">
            Enter a URL or search term to preview a page.
          </div>
        )}
      </div>
      <p className="border-t border-slate-800 px-2 py-1 text-[10px] text-fg-faint">
        Some sites block embedding; open in your browser to view.
      </p>
    </div>
  );
}
