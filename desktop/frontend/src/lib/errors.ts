// The Wails bridge rejects failed calls with an Error whose message carries
// the ACP JSON-RPC envelope: "session/prompt: rpc error -32602: usage: …".
// The transport details are noise in the UI; what the user needs is the
// server's own message.
const RPC_ENVELOPE = /^session\/[a-z]+: rpc error -?\d+: /;

export function errorText(e: unknown): string {
  const raw = e instanceof Error ? e.message : String(e);
  return raw.replace(RPC_ENVELOPE, "");
}
