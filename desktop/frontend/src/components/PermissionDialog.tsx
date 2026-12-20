import { Button, Dialog } from "@radix-ui/themes";
import type { PermissionOption } from "../types/session";
import { Icon } from "./Icon";

interface PermissionDialogProps {
  options: PermissionOption[];
  toolTitle?: string;
  onChoose: (optionId: string) => void;
}

/**
 * Blocking prompt for a tool permission request. Radix Dialog supplies the
 * focus trap, aria-modal semantics, initial focus and focus return; the choice
 * cannot be dismissed with Escape because the turn is waiting on an answer.
 */
export function PermissionDialog({ options, toolTitle, onChoose }: PermissionDialogProps) {
  return (
    <Dialog.Root open>
      <Dialog.Content
        maxWidth="520px"
        aria-describedby={undefined}
        onEscapeKeyDown={(event) => event.preventDefault()}
        onPointerDownOutside={(event) => event.preventDefault()}
      >
        <div className="flex items-center gap-2">
          <Icon name="shield" size={17} className="text-status-warning" />
          <Dialog.Title className="text-status-warning">Permission requested</Dialog.Title>
        </div>
        {toolTitle && <p className="mt-1 font-mono text-xs text-fg-muted">{toolTitle}</p>}
        <div className="mt-4 flex flex-wrap gap-2">
          {options.map((option) => (
            <Button
              key={option.optionId}
              size="2"
              variant={option.kind.startsWith("allow") ? "solid" : "soft"}
              color={option.kind.startsWith("allow") ? "green" : "gray"}
              onClick={() => onChoose(option.optionId)}
            >
              {option.name}
            </Button>
          ))}
        </div>
      </Dialog.Content>
    </Dialog.Root>
  );
}
