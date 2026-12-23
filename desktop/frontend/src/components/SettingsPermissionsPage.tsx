import { Button, TextField } from "@radix-ui/themes";
import { movePermission, newPermissionDraft, nextPermissionKey } from "../lib/config-editor";
import type { ConfigEditorForm, PermissionDraft } from "../lib/config-editor";
import { SELECT_CLASS } from "./SettingsControls";

export interface SettingsPermissionsPageProps {
  disabled: boolean;
  form: ConfigEditorForm;
  changeForm: (updater: (current: ConfigEditorForm) => ConfigEditorForm) => void;
}

export function SettingsPermissionsPage({ disabled, form, changeForm }: SettingsPermissionsPageProps) {
  const updateRule = (key: string, patch: Partial<Omit<PermissionDraft, "key">>) => {
    changeForm((current) => ({
      ...current,
      permissions: current.permissions.map((rule) => (rule.key === key ? { ...rule, ...patch } : rule)),
    }));
  };

  const addRule = () => {
    changeForm((current) => ({
      ...current,
      permissions: [...current.permissions, newPermissionDraft(nextPermissionKey(current.permissions))],
    }));
  };

  const removeRule = (key: string) => {
    changeForm((current) => ({
      ...current,
      permissions: current.permissions.filter((rule) => rule.key !== key),
    }));
  };

  const moveRule = (index: number, direction: -1 | 1) => {
    changeForm((current) => ({
      ...current,
      permissions: movePermission(current.permissions, index, direction),
    }));
  };

  return (
    <section aria-labelledby="settings-permissions-heading">
      <div className="mb-2 flex flex-wrap items-start justify-between gap-2">
        <div>
          <h3 id="settings-permissions-heading" className="section-label mb-2.5">
            Permissions
          </h3>
          <p className="max-w-2xl leading-relaxed text-fg-faint">
            Rules are evaluated in order; the last matching rule for a tool wins. Keep each tool’s rules grouped—YAML
            stores rules per tool. Use Up/Down to reorder rules within a tool. An empty resource matches every
            invocation for ordinary effects. allow_prefix is bash-only and requires a literal command prefix for one
            simple command.
          </p>
        </div>
        <Button
          size="1"
          type="button"
          variant="soft"
          color="gray"
          aria-label="Add permission rule"
          disabled={disabled}
          onClick={addRule}
        >
          Add rule
        </Button>
      </div>

      {form.permissions.length === 0 ? (
        <p className="rounded-lg border border-dashed border-slate-800/80 p-3 text-fg-faint">
          No permission rules configured.
        </p>
      ) : (
        <div className="overflow-x-auto rounded-lg border border-slate-800/80 bg-surround-panel/60 p-3">
          <table className="w-full border-separate border-spacing-y-1 text-left text-xs">
            <caption className="sr-only">Permission rules in evaluation order</caption>
            <thead>
              <tr className="text-[10px] font-medium text-fg-muted">
                <th className="pr-2 font-medium">Tool</th>
                <th className="pr-2 font-medium">Resource glob / prefix</th>
                <th className="pr-2 font-medium">Effect</th>
                <th className="font-medium">
                  <span className="sr-only">Actions</span>
                </th>
              </tr>
            </thead>
            <tbody>
              {form.permissions.map((rule, index) => {
                const rowLabel = `Permission rule ${index + 1}`;
                return (
                  <tr key={rule.key}>
                    <td className="pr-2">
                      <TextField.Root
                        size="1"
                        aria-label={`${rowLabel} tool`}
                        placeholder="bash"
                        value={rule.tool}
                        disabled={disabled}
                        spellCheck={false}
                        onChange={(event) => updateRule(rule.key, { tool: event.target.value })}
                      />
                    </td>
                    <td className="pr-2">
                      <TextField.Root
                        size="1"
                        aria-label={`${rowLabel} ${rule.effect === "allow_prefix" ? "resource prefix" : "resource glob"}`}
                        placeholder={rule.effect === "allow_prefix" ? "git diff" : "* or git push*"}
                        value={rule.resource}
                        disabled={disabled}
                        spellCheck={false}
                        onChange={(event) => updateRule(rule.key, { resource: event.target.value })}
                      />
                    </td>
                    <td className="pr-2">
                      <select
                        className={SELECT_CLASS}
                        aria-label={`${rowLabel} effect`}
                        value={rule.effect}
                        disabled={disabled}
                        onChange={(event) =>
                          updateRule(rule.key, { effect: event.target.value as PermissionDraft["effect"] })
                        }
                      >
                        <option value="allow">allow</option>
                        <option value="allow_prefix">allow_prefix</option>
                        <option value="deny">deny</option>
                        <option value="ask">ask</option>
                      </select>
                    </td>
                    <td>
                      <div className="flex items-center justify-end gap-1">
                        <Button
                          size="1"
                          type="button"
                          variant="soft"
                          color="gray"
                          aria-label={`Move permission rule ${index + 1} up`}
                          disabled={disabled || index === 0 || form.permissions[index - 1].tool !== rule.tool}
                          onClick={() => moveRule(index, -1)}
                        >
                          Up
                        </Button>
                        <Button
                          size="1"
                          type="button"
                          variant="soft"
                          color="gray"
                          aria-label={`Move permission rule ${index + 1} down`}
                          disabled={
                            disabled ||
                            index === form.permissions.length - 1 ||
                            form.permissions[index + 1].tool !== rule.tool
                          }
                          onClick={() => moveRule(index, 1)}
                        >
                          Down
                        </Button>
                        <Button
                          size="1"
                          type="button"
                          variant="soft"
                          color="gray"
                          aria-label={`Remove permission rule ${index + 1}`}
                          disabled={disabled}
                          onClick={() => removeRule(rule.key)}
                        >
                          Remove
                        </Button>
                      </div>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}
    </section>
  );
}
