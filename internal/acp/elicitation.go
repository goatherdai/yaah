package acp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/goatherdai/yaah/internal/control"
	"github.com/goatherdai/yaah/internal/toolcontract"
)

// elicitationFormSchema builds the JSON Schema a question entry
// becomes. The top level is an object schema (required by form
// renderers); the single `answer` property is a string enum of the
// option labels, or a string array of the same enum for a
// multiple-answer question. The question text and option descriptions
// travel in the property description so the form is self-describing
// without bespoke rendering.
func elicitationFormSchema(question string, multiple bool, opts []toolcontract.QuestionOption) json.RawMessage {
	var desc strings.Builder
	desc.WriteString(question)
	desc.WriteString("\n\n")
	for i, o := range opts {
		if i > 0 {
			desc.WriteString("\n")
		}
		desc.WriteString(o.Label)
		if o.Description != "" {
			desc.WriteString(" — " + o.Description)
		}
	}
	item := map[string]any{"type": "string"}
	labels := make([]string, 0, len(opts))
	for _, o := range opts {
		labels = append(labels, o.Label)
	}
	if len(labels) > 0 {
		item["enum"] = labels
		item["enumNames"] = labels
	}
	var prop any = item
	if multiple {
		prop = map[string]any{
			"type":        "array",
			"items":       item,
			"description": desc.String(),
		}
	} else {
		item["description"] = desc.String()
	}
	schema := map[string]any{
		"type":       "object",
		"properties": map[string]any{"answer": prop},
		"required":   []string{"answer"},
	}
	raw, err := json.Marshal(schema)
	if err != nil {
		return nil
	}
	return raw
}

// elicitAnswer routes one question through elicitation/create and
// returns the chosen option label. asked reports whether the
// elicitation path was even available (no connection, or the client
// did not advertise elicitation.form, keep it false) so the caller's
// legacy fallback — status prose plus AutoAnswerQuestions — applies
// exactly as before. On a decline/cancel/timeout or an unparseable
// answer the elicitation WAS asked but yielded nothing: accepted is
// false and the caller must answer empty rather than auto-answer (a
// user who declined must not be overridden by a default).
func (s *Server) elicitAnswer(
	ctx context.Context,
	st *sessionState,
	entry toolcontract.QuestionEntry,
) (answer string, asked, accepted bool) {
	s.mu.Lock()
	c := s.conn
	caps := s.clientCaps
	runCtx := st.prunCtx
	s.mu.Unlock()
	// Prefer the context of the call that asked: it carries the run's own
	// cancellation, so an abandoned turn ends the elicitation instead of sitting
	// out the full timeout.
	if ctx != nil {
		runCtx = ctx
	}
	if c == nil || !capsAdvertiseElicitation(caps) {
		return "", false, false
	}

	schema := elicitationFormSchema(entry.Question, entry.Multiple, entry.Options)
	if len(schema) == 0 {
		return "", false, false
	}
	message := fmt.Sprintf("%s: %s", entry.Header, entry.Question)

	timeout := s.answerTimeout()
	resp, outcome, err := s.requestClient(runCtx, c, "elicitation/create", ElicitationParams{
		Message:         message,
		Mode:            ElicitationModeForm,
		SessionID:       st.id,
		RequestedSchema: schema,
	}, clientRequestOptions{Timeout: timeout})
	if err != nil {
		return "", true, false
	}
	switch outcome {
	case clientTimedOut:
		s.logf("elicitation for session %s timed out", st.id)
		return "", true, false
	case clientTurnEnded:
		s.logf("elicitation for session %s abandoned: turn ended", st.id)
		return "", true, false
	}
	if resp.err != nil {
		s.logf("elicitation error: %v", resp.err)
		return "", true, false
	}
	var out ElicitationResult
	if err := json.Unmarshal(resp.result, &out); err != nil {
		s.logf("unparseable elicitation response: %v", err)
		return "", true, false
	}
	if out.Action != ElicitationAccept {
		s.logf("elicitation %s: %s", st.id, orEmpty(out.Action, "no action"))
		return "", true, false
	}
	labels := chosenLabels(out.Content, entry.Multiple)
	if len(labels) == 0 {
		return "", true, false
	}
	return strings.Join(labels, ", "), true, true
}

// chosenLabels maps the elicitation content back onto the answer
// value(s). The schema declares a single-string or string-array
// answer, but a client may echo back something less tidy (null
// content, one option chosen as a plain string): the tolerant shapes
// are matched, and unknown strings pass through verbatim so the agent
// still sees the user's intent.
func chosenLabels(content json.RawMessage, multiple bool) []string {
	if len(content) == 0 || string(content) == "null" {
		return nil
	}
	var fields struct {
		Answer json.RawMessage `json:"answer"`
	}
	if err := json.Unmarshal(content, &fields); err != nil {
		return nil
	}
	var labels []string
	if multiple {
		var arr []string
		if err := json.Unmarshal(fields.Answer, &arr); err != nil {
			// Maybe one option was chosen as a plain string.
			var one string
			if err2 := json.Unmarshal(fields.Answer, &one); err2 == nil {
				arr = []string{one}
			}
		}
		for _, a := range arr {
			if a == "" {
				continue
			}
			labels = append(labels, a)
		}
		return labels
	}
	var one string
	if err := json.Unmarshal(fields.Answer, &one); err != nil {
		return nil
	}
	if one != "" {
		labels = append(labels, one)
	}
	return labels
}

func capsAdvertiseElicitation(caps *ClientCaps) bool {
	return caps != nil && caps.Elicitation != nil && bool(caps.Elicitation.Form)
}

// The max-iteration continue dialog's options (ACP-19): the same two
// choices the TUI modal offers, routed through the shared form schema.
const (
	continueOption = "Continue"
	stopOption     = "Stop"
)

// elicitContinue routes the max-iteration continue ask (control.Continue,
// ACP-19) through elicitation/create when the client advertises
// elicitation.form. asked reports whether the request went out; the
// decision is delivered to m.AnswerCh from a goroutine so the ctrl
// forwarder never blocks on the client. When asked is false the caller
// applies the documented fallback: the notice chunk plus AutoContinue.
//
// The dialog mirrors the TUI modal's wording. Every outcome that is not an
// explicit Continue answers stop — decline, cancel, timeout, and an
// unparseable result — because continuing spends another round of budget on
// a run nobody confirmed (yaah-3p8y). m.Done closes when the asker stops
// waiting; it cancels the pending request so the dialog cannot park the
// connection's answer window past the ask.
func (s *Server) elicitContinue(st *sessionState, m *control.Continue) bool {
	s.mu.Lock()
	c := s.conn
	caps := s.clientCaps
	runCtx := st.prunCtx
	s.mu.Unlock()
	if c == nil || !capsAdvertiseElicitation(caps) || m.AnswerCh == nil {
		return false
	}
	if runCtx == nil {
		runCtx = context.Background()
	}
	question := fmt.Sprintf("The agent reached the iteration limit (%d). Continue?", m.MaxIter)
	schema := elicitationFormSchema(question, false, []toolcontract.QuestionOption{
		{Label: continueOption, Description: "run another round of turns"},
		{Label: stopOption, Description: "end the turn here"},
	})

	askCtx, cancel := context.WithCancel(runCtx)
	go func() {
		defer cancel()
		// The asker stops waiting on Done (its own timeout, or the turn
		// ending): abandon the client request with it.
		if m.Done != nil {
			go func() {
				select {
				case <-m.Done:
					cancel()
				case <-askCtx.Done():
				}
			}()
		}
		cont := false
		resp, outcome, err := s.requestClient(askCtx, c, "elicitation/create", ElicitationParams{
			Message:         question,
			Mode:            ElicitationModeForm,
			SessionID:       st.id,
			RequestedSchema: schema,
		}, clientRequestOptions{Timeout: s.answerTimeout()})
		if err == nil && outcome == clientAnswered && resp.err == nil {
			var out ElicitationResult
			if json.Unmarshal(resp.result, &out) == nil && out.Action == ElicitationAccept {
				labels := chosenLabels(out.Content, false)
				cont = len(labels) == 1 && labels[0] == continueOption
			}
		}
		if !cont {
			s.logf("continue elicitation for session %s: not continuing", st.id)
		}
		// Non-blocking: AskContinue buffers cap 1 and stops reading once
		// Done closes, so a late decision must not block.
		select {
		case m.AnswerCh <- cont:
		default:
		}
	}()
	return true
}

func orEmpty(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}
