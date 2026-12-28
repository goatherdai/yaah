import type { UsageCounts } from "../types/acp";

// cachedPromptShare is the cached share of cache-inclusive prompt tokens.
// PromptTokens alone cannot be the denominator because OpenAI-style usage
// already includes cache reads there while Anthropic-style usage excludes
// them. Legacy restored sessions omit the inclusive total when their historical
// provider shapes are unknown, so cachedPromptShare returns undefined for those
// rows and the UI falls back to the raw cached count instead of a percentage.
export function cachedPromptShare(
  counts: Pick<UsageCounts, "cachedPromptTokens" | "promptTokensInclusive" | "promptTokens">,
): number | undefined {
  const cached = counts.cachedPromptTokens ?? 0;
  const prompt = counts.promptTokensInclusive ?? 0;
  if (cached <= 0 || prompt <= 0) return undefined;
  return Math.min(100, Math.max(0, Math.round((cached / prompt) * 100)));
}
