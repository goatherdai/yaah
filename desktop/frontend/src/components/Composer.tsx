import { TextArea, Button } from "@radix-ui/themes";
import { useActions, useConversation, useDraft } from "../state/workbench";
import { Icon } from "./Icon";

export function Composer() {
  const { conversation, busy } = useConversation();
  const { send, cancel } = useActions();
  const { draft, setDraft } = useDraft();
  const canSend = Boolean(conversation.sessionId) && !busy;

  const submit = () => {
    const text = draft.trim();
    if (!text || !canSend) return;
    setDraft("");
    void send(text);
  };

  return (
    <div className="shrink-0 border-t border-slate-800/80 bg-surface/80 px-4 py-3">
      <div
        data-testid="composer"
        className="mx-auto w-full max-w-4xl overflow-hidden rounded-xl border border-slate-700/80 bg-slate-900/75 shadow-lg shadow-black/10 transition-colors focus-within:border-sky-500/70 focus-within:ring-2 focus-within:ring-sky-500/10"
      >
        <TextArea
          size="2"
          className="min-h-16 resize-none rounded-b-none border-0 bg-transparent shadow-none"
          rows={2}
          placeholder={conversation.sessionId ? "Ask yaah anything…" : "Start a session first"}
          aria-label="Prompt"
          value={draft}
          onChange={(e) => setDraft(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter" && !e.shiftKey) {
              e.preventDefault();
              submit();
            }
          }}
          disabled={!conversation.sessionId}
        />
        <div className="flex items-center justify-between gap-3 px-2.5 pb-2.5 pt-1">
          <span className="pl-1 text-[9px] text-slate-600">
            {busy ? "Yaah is working…" : "Enter to send · Shift+Enter for a new line"}
          </span>
          {busy ? (
            <Button size="1" variant="soft" color="gray" onClick={() => void cancel()}>
              Stop
            </Button>
          ) : (
            <Button size="1" onClick={submit} disabled={!conversation.sessionId || !draft.trim()}>
              <Icon name="send" size={12} />
              Send
            </Button>
          )}
        </div>
      </div>
    </div>
  );
}
