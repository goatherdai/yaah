package yaah

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// steerSessionStub answers the action handler's steer path and nothing else:
// the embedded nil webSession keeps the double to the one method under test
// (the steer case reaches no other session call).
type steerSessionStub struct {
	webSession
	accepted bool
	queued   []string
}

func (s *steerSessionStub) Steer(text string) bool {
	s.queued = append(s.queued, text)
	return s.accepted
}

// TestWebSteerAction_HonoursTheEnqueueResult pins the browser's steer path: a
// message the session could not enqueue must not come back 200, because the page
// would show the steer as sent while the running turn never receives it. The
// status is retryable — the queue drains as the turn takes its steers — so the
// browser can offer the retry it already renders for a failed request.
func TestWebSteerAction_HonoursTheEnqueueResult(t *testing.T) {
	post := func(t *testing.T, ws *webServer) *httptest.ResponseRecorder {
		t.Helper()
		body := `{"type":"steer","text":"keep it short"}`
		r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8080/api/action", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		ws.handleAction(rec, r)
		return rec
	}

	t.Run("accepted steer is a success", func(t *testing.T) {
		sess := &steerSessionStub{accepted: true}
		rec := post(t, &webServer{sess: sess})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body %q)", rec.Code, rec.Body.String())
		}
		if len(sess.queued) != 1 || sess.queued[0] != "keep it short" {
			t.Fatalf("queued %q, want the steer text", sess.queued)
		}
	})

	t.Run("dropped steer is a retryable failure", func(t *testing.T) {
		sess := &steerSessionStub{}
		rec := post(t, &webServer{sess: sess})
		if rec.Code != http.StatusTooManyRequests {
			t.Fatalf("status = %d, want %d for a dropped steer (body %q)",
				rec.Code, http.StatusTooManyRequests, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), "queue full") {
			t.Fatalf("body = %q, want it to name the full queue", rec.Body.String())
		}
	})
}
