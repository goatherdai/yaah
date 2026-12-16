import { useState } from "react";
import { Button, TextArea } from "@radix-ui/themes";

export interface TextPromptDialogProps {
  title: string;
  placeholder?: string;
  onSubmit: (text: string) => void;
  onClose: () => void;
}

export function TextPromptDialog({ title, placeholder, onSubmit, onClose }: TextPromptDialogProps) {
  const [value, setValue] = useState("");
  return (
    <div className="dialog-backdrop items-center" onClick={onClose}>
      <div
        role="dialog"
        aria-label={title}
        className="dialog-surface max-w-lg p-5"
        onClick={(e) => e.stopPropagation()}
      >
        <h2 className="text-sm font-semibold text-slate-100">{title}</h2>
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
            if (e.key === "Escape") onClose();
            if (e.key === "Enter" && (e.metaKey || e.ctrlKey) && value.trim()) onSubmit(value.trim());
          }}
        />
        <div className="mt-3 flex justify-end gap-2">
          <Button size="2" variant="soft" color="gray" onClick={onClose}>Cancel</Button>
          <Button size="2" disabled={!value.trim()} onClick={() => onSubmit(value.trim())}>Submit</Button>
        </div>
      </div>
    </div>
  );
}
