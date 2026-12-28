import { describe, expect, it } from "vitest";
import { cachedPromptShare } from "./usage";

describe("cachedPromptShare", () => {
  it("uses cache-inclusive prompt tokens", () => {
    expect(cachedPromptShare({ promptTokensInclusive: 100, cachedPromptTokens: 90 })).toBe(90);
    expect(cachedPromptShare({ promptTokens: 10, promptTokensInclusive: 100, cachedPromptTokens: 90 })).toBe(90);
    expect(cachedPromptShare({ promptTokensInclusive: 200, cachedPromptTokens: 1 })).toBe(1);
  });

  it("rounds and clamps the displayed share", () => {
    expect(cachedPromptShare({ promptTokensInclusive: 3, cachedPromptTokens: 2 })).toBe(67);
    expect(cachedPromptShare({ promptTokensInclusive: 10, cachedPromptTokens: 12 })).toBe(100);
  });

  it("is unavailable without cached tokens or a prompt total", () => {
    expect(cachedPromptShare({})).toBeUndefined();
    expect(cachedPromptShare({ promptTokensInclusive: 100 })).toBeUndefined();
    expect(cachedPromptShare({ cachedPromptTokens: 10 })).toBeUndefined();
    expect(cachedPromptShare({ promptTokens: 100, cachedPromptTokens: 10 })).toBeUndefined();
  });
});
