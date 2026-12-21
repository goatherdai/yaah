package providerhealth

import (
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/goatherdai/yaah/internal/atomicfile"
)

const snapshotVersion = 1

type diskSnapshot struct {
	Version  int                    `json:"version"`
	Breakers map[string]diskBreaker `json:"breakers"`
}

type diskBreaker struct {
	OpenedAt  time.Time `json:"opened_at"`
	TripCount int       `json:"trip_count"`
}

// marshalLocked serializes only open breakers. The map key is the double
// digest from keyID; no provider name, base URL, or credential is written.
// The caller holds r.mu.
func (r *Registry) marshalLocked() []byte {
	out := diskSnapshot{
		Version:  snapshotVersion,
		Breakers: make(map[string]diskBreaker),
	}
	for id, s := range r.states {
		if !s.open {
			continue
		}
		out.Breakers[id] = diskBreaker{
			OpenedAt:  s.openedAt.UTC(),
			TripCount: s.trips,
		}
	}
	data, err := json.Marshal(out)
	if err != nil {
		slog.Warn("provider health: could not encode state", "err", err)
		return nil
	}
	return data
}

// restore loads only unexpired open windows. Closed streaks and half-open
// probes are runtime state and are intentionally not restored.
func (r *Registry) restore() {
	if r.path == "" {
		return
	}
	data, err := os.ReadFile(r.path)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err != nil {
		slog.Warn("provider health: could not read state; starting with empty health", "path", r.path, "err", err)
		return
	}
	var in diskSnapshot
	if err := json.Unmarshal(data, &in); err != nil {
		slog.Warn("provider health: ignoring malformed state; starting with empty health", "path", r.path, "err", err)
		return
	}
	if in.Version != snapshotVersion {
		slog.Warn("provider health: ignoring unsupported state version", "path", r.path, "version", in.Version)
		return
	}
	now := r.timeNow()
	for id, saved := range in.Breakers {
		if saved.TripCount <= 0 || saved.OpenedAt.IsZero() {
			continue
		}
		if !now.Before(saved.OpenedAt.Add(Cooldown(saved.TripCount))) {
			continue
		}
		r.states[id] = &state{
			open:       true,
			trips:      saved.TripCount,
			openedAt:   saved.OpenedAt,
			generation: 1,
		}
	}
}

// writeSnapshot writes a revision only if no newer transition has superseded
// it. persistMu serializes file replacement; the revision check prevents an
// older snapshot from winning when two transitions complete out of order.
func (r *Registry) writeSnapshot(revision uint64, data []byte) {
	if r.path == "" || revision == 0 || len(data) == 0 {
		return
	}
	r.persistMu.Lock()
	defer r.persistMu.Unlock()
	r.mu.Lock()
	current := r.revision == revision
	r.mu.Unlock()
	if !current {
		return
	}
	if err := writeFileAtomic(r.path, data); err != nil {
		// Health tracking is advisory to the request path: a read-only home or
		// a full disk must not turn a provider response into a new failure.
		slog.Warn("provider health: could not persist state", "path", r.path, "err", err)
	}
}

// writeFileAtomic writes a 0600 snapshot beside its destination and replaces
// it through atomicfile, including the Windows replace-retry behavior. On a
// replace failure the temporary file is deliberately retained, matching
// atomicfile.Replace's recovery contract.
func writeFileAtomic(path string, data []byte) (err error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".provider-health-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	removeTemp := true
	defer func() {
		_ = f.Close()
		if removeTemp {
			_ = os.Remove(tmp)
		}
	}()
	if _, err := f.Write(data); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := atomicfile.Replace(tmp, path); err != nil {
		// atomicfile leaves the only complete new copy at Temp on failure.
		removeTemp = false
		return err
	}
	removeTemp = false
	return nil
}
