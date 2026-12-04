package dispatch

// retained_transcript.go is the READ half of the durable attempt transcript
// (yaah-szyp). The runtime can write one (ScopeManager.PersistAttemptTranscript)
// but exposes no reader for an ordinary attempt, so the conversation is read
// back through the same trace store the recovery path already uses: the fact is
// a `goatherd.attempt.transcript.v1` record whose payload carries either the
// base64 bytes inline or a named blob (blob_kind + blob_key), and both forms are
// verified against the sha256 digest the payload records.
//
// Nothing here reaches around the store: a transcript id that is not that schema
// is refused, and an unreadable or digest-mismatched transcript is an error. A
// sidecar store is deliberately NOT an option — the durable fact is the artifact.

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"

	kerneltrace "github.com/goatherdai/goatherd-kernel"
	goatherd "github.com/goatherdai/goatherd-runtime"

	"github.com/goatherdai/yaah/internal/types"
)

// TranscriptSource reads a durable attempt transcript back by fact id. It is an
// interface so a host can supply the reader it already holds (the composition
// root has the kernel store) without the dispatch lane opening a second store.
type TranscriptSource interface {
	LoadAttemptTranscript(ctx context.Context, transcriptID string) ([]byte, error)
}

// traceTranscriptSource reads attempt transcripts out of the kernel trace store.
type traceTranscriptSource struct {
	store *kerneltrace.SQLiteTraceStore
}

// NewTraceTranscriptSource returns the transcript reader over store. A nil store
// returns a nil source: a session with tracing off then refuses continue_from
// with its own message instead of panicking or inventing a store.
func NewTraceTranscriptSource(store *kerneltrace.SQLiteTraceStore) TranscriptSource {
	if store == nil {
		return nil
	}
	return traceTranscriptSource{store: store}
}

// LoadAttemptTranscript reads and verifies one attempt transcript.
func (s traceTranscriptSource) LoadAttemptTranscript(ctx context.Context, transcriptID string) ([]byte, error) {
	if transcriptID == "" {
		return nil, fmt.Errorf("an empty transcript id names no attempt")
	}
	rec, err := s.store.ReadFact(ctx, kerneltrace.TrustedReadContext, transcriptID)
	if err != nil {
		return nil, fmt.Errorf("read transcript %s: %w", transcriptID, err)
	}
	fact, ok := rec.(kerneltrace.Record)
	if !ok || fact.View == nil || fact.Envelope.SchemaRef != goatherd.SchemaAttemptTranscript {
		return nil, fmt.Errorf("%s is not a durable attempt transcript", transcriptID)
	}
	data, ok := decodeTranscriptPayload(ctx, s.store, fact.View.TraceOwnerID, fact.Body.Payload)
	if !ok {
		return nil, fmt.Errorf("transcript %s is corrupt or digest-mismatched", transcriptID)
	}
	return data, nil
}

// decodeTranscriptPayload decodes a transcript fact's bytes: the named blob when
// the fact recorded one, else the inline base64 value (an empty transcript is a
// value, not a missing field — base64 of zero bytes is the empty string and
// still has a valid digest). The digest check is what makes a truncated or
// edited store row fail instead of reseeding a mangled conversation.
func decodeTranscriptPayload(ctx context.Context, store *kerneltrace.SQLiteTraceStore, ownerID string, payload map[string]any) ([]byte, bool) {
	want, _ := payload["digest"].(string)
	if want == "" {
		return nil, false
	}
	var data []byte
	if key, _ := payload["blob_key"].(string); key != "" {
		kind, _ := payload["blob_kind"].(string)
		got, _, err := kerneltrace.GetBlob(ctx, store, ownerID, kind, key)
		if err != nil {
			return nil, false
		}
		data = got
	} else if encoded, present := payload["transcript"].(string); present {
		decoded, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil {
			return nil, false
		}
		data = decoded
	} else {
		return nil, false
	}
	sum := sha256.Sum256(data)
	if "sha256:"+fmt.Sprintf("%x", sum[:]) != want {
		return nil, false
	}
	return data, true
}

// loadContinueMessages resolves a continue_from id into the conversation to
// reseed. Every failure is refused with the id named: an unknown id, a
// transcript of another schema, a corrupt one, and a session with no trace store
// are four different answers and the caller can act on all four.
func loadContinueMessages(ctx context.Context, rt RetainedRuntime, transcriptID string) ([]types.Message, error) {
	if rt.Transcripts == nil {
		return nil, fmt.Errorf("continue_from %q needs the session's trace store to read a durable transcript back, and this session has none (tracing is off)", transcriptID)
	}
	data, err := rt.Transcripts.LoadAttemptTranscript(ctx, transcriptID)
	if err != nil {
		return nil, fmt.Errorf("continue_from %q: %w", transcriptID, err)
	}
	var messages []types.Message
	if err := json.Unmarshal(data, &messages); err != nil {
		return nil, fmt.Errorf("continue_from %q: decode transcript: %w", transcriptID, err)
	}
	if len(messages) == 0 {
		return nil, fmt.Errorf("continue_from %q: the retained transcript holds no messages", transcriptID)
	}
	return messages, nil
}
