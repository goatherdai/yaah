// The reasoning-effort axis: how much thinking a request buys from a
// reasoning-capable model. One vocabulary ("", low, medium, high) maps onto
// the provider-side knob (reasoning_effort on the OpenAI-compatible wire);
// empty omits the field and the provider picks. Like the other session
// axes it is a mid-session switch, effective at the next loop build.
package engine

import "fmt"

// ReasoningEffort reports the session's reasoning-effort selection: ""
// means the provider default (the field stays off the wire). Guarded by mu.
func (s *AgentSession) ReasoningEffort() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.reasoningEffort
}

// SetReasoningEffort switches the session's reasoning-effort axis
// mid-session (the ACP reasoning config option). Effective at the NEXT
// loop build; an in-flight run keeps the effort it started with. An
// invalid value is rejected, not clamped: callers validate against the
// advertised options first.
func (s *AgentSession) SetReasoningEffort(effort string) error {
	switch effort {
	case "", "low", "medium", "high":
	default:
		return fmt.Errorf("invalid reasoning effort %q (must be low, medium, or high)", effort)
	}
	s.mu.Lock()
	s.reasoningEffort = effort
	s.mu.Unlock()
	return nil
}
