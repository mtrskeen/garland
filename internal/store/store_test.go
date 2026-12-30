package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mtrskeen/garland/internal/model"
)

func TestStoreAtomicPersistenceAndRollback(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if snap := s.Snapshot(); len(snap.Devices) != 0 || len(snap.Groups) != 0 {
		t.Fatalf("expected empty initial snapshot, got %+v", snap)
	}

	err = s.Update(func(snap *Snapshot) error {
		snap.Devices = append(snap.Devices, SavedDevice{
			ID:          "02:00:5A:00:00:01",
			Name:        "Ёлка",
			Family:      model.FamilyZengge,
			SubProtocol: "zengge_symphony",
			Config: model.DeviceConfig{
				ColorOrder: "GRB",
				LEDCount:   180,
			},
		})
		snap.Groups = append(snap.Groups, model.Group{
			ID:      "g_1",
			Name:    "Двор",
			Members: []string{"02:00:5A:00:00:01"},
		})
		return nil
	})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}

	// Failed update must leave in-memory and disk state untouched.
	err = s.Update(func(snap *Snapshot) error {
		snap.Devices = nil
		return errors.New("abort")
	})
	if err == nil {
		t.Fatal("expected error from aborted Update")
	}
	if got := len(s.Snapshot().Devices); got != 1 {
		t.Fatalf("expected rollback to keep 1 device, got %d", got)
	}

	// No temp files left behind.
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Fatalf("leftover temp file %s", e.Name())
		}
	}

	// Re-open from disk and verify exact data survived.
	s2, err := Open(dir)
	if err != nil {
		t.Fatalf("re-Open %s: %v", filepath.Join(dir, stateFileName), err)
	}
	snap := s2.Snapshot()
	if len(snap.Devices) != 1 || snap.Devices[0].Config.ColorOrder != "GRB" || snap.Devices[0].Config.LEDCount != 180 {
		t.Fatalf("reloaded device mismatch: %+v", snap.Devices)
	}
	if len(snap.Groups) != 1 || snap.Groups[0].Name != "Двор" {
		t.Fatalf("reloaded group mismatch: %+v", snap.Groups)
	}
}
