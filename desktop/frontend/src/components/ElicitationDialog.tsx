import { useState } from "react";
import { Button, Dialog, TextField } from "@radix-ui/themes";
import { Icon } from "./Icon";

interface ElicitationDialogProps {
  message: string;
  options: string[];
  onAnswer: (answer: string) => void;
  onCancel: () => void;
}

export function ElicitationDialog({ message, options, onAnswer, onCancel }: ElicitationDialogProps) {
  const [value, setValue] = useState(options[0] ?? "");
  return (
    <Dialog.Root open>
      <Dialog.Content
        maxWidth="520px"
        onEscapeKeyDown={(event) => event.preventDefault()}
        onPointerDownOutside={(event) => event.preventDefault()}
      >
        <div className="flex items-center gap-2">
          <Icon name="sparkles" size={17} className="text-sky-300" />
          <Dialog.Title className="text-sky-200">Question from yaah</Dialog.Title>
        </div>
        <Dialog.Description size="2" className="mt-1">
          {message}
        </Dialog.Description>
        <div className="mt-3 space-y-2">
          {options.length > 0 ? (
            <div role="radiogroup" aria-label="answer">
              {options.map((option) => (
                <label key={option} className="flex items-center gap-2 text-sm text-slate-200">
                  <input
                    type="radio"
                    name="elicitation-answer"
                    value={option}
                    checked={value === option}
                    onChange={() => setValue(option)}
                  />
                  {option}
                </label>
              ))}
            </div>
          ) : (
            <TextField.Root
              size="2"
              value={value}
              onChange={(e) => setValue(e.target.value)}
              aria-label="answer"
            />
          )}
        </div>
        <div className="mt-4 flex justify-end gap-2">
          <Button size="2" variant="soft" color="gray" onClick={onCancel}>
            Cancel
          </Button>
          <Button size="2" onClick={() => onAnswer(value)}>
            Answer
          </Button>
        </div>
      </Dialog.Content>
    </Dialog.Root>
  );
}
