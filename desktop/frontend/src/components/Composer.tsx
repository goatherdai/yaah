import { useEffect, useMemo, useState } from "react";
import { TextArea, Button, IconButton } from "@radix-ui/themes";
import {
  commandCatalog,
  commandInsertion,
  completeCommands,
  isBuiltInCommand,
  parseColonCommand,
} from "../lib/commands";
import { promptPlaceholder, sendAction, type SendAction } from "../lib/composer";
import { useActions, useConversation, useDraft } from "../state/workbench";
import { ContextRing } from "./ContextRing";
import { Icon } from "./Icon";
import { Card } from "./ui/Card";
import { listRowHoverClass } from "./ui/ListRow";
import { Surface } from "./ui/Surface";

export function Composer() {
  const { conversation, busy } = useConversation();
  const { followUp, steer, send, cancel, runCommand } = useActions();
  const { draft, setDraft } = useDraft();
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
  const queue = async (value = draft, kind: "followup" | "steer" = "followup") => {
    const text = value.trim();
    if (!text || !hasSession) return;
    const accepted = kind === "steer" ? await steer(text) : await followUp(text);
    if (accepted) setDraft("");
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
      if (parsed.name === "followup" && parsed.args) {
        // While a turn runs, :followup queues with a server id like prose;
        // while idle it stays an ordinary prompt.
        if (busy) {
          void queue(parsed.args, "followup");
          return;
        }
        setDraft("");
        void send(parsed.args);
        return;
      }
      if (parsed.name === "steer" && parsed.args) {
        // :steer always goes through the steer action: while running it
        // queues with an id; while idle the action surfaces the TUI's
        // "no turn is running" error instead of sending a prompt.
        if (busy) {
          void queue(parsed.args, "steer");
          return;
        }
        void steer(parsed.args);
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
    <Surface tone="conversation" className="shrink-0 px-4 py-3">
      <div className="relative mx-auto w-full max-w-4xl">
        {suggestions.length > 0 && (
          <Card
            tone="conversation-surface"
            shade={95}
            radius="xl"
            border="slate-700/90"
            id="command-suggestions"
            role="listbox"
            aria-label="Command suggestions"
            className="absolute bottom-full left-0 right-0 z-30 mb-2 max-h-72 overflow-y-auto p-1.5 shadow-2xl shadow-black/40 backdrop-blur"
          >
            {suggestions.map((command, index) => (
              <button
                key={command.name}
                id={`command-suggestion-${index}`}
                type="button"
                role="option"
                aria-selected={index === activeIndex}
                className={`flex w-full items-baseline gap-3 rounded-lg px-3 py-2 text-left text-xs transition-colors ${
                  index === activeIndex
                    ? "bg-sky-500/15 text-conversation-fg"
                    : `text-fg-muted ${listRowHoverClass(80)}`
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
          </Card>
        )}
        <Card
          tone="conversation-surface"
          shade={75}
          radius="xl"
          border="slate-700/80"
          data-testid="composer"
          className="relative w-full overflow-hidden shadow-lg shadow-black/10 transition-colors focus-within:border-sky-500/70 focus-within:ring-2 focus-within:ring-sky-500/10"
        >
          {/* Context usage sits in the prompt's top-right corner; the
              textarea's right padding keeps typed text clear of it. */}
          <div className="absolute right-1.5 top-1.5 z-10">
            <ContextRing usage={conversation.usage} />
          </div>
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
          <ComposerPromptBar action={action} onPrimary={primary} onStop={() => void cancel()} />
        </Card>
      </div>
    </Surface>
  );
}

interface ComposerPromptBarProps {
  action: SendAction;
  onPrimary: () => void;
  onStop: () => void;
}

// The prompt's bottom row now holds only the send group, pinned right. The
// session config selectors moved to the info pane's agent card, where they
// share a row style with the other session facts instead of crowding the
// prompt. Props rather than contexts so the row's busy/idle button behaviour
// is testable without the workbench provider.
export function ComposerPromptBar({ action, onPrimary, onStop }: ComposerPromptBarProps) {
  return (
    <div className="flex items-center justify-end px-2.5 pb-2.5 pt-1">
      <div className="flex shrink-0 items-center gap-1.5">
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
