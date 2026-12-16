import { useState } from "react";

export interface TextPromptDialogProps {
  title: string;
  placeholder?: string;
  onSubmit: (text: string) => void;
  onClose: () => void;
}

export function TextPromptDialog({ title, placeholder, onSubmit, onClose }: TextPromptDialogProps) {
  const [value, setValue] = useState("");
  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 p-4"
      onClick={onClose}
    >
      <div
        role="dialog"
        aria-label={title}
        className="w-full max-w-lg rounded-lg border border-slate-700 bg-slate-900 p-4 shadow-xl"
        onClick={(e) => e.stopPropagation()}
      >
        <h2 className="text-sm font-semibold text-slate-100">{title}</h2>
        <textarea
          autoFocus
          rows={3}
          aria-label="prompt text"
          placeholder={placeholder}
          className="mt-2 w-full resize-none rounded-md border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100 placeholder:text-slate-600 focus:border-sky-500 focus:outline-none"
          value={value}
          onChange={(e) => setValue(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Escape") onClose();
            if (e.key === "Enter" && (e.metaKey || e.ctrlKey) && value.trim()) {
              onSubmit(value.trim());
            }
          }}
        />
        <div className="mt-3 flex justify-end gap-2">
          <button
            className="rounded-md border border-slate-700 px-3 py-1.5 text-sm"
            onClick={onClose}
          >
            Cancel
          </button>
          <button
            className="rounded-md bg-sky-600 px-3 py-1.5 text-sm font-medium text-white hover:bg-sky-500 disabled:opacity-50"
            disabled={!value.trim()}
            onClick={() => onSubmit(value.trim())}
          >
            Submit
          </button>
        </div>
      </div>
    </div>
  );
}
