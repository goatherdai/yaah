package config

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"testing"
)

// captureWarnMessages swaps the default logger for one that records only
// Warn-and-above messages and returns the captured message text, joined by
// newlines. Tests assert on the raw messages rather than a handler's
// rendered form, so they stay independent of slog's quoting rules.
func captureWarnMessages(t *testing.T, run func()) string {
	t.Helper()
	h := &warnCaptureHandler{}
	prev := slog.Default()
	slog.SetDefault(slog.New(h))
	t.Cleanup(func() { slog.SetDefault(prev) })

	run()

	return strings.Join(h.messages, "\n")
}

// warnCaptureHandler is the recording sink behind captureWarnMessages: a
// minimal handler that keeps each record's message verbatim.
type warnCaptureHandler struct {
	mu       sync.Mutex
	messages []string
}

func (h *warnCaptureHandler) Enabled(_ context.Context, level slog.Level) bool {
	return level >= slog.LevelWarn
}

func (h *warnCaptureHandler) Handle(_ context.Context, r slog.Record) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.messages = append(h.messages, r.Message)
	return nil
}

func (h *warnCaptureHandler) WithAttrs([]slog.Attr) slog.Handler { return h }

func (h *warnCaptureHandler) WithGroup(string) slog.Handler { return h }
