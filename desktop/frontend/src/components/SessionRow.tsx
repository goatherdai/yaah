import { memo, useState } from "react";
import { AlertDialog, Button, TextField } from "@radix-ui/themes";
import type { SessionSummary } from "../types/session";
import { useActions } from "../state/workbench";
import { Icon } from "./Icon";
import { listRowClass, listRowHoverClass } from "./ui/ListRow";

export interface SessionRowProps {
  session: SessionSummary;
  /** Resolved display name (label, then title, then id). */
  name: string;
  active: boolean;
  pinned: boolean;
  archived: boolean;
  running: boolean;
  attention: boolean;
  unread: boolean;
}

/**
 * One session row. Rename state is local: typing a new name touches this row
 * only, and only one row can be renaming at a time because the edit starts from
 * that row's own controls.
 */
export const SessionRow = memo(function SessionRow({
  session,
  name,
  active,
  pinned,
  archived,
  running,
  attention,
  unread,
}: SessionRowProps) {
  const { openSession, deleteSession, applySessionMeta } = useActions();
  const [renaming, setRenaming] = useState(false);
  const [value, setValue] = useState("");

  const startRename = () => {
    setValue(name);
    setRenaming(true);
  };

  const commitRename = () => {
    const label = value.trim();
    applySessionMeta(session.sessionId, { label: label || undefined });
    setRenaming(false);
  };

  return (
    <div className={`group relative flex items-center rounded-lg text-xs ${listRowClass(active, "bordered")}`}>
      {renaming ? (
        <TextField.Root
          autoFocus
          size="1"
          className="min-w-0 flex-1"
          aria-label={`Rename ${name}`}
          value={value}
          onChange={(e) => setValue(e.target.value)}
          onBlur={commitRename}
          onKeyDown={(e) => {
            if (e.key === "Enter") commitRename();
            if (e.key === "Escape") setRenaming(false);
          }}
        />
      ) : (
        <button
          className="min-w-0 flex-1 px-2.5 py-2 text-left"
          onClick={() => void openSession(session.sessionId)}
          onDoubleClick={startRename}
          title={session.title ?? session.sessionId}
        >
          <span className="flex min-w-0 items-center gap-1.5">
            {running && (
              <span aria-label="running" className="h-1.5 w-1.5 shrink-0 animate-pulse rounded-full bg-sky-400" />
            )}
            {attention && (
              <span aria-label="needs attention" className="h-1.5 w-1.5 shrink-0 rounded-full bg-amber-400" />
            )}
            {!running && !attention && unread && (
              <span aria-label="new activity" className="h-1.5 w-1.5 shrink-0 rounded-full bg-emerald-400" />
            )}
            <span className="truncate">{name}</span>
          </span>
        </button>
      )}
      {!renaming && (
        // The controls never take a column of their own: an in-flow cluster
        // shortened every title, and an in-flow-on-selection cluster left the
        // active row's text ending at a measured boundary. They overlay the
        // row's right end over a fade of the row's selection colour, so the
        // title keeps the full row width and slips under the icons instead of
        // ending at a measured boundary. Only the icons themselves take
        // pointer events, so a click on the fade still opens the session, and
        // their resting colour is the muted foreground rather than the faint
        // one: faint icons on the selection tint were invisible, which is what
        // made the cluster read as empty padding.
        <div
          className={`pointer-events-none absolute right-1 top-1/2 flex -translate-y-1/2 items-center rounded-md bg-linear-to-l from-selection from-80% to-transparent pl-5 pr-0.5 transition-opacity ${
            active || pinned
              ? "[&_button]:pointer-events-auto"
              : "opacity-0 group-hover:opacity-100 group-focus-within:opacity-100 group-hover:[&_button]:pointer-events-auto group-focus-within:[&_button]:pointer-events-auto"
          }`}
        >
          <button
            className={`rounded p-1 text-surround-fg transition-colors ${listRowHoverClass()} hover:text-status-warning`}
            aria-label={pinned ? `Unpin session ${name}` : `Pin session ${name}`}
            title={pinned ? "Unpin" : "Pin"}
            onClick={() => applySessionMeta(session.sessionId, { pinned: !pinned })}
          >
            <Icon name="pin" size={12} className={pinned ? "fill-current text-status-warning" : ""} />
          </button>
          <button
            className={`rounded p-1 text-surround-fg transition-colors ${listRowHoverClass()} hover:text-status-info`}
            aria-label={`Rename session ${name}`}
            title="Rename"
            onClick={startRename}
          >
            <Icon name="edit" size={12} />
          </button>
          <button
            className={`rounded p-1 text-surround-fg transition-colors ${listRowHoverClass()} hover:text-surround-fg`}
            aria-label={archived ? `Unarchive session ${name}` : `Archive session ${name}`}
            title={archived ? "Unarchive" : "Archive"}
            onClick={() => applySessionMeta(session.sessionId, { archived: !archived })}
          >
            <Icon name="archive" size={12} />
          </button>
          <AlertDialog.Root>
            <AlertDialog.Trigger>
              <button
                className="rounded p-1 text-surround-fg transition-colors hover:bg-rose-500/15 hover:text-status-danger"
                aria-label={`Delete session ${name}`}
                title="Delete"
              >
                <Icon name="close" size={12} />
              </button>
            </AlertDialog.Trigger>
            <AlertDialog.Content maxWidth="420px">
              <AlertDialog.Title>Delete this session?</AlertDialog.Title>
              <AlertDialog.Description size="2">
                {name} and its transcript will be removed from this workspace. This cannot be undone.
              </AlertDialog.Description>
              <div className="mt-4 flex justify-end gap-2">
                <AlertDialog.Cancel>
                  <Button size="2" variant="soft" color="gray">
                    Cancel
                  </Button>
                </AlertDialog.Cancel>
                <AlertDialog.Action>
                  <Button size="2" color="red" onClick={() => void deleteSession(session.sessionId)}>
                    Delete
                  </Button>
                </AlertDialog.Action>
              </div>
            </AlertDialog.Content>
          </AlertDialog.Root>
        </div>
      )}
    </div>
  );
});
