import { useEffect, useMemo, useState } from "react";
import { TextArea, Button, Select } from "@radix-ui/themes";
import {
  commandCatalog,
  commandInsertion,
  completeCommands,
  isBuiltInCommand,
  parseColonCommand,
} from "../lib/commands";
import { useActions, useConversation, useDraft } from "../state/workbench";
import { ConfigOptionItems } from "./ConfigOptionItems";
import { Icon } from "./Icon";
import { ModelSelect } from "./ModelSelect";

export function Composer() {
  const { conversation, busy } = useConversation();
  const { send, cancel, runCommand, changeConfig } = useActions();
  const { draft, setDraft } = useDraft();
  const [active, setActive] = useState(0);
  const [dismissed, setDismissed] = useState(false);
  const catalog = useMemo(() => commandCatalog(conversation.availableCommands), [conversation.availableCommands]);
  const matches = useMemo(() => completeCommands(draft, catalog), [draft, catalog]);
  const suggestions = dismissed ? [] : matches;
  const activeIndex = Math.min(active, Math.max(0, suggestions.length - 1));
  const canSend = Boolean(conversation.sessionId) && !busy;

  useEffect(() => setActive(0), [matches]);

  const updateDraft = (text: string) => {
    setDismissed(false);
    setDraft(text);
  };

  const acceptSuggestion = (index: number) => {
    const insertion = commandInsertion(suggestions[index]);
    setDraft(insertion);
    setDismissed(true);
    return insertion;
  };

  const submit = (value = draft) => {
    const text = value.trim();
    if (!text || !conversation.sessionId) return;
    const parsed = parseColonCommand(text);
    if (parsed) {
      const known = catalog.some((command) => command.name === parsed.name);
      if (known && !isBuiltInCommand(parsed.name)) {
        if (busy) return;
        setDraft("");
        void send(text);
        return;
      }
      if (parsed.name === "followup" && !busy && parsed.args) {
        setDraft("");
        void send(parsed.args);
        return;
      }
      void runCommand(text).then((accepted) => {
        if (accepted) setDraft("");
      });
      return;
    }
    if (!canSend) return;
    setDraft("");
    void send(text);
  };

  return (
    <div className="shrink-0 border-t border-slate-800/80 bg-surface/80 px-4 py-3">
      <div className="relative mx-auto w-full max-w-4xl">
        {suggestions.length > 0 && (
          <div
            id="command-suggestions"
            role="listbox"
            aria-label="Command suggestions"
            className="absolute bottom-full left-0 right-0 z-30 mb-2 max-h-72 overflow-y-auto rounded-xl border border-slate-700/90 bg-slate-900/95 p-1.5 shadow-2xl shadow-black/40 backdrop-blur"
          >
            {suggestions.map((command, index) => (
              <button
                key={command.name}
                id={`command-suggestion-${index}`}
                type="button"
                role="option"
                aria-selected={index === activeIndex}
                className={`flex w-full items-baseline gap-3 rounded-lg px-3 py-2 text-left text-xs transition-colors ${
                  index === activeIndex ? "bg-sky-500/15 text-slate-100" : "text-slate-400 hover:bg-slate-800/80"
                }`}
                onMouseEnter={() => setActive(index)}
                onMouseDown={(event) => event.preventDefault()}
                onClick={() => acceptSuggestion(index)}
              >
                <span className={`shrink-0 font-mono ${index === activeIndex ? "text-sky-300" : "text-slate-500"}`}>
                  :{command.name}
                </span>
                <span className="min-w-0 flex-1 truncate">{command.description}</span>
                {command.input?.hint && (
                  <span className="truncate text-[10px] text-slate-600">{command.input.hint}</span>
                )}
              </button>
            ))}
          </div>
        )}
        <div
          data-testid="composer"
          className="w-full overflow-hidden rounded-xl border border-slate-700/80 bg-slate-900/75 shadow-lg shadow-black/10 transition-colors focus-within:border-sky-500/70 focus-within:ring-2 focus-within:ring-sky-500/10"
        >
          <TextArea
            size="2"
            className="min-h-16 resize-none rounded-b-none border-0 bg-transparent shadow-none"
            rows={2}
            placeholder={conversation.sessionId ? "Ask yaah anything…" : "Start a session first"}
            aria-label="Prompt"
            aria-autocomplete="list"
            aria-expanded={suggestions.length > 0}
            aria-controls="command-suggestions"
            aria-activedescendant={suggestions.length > 0 ? `command-suggestion-${activeIndex}` : undefined}
            value={draft}
            onChange={(event) => updateDraft(event.target.value)}
            onKeyDown={(event) => {
              if (event.key === "Escape" && suggestions.length > 0) {
                event.preventDefault();
                setDismissed(true);
                return;
              }
              if (suggestions.length > 0 && (event.key === "ArrowDown" || event.key === "ArrowUp")) {
                event.preventDefault();
                const delta = event.key === "ArrowDown" ? 1 : -1;
                setActive((activeIndex + delta + suggestions.length) % suggestions.length);
                return;
              }
              if (event.key === "Tab" && suggestions.length > 0) {
                event.preventDefault();
                acceptSuggestion(activeIndex);
                return;
              }
              if (event.key === "Enter" && !event.shiftKey) {
                event.preventDefault();
                // Enter accepts the highlighted suggestion — with a bare
                // ":" too, which otherwise would be sent as an ordinary
                // prompt. No-arg commands run immediately; argument-pending
                // insertions stay for their arguments.
                const selected = suggestions[activeIndex];
                const body = draft.startsWith(":") ? draft.slice(1).trim() : "";
                if (selected && selected.name.toLowerCase() !== body.toLowerCase()) {
                  const insertion = acceptSuggestion(activeIndex);
                  if (!insertion.endsWith(" ")) submit(insertion);
                  return;
                }
                submit();
              }
            }}
            disabled={!conversation.sessionId}
          />
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1.5 px-2.5 pb-2.5 pt-1">
            {/* Session controls live inside the prompt widget (Zed-style
                pills) instead of crowding the banner's centered title. */}
            <div className="flex min-w-0 flex-wrap items-center gap-1.5">
              {conversation.configOptions.map((option) => {
                const current = (option.options ?? []).find((choice) => choice.value === option.currentValue);
                if (option.id === "model") {
                  return (
                    <ModelSelect
                      key={option.id}
                      option={option}
                      onValueChange={(value) => void changeConfig(option.id, value)}
                      triggerClassName="h-5 gap-1 px-1.5 text-[10px] font-medium text-slate-400"
                    >
                      <span className="text-slate-600">{option.name}</span>{" "}
                      <span>{current?.name ?? option.currentValue ?? "—"}</span>
                    </ModelSelect>
                  );
                }
                return (
                  <Select.Root
                    key={option.id}
                    size="1"
                    value={option.currentValue ?? ""}
                    onValueChange={(value) => void changeConfig(option.id, value)}
                  >
                    <Select.Trigger
                      variant="ghost"
                      color="gray"
                      className="h-5 gap-1 px-1.5 text-[10px] font-medium text-slate-400"
                      aria-label={option.name}
                      placeholder="Not set"
                    >
                      <span className="text-slate-600">{option.name}</span>{" "}
                      <span>{current?.name ?? option.currentValue ?? "—"}</span>
                    </Select.Trigger>
                    <Select.Content position="popper">
                      <ConfigOptionItems option={option} />
                    </Select.Content>
                  </Select.Root>
                );
              })}
            </div>
            <div className="ml-auto flex items-center gap-3">
              <span className="text-[11px] text-slate-500">
                {busy
                  ? "Yaah is working… · :steer or :followup"
                  : "Enter to send · Shift+Enter for a new line · : for commands"}
              </span>
              {busy ? (
                <Button size="1" variant="soft" color="gray" onClick={() => void cancel()}>
                  Stop
                </Button>
              ) : (
                <Button size="1" onClick={() => submit()} disabled={!conversation.sessionId || !draft.trim()}>
                  <Icon name="send" size={12} />
                  Send
                </Button>
              )}
            </div>
          </div>
        </div>
      </div>
    </div>
  );
}
