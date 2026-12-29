package control

import (
	"context"
	"fmt"
	"time"

	"github.com/goatherdai/yaah/internal/toolcontract"
)

// NewQuestion maps one question-tool entry onto the control-plane message a
// surface renders, wiring the channel the answer is returned on and the
// signal that the asker has stopped waiting (yaah-i8a8).
func NewQuestion(e toolcontract.QuestionEntry, ch chan<- string, done <-chan struct{}) *Question {
	opts := make([]Option, len(e.Options))
	for i, o := range e.Options {
		opts[i] = Option{Label: o.Label, Description: o.Description}
	}
	return &Question{
		Header:   e.Header,
		Question: e.Question,
		Options:  opts,
		Multiple: e.Multiple,
		AnswerCh: ch,
		Done:     done,
	}
}

// FormatAnswer renders one answered entry for the tool result.
func FormatAnswer(header, answer string) string {
	return fmt.Sprintf("%s: %s", header, answer)
}

// UnansweredNote marks a fallback answer as a default, not a user decision:
// the model must be able to tell "the user chose A" from "nobody answered
// and we guessed A" (yaah-i8a8).
const UnansweredNote = " — no user answer; defaulted to first option"

// NoOptionsNote marks a fallback for an entry that offered no options.
const NoOptionsNote = " — no user answer; no options offered"

// NoAnswerNote marks a fallback that supplied no answer at all (auto-answer
// disabled on a headless surface). Unlike UnansweredNote nothing was
// defaulted — the answer is empty and the model is told nobody chose.
const NoAnswerNote = " — no user answer"

// FirstOptionAnswer is the fallback for an entry that could not be put to the
// user: the first declared option, or an empty answer when the entry offers
// none. Answering beats blocking the turn on a surface that is gone. The
// answer is marked as a default so the model can pause and re-confirm
// instead of acting on a guess as if it were a decision (yaah-i8a8).
func FirstOptionAnswer(e toolcontract.QuestionEntry) string {
	if len(e.Options) > 0 {
		return FormatAnswer(e.Header, e.Options[0].Label) + UnansweredNote
	}
	return FormatAnswer(e.Header, "") + NoOptionsNote
}

// AskFunc answers one question-tool entry. answered is false when the surface
// could not put the entry to the user at all, which is when the caller's
// fallback supplies the answer instead.
type AskFunc func(e toolcontract.QuestionEntry) (answer string, answered bool)

// AskEach drives one question-tool call for any surface: every entry goes to
// askEntry, a decision is rendered with FormatAnswer, and an entry that could
// not be presented gets fallback's answer. It always returns one answer per
// entry, so a shorter result can only come from a caller whose input ended.
func AskEach(
	entries []toolcontract.QuestionEntry,
	askEntry AskFunc,
	fallback func(toolcontract.QuestionEntry) string,
) []string {
	answers := make([]string, 0, len(entries))
	for _, e := range entries {
		answer, answered := askEntry(e)
		if !answered {
			answers = append(answers, fallback(e))
			continue
		}
		answers = append(answers, FormatAnswer(e.Header, answer))
	}
	return answers
}

// AskQuestions is the shared question-tool handler for the control-plane
// surfaces (TUI, web): each entry is sent to the surface and the answer is
// waited for under the shared timeout policy. An entry the surface cannot
// present, one the user does not answer in time, and one whose run is abandoned
// mid-ask fall back to the first option instead of blocking the turn.
func AskQuestions(ctx context.Context, s Surface, entries []toolcontract.QuestionEntry) []string {
	return AskEach(entries, func(e toolcontract.QuestionEntry) (string, bool) {
		return askSurface(ctx, s, e)
	}, FirstOptionAnswer)
}

// askSurface offers one entry to the surface and waits for its answer.
func askSurface(ctx context.Context, s Surface, e toolcontract.QuestionEntry) (string, bool) {
	return askSurfaceWithin(ctx, s, e, AnswerTimeout)
}

// askSurfaceWithin is askSurface with an explicit decision timeout, so a
// test can exercise the timeout branch without waiting minutes for it.
// Done is closed on every exit path — answered, timed out, cancelled, or
// undeliverable — so the surface can dismiss the prompt it was shown
// (yaah-i8a8).
func askSurfaceWithin(ctx context.Context, s Surface, e toolcontract.QuestionEntry, timeout time.Duration) (string, bool) {
	ch := make(chan string, 1)
	done := make(chan struct{})
	gone, ok := s.Send(NewQuestion(e, ch, done))
	if !ok {
		close(done)
		return "", false
	}
	answer, answered := awaitAnswer(ctx, ch, gone, timeout)
	close(done)
	return answer, answered
}
