package core

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/mtrskeen/garland/internal/model"
	"github.com/mtrskeen/garland/internal/store"
)

func (e *Engine) activeScenePack() *model.ScenePack {
	e.mu.RLock()
	p := e.scenePack
	e.mu.RUnlock()
	if p == nil {
		return model.DefaultScenePack()
	}
	return p
}

func (e *Engine) scenePackFilePath() string {
	if e.dataDir == "" {
		return ""
	}
	return filepath.Join(e.dataDir, model.ScenePackFileName)
}

func (e *Engine) scenePackInfoLocked(includeJSON bool) map[string]any {
	p := e.scenePack
	if p == nil {
		p = model.DefaultScenePack()
	}
	u := e.scenePackURL
	if u == "" {
		u = model.DefaultScenePackURL
	}
	res := map[string]any{
		"schema":         model.ScenePackSchema,
		"version":        p.Version(),
		"name":           p.Name(),
		"source":         p.Source(),
		"updatedAt":      p.UpdatedAt(),
		"url":            u,
		"defaultUrl":     model.DefaultScenePackURL,
		"paletteCount":   p.PaletteCount(),
		"customPalettes": p.CustomPalettes(),
		"sceneDefaults":  p.SceneDefaults(),
	}
	if includeJSON {
		res["json"] = p.ExportJSON()
	}
	return res
}

// GetScenePack returns active ScenePack metadata, custom palettes, and full JSON export.
// When share is true, invokes the platform share sheet with the exported scene-pack.json.
func (e *Engine) GetScenePack(share bool) (map[string]any, error) {
	e.mu.RLock()
	res := e.scenePackInfoLocked(true)
	e.mu.RUnlock()
	if share && e.net != nil {
		if j, ok := res["json"].(string); ok {
			if err := e.net.ShareText("Garland scene-pack.json", j); err != nil {
				return nil, err
			}
		}
	}
	return res, nil
}

// ImportScenePack strictly validates a JSON scene pack, persists it atomically to
// DataDir/scene-pack.json, hot-reloads device catalogs, and notifies the UI.
func (e *Engine) ImportScenePack(rawJSON string) (map[string]any, error) {
	raw := []byte(strings.TrimSpace(rawJSON))
	overlay, err := model.ParseScenePackDoc(raw)
	if err != nil {
		return nil, err
	}
	baseDoc, err := model.ParseScenePackDoc(model.DefaultScenePackBytes())
	if err != nil {
		return nil, err
	}

	e.mu.RLock()
	customs := append([]model.CustomPalette(nil), e.customPalettes...)
	e.mu.RUnlock()

	// If the imported pack includes customPalettes, merge any new ones cleanly.
	if len(overlay.CustomPalettes) > 0 {
		customs = mergeImportedCustomPalettes(customs, overlay.CustomPalettes)
	}

	compiled, err := model.CompileScenePack(baseDoc, overlay, customs, "local")
	if err != nil {
		return nil, err
	}
	if err := writeAtomicFile(e.scenePackFilePath(), raw); err != nil {
		return nil, model.NewError(model.ErrGATTWriteFailed, "save scene-pack.json: "+err.Error())
	}

	if len(overlay.CustomPalettes) > 0 {
		persistedCustoms := compiled.CustomPalettes()
		if err := e.store.Update(func(s *store.Snapshot) error {
			s.CustomPalettes = persistedCustoms
			return nil
		}); err != nil {
			return nil, model.NewError(model.ErrGATTWriteFailed, err.Error())
		}
		e.mu.Lock()
		e.customPalettes = persistedCustoms
		e.mu.Unlock()
	}

	e.applyCompiledScenePack(compiled)

	e.mu.RLock()
	res := e.scenePackInfoLocked(false)
	e.mu.RUnlock()
	return res, nil
}

// UpdateScenePackFromURL downloads a scene-pack.json strictly over HTTPS (<= 512 KB, 10 s timeout)
// using the validated public internet network (never routed into offline WLED-AP).
func (e *Engine) UpdateScenePackFromURL(ctx context.Context, rawURL string) (map[string]any, error) {
	uStr := strings.TrimSpace(rawURL)
	if uStr == "" {
		e.mu.RLock()
		uStr = e.scenePackURL
		e.mu.RUnlock()
	}
	if uStr == "" {
		uStr = model.DefaultScenePackURL
	}
	parsed, err := url.Parse(uStr)
	if err != nil || !strings.EqualFold(parsed.Scheme, "https") || parsed.Host == "" {
		return nil, model.NewError(model.ErrInvalidParams, "only https:// URLs are allowed for scene pack updates")
	}
	if parsed.User != nil {
		return nil, model.NewError(model.ErrInvalidParams, "credentials in URL are not allowed")
	}

	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, uStr, nil)
	if err != nil {
		return nil, model.NewError(model.ErrInvalidParams, err.Error())
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Garland/"+appVersion)

	baseClient := e.net.PublicHTTPClient()
	dlClient := &http.Client{
		Transport: baseClient.Transport,
		Timeout:   10 * time.Second,
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			if !strings.EqualFold(r.URL.Scheme, "https") || r.URL.Host == "" || r.URL.User != nil {
				return model.NewError(model.ErrInvalidParams, "scene pack redirect must use https:// without credentials")
			}
			return nil
		},
	}
	resp, err := dlClient.Do(req)
	if err != nil {
		return nil, model.NewError(model.ErrLANUnavailable, "failed to download scene pack: "+err.Error())
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, model.NewError(model.ErrLANUnavailable, fmt.Sprintf("scene pack server returned HTTP %d", resp.StatusCode))
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, model.MaxScenePackBytes+1))
	if err != nil {
		return nil, model.NewError(model.ErrLANUnavailable, "failed to read scene pack: "+err.Error())
	}
	if len(body) > model.MaxScenePackBytes {
		return nil, model.NewError(model.ErrInvalidParams, fmt.Sprintf("scene pack exceeds %d KB limit", model.MaxScenePackBytes/1024))
	}

	res, err := e.ImportScenePack(string(body))
	if err != nil {
		return nil, err
	}
	if err := e.store.Update(func(s *store.Snapshot) error {
		s.ScenePackURL = uStr
		return nil
	}); err != nil {
		return nil, model.NewError(model.ErrGATTWriteFailed, err.Error())
	}
	e.mu.Lock()
	e.scenePackURL = uStr
	res = e.scenePackInfoLocked(false)
	e.mu.Unlock()
	return res, nil
}

// ResetScenePack removes DataDir/scene-pack.json and reverts to the embedded offline catalog.
// By default keepCustom is true so user-created customPalettes are preserved.
func (e *Engine) ResetScenePack(keepCustom bool) (map[string]any, error) {
	if p := e.scenePackFilePath(); p != "" {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			return nil, model.NewError(model.ErrGATTWriteFailed, err.Error())
		}
	}
	if !keepCustom {
		if err := e.store.Update(func(s *store.Snapshot) error {
			s.CustomPalettes = []model.CustomPalette{}
			return nil
		}); err != nil {
			return nil, model.NewError(model.ErrGATTWriteFailed, err.Error())
		}
		e.mu.Lock()
		e.customPalettes = []model.CustomPalette{}
		e.mu.Unlock()
	}

	e.mu.RLock()
	customs := append([]model.CustomPalette(nil), e.customPalettes...)
	e.mu.RUnlock()

	baseDoc, err := model.ParseScenePackDoc(model.DefaultScenePackBytes())
	if err != nil {
		return nil, err
	}
	compiled, err := model.CompileScenePack(baseDoc, nil, customs, "builtin")
	if err != nil {
		return nil, err
	}
	e.applyCompiledScenePack(compiled)

	e.mu.RLock()
	res := e.scenePackInfoLocked(false)
	e.mu.RUnlock()
	return res, nil
}

// SaveCustomPalette creates or updates a user color palette (2..6 HEX colors)
// and immediately injects it into Symphony and soft-crossfade scene profiles.
func (e *Engine) SaveCustomPalette(id, name string, colors []string) (map[string]any, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, model.NewError(model.ErrInvalidParams, "palette name is required")
	}
	if len([]rune(name)) > 40 {
		name = string([]rune(name)[:40])
	}
	if len(colors) < 2 || len(colors) > 6 {
		return nil, model.NewError(model.ErrInvalidParams, "custom palette requires 2..6 colors")
	}
	norm := make([]string, 0, len(colors))
	for _, c := range colors {
		h, err := model.NormalizeHexColor(c)
		if err != nil {
			return nil, model.NewError(model.ErrInvalidParams, err.Error())
		}
		norm = append(norm, h)
	}

	e.mu.RLock()
	cur := append([]model.CustomPalette(nil), e.customPalettes...)
	e.mu.RUnlock()

	id = strings.TrimSpace(id)
	var saved model.CustomPalette
	updated := false
	for i := range cur {
		if id != "" && cur[i].ID == id {
			cur[i].Name = name
			cur[i].Colors = norm
			saved = cur[i]
			updated = true
			break
		}
	}
	if !updated {
		if len(cur) >= model.MaxCustomPalettes {
			return nil, model.NewError(model.ErrInvalidParams, "maximum custom palettes reached")
		}
		used := make(map[int]bool, len(cur))
		for _, cp := range cur {
			used[cp.NativeID] = true
		}
		nid := 0
		for cand := model.CustomPaletteMinID; cand <= model.CustomPaletteMaxID; cand++ {
			if !used[cand] {
				nid = cand
				break
			}
		}
		if nid == 0 {
			return nil, model.NewError(model.ErrInvalidParams, "no custom palette slots available")
		}
		if id == "" {
			id = fmt.Sprintf("cp_%d", time.Now().UnixNano())
		}
		saved = model.CustomPalette{
			ID:       id,
			Name:     name,
			NativeID: nid,
			Colors:   norm,
		}
		cur = append(cur, saved)
	}

	if err := e.store.Update(func(s *store.Snapshot) error {
		s.CustomPalettes = cur
		return nil
	}); err != nil {
		return nil, model.NewError(model.ErrGATTWriteFailed, err.Error())
	}
	e.mu.Lock()
	e.customPalettes = cur
	e.mu.Unlock()

	compiled := model.LoadScenePackFromDir(e.dataDir, cur)
	e.applyCompiledScenePack(compiled)

	e.mu.RLock()
	res := e.scenePackInfoLocked(false)
	e.mu.RUnlock()
	res["palette"] = saved
	return res, nil
}

// DeleteCustomPalette removes a user-created color palette and updates catalogs.
func (e *Engine) DeleteCustomPalette(id string) (map[string]any, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, model.NewError(model.ErrInvalidParams, "palette id is required")
	}

	e.mu.RLock()
	cur := make([]model.CustomPalette, 0, len(e.customPalettes))
	found := false
	for _, cp := range e.customPalettes {
		if cp.ID == id {
			found = true
			continue
		}
		cur = append(cur, cp)
	}
	e.mu.RUnlock()
	if !found {
		return nil, model.NewError(model.ErrInvalidParams, "palette not found")
	}

	if err := e.store.Update(func(s *store.Snapshot) error {
		s.CustomPalettes = cur
		return nil
	}); err != nil {
		return nil, model.NewError(model.ErrGATTWriteFailed, err.Error())
	}
	e.mu.Lock()
	e.customPalettes = cur
	e.mu.Unlock()

	compiled := model.LoadScenePackFromDir(e.dataDir, cur)
	e.applyCompiledScenePack(compiled)

	e.mu.RLock()
	res := e.scenePackInfoLocked(false)
	e.mu.RUnlock()
	return res, nil
}

func (e *Engine) applyCompiledScenePack(pack *model.ScenePack) {
	e.mu.Lock()
	e.scenePack = pack
	e.presets = pack.CrossPresets()
	rts := make([]*deviceRuntime, 0, len(e.order))
	for _, id := range e.order {
		if rt := e.devices[id]; rt != nil {
			rts = append(rts, rt)
		}
	}
	e.mu.Unlock()

	for _, rt := range rts {
		rt.mu.Lock()
		if rt.dev.Family == model.FamilyWLED {
			rt.mu.Unlock()
			continue
		}
		cat := pack.CatalogForSubProtocol(rt.dev.SubProtocol)
		if !rt.dev.Caps.SupportsHardwareMic {
			cat.Mic = []model.MicItem{}
		}
		rt.dev.Catalog = cat
		id := rt.dev.ID
		scenes := cat.Scenes
		mics := cat.Mic
		rt.mu.Unlock()
		e.emit("device.catalogLoaded", map[string]any{"deviceId": id, "kind": "scenes", "items": scenes})
		e.emit("device.catalogLoaded", map[string]any{"deviceId": id, "kind": "mic", "items": mics})
	}
}

func mergeImportedCustomPalettes(existing, imported []model.CustomPalette) []model.CustomPalette {
	out := append([]model.CustomPalette(nil), existing...)
	byID := make(map[string]int, len(out))
	for i, cp := range out {
		byID[cp.ID] = i
	}
	for _, imp := range imported {
		if imp.ID == "" {
			imp.ID = fmt.Sprintf("cp_imp_%d", len(out)+1)
		}
		if idx, ok := byID[imp.ID]; ok {
			out[idx].Name = imp.Name
			out[idx].Colors = append([]string(nil), imp.Colors...)
		} else if len(out) < model.MaxCustomPalettes {
			byID[imp.ID] = len(out)
			out = append(out, imp)
		}
	}
	return out
}

func writeAtomicFile(path string, data []byte) error {
	if path == "" {
		return nil
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".scene-pack-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}
