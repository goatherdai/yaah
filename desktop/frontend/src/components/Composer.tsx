import { useEffect, useMemo, useState } from "react";
import { TextArea, Button, IconButton, Select } from "@radix-ui/themes";
import {
  commandCatalog,
  commandInsertion,
  completeCommands,
  isBuiltInCommand,
  parseColonCommand,
} from "../lib/commands";
import { promptPlaceholder, sendAction, type SendAction } from "../lib/composer";
import { useActions, useConversation, useDraft, useWorkbench } from "../state/workbench";
import type { ACPConfigOption } from "../types/acp";
import { ConfigOptionItems } from "./ConfigOptionItems";
import { ContextRing } from "./ContextRing";
import { Icon } from "./Icon";
import { ModelSelect } from "./ModelSelect";

export function Composer() {
  const { conversation, busy } = useConversation();
  const { followUp, send, cancel, runCommand, changeConfig } = useActions();
  const { draft, setDraft } = useDraft();
  const { queued } = useWorkbench();
  const [active, setActive] = useState(0);
  const [dismissed, setDismissed] = useState(false);
  const catalog = useMemo(() => commandCatalog(conversation.availableCommands), [conversation.availableCommands]);
  const matches = useMemo(() => completeCommands(draft, catalog), [draft, catalog]);
  const suggestions = dismissed ? [] : matches;
  const activeIndex = Math.min(active, Math.max(0, suggestions.length - 1));
  const hasSession = Boolean(conversation.sessionId);
  // Busy no longer disables the composer: a non-empty draft queues as a
  // follow-up on the running turn, so the primary button's job is derived.
  const action = sendAction({ hasSession, busy, draft });
  const queuedCount = conversation.sessionId ? (queued[conversation.sessionId] ?? 0) : 0;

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

  // Queue the draft on the running turn. The draft is cleared only once the
  // server accepts it, so a refused follow-up leaves the text in place for
  // the error banner to explain.
  const queue = async (value = draft) => {
    const text = value.trim();
    if (!text || !hasSession) return;
    if (await followUp(text)) setDraft("");
  };

  const submit = (value = draft) => {
    const text = value.trim();
    if (!text || !hasSession) return;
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
    // A plain prompt during a turn queues on it rather than being dropped.
    // Colon commands keep their own routing above (:steer redirects, :compact
    // runs); only prose becomes the follow-up Send promises.
    if (busy) {
      void queue(text);
      return;
    }
    setDraft("");
    void send(text);
  };

  const primary = () => {
    if (action === "stop") void cancel();
    else if (action !== "disabled") submit();
  };

  return (
    <div className="shrink-0 border-t border-slate-800/80 bg-surface/80 px-4 py-3">
      <div className="relative mx-auto w-full max-w-4xl">
        {suggestions.length > 0 && (
          <div
            id="command-suggestions"
            role="listbox"
            aria-label="Command suggestions"
            className="absolute bottom-full left-0 right-0 z-30 mb-2 max-h-72 overflow-y-auto rounded-xl border border-slate-700/90 bg-conversation-surface/95 p-1.5 shadow-2xl shadow-black/40 backdrop-blur"
          >
            {suggestions.map((command, index) => (
              <button
                key={command.name}
                id={`command-suggestion-${index}`}
                type="button"
                role="option"
                aria-selected={index === activeIndex}
                className={`flex w-full items-baseline gap-3 rounded-lg px-3 py-2 text-left text-xs transition-colors ${
                  index === activeIndex ? "bg-sky-500/15 text-conversation-fg" : "text-fg-muted hover:bg-selection/80"
                }`}
                onMouseEnter={() => setActive(index)}
                onMouseDown={(event) => event.preventDefault()}
                onClick={() => acceptSuggestion(index)}
              >
                <span className={`shrink-0 font-mono ${index === activeIndex ? "text-status-info" : "text-fg-faint"}`}>
                  :{command.name}
                </span>
                <span className="min-w-0 flex-1 truncate">{command.description}</span>
                {command.input?.hint && (
                  <span className="truncate text-[10px] text-fg-faint">{command.input.hint}</span>
                )}
              </button>
            ))}
          </div>
        )}
        <div
          data-testid="composer"
          className="relative w-full overflow-hidden rounded-xl border border-slate-700/80 bg-conversation-surface/75 shadow-lg shadow-black/10 transition-colors focus-within:border-sky-500/70 focus-within:ring-2 focus-within:ring-sky-500/10"
        >
          {/* Context usage sits in the prompt's top-right corner; the
              textarea's right padding keeps typed text clear of it. */}
          <div className="absolute right-1.5 top-1.5 z-10">
            <ContextRing usage={conversation.usage} />
          </div>
          {queuedCount > 0 && (
            <div className="flex px-2.5 pt-2">
              <span
                role="status"
                className="inline-flex items-center gap-1 rounded-full bg-sky-500/15 px-1.5 py-0.5 text-[10px] font-medium text-status-info"
              >
                <Icon name="check" size={11} className="shrink-0" />
                Queued
              </span>
            </div>
          )}
          <TextArea
            size="2"
            className="min-h-16 resize-none rounded-b-none border-0 bg-transparent pr-16 shadow-none"
            rows={2}
            placeholder={promptPlaceholder(hasSession)}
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
                // Enter takes the same routing as the primary button: a
                // running turn queues, and an empty draft does nothing (Stop
                // is a control, not an Enter action).
                submit();
              }
            }}
            disabled={!hasSession}
          />
          <ComposerPromptBar
            options={conversation.configOptions}
            action={action}
            onPrimary={primary}
            onStop={() => void cancel()}
            onConfigChange={(configId, value) => void changeConfig(configId, value)}
          />
        </div>
      </div>
    </div>
  );
}

interface ComposerPromptBarProps {
  options: ACPConfigOption[];
  action: SendAction;
  onPrimary: () => void;
  onStop: () => void;
  onConfigChange: (configId: string, value: string) => void;
}

// The model catalog advertises each choice as "<model> (<provider>)"; the
// pill shows only the model so the row stays compact — the provider stays
// visible in the picker's group headings and item labels.
const modelDisplayName = (choice?: { name?: string }) => (choice?.name ?? "").replace(/\s*\([^()]*\)\s*$/, "").trim();

// The prompt's bottom row: session pills left, send group pinned right, one
// row at normal widths. Props rather than contexts so the row's busy/idle
// button behaviour is testable without the workbench provider.
export function ComposerPromptBar({ options, action, onPrimary, onStop, onConfigChange }: ComposerPromptBarProps) {
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-1.5 px-2.5 pb-2.5 pt-1">
      {/* Session controls live inside the prompt widget (Zed-style pills)
          instead of crowding the banner's centered title. They share the row
          with the send group and wrap only when the pills cannot fit. */}
      <div className="flex min-w-0 flex-wrap items-center gap-2">
        {options.map((option) => {
          const current = (option.options ?? []).find((choice) => choice.value === option.currentValue);
          if (option.id === "model") {
            return (
              <ModelSelect
                key={option.id}
                option={option}
                onValueChange={(value) => onConfigChange(option.id, value)}
                triggerClassName="mx-0 h-5 gap-1 px-1.5 text-[9px] font-medium text-fg-muted"
              >
                <span className="text-fg-faint">{option.name}</span>{" "}
                <span>{modelDisplayName(current) || option.currentValue || "—"}</span>
              </ModelSelect>
            );
          }
          return (
            <Select.Root
              key={option.id}
              size="1"
              value={option.currentValue ?? ""}
              onValueChange={(value) => onConfigChange(option.id, value)}
            >
              <Select.Trigger
                variant="ghost"
                color="gray"
                className="mx-0 h-5 gap-1 px-1.5 text-[9px] font-medium text-fg-muted"
                aria-label={option.name}
                placeholder="Not set"
              >
                <span className="text-fg-faint">{option.name}</span>{" "}
                <span>{current?.name ?? option.currentValue ?? "—"}</span>
              </Select.Trigger>
              <Select.Content position="popper">
                <ConfigOptionItems option={option} />
              </Select.Content>
            </Select.Root>
          );
        })}
      </div>
      <div className="ml-auto flex shrink-0 items-center gap-1.5">
        {/* Stopping must never require clearing the draft, so a turn with
            text typed keeps a compact secondary Stop beside the Send that
            queues that text. */}
        {action === "queue" && (
          <IconButton size="1" variant="soft" color="gray" aria-label="Stop turn" onClick={onStop}>
            <Icon name="close" size={12} />
          </IconButton>
        )}
        <Button
          size="1"
          variant={action === "stop" || action === "queue" ? "soft" : "classic"}
          color={action === "stop" || action === "queue" ? "gray" : undefined}
          onClick={onPrimary}
          disabled={action === "disabled"}
        >
          <Icon name={action === "stop" ? "close" : "send"} size={12} />
          {action === "stop" ? "Stop" : "Send"}
        </Button>
      </div>
    </div>
  );
}
