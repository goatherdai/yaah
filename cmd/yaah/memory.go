package yaah

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/memory"
	"github.com/goatherdai/yaah/internal/observability"
	"github.com/goatherdai/yaah/internal/tools"
	"github.com/spf13/cobra"
)

// memoryCmd is the `yaah memory` subcommand tree.
var memoryCmd = &cobra.Command{
	Use:   "memory",
	Short: "Manage persistent memory notes",
}

// memorySearchCmd searches memory entries.
var memorySearchCmd = &cobra.Command{
	Use:   "search <query...>",
	Short: "Search memory entries by keyword",
	Long: `Search memory entries by keyword.

The query may be written without quoting: every positional argument is joined
with single spaces. Use '--' when the query itself begins with a dash:

  yaah memory search -- -v is a flag to the tool, not to grep`,
	Example: "  yaah memory search workspace sandbox policy\n  yaah memory search -- --strict handling",
	Args:    cobra.MinimumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		db, err := memory.OpenDefault()
		if err != nil {
			return fmt.Errorf("open database: %w", err)
		}
		defer db.Close()
		initDBEmbedder(db)

		return searchMemoryCLI(cmd, db, strings.Join(args, " "))
	},
}

// searchMemoryCLI renders one `yaah memory search` page against db. Split out of
// the cobra RunE so every output path can be pinned without a configured
// embedder: the CLI is the inspection view, and a dropped dimension note is
// invisible exactly when the vector path found nothing (PR #824 review).
func searchMemoryCLI(cmd *cobra.Command, db *memory.DB, query string) error {
	// The CLI is the inspection view: it spans every tier unless asked to
	// narrow. The agent tool defaults to global for a different reason —
	// an unwidened recall there must not pull in another session's
	// working context.
	scope, err := memory.NormalizeScopeFilter(cliScopeFlag(cmd))
	if err != nil {
		return err
	}

	// Try vector search first, fall back to FTS5. Name the path so a
	// degraded semantic recall is distinguishable from a true miss
	// (yaah-17s); the label formatter is shared with the agent tool so the
	// two front-ends cannot drift.
	hasEmbedder := db.Embedder() != nil
	attemptVector := query != "" && hasEmbedder
	var vecResults []memory.VectorResult
	var vecErr error
	var report memory.VectorSearchReport
	// note names the rows a vector search could not compare at their stored
	// embedding width. It is computed before the page-size branch because every
	// path below can carry that omission: a store whose only stale rows share no
	// word with the query yields zero vector hits, falls through to keyword
	// search, and would report a plain miss — the exact silent omission the note
	// exists to fix. This mirrors internal/tools/memory.go (shq review).
	var note string
	if attemptVector {
		report, vecErr = db.SearchMemoryVectorScopedReport(cmd.Context(), query, 10, scope)
		vecResults = report.Hits
		note = tools.DimMismatchNote(report)
		if vecErr == nil && len(vecResults) > 0 {
			// Rows a previous embedding model left at another width come
			// back keyword-scored, so the path label and the closing note
			// have to say so (yaah-shq).
			cmd.Printf("%s\nFound %d result(s):\n\n", tools.VectorPageLabel(vecResults), len(vecResults))
			for _, r := range vecResults {
				cmd.Printf("  %s  (score: %.2f)\n", Bold(r.Text), r.Score)
				cmd.Printf("        id: %s\n", Dim(r.ID))
				if r.Tags != "" && r.Tags != "null" {
					cmd.Printf("        tags: %s\n", Dim(r.Tags))
				}
				cmd.Printf("        %s\n", Dim(fmt.Sprintf("source: %s | scope: %s | created: %s", r.Source, r.Scope,
					time.Unix(r.CreatedAt, 0).Format("2006-01-02 15:04"))))
			}
			printDimNote(cmd, note)
			return nil
		}
	}

	// Print the path before the keyword call so a store error still carries
	// the degradation reason that led here.
	cmd.Printf("%s\n", tools.RetrievalLabel(query, "", hasEmbedder, vecErr, len(vecResults)))
	results, err := db.SearchMemoryScoped(query, 10, "", scope)
	if err != nil {
		return fmt.Errorf("search: %w", err)
	}

	if len(results) == 0 {
		cmd.Println("No matching memories found.")
		printDimNote(cmd, note)
		return nil
	}

	cmd.Printf("Found %d result(s):\n\n", len(results))
	for _, r := range results {
		cmd.Printf("  %s\n", Bold(r.Text))
		cmd.Printf("        id: %s\n", Dim(r.ID))
		if r.Tags != "" && r.Tags != "null" {
			cmd.Printf("        tags: %s\n", Dim(r.Tags))
		}
		cmd.Printf("        %s\n", Dim(fmt.Sprintf("source: %s | scope: %s | created: %s", r.Source, r.Scope,
			time.Unix(r.CreatedAt, 0).Format("2006-01-02 15:04"))))
	}
	printDimNote(cmd, note)
	return nil
}

// printDimNote writes the stale-width note as the page's closing line. Every
// path calls it — the vector page, the keyword fall-through and the empty
// result — because all three can be missing rows the vector path could not
// compare, and dropping the note turns that omission back into a silent one
// (PR #824 review).
func printDimNote(cmd *cobra.Command, note string) {
	if note == "" {
		return
	}
	cmd.Printf("\n%s\n", note)
}

// memoryAddCmd adds a memory entry.
var memoryAddCmd = &cobra.Command{
	Use:   "add <text...>",
	Short: "Add a new memory note",
	Long: `Add a new memory note.

The note is taken from the positional arguments, joined with single spaces, so
it does not need quoting. Use '--' when the text begins with a dash:

  yaah memory add -- --allow-home is opt-in, not a default`,
	Example: "  yaah memory add workspace sandbox denies egress by default\n  yaah memory add --tags '[\"decision\"]' -- adopt --listen everywhere",
	Args:    cobra.MinimumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		text := strings.Join(args, " ")
		tags, _ := cmd.Flags().GetString("tags")

		db, err := memory.OpenDefault()
		if err != nil {
			return fmt.Errorf("open database: %w", err)
		}
		defer db.Close()
		initDBEmbedder(db)

		id := memory.NewEntryID()
		entry := memory.Entry{
			ID:        id,
			Text:      text,
			Tags:      tags,
			Source:    "cli",
			Scope:     memory.ScopeGlobal,
			CreatedAt: time.Now().Unix(),
		}
		if scope, err := cmd.Flags().GetString("scope"); err == nil && scope != "" {
			normalized, normErr := memory.NormalizeScope(scope)
			if normErr != nil {
				return normErr
			}
			entry.Scope = normalized
		}

		if err := db.AddMemory(entry); err != nil {
			return fmt.Errorf("add memory: %w", err)
		}

		// Embed synchronously so the entry is immediately searchable.
		if ch := db.EmbedMemoryAsync(entry.ID, entry.Text); ch != nil {
			<-ch
		}

		cmd.Printf("Added memory: %s\n", text)
		// The full ID is the canonical handle for the entry: the agent tools
		// accept it, and it is the only way to refer to this exact row later
		// (including from a future CLI update/delete subcommand).
		cmd.Printf("ID: %s\n", id)
		return nil
	},
}

// embedderFor builds the configured embedder without touching a DB.
// Separated from attachEmbedder so the provider→embedder field mapping
// can be tested directly (it was once shipped with model and API key
// swapped, silently breaking semantic search). Enablement is decided by
// config.EmbeddingSearchLive — the same predicate the TUI info pane and
// `yaah config` display — so status cannot drift from runtime behavior.
func embedderFor(cfg *config.Config) (memory.Embedder, bool) {
	if !cfg.EmbeddingSearchLive() {
		warnEmbedderDisabled(cfg)
		return nil, false
	}
	if cfg.Embedding.Backend == config.EmbeddingBackendGGUF {
		return memory.NewGGUFEmbedder(cfg.Embedding.LibPath, cfg.Embedding.ModelPath, cfg.Embedding.QueryPrefix, cfg.Embedding.DocumentPrefix), true
	}
	// EmbeddingSearchLive guarantees the provider resolves here.
	// Resolve ${VAR} placeholders — provider_resolve does this for LLM
	// providers; the embedder path must too or literal placeholders
	// reach the endpoint.
	p := config.Resolve(cfg.Providers[cfg.Embedding.Provider])
	e := memory.NewEmbedder(p.BaseURL, p.APIKey, cfg.Embedding.Model, nil)
	// nomic-style asymmetric prefixes apply on the http path too, so the
	// crash-prone in-process gguf backend is no longer required to get them.
	e.QueryPrefix = cfg.Embedding.QueryPrefix
	e.DocumentPrefix = cfg.Embedding.DocumentPrefix
	return e, true
}

// warnEmbedderDisabled diagnoses a disabled embedder on stderr. Silent
// for an absent or half-set http stanza — no embedder is a legitimate
// opt-out — while a backend or provider that is named but not honored is
// a misconfiguration worth reporting.
func warnEmbedderDisabled(cfg *config.Config) {
	e := cfg.Embedding
	switch {
	case e.Backend == config.EmbeddingBackendGGUF && e.ModelPath == "":
		slog.Warn("embedding backend requires embedding.model_path", "backend", config.EmbeddingBackendGGUF)
	case e.Backend != "" && e.Backend != config.EmbeddingBackendHTTP && e.Backend != config.EmbeddingBackendGGUF:
		slog.Warn("unknown embedding backend", "backend", e.Backend, "want", fmt.Sprintf("%q or %q", config.EmbeddingBackendHTTP, config.EmbeddingBackendGGUF))
	case e.Backend != config.EmbeddingBackendGGUF && e.Provider != "" && e.Model != "":
		slog.Warn("embedding provider not found in providers", "provider", e.Provider)
	}
}

// attachEmbedder resolves the configured embedding provider and sets the
// embedder on db. It reports configuration mistakes on stderr.
func attachEmbedder(db *memory.DB, cfg *config.Config) bool {
	e, ok := embedderFor(cfg)
	if !ok {
		return false
	}
	db.SetEmbedder(e)
	return true
}

// otelEmbedFailureRecorder binds memory's EmbedFailureRecorder port to the OTel
// counter. The adapter lives here in the composition root because this is the
// one layer allowed to import both storage and telemetry — internal/memory
// must not name internal/observability.
type otelEmbedFailureRecorder struct{}

// RecordEmbedFailure increments yaah.memory.embed_failures for op. Until
// observability.Setup runs the counter is uninitialised and the call is a
// no-op, exactly as the direct call this port replaced behaved.
func (otelEmbedFailureRecorder) RecordEmbedFailure(op string) {
	observability.RecordMemoryEmbedFailure(context.Background(), op)
}

// attachEmbedFailureRecorder points db's embed-failure port at the telemetry
// counter. Binding happens once, at wiring time; a nil db (the store failed to
// open) has no port to bind and is left alone.
func attachEmbedFailureRecorder(db *memory.DB) {
	if db == nil {
		return
	}
	db.SetEmbedFailureRecorder(otelEmbedFailureRecorder{})
}

// embedProbeSyncWait bounds how long startup waits on the startup probe
// before letting the session continue. A probe still pending after this
// long is finished in the background: a cold embedder (a GGUF model or an
// HTTP server still loading one) is alive but slow, and a false
// "unreachable" warning is worse than a late, accurate one (ka6 review).
var embedProbeSyncWait = 5 * time.Second

// embedProbeTimeout bounds the probe overall -- long enough to outlast the
// HTTP embedder's own per-call timeout, so the probe cannot declare
// "unreachable" a server the client would have waited for (ka6 review).
var embedProbeTimeout = 30 * time.Second

// probeEmbedder issues one cheap embed call so an unreachable embedding
// server is visible at startup instead of showing up as an unexplained
// absence of semantic results later (yaah-ka6). A nil embedder has nothing
// to probe.
func probeEmbedder(ctx context.Context, e memory.Embedder) error {
	if e == nil {
		return nil
	}
	_, err := e.Embed(ctx, "ping")
	return err
}

// embedderLabel names the embedder target for warnings: endpoint for the
// http backend, model file for in-process gguf (yaah-ka6 probe messages).
func embedderLabel(e memory.Embedder) string {
	switch t := e.(type) {
	case *memory.HTTPEmbedder:
		return t.BaseURL
	case *memory.GGUFEmbedder:
		return t.ModelPath
	}
	return fmt.Sprintf("%T", e)
}

// embedderModel names the embedding model for warnings alongside the label.
func embedderModel(e memory.Embedder) string {
	switch t := e.(type) {
	case *memory.HTTPEmbedder:
		return t.Model
	case *memory.GGUFEmbedder:
		return t.ModelPath
	}
	return ""
}

func checkEmbedderAtStartup(e memory.Embedder, cfg *config.Config) bool {
	if e == nil {
		return false
	}
	done := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), embedProbeTimeout)
		defer cancel()
		done <- probeEmbedder(ctx, e)
	}()
	warn := func(err error) {
		slog.Warn(probeFailureLabel(e, err),
			"provider", cfg.Embedding.Provider, "model", embedderModel(e), "err", err)
	}
	select {
	case err := <-done:
		if err != nil {
			warn(err)
			return false
		}
		slog.Debug("memory: embedder reachable", "addr", embedderLabel(e), "model", embedderModel(e))
		return true
	case <-time.After(embedProbeSyncWait):
		// Still probing: continue without a verdict and let the background
		// goroutine warn if the probe ultimately fails.
		go func() {
			if err := <-done; err != nil {
				warn(err)
			}
		}()
		return true
	}
}

// ensureVectorIndexAtStartup reconciles the vec0 vector index against the
// configured embedder's width, bounded so a cold or slow embedder cannot
// block startup past the sync-probe window. Best-effort: a failure here only
// means vector search falls back to the brute-force scan until the write/
// reconcile paths create the index lazily.
func ensureVectorIndexAtStartup(db *memory.DB) {
	ctx, cancel := context.WithTimeout(context.Background(), embedProbeSyncWait)
	defer cancel()
	if _, err := db.EnsureVectorIndex(ctx); err != nil {
		slog.Warn("memory: vector index ensure failed", "err", err)
	}
}

// probeFailureLabel classifies a probe failure so the warning never calls an
// auth error, a 404, or a slow-but-alive server "unreachable" (ka6 review).
func probeFailureLabel(e memory.Embedder, err error) string {
	head := "embedder at " + embedderLabel(e)
	tail := " -- semantic memory search will fall back to keyword"
	var netErr net.Error
	if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &netErr) && netErr.Timeout()) {
		return head + " did not respond within " + embedProbeTimeout.String() + " (cold start or overloaded)" + tail
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return head + " unreachable" + tail + " (" + urlErr.Err.Error() + ")"
	}
	return head + " returned an error -- check embedding provider/model/API key" + tail + " (" + err.Error() + ")"
}

// initDBEmbedder loads config and attaches the embedder for CLI commands.
// The embed-failure recorder is bound here too, not at the open: a store
// counts failures only once it has an embedder, and this is the one seam
// every CLI embedder attachment goes through (yaah-999).
func initDBEmbedder(db *memory.DB) {
	attachEmbedFailureRecorder(db)
	cfg, err := config.Load()
	if err != nil {
		return
	}
	attachEmbedder(db, cfg)
}

// pruneMemoryAtClose runs the memory-hygiene staleness sweep on the session
// teardown path. It deliberately does NOT prune session-scoped atoms by
// session: yaah sessions are resumable, so a session's working context may be
// recalled again later. The sweep is age-based (30-day floor) and never
// touches an accessed atom, so a close cannot race an in-flight consolidation
// or destroy recall a resume might want. Best-effort: a failed sweep is
// logged and the close continues.
func pruneMemoryAtClose(db *memory.DB) {
	if db == nil {
		return
	}
	if n, err := db.PruneStaleCompaction(time.Now().Add(-memory.StaleAge)); err != nil {
		slog.Warn("session: prune stale compaction memory failed", "err", err)
	} else if n > 0 {
		slog.Debug("session: pruned stale compaction memory", "deleted", n)
	}
}

// memoryStatsCmd renders the introspection view: aggregate memory/skill stats
// plus a merged, newest-first journey of what the store has learned.
// docs/compaction-as-sleep.md §8 P4 — a render, never a write.
var memoryStatsCmd = &cobra.Command{
	Use:   "stats",
	Short: "Show memory and skill stats plus a recent learning journey",
	RunE: func(cmd *cobra.Command, args []string) error {
		db, err := memory.OpenDefault()
		if err != nil {
			return fmt.Errorf("open database: %w", err)
		}
		defer db.Close()

		stats, err := db.Stats()
		if err != nil {
			return err
		}
		cmd.Printf("%s\n", Bold("Memory"))
		cmd.Printf("  total:            %d\n", stats.Total)
		cmd.Printf("  global:           %d\n", stats.Global)
		cmd.Printf("  session-scoped:   %d\n", stats.Session)
		cmd.Printf("  never accessed:   %d\n", stats.NeverAccessed)
		cmd.Printf("  stale candidates: %d\n", stats.StaleCandidates)
		cmd.Printf("  created:          %s → %s\n",
			formatStatsTime(stats.OldestCreatedAt), formatStatsTime(stats.NewestCreatedAt))
		cmd.Printf("\n%s\n", Bold("Skills"))
		cmd.Printf("  tracked:          %d\n", stats.SkillsTracked)
		cmd.Printf("  ledger entries:   %d\n", stats.SkillLedgerEntries)

		events, err := db.Journey(20)
		if err != nil {
			return err
		}
		if len(events) == 0 {
			return nil
		}
		cmd.Printf("\n%s\n", Bold("Recent learning journey"))
		for _, e := range events {
			kind := e.Kind
			if kind == "memory" {
				kind = Bold("mem ")
			} else {
				kind = Bold("skill")
			}
			detail := e.Detail
			if r := []rune(detail); len(r) > 60 {
				detail = string(r[:60]) + "…"
			}
			cmd.Printf("  %s %s  %s\n", kind, Dim(formatStatsTime(e.CreatedAt)), detail)
		}
		return nil
	},
}

// formatStatsTime renders a Unix-seconds timestamp, or "-" for a zero value
// (an empty store has no oldest/newest).
func formatStatsTime(unixSeconds int64) string {
	if unixSeconds == 0 {
		return "-"
	}
	return time.Unix(unixSeconds, 0).Format("2006-01-02 15:04")
}

// cliScopeFlag returns the --scope value, or ScopeAll when unset so an
// unqualified CLI search spans every tier.
func cliScopeFlag(cmd *cobra.Command) string {
	scope, err := cmd.Flags().GetString("scope")
	if err != nil || scope == "" {
		return memory.ScopeAll
	}
	return scope
}

func init() {
	memoryAddCmd.Flags().String("tags", "", "JSON array of tags (e.g. '[\"preference\",\"ui\"]')")
	memoryAddCmd.Flags().String("scope", "", "Memory tier: global (default) or session")
	memorySearchCmd.Flags().String("scope", "", "Tier filter: all (default), global, or session")
	memoryCmd.AddCommand(memorySearchCmd)
	memoryCmd.AddCommand(memoryAddCmd)
	memoryCmd.AddCommand(memoryStatsCmd)
	rootCmd.AddCommand(memoryCmd)
}
