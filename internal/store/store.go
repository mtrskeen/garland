// Package store implements atomic JSON persistence for saved garlands,
// optional groups, and favorites inside the application data directory.
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/mtrskeen/garland/internal/model"
)

const (
	currentSchemaVersion = 1
	stateFileName        = "garland-state.json"
)

// SavedState persists the last known operational light state of a garland across restarts.
type SavedState struct {
	Power       bool                   `json:"power"`
	ActiveMode  string                 `json:"activeMode"`
	Brightness  int                    `json:"brightness"`
	Color       model.RGB              `json:"color"`
	CCT         model.CCT              `json:"cct"`
	Scene       model.SceneState       `json:"scene"`
	HardwareMic model.HardwareMicState `json:"hardwareMic"`
}

// SavedDevice holds the durable parts of a device persisted across app restarts.
type SavedDevice struct {
	ID            string                   `json:"id"`
	Name          string                   `json:"name"`
	Family        string                   `json:"family"`
	Model         string                   `json:"model"`
	SubProtocol   string                   `json:"subProtocol"`
	Caps          model.DeviceCapabilities `json:"caps"`
	Config        model.DeviceConfig       `json:"config"`
	ConfigOptions model.ConfigOptions      `json:"configOptions"`
	TransportMeta *model.TransportMeta     `json:"transportMeta,omitempty"`
	Info          *model.WledInfo          `json:"info,omitempty"`
	LastState     *SavedState              `json:"lastState,omitempty"`
	BLEVersion    byte                     `json:"bleVersion,omitempty"`
	ProductID     uint16                   `json:"productId,omitempty"`
}

// Snapshot is the full persisted JSON document.
type Snapshot struct {
	Version           int                   `json:"version"`
	Devices           []SavedDevice         `json:"devices"`
	Groups            []model.Group         `json:"groups"`
	Favorites         []model.Favorite      `json:"favorites"`
	ScenePackURL      string                `json:"scenePackUrl,omitempty"`
	CustomPalettes    []model.CustomPalette `json:"customPalettes,omitempty"`
	ReleaseRepo       string                `json:"releaseRepo,omitempty"`
	LastUpdateCheckMs int64                 `json:"lastUpdateCheckMs,omitempty"`
}

// Store manages thread-safe atomic reads and writes of garland state.
type Store struct {
	mu   sync.RWMutex
	dir  string
	path string
	data Snapshot
}

// Open initializes a Store rooted at dataDir and loads any existing state file.
func Open(dataDir string) (*Store, error) {
	if dataDir == "" {
		return nil, errors.New("store: empty data directory")
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, fmt.Errorf("store: mkdir %s: %w", dataDir, err)
	}
	s := &Store{
		dir:  dataDir,
		path: filepath.Join(dataDir, stateFileName),
		data: Snapshot{
			Version:   currentSchemaVersion,
			Devices:   []SavedDevice{},
			Groups:    []model.Group{},
			Favorites: []model.Favorite{},
		},
	}
	if err := s.load(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) load() error {
	raw, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("store: read %s: %w", s.path, err)
	}
	if len(raw) == 0 {
		return nil
	}
	var snap Snapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		return fmt.Errorf("store: parse %s: %w", s.path, err)
	}
	if snap.Version == 0 {
		snap.Version = currentSchemaVersion
	}
	if snap.Devices == nil {
		snap.Devices = []SavedDevice{}
	}
	if snap.Groups == nil {
		snap.Groups = []model.Group{}
	}
	if snap.Favorites == nil {
		snap.Favorites = []model.Favorite{}
	}
	if snap.CustomPalettes == nil {
		snap.CustomPalettes = []model.CustomPalette{}
	}
	s.data = snap
	return nil
}

// Snapshot returns a deep copy of the current persisted state.
func (s *Store) Snapshot() Snapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return cloneSnapshot(s.data)
}

// Update atomically mutates the snapshot under lock and persists it to disk
// using write-temp + fsync + rename. If writing fails, in-memory state is
// rolled back.
func (s *Store) Update(fn func(*Snapshot) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	next := cloneSnapshot(s.data)
	next.Version = currentSchemaVersion
	if err := fn(&next); err != nil {
		return err
	}
	if err := s.writeAtomic(next); err != nil {
		return err
	}
	s.data = next
	return nil
}

func (s *Store) writeAtomic(snap Snapshot) error {
	raw, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return fmt.Errorf("store: marshal: %w", err)
	}
	raw = append(raw, '\n')

	tmp, err := os.CreateTemp(s.dir, ".garland-state-*.tmp")
	if err != nil {
		return fmt.Errorf("store: create temp: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("store: write temp: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("store: sync temp: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("store: close temp: %w", err)
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		return fmt.Errorf("store: rename: %w", err)
	}
	cleanup = false
	return nil
}

func cloneSnapshot(in Snapshot) Snapshot {
	raw, err := json.Marshal(in)
	if err != nil {
		return Snapshot{Version: currentSchemaVersion, Devices: []SavedDevice{}, Groups: []model.Group{}, Favorites: []model.Favorite{}}
	}
	var out Snapshot
	_ = json.Unmarshal(raw, &out)
	if out.Devices == nil {
		out.Devices = []SavedDevice{}
	}
	if out.Groups == nil {
		out.Groups = []model.Group{}
	}
	if out.Favorites == nil {
		out.Favorites = []model.Favorite{}
	}
	if out.CustomPalettes == nil {
		out.CustomPalettes = []model.CustomPalette{}
	}
	return out
}
