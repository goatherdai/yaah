package providers

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/goatherdai/yaah/internal/types"
)

// acquireResult is the outcome of one asynchronous acquire.
type acquireResult struct {
	release func()
	err     error
}

// acquireAsync runs acquire in a goroutine so tests can assert blocking.
func acquireAsync(ctx context.Context, r *InflightRegistry, key string, limit int) <-chan acquireResult {
	ch := make(chan acquireResult, 1)
	go func() {
		rel, err := r.acquire(ctx, key, limit)
		ch <- acquireResult{rel, err}
	}()
	return ch
}

// assertAcquires proves a slot is free right now: the acquire must succeed
// within the timeout instead of queueing.
func assertAcquires(t *testing.T, r *InflightRegistry, key string, limit int) {
	t.Helper()
	select {
	case res := <-acquireAsync(context.Background(), r, key, limit):
		if res.err != nil {
			t.Fatalf("acquire error: %v", res.err)
		}
		res.release()
	case <-time.After(2 * time.Second):
		t.Fatal("acquire queued: slot still held")
	}
}

func TestInflightRegistry_Uncapped(t *testing.T) {
	r := NewInflightRegistry()
	ctx := context.Background()
	for i := 0; i < 64; i++ {
		rel, err := r.acquire(ctx, "k", 0)
		if err != nil {
			t.Fatalf("acquire %d: %v", i, err)
		}
		rel()
	}
	if rel, err := r.acquire(ctx, "k", -3); err != nil {
		t.Fatalf("negative limit must be uncapped: %v", err)
	} else {
		rel()
	}
}

func TestInflightRegistry_BlocksAtLimitAndReleases(t *testing.T) {
	r := NewInflightRegistry()
	ctx := context.Background()
	rel1, err := r.acquire(ctx, "k", 1)
	if err != nil {
		t.Fatal(err)
	}

	second := acquireAsync(ctx, r, "k", 1)
	select {
	case <-second:
		t.Fatal("second acquire succeeded while the only slot was held")
	case <-time.After(100 * time.Millisecond):
		// still queued, as required
	}

	rel1()
	select {
	case res := <-second:
		if res.err != nil {
			t.Fatalf("queued acquire error: %v", res.err)
		}
		res.release()
	case <-time.After(2 * time.Second):
		t.Fatal("queued acquire did not proceed after release")
	}
}

func TestInflightRegistry_ContextCancelWhileQueued(t *testing.T) {
	r := NewInflightRegistry()
	rel1, err := r.acquire(context.Background(), "k", 1)
	if err != nil {
		t.Fatal(err)
	}
	defer rel1()

	ctx, cancel := context.WithCancel(context.Background())
	second := acquireAsync(ctx, r, "k", 1)
	cancel()
	select {
	case res := <-second:
		if !errors.Is(res.err, context.Canceled) {
			t.Fatalf("error = %v, want context.Canceled", res.err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("canceled acquire did not return")
	}
}

func TestInflightRegistry_PerCredentialIsolation(t *testing.T) {
	r := NewInflightRegistry()
	relA, err := r.acquire(context.Background(), "key-a", 1)
	if err != nil {
		t.Fatal(err)
	}
	defer relA()

	// key-b must not queue behind key-a's held slot: the cap is per
	// credential, not global.
	select {
	case res := <-acquireAsync(context.Background(), r, "key-b", 1):
		if res.err != nil {
			t.Fatal(res.err)
		}
		res.release()
	case <-time.After(2 * time.Second):
		t.Fatal("key-b blocked behind key-a's slot; caps must be per credential")
	}
}

func TestInflightRegistry_ReleaseIdempotent(t *testing.T) {
	r := NewInflightRegistry()
	rel, err := r.acquire(context.Background(), "k", 1)
	if err != nil {
		t.Fatal(err)
	}
	rel()
	rel() // a second release must be a no-op, not a second slot

	rel2, err := r.acquire(context.Background(), "k", 1)
	if err != nil {
		t.Fatalf("slot not free after release: %v", err)
	}
	queued := acquireAsync(context.Background(), r, "k", 1)
	select {
	case <-queued:
		t.Fatal("double release freed two slots")
	case <-time.After(100 * time.Millisecond):
	}
	rel2()
	select {
	case res := <-queued:
		if res.err != nil {
			t.Fatal(res.err)
		}
		res.release()
	case <-time.After(2 * time.Second):
		t.Fatal("acquire did not proceed after release")
	}
}

// concurrencyProbe records the maximum number of HTTP handlers running at
// once against a test server.
type concurrencyProbe struct {
	cur atomic.Int32
	max atomic.Int32
}

func (p *concurrencyProbe) enter() {
	cur := p.cur.Add(1)
	for {
		m := p.max.Load()
		if cur <= m || p.max.CompareAndSwap(m, cur) {
			return
		}
	}
}

func (p *concurrencyProbe) leave() { p.cur.Add(-1) }

const openAIOKBody = `{"choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`

func openAIChatRequest() types.ChatRequest {
	return types.ChatRequest{
		Model:    "m",
		Messages: []types.Message{{Role: "user", Content: "hi"}},
	}
}

// runConcurrentSends fires n Sends at one client simultaneously and returns
// the probe's max concurrency. All sends must succeed.
func runConcurrentSends(t *testing.T, c *OpenAIClient, probe *concurrencyProbe, n int) {
	t.Helper()
	start := make(chan struct{})
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := c.Send(context.Background(), openAIChatRequest())
			errs <- err
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("Send() error: %v", err)
		}
	}
}

func newSlowOKServer(t *testing.T, probe *concurrencyProbe) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		probe.enter()
		defer probe.leave()
		time.Sleep(100 * time.Millisecond) // widen the overlap window
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, openAIOKBody)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestOpenAIClient_SendEnforcesMaxInflight(t *testing.T) {
	t.Run("capped serializes", func(t *testing.T) {
		probe := &concurrencyProbe{}
		srv := newSlowOKServer(t, probe)
		c := NewOpenAIClient(srv.URL, "sk-test", 30)
		c.MaxInflight = 1
		c.Inflight = NewInflightRegistry()
		runConcurrentSends(t, c, probe, 3)
		if got := probe.max.Load(); got != 1 {
			t.Fatalf("max concurrent handlers = %d, want 1", got)
		}
	})

	t.Run("uncapped control overlaps", func(t *testing.T) {
		// Without a cap the same fan-out must overlap, or the capped
		// subtest above would pass vacuously.
		probe := &concurrencyProbe{}
		srv := newSlowOKServer(t, probe)
		c := NewOpenAIClient(srv.URL, "sk-test", 30)
		c.Inflight = NewInflightRegistry()
		runConcurrentSends(t, c, probe, 3)
		if got := probe.max.Load(); got < 2 {
			t.Fatalf("max concurrent handlers = %d, want >= 2 without a cap", got)
		}
	})

	t.Run("same credential aggregates across client instances", func(t *testing.T) {
		// yaah mints a fresh client per dispatch; the cap must still
		// aggregate them because the provider limit applies to the key.
		probe := &concurrencyProbe{}
		srv := newSlowOKServer(t, probe)
		reg := NewInflightRegistry()
		c1 := NewOpenAIClient(srv.URL, "sk-shared", 30)
		c2 := NewOpenAIClient(srv.URL, "sk-shared", 30)
		c1.MaxInflight, c2.MaxInflight = 1, 1
		c1.Inflight, c2.Inflight = reg, reg

		start := make(chan struct{})
		var wg sync.WaitGroup
		errs := make(chan error, 2)
		for _, c := range []*OpenAIClient{c1, c2} {
			wg.Add(1)
			go func(c *OpenAIClient) {
				defer wg.Done()
				<-start
				_, err := c.Send(context.Background(), openAIChatRequest())
				errs <- err
			}(c)
		}
		close(start)
		wg.Wait()
		close(errs)
		for err := range errs {
			if err != nil {
				t.Fatalf("Send() error: %v", err)
			}
		}
		if got := probe.max.Load(); got != 1 {
			t.Fatalf("max concurrent handlers = %d, want 1 across instances sharing a credential", got)
		}
	})

	t.Run("different credentials are independent", func(t *testing.T) {
		probe := &concurrencyProbe{}
		srv := newSlowOKServer(t, probe)
		reg := NewInflightRegistry()
		c1 := NewOpenAIClient(srv.URL, "sk-a", 30)
		c2 := NewOpenAIClient(srv.URL, "sk-b", 30)
		c1.MaxInflight, c2.MaxInflight = 1, 1
		c1.Inflight, c2.Inflight = reg, reg

		start := make(chan struct{})
		var wg sync.WaitGroup
		for _, c := range []*OpenAIClient{c1, c2} {
			wg.Add(1)
			go func(c *OpenAIClient) {
				defer wg.Done()
				<-start
				if _, err := c.Send(context.Background(), openAIChatRequest()); err != nil {
					t.Errorf("Send() error: %v", err)
				}
			}(c)
		}
		close(start)
		wg.Wait()
		if got := probe.max.Load(); got < 2 {
			t.Fatalf("max concurrent handlers = %d, want >= 2 for distinct credentials", got)
		}
	})
}

const sseOKChunk = "data: {\"id\":\"chat-1\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"hi\"},\"finish_reason\":null}]}\n\n"

// collectStream consumes a stream to its end and returns the terminal error,
// if any.
func collectStream(chunks <-chan StreamChunk, errs <-chan error) error {
	for range chunks {
	}
	if err, ok := <-errs; ok {
		return err
	}
	return nil
}

func TestOpenAIClient_SendStreamReleasesSlot(t *testing.T) {
	newClient := func(srv *httptest.Server) (*OpenAIClient, *InflightRegistry) {
		reg := NewInflightRegistry()
		c := NewOpenAIClient(srv.URL, "sk-test", 30)
		c.MaxInflight = 1
		c.Inflight = reg
		return c, reg
	}
	key := func(srv *httptest.Server) string { return inflightKey(srv.URL, "sk-test") }

	t.Run("completion", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, sseOKChunk)
			fmt.Fprint(w, "data: [DONE]\n\n")
		}))
		t.Cleanup(srv.Close)
		c, reg := newClient(srv)
		chunks, errs := c.SendStream(context.Background(), openAIChatRequest())
		if err := collectStream(chunks, errs); err != nil {
			t.Fatalf("stream error: %v", err)
		}
		assertAcquires(t, reg, key(srv), 1)
	})

	t.Run("http error", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
			fmt.Fprint(w, `{"error":"boom"}`)
		}))
		t.Cleanup(srv.Close)
		c, reg := newClient(srv)
		chunks, errs := c.SendStream(context.Background(), openAIChatRequest())
		if err := collectStream(chunks, errs); err == nil {
			t.Fatal("expected a stream error from the 500 response")
		}
		assertAcquires(t, reg, key(srv), 1)
	})

	t.Run("context cancel mid-stream", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, sseOKChunk)
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			<-r.Context().Done() // hold the stream open until the client cancels
		}))
		t.Cleanup(srv.Close)
		c, reg := newClient(srv)
		ctx, cancel := context.WithCancel(context.Background())
		chunks, errs := c.SendStream(ctx, openAIChatRequest())
		<-chunks // first chunk arrived; the stream is genuinely in flight
		cancel()
		collectStream(chunks, errs) // terminal error is acceptable here
		assertAcquires(t, reg, key(srv), 1)
	})

	t.Run("queued caller waits for the slot", func(t *testing.T) {
		gate := make(chan struct{})
		var calls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			if calls.Add(1) == 1 {
				<-gate // first stream holds the slot until the test opens the gate
			}
			fmt.Fprint(w, "data: [DONE]\n\n")
		}))
		t.Cleanup(srv.Close)
		c, _ := newClient(srv)

		chunks1, errs1 := c.SendStream(context.Background(), openAIChatRequest())
		defer collectStream(chunks1, errs1)

		secondReturned := make(chan struct{})
		go func() {
			chunks2, errs2 := c.SendStream(context.Background(), openAIChatRequest())
			collectStream(chunks2, errs2)
			close(secondReturned)
		}()

		select {
		case <-secondReturned:
			t.Fatal("second SendStream returned while the only slot was held")
		case <-time.After(100 * time.Millisecond):
		}
		close(gate)
		select {
		case <-secondReturned:
		case <-time.After(2 * time.Second):
			t.Fatal("second SendStream did not proceed after the first stream ended")
		}
	})
}

func TestAnthropicClient_SendEnforcesMaxInflight(t *testing.T) {
	probe := &concurrencyProbe{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		probe.enter()
		defer probe.leave()
		time.Sleep(100 * time.Millisecond)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"id":"m1","type":"message","role":"assistant","model":"m","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`)
	}))
	t.Cleanup(srv.Close)

	c := NewAnthropicClient(srv.URL, "sk-test", 30)
	c.MaxInflight = 1
	c.Inflight = NewInflightRegistry()

	const n = 3
	start := make(chan struct{})
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := c.Send(context.Background(), types.ChatRequest{
				Model:     "m",
				MaxTokens: 64,
				Messages:  []types.Message{{Role: "user", Content: "hi"}},
			})
			errs <- err
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("Send() error: %v", err)
		}
	}
	if got := probe.max.Load(); got != 1 {
		t.Fatalf("max concurrent handlers = %d, want 1", got)
	}
}
