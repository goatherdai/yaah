import type { ReactNode } from "react";
import type { SelectOption } from "../lib/config-editor";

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

/**
 * A labelled native select. The leading blank option is rendered when
 * blankLabel is set; options must already include the current value (see
 * withCurrentValue in lib/config-editor) so a stored value never resets.
 */
export function SelectField({
  label,
  hint,
  ariaLabel,
  value,
  disabled,
  blankLabel,
  options,
  onChange,
}: {
  label: string;
  hint?: string;
  ariaLabel: string;
  value: string;
  disabled: boolean;
  /** Label of the leading "" option; omitted when blank is not selectable. */
  blankLabel?: string;
  options: SelectOption[];
  onChange: (value: string) => void;
}) {
  return (
    <Field label={label} hint={hint}>
      <select
        className={SELECT_CLASS}
        aria-label={ariaLabel}
        value={value.trim()}
        disabled={disabled}
        onChange={(event) => onChange(event.target.value)}
      >
        {blankLabel !== undefined && <option value="">{blankLabel}</option>}
        {options.map((option) => (
          <option key={option.value} value={option.value}>
            {option.label}
          </option>
        ))}
      </select>
    </Field>
  );
}
