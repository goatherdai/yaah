// Normalize what the user typed in the Browser panel URL bar.
// Accepts http(s) URLs, bare hosts (prefixed with https://), localhost with a
// port (prefixed with http://), and otherwise falls back to a web search.
export function normalizeBrowserUrl(input: string): string | null {
  const trimmed = input.trim();
  if (!trimmed) return null;
  let candidate = trimmed;
  const localHost = /^(localhost|127\.0\.0\.1)(:\d+)?(\/|$)/.test(candidate);
  if (localHost) {
    candidate = `http://${candidate}`;
  } else if (!/^[a-zA-Z][a-zA-Z0-9+.-]*:/.test(candidate)) {
    candidate =
      !/\s/.test(candidate) && candidate.includes(".")
        ? `https://${candidate}`
        : `https://duckduckgo.com/?q=${encodeURIComponent(candidate)}`;
  }
  try {
    const url = new URL(candidate);
    if (url.protocol !== "http:" && url.protocol !== "https:") return null;
    return url.toString();
  } catch {
    return null;
  }
}
