import { useEffect, useState } from "react";
import { Button, Dialog, TextArea } from "@radix-ui/themes";

export interface TextPromptDialogProps {
  open: boolean;
  title: string;
  placeholder?: string;
  onSubmit: (text: string) => void;
  onClose: () => void;
}

export function TextPromptDialog({ open, title, placeholder, onSubmit, onClose }: TextPromptDialogProps) {
  const [value, setValue] = useState("");
  useEffect(() => {
    if (open) setValue("");
  }, [open]);
  return (
    <Dialog.Root open={open} onOpenChange={(next) => !next && onClose()}>
      <Dialog.Content maxWidth="520px" aria-describedby={undefined}>
        <Dialog.Title>{title}</Dialog.Title>
        <TextArea
          autoFocus
          size="2"
          rows={3}
          aria-label="prompt text"
          placeholder={placeholder}
          className="mt-3 resize-none"
          value={value}
          onChange={(e) => setValue(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter" && (e.metaKey || e.ctrlKey) && value.trim()) onSubmit(value.trim());
          }}
        />
        <div className="mt-3 flex justify-end gap-2">
          <Button size="2" variant="soft" color="gray" onClick={onClose}>
            Cancel
          </Button>
          <Button size="2" disabled={!value.trim()} onClick={() => onSubmit(value.trim())}>
            Submit
          </Button>
        </div>
      </Dialog.Content>
    </Dialog.Root>
  );
}
