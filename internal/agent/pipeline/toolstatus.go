package pipeline

// toolstatus.go: in-band status classification, shared by the middlewares that
// have to ask "did this call actually do anything?" of a result whose failure
// is in the PAYLOAD rather than the Go error. Several tools report an outcome
// the model must act on as a nil-error result — a refused settlement
// ({"status":"conflict"}), a dispatch that timed out ({"error":"timed out"}) —
// because it is a decision, not a failed call. The evidence therefore has to be
// read out of the text.
//
// It lives in its own file because two middlewares need it: intent_loop (was
// this coordination call progress?) and evidence_guard (did this settlement
// settle?). Defined in either middleware's file, the other would depend on its
// private helpers, and the name inherited from whichever came first.

import "regexp"

// toolStatusEnvelope matches a head-anchored {"status": "..."} envelope, the
// shape a dispatch and a settlement report their outcome in.
var toolStatusEnvelope = regexp.MustCompile(`^\s*\{\s*"status"\s*:\s*"([A-Za-z _-]+)"`)

// statusRefused reports whether a result carries a refusal status: "conflict"
// is a refused apply (the overlap paths are named in the envelope), "error" is
// a settlement that failed inside its payload. Both leave the proposal — and
// the plan — where they were.
//
// The status is matched at the head rather than read by unmarshaling the whole
// result: the loop caps tool output, so a long conflict envelope can be cut
// mid-JSON and a full parse would misread the refusal as progress. The match is
// `^\s*`-anchored, so it reads from the envelope's own opening brace and needs
// no window — a cut after the status cannot hide it.
func statusRefused(result string) bool {
	match := toolStatusEnvelope.FindStringSubmatch(result)
	return len(match) == 2 && (match[1] == "conflict" || match[1] == "error")
}
