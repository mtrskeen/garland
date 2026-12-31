package model

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

const (
	ScenePackSchema     = "garland.scenePack/1"
	ScenePackFileName   = "scene-pack.json"
	DefaultScenePackURL = "https://mtrskeen.github.io/garland/scene-pack.json"
	MaxScenePackBytes   = 512 * 1024

	SoftSceneMinID       = 900
	SoftSceneMaxID       = 949
	CustomPaletteMinID   = 920
	CustomPaletteMaxID   = 949
	MaxCustomPalettes    = 30
	MinPaletteStopColors = 2
	MaxPaletteStopColors = 16
)

//go:embed default_scenepack.json
var defaultScenePackJSON []byte

// SceneDefaults holds declarative default parameters for newly selected scenes.
type SceneDefaults struct {
	SpeedPct         int  `json:"speedPct"`
	IntensityPct     int  `json:"intensityPct"`
	DirectionForward bool `json:"directionForward"`
	LengthPct        int  `json:"lengthPct"`
	Loop             bool `json:"loop"`
}

// ScenePackPalette describes one named color palette in a scene pack.
type ScenePackPalette struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	NameEn string   `json:"nameEn,omitempty"`
	Colors []string `json:"colors"`
}

// CustomPalette describes a user-created color palette persisted locally.
type CustomPalette struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	NativeID int      `json:"nativeId"`
	Colors   []string `json:"colors"`
}

// SoftSceneDef describes one software-interpolated scene stop list (nativeId 900..949).
type SoftSceneDef struct {
	NativeID int      `json:"nativeId"`
	Name     string   `json:"name"`
	NameEn   string   `json:"nameEn,omitempty"`
	Stops    []string `json:"stops"`
}

// ScenePackCrossPreset is the declarative form of CrossPreset in scene-pack.json.
type ScenePackCrossPreset struct {
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	Category  string         `json:"category"`
	PaletteID string         `json:"paletteId,omitempty"`
	Palette   []string       `json:"palette,omitempty"`
	Mic       bool           `json:"mic,omitempty"`
	Map       map[string]int `json:"map"`
}

// ScenePackProfileDef is a declarative color profile inside a collapsed scene card.
type ScenePackProfileDef struct {
	NativeID  int      `json:"nativeId"`
	Name      string   `json:"name"`
	PaletteID string   `json:"paletteId,omitempty"`
	Palette   []string `json:"palette,omitempty"`
}

// ScenePackSceneDef is a declarative scene card definition inside a subProtocol.
type ScenePackSceneDef struct {
	NativeID             int                   `json:"nativeId,omitempty"`
	Name                 string                `json:"name"`
	Category             string                `json:"category"`
	PaletteID            string                `json:"paletteId,omitempty"`
	Palette              []string              `json:"palette,omitempty"`
	Profiles             []ScenePackProfileDef `json:"profiles,omitempty"`
	AppendCustomPalettes bool                  `json:"appendCustomPalettes,omitempty"`
}

// ScenePackMicDef is a declarative hardware mic item inside a subProtocol.
type ScenePackMicDef struct {
	NativeID      int    `json:"nativeId"`
	Name          string `json:"name"`
	SupportsColor bool   `json:"supportsColor"`
}

// ScenePackSubProtocol holds scenes and hardware mic items for one subProtocol.
type ScenePackSubProtocol struct {
	Scenes []ScenePackSceneDef `json:"scenes"`
	Mic    []ScenePackMicDef   `json:"mic"`
}

// ScenePackDoc is the versioned JSON schema for default_scenepack.json and updates.
type ScenePackDoc struct {
	Schema              string                          `json:"schema"`
	Version             int                             `json:"version"`
	Name                string                          `json:"name,omitempty"`
	UpdatedAt           string                          `json:"updatedAt,omitempty"`
	SceneDefaults       *SceneDefaults                  `json:"sceneDefaults,omitempty"`
	Palettes            []ScenePackPalette              `json:"palettes,omitempty"`
	CustomPalettes      []CustomPalette                 `json:"customPalettes,omitempty"`
	SoftScenes          []SoftSceneDef                  `json:"softScenes,omitempty"`
	PhoneMicPastelStops []string                        `json:"phoneMicPastelStops,omitempty"`
	CrossPresets        []ScenePackCrossPreset          `json:"crossPresets,omitempty"`
	SubProtocols        map[string]ScenePackSubProtocol `json:"subProtocols,omitempty"`
}

// ScenePack is the compiled, validated, immutable runtime catalog derived from
// the embedded built-in base, optional DataDir/scene-pack.json overlay, and user CustomPalettes.
type ScenePack struct {
	doc            ScenePackDoc
	source         string // "builtin" | "local"
	palettesByID   map[string][]string
	softStops      map[int][]RGB
	phoneMicStops  []RGB
	sceneDefaults  SceneDefaults
	customPalettes []CustomPalette
}

var (
	defaultPackOnce sync.Once
	defaultPackInst *ScenePack
)

// DefaultScenePack returns the compiled built-in offline ScenePack.
func DefaultScenePack() *ScenePack {
	defaultPackOnce.Do(func() {
		doc, err := ParseScenePackDoc(defaultScenePackJSON)
		if err != nil {
			panic("invalid embedded default_scenepack.json: " + err.Error())
		}
		pack, err := CompileScenePack(doc, nil, nil, "builtin")
		if err != nil {
			panic("failed to compile embedded default_scenepack.json: " + err.Error())
		}
		defaultPackInst = pack
	})
	return defaultPackInst
}

// DefaultScenePackBytes returns a copy of the embedded built-in scene-pack.json bytes.
func DefaultScenePackBytes() []byte {
	return append([]byte(nil), defaultScenePackJSON...)
}

// IsValidHexColor reports whether s is a strict 6-digit #RRGGBB HEX string.
func IsValidHexColor(s string) bool {
	if len(s) != 7 || s[0] != '#' {
		return false
	}
	for i := 1; i < 7; i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

// ParseHexRGB parses a strict #RRGGBB string into an RGB struct.
func ParseHexRGB(s string) (RGB, error) {
	if !IsValidHexColor(s) {
		return RGB{}, fmt.Errorf("invalid hex color %q", s)
	}
	v, err := strconv.ParseUint(s[1:], 16, 24)
	if err != nil {
		return RGB{}, err
	}
	return RGB{
		R: uint8((v >> 16) & 0xFF),
		G: uint8((v >> 8) & 0xFF),
		B: uint8(v & 0xFF),
	}, nil
}

// NormalizeHexColor validates and lowercases a #RRGGBB hex string.
func NormalizeHexColor(s string) (string, error) {
	clean := strings.TrimSpace(strings.ToLower(s))
	if !IsValidHexColor(clean) {
		return "", fmt.Errorf("invalid hex color %q", s)
	}
	return clean, nil
}

// ParseScenePackDoc strictly parses and validates a scene-pack.json payload.
func ParseScenePackDoc(raw []byte) (*ScenePackDoc, error) {
	if len(raw) == 0 {
		return nil, NewError(ErrInvalidParams, "empty scene pack JSON")
	}
	if len(raw) > MaxScenePackBytes {
		return nil, NewError(ErrInvalidParams, fmt.Sprintf("scene pack exceeds %d KB limit", MaxScenePackBytes/1024))
	}
	var doc ScenePackDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, NewError(ErrInvalidParams, "invalid scene pack JSON: "+err.Error())
	}
	if err := ValidateScenePackDoc(&doc); err != nil {
		return nil, err
	}
	return &doc, nil
}

// ValidateScenePackDoc verifies schema, version, colors, ranges and references.
func ValidateScenePackDoc(doc *ScenePackDoc) error {
	if doc == nil {
		return NewError(ErrInvalidParams, "nil scene pack")
	}
	if doc.Schema != ScenePackSchema {
		return NewError(ErrInvalidParams, fmt.Sprintf("unsupported scene pack schema %q (want %q)", doc.Schema, ScenePackSchema))
	}
	if doc.Version < 1 {
		return NewError(ErrInvalidParams, "scene pack version must be >= 1")
	}
	if doc.SceneDefaults != nil {
		if doc.SceneDefaults.SpeedPct < 1 || doc.SceneDefaults.SpeedPct > 100 {
			return NewError(ErrInvalidParams, "sceneDefaults.speedPct must be 1..100")
		}
		if doc.SceneDefaults.IntensityPct < 0 || doc.SceneDefaults.IntensityPct > 100 {
			return NewError(ErrInvalidParams, "sceneDefaults.intensityPct must be 0..100")
		}
		if doc.SceneDefaults.LengthPct < 1 || doc.SceneDefaults.LengthPct > 100 {
			return NewError(ErrInvalidParams, "sceneDefaults.lengthPct must be 1..100")
		}
	}

	seenPal := make(map[string]bool)
	for i := range doc.Palettes {
		p := &doc.Palettes[i]
		p.ID = strings.TrimSpace(p.ID)
		p.Name = strings.TrimSpace(p.Name)
		if p.ID == "" || p.Name == "" {
			return NewError(ErrInvalidParams, fmt.Sprintf("palettes[%d] requires non-empty id and name", i))
		}
		if seenPal[p.ID] {
			return NewError(ErrInvalidParams, fmt.Sprintf("duplicate palette id %q", p.ID))
		}
		seenPal[p.ID] = true
		if len(p.Colors) < MinPaletteStopColors || len(p.Colors) > MaxPaletteStopColors {
			return NewError(ErrInvalidParams, fmt.Sprintf("palette %q must have %d..%d colors", p.ID, MinPaletteStopColors, MaxPaletteStopColors))
		}
		for ci, c := range p.Colors {
			norm, err := NormalizeHexColor(c)
			if err != nil {
				return NewError(ErrInvalidParams, fmt.Sprintf("palette %q color[%d]: %v", p.ID, ci, err))
			}
			p.Colors[ci] = norm
		}
	}

	for i := range doc.CustomPalettes {
		cp := &doc.CustomPalettes[i]
		cp.ID = strings.TrimSpace(cp.ID)
		cp.Name = strings.TrimSpace(cp.Name)
		if cp.Name == "" {
			return NewError(ErrInvalidParams, fmt.Sprintf("customPalettes[%d] requires name", i))
		}
		if len(cp.Colors) < MinPaletteStopColors || len(cp.Colors) > MaxPaletteStopColors {
			return NewError(ErrInvalidParams, fmt.Sprintf("customPalette %q must have %d..%d colors", cp.Name, MinPaletteStopColors, MaxPaletteStopColors))
		}
		for ci, c := range cp.Colors {
			norm, err := NormalizeHexColor(c)
			if err != nil {
				return NewError(ErrInvalidParams, fmt.Sprintf("customPalette %q color[%d]: %v", cp.Name, ci, err))
			}
			cp.Colors[ci] = norm
		}
	}

	for i := range doc.SoftScenes {
		ss := &doc.SoftScenes[i]
		ss.Name = strings.TrimSpace(ss.Name)
		if ss.NativeID < SoftSceneMinID || ss.NativeID > SoftSceneMaxID || ss.NativeID == SoftSceneCandle || ss.NativeID == SoftSceneStrobe {
			return NewError(ErrInvalidParams, fmt.Sprintf("softScenes[%d] nativeId %d out of range (%d..%d)", i, ss.NativeID, SoftSceneMinID, SoftSceneMaxID))
		}
		if len(ss.Stops) < MinPaletteStopColors || len(ss.Stops) > MaxPaletteStopColors {
			return NewError(ErrInvalidParams, fmt.Sprintf("softScenes[%d] (%d) must have %d..%d stops", i, ss.NativeID, MinPaletteStopColors, MaxPaletteStopColors))
		}
		for ci, c := range ss.Stops {
			norm, err := NormalizeHexColor(c)
			if err != nil {
				return NewError(ErrInvalidParams, fmt.Sprintf("softScenes[%d] stop[%d]: %v", i, ci, err))
			}
			ss.Stops[ci] = norm
		}
	}

	if len(doc.PhoneMicPastelStops) > 0 {
		if len(doc.PhoneMicPastelStops) < MinPaletteStopColors || len(doc.PhoneMicPastelStops) > MaxPaletteStopColors {
			return NewError(ErrInvalidParams, fmt.Sprintf("phoneMicPastelStops must have %d..%d colors", MinPaletteStopColors, MaxPaletteStopColors))
		}
		for ci, c := range doc.PhoneMicPastelStops {
			norm, err := NormalizeHexColor(c)
			if err != nil {
				return NewError(ErrInvalidParams, fmt.Sprintf("phoneMicPastelStops[%d]: %v", ci, err))
			}
			doc.PhoneMicPastelStops[ci] = norm
		}
	}

	for i := range doc.CrossPresets {
		cp := &doc.CrossPresets[i]
		if strings.TrimSpace(cp.ID) == "" || strings.TrimSpace(cp.Name) == "" {
			return NewError(ErrInvalidParams, fmt.Sprintf("crossPresets[%d] requires id and name", i))
		}
		for ci, c := range cp.Palette {
			norm, err := NormalizeHexColor(c)
			if err != nil {
				return NewError(ErrInvalidParams, fmt.Sprintf("crossPresets[%d] palette[%d]: %v", i, ci, err))
			}
			cp.Palette[ci] = norm
		}
	}

	validCat := func(c string) bool {
		switch c {
		case "calm", "rainbow", "dynamic", "holiday":
			return true
		default:
			return false
		}
	}
	for sub, sp := range doc.SubProtocols {
		for si := range sp.Scenes {
			sc := &sp.Scenes[si]
			sc.Name = strings.TrimSpace(sc.Name)
			if sc.Name == "" {
				return NewError(ErrInvalidParams, fmt.Sprintf("subProtocols.%s.scenes[%d] requires name", sub, si))
			}
			if !validCat(sc.Category) {
				return NewError(ErrInvalidParams, fmt.Sprintf("subProtocols.%s.scenes[%d] invalid category %q", sub, si, sc.Category))
			}
			if len(sc.Profiles) == 0 {
				if sc.NativeID <= 0 {
					return NewError(ErrInvalidParams, fmt.Sprintf("subProtocols.%s.scenes[%d] requires nativeId > 0", sub, si))
				}
				for ci, c := range sc.Palette {
					norm, err := NormalizeHexColor(c)
					if err != nil {
						return NewError(ErrInvalidParams, fmt.Sprintf("subProtocols.%s.scenes[%d] palette[%d]: %v", sub, si, ci, err))
					}
					sc.Palette[ci] = norm
				}
			} else {
				for pi := range sc.Profiles {
					pr := &sc.Profiles[pi]
					pr.Name = strings.TrimSpace(pr.Name)
					if pr.NativeID <= 0 || pr.Name == "" {
						return NewError(ErrInvalidParams, fmt.Sprintf("subProtocols.%s.scenes[%d].profiles[%d] requires nativeId > 0 and name", sub, si, pi))
					}
					for ci, c := range pr.Palette {
						norm, err := NormalizeHexColor(c)
						if err != nil {
							return NewError(ErrInvalidParams, fmt.Sprintf("subProtocols.%s.scenes[%d].profiles[%d] palette[%d]: %v", sub, si, pi, ci, err))
						}
						pr.Palette[ci] = norm
					}
				}
			}
		}
	}
	return nil
}

// CompileScenePack merges base + optional overlay + user customPalettes into an immutable ScenePack.
func CompileScenePack(base, overlay *ScenePackDoc, customPalettes []CustomPalette, source string) (*ScenePack, error) {
	if base == nil {
		return nil, NewError(ErrInvalidParams, "nil base scene pack")
	}
	merged := cloneScenePackDoc(*base)
	if overlay != nil {
		if overlay.Version > 0 {
			merged.Version = overlay.Version
		}
		if overlay.Name != "" {
			merged.Name = overlay.Name
		}
		if overlay.UpdatedAt != "" {
			merged.UpdatedAt = overlay.UpdatedAt
		}
		if overlay.SceneDefaults != nil {
			sd := *overlay.SceneDefaults
			merged.SceneDefaults = &sd
		}
		if len(overlay.Palettes) > 0 {
			idxByID := make(map[string]int, len(merged.Palettes))
			for i, p := range merged.Palettes {
				idxByID[p.ID] = i
			}
			for _, op := range overlay.Palettes {
				if idx, ok := idxByID[op.ID]; ok {
					merged.Palettes[idx] = op
				} else {
					idxByID[op.ID] = len(merged.Palettes)
					merged.Palettes = append(merged.Palettes, op)
				}
			}
		}
		if len(overlay.SoftScenes) > 0 {
			idxByID := make(map[int]int, len(merged.SoftScenes))
			for i, ss := range merged.SoftScenes {
				idxByID[ss.NativeID] = i
			}
			for _, oss := range overlay.SoftScenes {
				if idx, ok := idxByID[oss.NativeID]; ok {
					merged.SoftScenes[idx] = oss
				} else {
					idxByID[oss.NativeID] = len(merged.SoftScenes)
					merged.SoftScenes = append(merged.SoftScenes, oss)
				}
			}
		}
		if len(overlay.PhoneMicPastelStops) > 0 {
			merged.PhoneMicPastelStops = append([]string(nil), overlay.PhoneMicPastelStops...)
		}
		if len(overlay.CrossPresets) > 0 {
			merged.CrossPresets = append([]ScenePackCrossPreset(nil), overlay.CrossPresets...)
		}
		if len(overlay.SubProtocols) > 0 {
			if merged.SubProtocols == nil {
				merged.SubProtocols = make(map[string]ScenePackSubProtocol)
			}
			for k, v := range overlay.SubProtocols {
				merged.SubProtocols[k] = v
			}
		}
	}

	// Build palette lookup.
	palMap := make(map[string][]string, len(merged.Palettes))
	for _, p := range merged.Palettes {
		palMap[p.ID] = append([]string(nil), p.Colors...)
	}

	// Verify palette references after merge.
	for _, cp := range merged.CrossPresets {
		if len(cp.Palette) == 0 && cp.PaletteID != "" {
			if _, ok := palMap[cp.PaletteID]; !ok {
				return nil, NewError(ErrInvalidParams, fmt.Sprintf("crossPreset %q references unknown paletteId %q", cp.ID, cp.PaletteID))
			}
		}
	}
	for sub, sp := range merged.SubProtocols {
		for _, sc := range sp.Scenes {
			if len(sc.Profiles) == 0 {
				if len(sc.Palette) == 0 {
					if _, ok := palMap[sc.PaletteID]; !ok {
						return nil, NewError(ErrInvalidParams, fmt.Sprintf("scene %s/%q references unknown paletteId %q", sub, sc.Name, sc.PaletteID))
					}
				}
			} else {
				for _, pr := range sc.Profiles {
					if len(pr.Palette) == 0 {
						if _, ok := palMap[pr.PaletteID]; !ok {
							return nil, NewError(ErrInvalidParams, fmt.Sprintf("profile %s/%q/%q references unknown paletteId %q", sub, sc.Name, pr.Name, pr.PaletteID))
						}
					}
				}
			}
		}
	}

	// Compile software scene stops.
	softStops := make(map[int][]RGB, len(merged.SoftScenes)+len(customPalettes))
	for _, ss := range merged.SoftScenes {
		rgbs := make([]RGB, 0, len(ss.Stops))
		for _, h := range ss.Stops {
			c, err := ParseHexRGB(h)
			if err != nil {
				return nil, NewError(ErrInvalidParams, err.Error())
			}
			rgbs = append(rgbs, c)
		}
		softStops[ss.NativeID] = rgbs
	}

	// Assign/validate custom palettes into softStops (920..949), strictly guaranteeing
	// unique nativeIds so imported packs can never overwrite existing user palettes.
	type validCustom struct {
		id      string
		name    string
		wantNID int
		normHex []string
		rgbs    []RGB
	}
	candidates := make([]validCustom, 0, len(customPalettes))
	for _, cp := range customPalettes {
		if len(candidates) >= MaxCustomPalettes {
			break
		}
		rgbs := make([]RGB, 0, len(cp.Colors))
		normHex := make([]string, 0, len(cp.Colors))
		valid := true
		for _, h := range cp.Colors {
			nh, err := NormalizeHexColor(h)
			if err != nil {
				valid = false
				break
			}
			c, _ := ParseHexRGB(nh)
			normHex = append(normHex, nh)
			rgbs = append(rgbs, c)
		}
		if !valid || len(rgbs) < MinPaletteStopColors {
			continue
		}
		candidates = append(candidates, validCustom{
			id:      cp.ID,
			name:    strings.TrimSpace(cp.Name),
			wantNID: cp.NativeID,
			normHex: normHex,
			rgbs:    rgbs,
		})
	}

	assignedNative := make(map[int]bool, len(candidates))
	finalNID := make([]int, len(candidates))
	// Pass 1: keep valid, non-colliding nativeIds in priority order (existing palettes first).
	for i, c := range candidates {
		if c.wantNID >= CustomPaletteMinID && c.wantNID <= CustomPaletteMaxID && !assignedNative[c.wantNID] {
			assignedNative[c.wantNID] = true
			finalNID[i] = c.wantNID
		}
	}
	// Pass 2: assign free nativeIds for missing, out-of-range, or colliding entries.
	nextFreeNative := func() int {
		for id := CustomPaletteMinID; id <= CustomPaletteMaxID; id++ {
			if !assignedNative[id] {
				assignedNative[id] = true
				return id
			}
		}
		return 0
	}
	cleanCustom := make([]CustomPalette, 0, len(candidates))
	for i, c := range candidates {
		nid := finalNID[i]
		if nid == 0 {
			nid = nextFreeNative()
		}
		if nid == 0 {
			continue
		}
		cleanCustom = append(cleanCustom, CustomPalette{
			ID:       c.id,
			Name:     c.name,
			NativeID: nid,
			Colors:   c.normHex,
		})
		softStops[nid] = c.rgbs
	}
	merged.CustomPalettes = cleanCustom

	phoneStops := make([]RGB, 0, len(merged.PhoneMicPastelStops))
	for _, h := range merged.PhoneMicPastelStops {
		if c, err := ParseHexRGB(h); err == nil {
			phoneStops = append(phoneStops, c)
		}
	}
	if len(phoneStops) == 0 {
		phoneStops = []RGB{{255, 176, 132}, {255, 142, 186}, {180, 158, 255}, {132, 238, 206}}
	}

	sd := SceneDefaults{SpeedPct: 50, IntensityPct: 50, DirectionForward: true, LengthPct: 40, Loop: true}
	if merged.SceneDefaults != nil {
		sd = *merged.SceneDefaults
	}

	if source == "" {
		source = "builtin"
	}
	return &ScenePack{
		doc:            merged,
		source:         source,
		palettesByID:   palMap,
		softStops:      softStops,
		phoneMicStops:  phoneStops,
		sceneDefaults:  sd,
		customPalettes: cleanCustom,
	}, nil
}

// LoadScenePackFromDir loads DataDir/scene-pack.json overlaid on the embedded default pack,
// falling back safely to the built-in pack if the file is absent or corrupt.
func LoadScenePackFromDir(dataDir string, customPalettes []CustomPalette) *ScenePack {
	baseDoc, err := ParseScenePackDoc(defaultScenePackJSON)
	if err != nil {
		return DefaultScenePack()
	}
	if dataDir != "" {
		p := filepath.Join(dataDir, ScenePackFileName)
		if raw, rerr := os.ReadFile(p); rerr == nil && len(raw) > 0 {
			if overlay, perr := ParseScenePackDoc(raw); perr == nil {
				if compiled, cerr := CompileScenePack(baseDoc, overlay, customPalettes, "local"); cerr == nil {
					return compiled
				}
			}
		}
	}
	compiled, err := CompileScenePack(baseDoc, nil, customPalettes, "builtin")
	if err != nil {
		return DefaultScenePack()
	}
	return compiled
}

func cloneScenePackDoc(in ScenePackDoc) ScenePackDoc {
	raw, _ := json.Marshal(in)
	var out ScenePackDoc
	_ = json.Unmarshal(raw, &out)
	return out
}

func (p *ScenePack) Source() string               { return p.source }
func (p *ScenePack) Version() int                 { return p.doc.Version }
func (p *ScenePack) Name() string                 { return p.doc.Name }
func (p *ScenePack) UpdatedAt() string            { return p.doc.UpdatedAt }
func (p *ScenePack) SceneDefaults() SceneDefaults { return p.sceneDefaults }
func (p *ScenePack) PaletteCount() int            { return len(p.doc.Palettes) }

func (p *ScenePack) CustomPalettes() []CustomPalette {
	out := make([]CustomPalette, len(p.customPalettes))
	for i, cp := range p.customPalettes {
		cp.Colors = append([]string(nil), cp.Colors...)
		out[i] = cp
	}
	return out
}

// ExportJSON returns pretty-printed JSON representing the effective scene pack.
func (p *ScenePack) ExportJSON() string {
	b, err := json.MarshalIndent(p.doc, "", "  ")
	if err != nil {
		return string(defaultScenePackJSON)
	}
	return string(b)
}

// SoftSceneStops returns the RGB stop colors for a software scene nativeID.
func (p *ScenePack) SoftSceneStops(nativeID int) []RGB {
	if p != nil {
		if stops := p.softStops[nativeID]; len(stops) >= 2 {
			return stops
		}
		if stops := p.softStops[SoftSceneSunset]; len(stops) >= 2 {
			return stops
		}
	}
	return []RGB{{255, 175, 120}, {255, 138, 170}, {196, 152, 255}, {255, 196, 148}}
}

// HasSoftScene reports whether nativeID has software color stops in this pack.
func (p *ScenePack) HasSoftScene(nativeID int) bool {
	if p == nil {
		return false
	}
	_, ok := p.softStops[nativeID]
	return ok
}

// PhoneMicPastelStops returns RGB stops for phone-mic pastel beat mode.
func (p *ScenePack) PhoneMicPastelStops() []RGB {
	if p != nil && len(p.phoneMicStops) > 0 {
		return p.phoneMicStops
	}
	return []RGB{{255, 176, 132}, {255, 142, 186}, {180, 158, 255}, {132, 238, 206}}
}

func (p *ScenePack) resolveColors(paletteID string, inline []string) []string {
	if len(inline) > 0 {
		return append([]string(nil), inline...)
	}
	if cols, ok := p.palettesByID[paletteID]; ok {
		return append([]string(nil), cols...)
	}
	return []string{"#ff5f57", "#ffb347", "#5ec8f2"}
}

// CrossPresets compiles the cross-brand group presets from the pack.
func (p *ScenePack) CrossPresets() []CrossPreset {
	out := make([]CrossPreset, 0, len(p.doc.CrossPresets))
	for _, cp := range p.doc.CrossPresets {
		m := make(map[string]int, len(cp.Map))
		for k, v := range cp.Map {
			m[k] = v
		}
		out = append(out, CrossPreset{
			ID:       cp.ID,
			Name:     cp.Name,
			Category: cp.Category,
			Palette:  p.resolveColors(cp.PaletteID, cp.Palette),
			Mic:      cp.Mic,
			Map:      m,
		})
	}
	return out
}

func canonicalSubProtocolKey(subProtocol string) string {
	switch subProtocol {
	case "zengge_unified", "zengge_legacy":
		return "zengge_classic"
	case "banlanx_gen1b":
		return "banlanx_gen1"
	default:
		return subProtocol
	}
}

// CatalogForSubProtocol builds the DeviceCatalog for a BLE sub-protocol from this pack,
// injecting user customPalettes into scenes marked appendCustomPalettes.
func (p *ScenePack) CatalogForSubProtocol(subProtocol string) DeviceCatalog {
	key := canonicalSubProtocolKey(subProtocol)
	sp, ok := p.doc.SubProtocols[key]
	if !ok {
		return DeviceCatalog{Scenes: []SceneItem{}, Mic: []MicItem{}}
	}

	scenes := make([]SceneItem, 0, len(sp.Scenes))
	for _, sc := range sp.Scenes {
		if len(sc.Profiles) == 0 {
			scenes = append(scenes, scene(sc.NativeID, sc.Name, sc.Category, p.resolveColors(sc.PaletteID, sc.Palette)))
			continue
		}
		profiles := make([]SceneProfile, 0, len(sc.Profiles)+len(p.customPalettes))
		for _, pr := range sc.Profiles {
			profiles = append(profiles, prof(pr.NativeID, pr.Name, p.resolveColors(pr.PaletteID, pr.Palette)))
		}
		if sc.AppendCustomPalettes && len(p.customPalettes) > 0 {
			for _, cp := range p.customPalettes {
				profiles = append(profiles, prof(cp.NativeID, cp.Name, cp.Colors))
			}
		}
		scenes = append(scenes, sceneProfiles(sc.Name, sc.Category, profiles))
	}

	mics := make([]MicItem, 0, len(sp.Mic)+3)
	for _, m := range sp.Mic {
		mics = append(mics, MicItem{
			ID:            fmt.Sprintf("m%d", m.NativeID),
			NativeID:      m.NativeID,
			Name:          m.Name,
			SupportsColor: m.SupportsColor,
		})
	}
	mics = append(mics, phoneMicItems()...)

	return DeviceCatalog{
		Scenes: scenes,
		Mic:    mics,
	}
}
