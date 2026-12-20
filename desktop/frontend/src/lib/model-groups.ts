// The ACP model picker advertises choices whose wire value is
// "<provider>/<model>": provider names never contain a slash, while model
// ids may ("openrouter/anthropic/claude-3.5-sonnet"), so only the FIRST
// slash separates them (internal/acp/config_options.go splitModelValue).
// Grouping by provider is a presentation concern, done here on the same
// first-slash rule rather than widening the wire type.

export interface ModelChoice {
  value: string;
  name: string;
  description?: string;
}

export interface ModelGroup {
  provider: string;
  choices: ModelChoice[];
}

/** Heading for choices whose value carries no provider prefix. */
export const UNGROUPED_PROVIDER = "Other";

export function groupModelChoices(choices: ModelChoice[]): ModelGroup[] {
  const groups: ModelGroup[] = [];
  const byProvider = new Map<string, ModelChoice[]>();
  for (const choice of choices) {
    const slash = choice.value.indexOf("/");
    const provider = slash > 0 ? choice.value.slice(0, slash) : UNGROUPED_PROVIDER;
    let bucket = byProvider.get(provider);
    if (!bucket) {
      bucket = [];
      byProvider.set(provider, bucket);
      groups.push({ provider, choices: bucket });
    }
    bucket.push(choice);
  }
  return groups;
}
