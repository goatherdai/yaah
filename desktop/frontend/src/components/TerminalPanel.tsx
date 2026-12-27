import { useEffect, useRef, useState } from "react";
import { Terminal } from "@xterm/xterm";
import { FitAddon } from "@xterm/addon-fit";
import { Events } from "@wailsio/runtime";
import "@xterm/xterm/css/xterm.css";
import {
  TerminalClose,
  TerminalCreate,
  TerminalResize,
  TerminalWrite,
} from "../../bindings/github.com/goatherdai/yaah/desktop/desktopbridge.js";

export function TerminalPanel({ cwd }: { cwd: string }) {
  const containerRef = useRef<HTMLDivElement | null>(null);
  const [error, setError] = useState("");

  useEffect(() => {
    const container = containerRef.current;
    if (!container) return;
    setError("");
    const term = new Terminal({
      fontSize: 12,
      cursorBlink: true,
      theme: { background: "#020617", foreground: "#cbd5e1", cursor: "#38bdf8" },
    });
    const fit = new FitAddon();
    term.loadAddon(fit);
    term.open(container);
    const safeFit = () => {
      try {
        fit.fit();
      } catch {
        // Container can be temporarily zero-sized during layout.
      }
    };
    safeFit();

    let terminalId = "";
    let disposed = false;
    const offData = Events.On("yaah:terminal:data", (ev: unknown) => {
      const payload = (ev as { data?: { id?: string; data?: string } } | undefined)?.data;
      if (payload?.id && payload.id === terminalId && payload.data) {
        term.write(payload.data);
      }
    });
    const offExit = Events.On("yaah:terminal:exit", (ev: unknown) => {
      const payload = (ev as { data?: { id?: string; code?: number } } | undefined)?.data;
      if (payload?.id === terminalId) {
        term.writeln(`\r\n[process exited ${payload.code ?? 0}]`);
      }
    });

    const pendingInput: string[] = [];
    const inputDisposable = term.onData((data) => {
      if (terminalId) void TerminalWrite(terminalId, data);
      else pendingInput.push(data);
    });
    const resizeDisposable = term.onResize(({ cols, rows }) => {
      if (terminalId) void TerminalResize(terminalId, cols, rows);
    });
    void (async () => {
      try {
        const id = await TerminalCreate(cwd, term.cols || 80, term.rows || 24);
        if (disposed) {
          void TerminalClose(id);
          return;
        }
        terminalId = id;
        for (const data of pendingInput.splice(0)) {
          void TerminalWrite(id, data);
        }
        safeFit();
        term.focus();
      } catch (e) {
        if (!disposed) setError(String(e));
      }
    })();

    const observer = typeof ResizeObserver !== "undefined" ? new ResizeObserver(() => safeFit()) : null;
    observer?.observe(container);
    const onWindowResize = () => safeFit();
    window.addEventListener("resize", onWindowResize);

    return () => {
      disposed = true;
      window.removeEventListener("resize", onWindowResize);
      observer?.disconnect();
      offData();
      offExit();
      inputDisposable?.dispose();
      resizeDisposable?.dispose();
      if (terminalId) void TerminalClose(terminalId);
      term.dispose();
    };
  }, [cwd]);

  return (
    <div className="flex h-full flex-col overflow-hidden text-xs">
      <div className="panel-header">
        <span className="panel-title">Terminal</span>
      </div>
      {error && <p className="border-b border-rose-500/30 bg-rose-500/10 px-3 py-1.5 text-status-danger">{error}</p>}
      <div ref={containerRef} className="min-h-0 flex-1 overflow-hidden p-1" data-testid="terminal" />
    </div>
  );
}
