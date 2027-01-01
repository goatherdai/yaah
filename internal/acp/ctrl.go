package acp

import (
	"context"
	"strconv"
	"strings"

	"github.com/goatherdai/yaah/internal/control"
	"github.com/goatherdai/yaah/internal/todo"
)

// forwardCtrl translates control-channel messages into session/update
// notifications. It serves two lifetimes:
//
//   - per prompt turn: the ctrl channel drains concurrently while the
//     run is active (todo writes use blocking sends), then a close of
//     the flush channel delivers one final deterministic batch of
//     queued messages before the session/prompt response. ctrlDone is
//     closed when goroutine work is fully finished — either after the
//     post-run flush batch was delivered, or on cancellation — so the
//     run goroutine can join before answering the prompt.
//
//   - per session (idle): installed in buildSession, no flush signal,
//     exits when teardown cancels its context or the session's Done
//     sentinel arrives.
//
// st carries the session state the translator needs (session id, the
// compaction-id counter, and the open manual-compaction card).
//
// Continue and question policies are governed by the Server's
// AutoContinue and AutoAnswerQuestions fields. The question tool is
// routed through the QuestionTool handler override installed in
// session_lifecycle.go, so there is deliberately no control.Question path
// here.
func (s *Server) forwardCtrl(
	ctx context.Context,
	ch <-chan control.Msg,
	st *sessionState,
	send updateSender,
	flush <-chan struct{},
	ctrlDone chan<- struct{},
) {
	defer close(ctrlDone)
	for {
		select {
		case msg, ok := <-ch:
			if !ok {
				return
			}
			if !forwardOne(msg, st, send, s, ch) {
				return
			}
		case <-flush:
			// RunPrompt has returned: no more producers. Drain whatever
			// is already queued (ignoring ctx so the prompt response is
			// the very last message the client sees) and finish.
			for {
				select {
				case msg, ok := <-ch:
					if !ok {
						return
					}
					if !forwardOne(msg, st, send, s, ch) {
						return
					}
				default:
					return
				}
			}
		case <-ctx.Done():
			return
		}
	}
}

// forwardOne translates a single control message, reporting idle-exit
// conditions as false. The channel is passed to drain the Done
// sentinel's remaining queue in place.
func forwardOne(msg control.Msg, st *sessionState, send updateSender, s *Server, ch <-chan control.Msg) bool {
	switch m := msg.(type) {
	case *control.Status:
		// While a manual-compaction card is open, the note (a no-op or
		// skipped pass) is the card's honest outcome if no summary
		// follows; remember it for the card close.
		s.recordManualCompactionNote(st, m.Text)
		send(st.id, ChunkUpdate{
			SessionUpdate: UpdateAgentMessageChunk,
			Content:       textContent(m.Text),
		})
	case *control.Error:
		if s.logf != nil && m.Err != nil {
			s.logf("control error: %v", m.Err)
		}
		send(st.id, ChunkUpdate{
			SessionUpdate: UpdateAgentMessageChunk,
			Content:       textContent(text("error: %v", m.Err)),
		})
	case *control.Fallback:
		send(st.id, ChunkUpdate{
			SessionUpdate: UpdateAgentMessageChunk,
			Content:       textContent(text("fallback to %s/%s", m.Provider, m.Model)),
		})
	case *control.ContextInfo:
		if m.Window > 0 {
			used := m.LastPromptTokensInclusive
			if used == 0 {
				used = m.Tokens
			}
			// Remember the occupancy so a UsageInfo translation below
			// can restate honest used/size values.
			s.mu.Lock()
			st.lastUsed, st.lastSize = used, m.Window
			s.mu.Unlock()
			send(st.id, UsageUpdate{
				SessionUpdate: UpdateUsageUpdate,
				Used:          used,
				Size:          m.Window,
			})
		}
	case *control.UsageInfo:
		// The session-cumulative agent/sub-agent token split (ACP-17):
		// the split rides usage_update._meta; used/size restate the
		// last occupancy the ContextInfo path recorded, because the
		// spec-required fields mean context occupancy, not spend. An
		// entirely zero split carries nothing new and is skipped.
		meta := usageSplitMeta(m.Agent, m.Sub)
		if meta == nil {
			return true
		}
		s.mu.Lock()
		used, size := st.lastUsed, st.lastSize
		s.mu.Unlock()
		send(st.id, UsageUpdate{
			SessionUpdate: UpdateUsageUpdate,
			Used:          used,
			Size:          size,
			Meta:          meta,
		})
	case *control.CompactionActivity:
		// The manual (:compact) busy signal (ACP-10): with the
		// compaction capability the pair opens and closes one
		// ID-addressed card; without it, the start raises the plain
		// notice and the finish is silent (the outcome follows as an
		// ordinary message from the summary translation below).
		if m.Active {
			s.openManualCompaction(st, send)
		} else {
			s.closeManualCompaction(st, send)
		}
	case *control.CompactionSummary:
		s.forwardManualSummary(st, send, m)
	case *control.Todos:
		// A client advertising the plan capability gets the ID-addressed
		// plan_update/plan_removed pair (unstable); every other client
		// keeps the v1 `plan` full-replace, which never announces a
		// cleared list.
		if capsSupportsPlanUpdates(s.clientCaps) {
			if len(m.Items) > 0 {
				send(st.id, PlanItemsUpdate{
					SessionUpdate: UpdatePlanUpdate,
					Plan: PlanItemsBag{
						Type:    "items",
						PlanID:  todoPlanID,
						Entries: planEntries(m.Items),
					},
				})
			} else {
				send(st.id, PlanRemovedUpdate{
					SessionUpdate: UpdatePlanRemoved,
					PlanID:        todoPlanID,
				})
			}
			break
		}
		if len(m.Items) > 0 {
			send(st.id, PlanUpdate{
				SessionUpdate: UpdatePlan,
				Entries:       planEntries(m.Items),
			})
		}
	case *control.Continue:
		// Max-iteration ask (ACP-19): a client that advertises
		// elicitation gets the native continue dialog, answered
		// asynchronously; every other client keeps the documented
		// fallback — the notice (or notice chunk) plus AutoContinue.
		if s.elicitContinue(st, m) {
			return true
		}
		if capsSupportsNotices(s.clientCaps) {
			send(st.id, NoticeUpdate{
				SessionUpdate: UpdateNotice,
				Severity:      NoticeWarning,
				Title:         text("Max iterations (%d) reached", m.MaxIter),
				Description:   "Continuing automatically.",
			})
		} else {
			send(st.id, ChunkUpdate{
				SessionUpdate: UpdateAgentMessageChunk,
				Content:       textContent(text("Max iterations (%d) reached — continuing.", m.MaxIter)),
			})
		}
		if s.AutoContinue && m.AnswerCh != nil {
			select {
			case m.AnswerCh <- true:
			default:
			}
		}
	case *control.WorkflowProgress:
		// One live node/run transition (ACP-18): the yaah extension
		// notification, not a session/update variant — the v1 update
		// union is a closed set and an unknown sessionUpdate tag can
		// fail a strict client's whole-notification parse (see
		// workflow_notify.go).
		s.notifyWorkflowProgress(st.id, m)
	case *control.WorkflowRunReport:
		// A completed run's report is worth reading in place (the TUI
		// renders it as a durable transcript entry): the verdict line,
		// then the markdown body.
		status := "ok"
		if !m.OK {
			status = "failed"
		}
		body := text("workflow %s: %s", m.Path, status)
		if m.Report != "" {
			body += "\n\n" + m.Report
		}
		send(st.id, ChunkUpdate{
			SessionUpdate: UpdateAgentMessageChunk,
			Content:       textContent(body),
		})
	case *control.WorkflowList:
		// The discovered-spec listing as one readable chunk, the same
		// "name  path" rows the TUI renders.
		send(st.id, ChunkUpdate{
			SessionUpdate: UpdateAgentMessageChunk,
			Content:       textContent(workflowListText(m.Specs)),
		})
	case *control.Done:
		// Session closing. The queue is producerless past this point;
		// drain it and stop.
		for {
			select {
			case _, ok := <-ch:
				if !ok {
					return false
				}
			default:
				return false
			}
		}
	}
	return true
}

// openManualCompaction raises the manual-compaction indicator. With the
// session.compaction capability the card is an in_progress
// compaction_update with a fresh session-scoped id (the same cmp-<n>
// namespace the automatic path uses); without it, the plain notice
// chunk — the spec's fallback rule, the same wording the automatic
// path streams.
func (s *Server) openManualCompaction(st *sessionState, send updateSender) {
	s.mu.Lock()
	caps := s.clientCaps
	id := ""
	if capsSupportsCompaction(caps) {
		id = "cmp-" + strconv.FormatInt(st.compactionSeq.Add(1), 10)
		st.manualCompact = &manualCompaction{id: id}
	}
	s.mu.Unlock()
	if id == "" {
		// No compaction card: a notices-capable client gets the busy
		// marker as a live notice; the fallback chunk stays for
		// everyone else.
		if capsSupportsNotices(s.clientCaps) {
			send(st.id, NoticeUpdate{
				SessionUpdate: UpdateNotice,
				Severity:      NoticeInfo,
				Title:         control.CompactingNotice,
			})
			return
		}
		send(st.id, ChunkUpdate{
			SessionUpdate: UpdateAgentMessageChunk,
			Content:       textContent("[" + control.CompactingNotice + "]"),
		})
		return
	}
	send(st.id, CompactionUpdate{
		SessionUpdate: UpdateCompaction,
		CompactionID:  id,
		Status:        CompactionInProgress,
		Summary:       []ContentBlock{textContent(control.CompactingNotice)},
	})
}

// closeManualCompaction closes the open card with an honest outcome:
// completed, with the pass's method in _meta, and — when no summary
// chunk was streamed — the outcome note as the card's content (the
// no-op and skipped paths report by plain status; the note IS what
// happened). Without the capability there is no card and nothing to
// close.
func (s *Server) closeManualCompaction(st *sessionState, send updateSender) {
	s.mu.Lock()
	card := st.manualCompact
	st.manualCompact = nil
	s.mu.Unlock()
	if card == nil {
		return
	}
	meta := map[string]any{}
	if card.method != "" {
		meta["method"] = card.method
	}
	update := CompactionUpdate{
		SessionUpdate: UpdateCompaction,
		CompactionID:  card.id,
		Status:        CompactionCompleted,
		Meta:          meta,
	}
	if !card.summarized {
		// The pass produced no summary chunk: the card's content is
		// still the busy notice, so patch it with the honest outcome.
		note := card.lastNote
		if note == "" {
			note = control.NoSummaryText
		}
		update.Summary = []ContentBlock{textContent(note)}
	}
	send(st.id, update)
}

// forwardManualSummary streams the manual pass's outcome. With the
// capability and an open card, the header plus the summary ride a
// compaction_summary_chunk appended to the card (the content block IS
// the summary per spec); a pass that produced no summary carries the
// shared no-summary note. Without the capability (or no open card)
// the same body is one plain message chunk.
func (s *Server) forwardManualSummary(st *sessionState, send updateSender, m *control.CompactionSummary) {
	body := m.Header() + "\n\n"
	if m.Summary != "" {
		body += m.Summary
	} else {
		body += control.NoSummaryText
	}
	s.mu.Lock()
	card := st.manualCompact
	if card != nil {
		card.summary = m.Summary
		card.method = m.Method
		card.summarized = true
	}
	s.mu.Unlock()
	if card == nil {
		send(st.id, ChunkUpdate{
			SessionUpdate: UpdateAgentMessageChunk,
			Content:       textContent(body),
		})
		return
	}
	send(st.id, CompactionSummaryChunk{
		SessionUpdate: UpdateCompactionSummaryChunk,
		CompactionID:  card.id,
		Content:       textContent(body),
	})
}

// recordManualCompactionNote remembers the last status text seen while
// a manual-compaction card is open: the no-op and skipped passes report
// by plain status, and that note is the card's closing content when no
// summary follows.
func (s *Server) recordManualCompactionNote(st *sessionState, note string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if st.manualCompact != nil {
		st.manualCompact.lastNote = note
	}
}

// workflowListText renders the discovered workflow specs as the
// readable listing every surface shows: one "name  path" row per spec,
// the TUI's dim-row shape. Shared by the ctrl translation and the
// /workflow list command so the wording cannot drift.
func workflowListText(specs []control.WorkflowListEntry) string {
	if len(specs) == 0 {
		return "no workflow specs found"
	}
	var b strings.Builder
	for i, spec := range specs {
		if i > 0 {
			b.WriteString("\n")
		}
		b.WriteString(spec.Name)
		b.WriteString("  ")
		b.WriteString(spec.Path)
	}
	return b.String()
}

// planEntries maps todo items onto ACP plan entries. todo statuses
// outside the ACP set (cancelled) clamp to pending so the entry stays
// visible; priority passthrough matches the ACP enum exactly.
func planEntries(items []todo.Item) []PlanEntry {
	entries := make([]PlanEntry, 0, len(items))
	for _, it := range items {
		status := it.Status
		switch status {
		case PlanPending, PlanInProgress, PlanCompleted:
		default:
			status = PlanPending
		}
		entries = append(entries, PlanEntry{
			Content:  it.Content,
			Priority: it.Priority,
			Status:   status,
		})
	}
	return entries
}
