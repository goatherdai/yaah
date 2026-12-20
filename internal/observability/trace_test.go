package observability

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

// parseTraceParentCases pins the W3C traceparent parser: a well-formed
// header yields the remote span context it names, and every malformed
// shape is refused (no link is made from a value that did not parse).
func TestParseTraceParent(t *testing.T) {
	valid := "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"
	sc, ok := ParseTraceParent(valid)
	require.True(t, ok, "well-formed traceparent must parse")
	require.Equal(t, "4bf92f3577b34da6a3ce929d0e0e4736", sc.TraceID().String())
	require.Equal(t, "00f067aa0ba902b7", sc.SpanID().String())
	require.True(t, sc.IsRemote(), "the linked span context is the client's, i.e. remote")
	require.True(t, sc.IsSampled(), "flags 01 mark the client span sampled")

	cases := []struct {
		name string
		in   string
	}{
		{"empty", ""},
		{"wrong part count", "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7"},
		{"short trace id", "00-4bf92f-00f067aa0ba902b7-01"},
		{"short span id", "00-4bf92f3577b34da6a3ce929d0e0e4736-00f0-01"},
		{"non-hex trace id", "00-zzf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"},
		{"non-hex span id", "00-4bf92f3577b34da6a3ce929d0e0e4736-zzf067aa0ba902b7-01"},
		{"version too long", "0000-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sc, ok := ParseTraceParent(tc.in)
			require.False(t, ok, "malformed traceparent must be refused")
			require.False(t, sc.IsValid(), "refused traceparent must yield no valid span context")
		})
	}
}

// TestStartPrompt_LinksClientTrace pins the _meta.traceparent behavior: a
// prompt root span started from a context carrying the client's
// traceparent LINKS to the client's span (a link, not a parent — the
// traces correlate, they do not nest), and a context without one starts
// the root span unlinked.
func TestStartPrompt_LinksClientTrace(t *testing.T) {
	rec := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec))
	old := otel.GetTracerProvider()
	otel.SetTracerProvider(tp)
	defer func() {
		otel.SetTracerProvider(old)
		_ = tp.Shutdown(context.Background())
	}()

	clientTP := "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"
	ctx := WithClientTraceParent(context.Background(), clientTP)
	_, span := StartPrompt(ctx, "sess-1", "turn-1", "hello")
	span.End()

	spans := rec.Ended()
	require.Len(t, spans, 1)
	require.Len(t, spans[0].Links(), 1, "root span must link the client's trace")
	link := spans[0].Links()[0]
	require.Equal(t, "4bf92f3577b34da6a3ce929d0e0e4736", link.SpanContext.TraceID().String())
	require.Equal(t, "00f067aa0ba902b7", link.SpanContext.SpanID().String())
	require.NotEqual(t, spans[0].SpanContext().TraceID(), link.SpanContext.TraceID(),
		"the client's trace must not become the parent trace")

	// A malformed traceparent degrades to an unlinked root span, never
	// an error — the prompt still runs.
	rec.Reset()
	_, span = StartPrompt(WithClientTraceParent(context.Background(), "not-a-traceparent"), "sess-1", "turn-2", "hello")
	span.End()
	spans = rec.Ended()
	require.Len(t, spans, 1)
	require.Empty(t, spans[0].Links())

	// No traceparent at all: no link, same span shape.
	rec.Reset()
	_, span = StartPrompt(context.Background(), "sess-1", "turn-3", "hello")
	span.End()
	spans = rec.Ended()
	require.Len(t, spans, 1)
	require.Empty(t, spans[0].Links())

	// The ctx round-trip carries the raw value.
	require.Equal(t, clientTP, ClientTraceParentFrom(WithClientTraceParent(context.Background(), clientTP)))
	require.Equal(t, "", ClientTraceParentFrom(context.Background()))
	require.Equal(t, "", ClientTraceParentFrom(WithClientTraceParent(context.Background(), "")))
}
