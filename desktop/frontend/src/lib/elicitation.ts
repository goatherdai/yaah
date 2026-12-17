/**
 * Read the selectable answers out of an elicitation JSON schema. The agent
 * sends `{ properties: { answer: { enum: [...] } } }`; anything else means a
 * free-text answer.
 */
export function elicitationOptions(schema: unknown): string[] {
  if (typeof schema !== "object" || schema === null) return [];
  const props = (schema as { properties?: unknown }).properties;
  if (typeof props !== "object" || props === null) return [];
  const answer = (props as { answer?: unknown }).answer;
  if (typeof answer !== "object" || answer === null) return [];
  const values = (answer as { enum?: unknown }).enum;
  if (!Array.isArray(values)) return [];
  return values.filter((value): value is string => typeof value === "string");
}
