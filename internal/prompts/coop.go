package prompts

// CoopPeerNote is the per-dispatch relay block: the worker's own address on the
// coop arm's relay, and the two calls that reach it (yaah-cny5).
//
// It is appended immediately after the environment header because it is the
// same kind of fact — who and where this dispatch is — and both are the
// prompt's volatile tail, after the cacheable block. An empty address returns
// "" so a run with no relay renders no block at all: a worker must never be
// told it can coordinate when no relay is wired.
func CoopPeerNote(address string) string {
	if address == "" {
		return ""
	}
	return "## Relay\n\nYou are worker `" + address + "` on this run's relay. `relay peers` lists the other workers, `relay send` posts a note to one of them, and `relay inbox` returns the notes waiting for you. Nothing is pushed to you and nothing interrupts you: a peer's note arrives only when you call `inbox`."
}
