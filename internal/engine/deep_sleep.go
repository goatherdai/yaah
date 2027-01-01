// deep_sleep.go holds the light/deep sleep policy gate the composition
// root's consolidation nudge asks whether to fork the consolidator. The
// dispatch itself stays in the composition root (it needs the session's
// tool registry to reach the sub-agent runner); only the policy lives here.

package engine

import "sync/atomic"

// DeepSleepGate is the light/deep sleep policy (docs/compaction-as-sleep.md
// §8 P3, direction 5): the expensive consolidator fork runs only on every
// deepEvery-th nudge; the nudges in between take the cheap "light sleep" path
// and skip the fork. Conversation pruning and compaction already reclaim
// cheaply elsewhere, so light sleep is simply not spending an LLM sub-agent
// when nothing new has accumulated.
//
// deepEvery <= 1 collapses to "always deep" (the historical behaviour), so an
// unset config changes nothing.
type DeepSleepGate struct {
	DeepEvery int64
	fires     atomic.Int64
}

func NewDeepSleepGate(deepEvery int) *DeepSleepGate {
	if deepEvery <= 0 {
		deepEvery = 1
	}
	return &DeepSleepGate{DeepEvery: int64(deepEvery)}
}

// Deep reports whether this nudge should run the deep-sleep fork.
func (g *DeepSleepGate) Deep() bool {
	if g.DeepEvery <= 1 {
		return true
	}
	return g.fires.Add(1)%g.DeepEvery == 1
}
