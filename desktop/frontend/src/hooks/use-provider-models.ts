import { useEffect, useRef, useState } from "react";
import { ListProviderModels } from "../../bindings/github.com/goatherdai/yaah/desktop/desktopbridge.js";

export type ProviderModelMap = Readonly<Record<string, string[]>>;

// Dialog-lifetime model discovery for the Settings selects. The cache lives
// above the individual Settings pages so navigating between pages does not
// refetch; closing the dialog clears it. Failures resolve to an empty list:
// the selects still offer the models declared in the form being edited.
export function useProviderModels(active: boolean, providerNames: string[]): ProviderModelMap {
  const cacheRef = useRef<Map<string, Promise<string[]>>>(new Map());
  const [models, setModels] = useState<Record<string, string[]>>({});
  // Canonicalizing the names keeps unrelated form keystrokes from rerunning
  // the effect, while a newly chosen provider still triggers its first fetch.
  const requestKey = JSON.stringify([...new Set(providerNames.map((name) => name.trim()).filter(Boolean))].sort());

  useEffect(() => {
    if (!active) {
      cacheRef.current.clear();
      setModels({});
      return;
    }
    let cancelled = false;
    const names = JSON.parse(requestKey) as string[];
    for (const name of names) {
      let pending = cacheRef.current.get(name);
      if (!pending) {
        pending = ListProviderModels(name)
          .then((listed) => (Array.isArray(listed) ? listed : []))
          .catch(() => []);
        cacheRef.current.set(name, pending);
      }
      void pending.then((listed) => {
        if (cancelled) return;
        setModels((current) => {
          if (current[name] === listed) return current;
          return { ...current, [name]: listed };
        });
      });
    }
    return () => {
      cancelled = true;
    };
  }, [active, requestKey]);

  return models;
}
