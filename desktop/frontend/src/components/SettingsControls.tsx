import type { ReactNode } from "react";

export function Field({
  label,
  hint,
  className = "",
  children,
}: {
  label: string;
  hint?: string;
  className?: string;
  children: ReactNode;
}) {
  return (
    <div className={`flex min-w-0 flex-col gap-1 ${className}`}>
      <span className="text-[10px] font-medium text-fg-muted">{label}</span>
      {children}
      {hint && <span className="text-[10px] text-fg-faint">{hint}</span>}
    </div>
  );
}

export const SELECT_CLASS =
  "h-6 rounded-md border border-slate-700 bg-slate-950 px-1.5 text-xs text-slate-200 outline-none focus:border-sky-500 disabled:opacity-50";

export const CHECKBOX_CLASS = "h-3.5 w-3.5 accent-sky-500 disabled:opacity-50";
