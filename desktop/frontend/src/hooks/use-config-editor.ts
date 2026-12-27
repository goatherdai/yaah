import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { GetConfigEditor } from "../lib/desktop-bridge";
import {
  baselineFromSnapshot,
  buildConfigEditorInput,
  configSaveNotice,
  formFromSnapshot,
  isConfigFormDirty,
  validateConfigForm,
  type ConfigEditorForm,
} from "../lib/config-editor";
import { errorText } from "../lib/errors";
import type { ConfigEditorInput, ConfigEditorSaveResult, ConfigEditorSnapshot } from "../types/settings";

// Async loading/saving and shared form state for the guided config editor.
// Pure form semantics live in lib/config-editor.ts; this hook owns the
// DesktopBridge calls and the messages that surround them.

export interface ConfigEditorController {
  snapshot: ConfigEditorSnapshot | null;
  form: ConfigEditorForm | null;
  loading: boolean;
  saving: boolean;
  error: string;
  notice: string;
  dirty: boolean;
  canSave: boolean;
  changeForm: (updater: (current: ConfigEditorForm) => ConfigEditorForm) => void;
  reload: () => Promise<void>;
  // Reload never prompts: confirming the discard of unsaved edits belongs to
  // the panel, the same place that confirms closing.
  reloadFromDisk: () => void;
  save: () => Promise<void>;
}

export function useConfigEditor(
  active: boolean,
  onSave: (input: ConfigEditorInput) => Promise<ConfigEditorSaveResult>,
): ConfigEditorController {
  const [snapshot, setSnapshot] = useState<ConfigEditorSnapshot | null>(null);
  const [form, setForm] = useState<ConfigEditorForm | null>(null);
  const [loading, setLoading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const reloadSequence = useRef(0);

  const reload = useCallback(async () => {
    const sequence = ++reloadSequence.current;
    setLoading(true);
    setError("");
    try {
      const next = await GetConfigEditor();
      if (sequence !== reloadSequence.current) return;
      setSnapshot(next);
      setForm(formFromSnapshot(next));
    } catch (cause) {
      if (sequence !== reloadSequence.current) return;
      setSnapshot(null);
      setForm(null);
      setError(errorText(cause));
    } finally {
      if (sequence === reloadSequence.current) setLoading(false);
    }
  }, []);

  useEffect(() => {
    if (!active) {
      reloadSequence.current += 1;
      setSnapshot(null);
      setForm(null);
      setLoading(false);
      setSaving(false);
      setError("");
      setNotice("");
      return;
    }
    setNotice("");
    void reload();
  }, [active, reload]);

  const baseline = useMemo(() => (snapshot ? baselineFromSnapshot(snapshot) : null), [snapshot]);
  const dirty = form !== null && baseline !== null && isConfigFormDirty(form, baseline);
  const canSave = Boolean(snapshot && form && dirty && !saving && !loading);

  const changeForm = useCallback((updater: (current: ConfigEditorForm) => ConfigEditorForm) => {
    setForm((current) => (current ? updater(current) : current));
    setError("");
    setNotice("");
  }, []);

  const reloadFromDisk = useCallback(() => {
    void reload();
  }, [reload]);

  const save = useCallback(async () => {
    if (!snapshot || !form || saving || loading || !dirty) return;
    const validation = validateConfigForm(form);
    if (validation) {
      setError(validation);
      setNotice("");
      return;
    }
    setSaving(true);
    setError("");
    setNotice("");
    try {
      const input = buildConfigEditorInput(form, snapshot.digest);
      const result = await onSave(input);
      const savedNotice = configSaveNotice(result.backup_path, result.restarted);
      if (result.snapshot) {
        setSnapshot(result.snapshot);
        setForm(formFromSnapshot(result.snapshot));
      } else {
        // A post-commit reload failure returned identity only. Keep the
        // user's form intact; Reload from disk remains available.
        setSnapshot((current) => (current ? { ...current, path: result.path, digest: result.digest } : current));
      }
      setNotice(savedNotice);
      if (result.warning) setError(result.warning);
    } catch (cause) {
      setError(errorText(cause));
    } finally {
      setSaving(false);
    }
  }, [snapshot, form, saving, loading, dirty, onSave]);

  return {
    snapshot,
    form,
    loading,
    saving,
    error,
    notice,
    dirty,
    canSave,
    changeForm,
    reload,
    reloadFromDisk,
    save,
  };
}
