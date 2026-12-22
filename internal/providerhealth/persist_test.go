package providerhealth

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"
)

func readDiskSnapshot(t *testing.T, path string) diskSnapshot {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile(%s): %v", path, err)
	}
	var out diskSnapshot
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("state file is not valid JSON: %v\n%s", err, data)
	}
	return out
}

func TestPersistenceRestoreOnlyUnexpiredWindows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "provider-health.json")
	clock := newTestClock()
	key := "sk-raw-key-must-not-be-persisted"
	r := NewRegistryWithClock(path, clock.Now)
	recordTestFailure(t, r, key, FailureHard)

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if bytes.Contains(data, []byte(key)) {
		t.Fatalf("state file contains raw key material: %s", data)
	}
	if info, err := os.Stat(path); err != nil {
		t.Fatalf("Stat: %v", err)
	} else if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		// Windows does not report Unix permission bits; the write path still
		// requests 0600, but Go's Stat cannot observe it there.
		t.Fatalf("state file mode = %o, want 600", info.Mode().Perm())
	}
	disk := readDiskSnapshot(t, path)
	if disk.Version != snapshotVersion || len(disk.Breakers) != 1 {
		t.Fatalf("disk snapshot = %+v, want version 1 with one breaker", disk)
	}

	restored := NewRegistryWithClock(path, clock.Now)
	state := restored.Snapshot(key)
	if !state.Open || state.Trips != 1 || state.Remaining != time.Minute {
		t.Fatalf("restored state = %+v, want open trip 1 with 1m remaining", state)
	}

	clock.Advance(time.Minute)
	expired := NewRegistryWithClock(path, clock.Now)
	if state := expired.Snapshot(key); state.Open {
		t.Fatalf("expired row restored as open: state = %+v", state)
	}
}

func TestPersistenceSuccessfulProbeDropsRow(t *testing.T) {
	path := filepath.Join(t.TempDir(), "provider-health.json")
	clock := newTestClock()
	key := "credential-clear"
	r := NewRegistryWithClock(path, clock.Now)
	recordTestFailure(t, r, key, FailureHard)
	clock.Advance(time.Minute)
	probe, ok := r.Admit(key)
	if !ok {
		t.Fatal("Admit denied probe")
	}
	r.RecordSuccess(probe)

	disk := readDiskSnapshot(t, path)
	if len(disk.Breakers) != 0 {
		t.Fatalf("successful probe left persisted rows: %+v", disk.Breakers)
	}
	restored := NewRegistryWithClock(path, clock.Now)
	if state := restored.Snapshot(key); state.Open || state.Trips != 0 {
		t.Fatalf("cleared row restored: state = %+v", state)
	}
}

func TestPersistenceRestoresTripCountForNextRung(t *testing.T) {
	path := filepath.Join(t.TempDir(), "provider-health.json")
	clock := newTestClock()
	key := "credential-trips"
	r := NewRegistryWithClock(path, clock.Now)
	recordTestFailure(t, r, key, FailureHard)
	forced := r.Force(key)
	r.RecordFailure(forced, FailureTransient)

	restored := NewRegistryWithClock(path, clock.Now)
	state := restored.Snapshot(key)
	if !state.Open || state.Trips != 2 || state.Remaining != 5*time.Minute {
		t.Fatalf("restored state = %+v, want trip 2 with 5m cooldown", state)
	}
}

func TestPersistenceMalformedFileStartsEmpty(t *testing.T) {
	path := filepath.Join(t.TempDir(), "provider-health.json")
	if err := os.WriteFile(path, []byte("{not-json"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	r := NewRegistryWithClock(path, newTestClock().Now)
	if state := r.Snapshot("any-key"); state.Open || state.Trips != 0 {
		t.Fatalf("malformed file produced health state: %+v", state)
	}
}

func TestSharedUsesCachedRegistryWithoutReloading(t *testing.T) {
	path := filepath.Join(t.TempDir(), "provider-health.json")
	key := "shared-cache-key"
	first := Shared(path)
	recordTestFailure(t, first, key, FailureHard)
	// A reload would reject this malformed file and lose the open row. The
	// cached registry must not touch disk again on every loop construction.
	if err := os.WriteFile(path, []byte("{not-json"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	second := Shared(path)
	if second != first {
		t.Fatal("Shared replaced the cached registry")
	}
	if state := second.Snapshot(key); !state.Open {
		t.Fatal("Shared reloaded disk instead of preserving cached health")
	}
}

func TestPersistenceConcurrentTransitionsLeaveLatestValidSnapshot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "provider-health.json")
	r := NewRegistryWithClock(path, newTestClock().Now)
	const writers = 20
	var wg sync.WaitGroup
	for i := range writers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			key := fmt.Sprintf("credential-%02d", i)
			p, ok := r.Admit(key)
			if !ok {
				t.Errorf("Admit(%s) denied a new key", key)
				return
			}
			r.RecordFailure(p, FailureHard)
		}()
	}
	wg.Wait()

	disk := readDiskSnapshot(t, path)
	if len(disk.Breakers) != writers {
		t.Fatalf("persisted breakers = %d, want %d; an older snapshot won the race", len(disk.Breakers), writers)
	}
	for id, saved := range disk.Breakers {
		if len(id) != 64 || saved.TripCount != 1 || saved.OpenedAt.IsZero() {
			t.Fatalf("invalid persisted row %q: %+v", id, saved)
		}
	}
}
