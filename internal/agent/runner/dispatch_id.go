package runner

// dispatch_id.go mints the per-dispatch identity: the clock that stamps
// dispatch IDs and the unique trace/scope owner ID built from it.

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strconv"
	"time"

	"github.com/goatherdai/yaah/internal/agent/subagent"
)

// dispatchClock returns the clock that stamps dispatch IDs: the test
// override when set, time.Now otherwise.
func dispatchClock(opts taskRunnerOpts) time.Time {
	if opts.now != nil {
		return opts.now()
	}
	return time.Now()
}

// subAgentTraceID mints the trace/scope owner ID for one dispatch. The
// kernel registers the sub-agent scope under this exact string
// ("scope:" + owner), so it must be unique per dispatch: two parallel
// delegate calls routinely start within one clock tick, which is why a
// timestamp alone is not a key — the same reason NewEntryID abandoned
// mem-<UnixNano>. The timestamp stays for ordering and readability in
// traces; 128 bits of crypto/rand make uniqueness structural.
func subAgentTraceID(role subagent.SubAgentRole, parent string, at time.Time) string {
	return fmt.Sprintf("sub-%s-%s-%d-%s", role, parent, at.UnixNano(), dispatchSuffix())
}

// dispatchSuffix returns 128 bits of crypto/rand, hex-encoded, matching
// newTurnID and NewEntryID. If the system entropy source is unavailable
// the timestamp is the fallback, accepting the collision risk that only
// a broken entropy source creates.
func dispatchSuffix() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 10)
	}
	return hex.EncodeToString(b[:])
}
