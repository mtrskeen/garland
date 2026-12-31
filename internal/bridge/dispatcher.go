// Package bridge implements the JSON-RPC Bridge API dispatcher connecting
// the WebView UI (ui/js/bridge.js) with the native Go Engine.
package bridge

import (
	"context"
	"encoding/json"
	"sync"

	"github.com/mtrskeen/garland/internal/core"
	"github.com/mtrskeen/garland/internal/driver"
	"github.com/mtrskeen/garland/internal/model"
)

// SupportedMethods lists every Bridge API method implemented by Dispatcher
// (must stay in 1:1 sync with ui/js/bridge.js METHODS).
var SupportedMethods = []string{
	"app.getBootstrap",
	"discovery.startScan", "discovery.stopScan",
	"wled.probeHost", "wled.connectAp", "wled.disconnectAp", "wled.openNativeSettings",
	"device.add", "device.remove", "device.rename",
	"device.connect", "device.disconnect",
	"device.setPower", "device.setBrightness", "device.setColor", "device.setCct",
	"device.setScene", "device.setPalette", "device.setPreset", "device.setSegments",
	"device.setHardwareMic", "device.setConfig", "device.probeRawChannel",
	"group.save", "group.delete", "group.apply",
	"favorite.save", "favorite.delete", "favorite.apply",
	"diag.captureDump", "diag.openSession", "diag.closeSession",
	"diag.readChar", "diag.probeWrite", "diag.markReaction", "diag.probeHttp",
	"scenepack.get", "scenepack.import", "scenepack.updateUrl",
	"scenepack.reset", "scenepack.savePalette", "scenepack.deletePalette",
	"app.checkUpdate", "app.installUpdate",
}

// SupportedEvents lists every push event emitted by Dispatcher.
var SupportedEvents = []string{
	"ble.adapterState", "lan.networkState", "scan.discovered", "device.connectionChanged",
	"device.stateChanged", "device.catalogLoaded", "group.partialFailure", "diag.frame",
}

type rpcRequest struct {
	ID     string          `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

type rpcResponse struct {
	ID    string             `json:"id"`
	OK    bool               `json:"ok"`
	Data  any                `json:"data,omitempty"`
	Error *model.BridgeError `json:"error,omitempty"`
}

type rpcEvent struct {
	Event   string `json:"event"`
	Payload any    `json:"payload"`
}

// Dispatcher handles incoming Bridge API JSON messages and pushes events back to UI.
type Dispatcher struct {
	engine *core.Engine
	mu     sync.RWMutex
	send   func(jsonMsg string)
}

// New creates a Bridge Dispatcher bound to engine and registers its push callback.
func New(engine *core.Engine, send func(jsonMsg string)) *Dispatcher {
	d := &Dispatcher{engine: engine, send: send}
	engine.SetEventHandler(func(event string, payload any) {
		raw, err := json.Marshal(rpcEvent{Event: event, Payload: payload})
		if err != nil {
			return
		}
		d.mu.RLock()
		fn := d.send
		d.mu.RUnlock()
		if fn != nil {
			fn(string(raw))
		}
	})
	return d
}

// SetSender replaces the outbound JSON message sink (e.g. WebView callback).
func (d *Dispatcher) SetSender(send func(jsonMsg string)) {
	d.mu.Lock()
	d.send = send
	d.mu.Unlock()
}

// HandleJSON parses a single Bridge API request JSON string and returns the
// serialized response JSON string.
func (d *Dispatcher) HandleJSON(ctx context.Context, rawReq string) string {
	var req rpcRequest
	if err := json.Unmarshal([]byte(rawReq), &req); err != nil {
		return marshalResp(rpcResponse{
			OK:    false,
			Error: model.NewError(model.ErrInvalidParams, "malformed request JSON: "+err.Error()),
		})
	}
	data, err := d.dispatch(ctx, req.Method, req.Params)
	if err != nil {
		return marshalResp(rpcResponse{
			ID:    req.ID,
			OK:    false,
			Error: model.AsBridgeError(err, model.ErrGATTWriteFailed),
		})
	}
	if data == nil {
		data = map[string]any{}
	}
	return marshalResp(rpcResponse{ID: req.ID, OK: true, Data: data})
}

func marshalResp(r rpcResponse) string {
	b, err := json.Marshal(r)
	if err != nil {
		return `{"ok":false,"error":{"code":"INVALID_PARAMS","message":"failed to encode response"}}`
	}
	return string(b)
}

func decodeParams(raw json.RawMessage, dst any) error {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return model.NewError(model.ErrInvalidParams, err.Error())
	}
	return nil
}

func (d *Dispatcher) dispatch(ctx context.Context, method string, raw json.RawMessage) (any, error) {
	switch method {
	case "app.getBootstrap":
		return d.engine.Bootstrap(), nil

	case "discovery.startScan":
		var p struct {
			IncludeUnknown bool `json:"includeUnknown"`
		}
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		return d.engine.StartScan(ctx, p.IncludeUnknown)

	case "discovery.stopScan":
		return map[string]any{}, d.engine.StopScan()

	case "wled.probeHost":
		var p struct {
			Host string `json:"host"`
			Add  *bool  `json:"add"`
		}
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		add := true
		if p.Add != nil {
			add = *p.Add
		}
		return d.engine.ProbeWLEDHost(ctx, p.Host, add)

	case "wled.connectAp":
		var p struct {
			DeviceID   string `json:"deviceId"`
			SSID       string `json:"ssid"`
			Passphrase string `json:"passphrase"`
			Add        *bool  `json:"add"`
		}
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		add := true
		if p.Add != nil {
			add = *p.Add
		}
		return d.engine.ConnectWLEDAP(ctx, p.DeviceID, p.SSID, p.Passphrase, add)

	case "wled.disconnectAp":
		return map[string]any{}, d.engine.DisconnectWLEDAP(ctx)

	case "wled.openNativeSettings":
		var p struct {
			DeviceID string `json:"deviceId"`
		}
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		return d.engine.OpenWLEDNativeSettings(p.DeviceID)

	case "device.add":
		var p struct {
			Address string `json:"address"`
		}
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		return d.engine.AddDevice(ctx, p.Address)

	case "device.remove":
		var p struct {
			DeviceID string `json:"deviceId"`
		}
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		return map[string]any{}, d.engine.RemoveDevice(ctx, p.DeviceID)

	case "device.rename":
		var p struct {
			DeviceID string `json:"deviceId"`
			Name     string `json:"name"`
		}
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		name, err := d.engine.RenameDevice(p.DeviceID, p.Name)
		if err != nil {
			return nil, err
		}
		return map[string]any{"name": name}, nil

	case "device.connect":
		var p struct {
			DeviceID string `json:"deviceId"`
		}
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		return map[string]any{}, d.engine.Connect(ctx, p.DeviceID)

	case "device.disconnect":
		var p struct {
			DeviceID string `json:"deviceId"`
		}
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		return map[string]any{}, d.engine.Disconnect(ctx, p.DeviceID)

	case "device.setPower":
		var p struct {
			DeviceID string `json:"deviceId"`
			On       bool   `json:"on"`
		}
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		return map[string]any{}, d.engine.SetPower(ctx, p.DeviceID, p.On)

	case "device.setBrightness":
		var p struct {
			DeviceID string `json:"deviceId"`
			Pct      int    `json:"pct"`
			Commit   *bool  `json:"commit"`
		}
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		commit := true
		if p.Commit != nil {
			commit = *p.Commit
		}
		return map[string]any{}, d.engine.SetBrightness(ctx, p.DeviceID, p.Pct, commit)

	case "device.setColor":
		var p struct {
			DeviceID string `json:"deviceId"`
			R        uint8  `json:"r"`
			G        uint8  `json:"g"`
			B        uint8  `json:"b"`
			Slot     int    `json:"slot"`
			Commit   *bool  `json:"commit"`
		}
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		commit := true
		if p.Commit != nil {
			commit = *p.Commit
		}
		return map[string]any{}, d.engine.SetColor(ctx, p.DeviceID, p.R, p.G, p.B, p.Slot, commit)

	case "device.setCct":
		var p struct {
			DeviceID      string `json:"deviceId"`
			WarmthPct     int    `json:"warmthPct"`
			BrightnessPct int    `json:"brightnessPct"`
			Commit        *bool  `json:"commit"`
		}
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		commit := true
		if p.Commit != nil {
			commit = *p.Commit
		}
		return map[string]any{}, d.engine.SetCCT(ctx, p.DeviceID, p.WarmthPct, p.BrightnessPct, commit)

	case "device.setScene":
		var p struct {
			DeviceID         string `json:"deviceId"`
			NativeID         *int   `json:"nativeId"`
			SpeedPct         *int   `json:"speedPct"`
			IntensityPct     *int   `json:"intensityPct"`
			DirectionForward *bool  `json:"directionForward"`
			LengthPct        *int   `json:"lengthPct"`
			Paused           *bool  `json:"paused"`
			Loop             *bool  `json:"loop"`
			PaletteID        *int   `json:"paletteId"`
			Commit           *bool  `json:"commit"`
		}
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		return map[string]any{}, d.engine.SetScene(ctx, p.DeviceID, driver.SceneReq{
			NativeID:         p.NativeID,
			SpeedPct:         p.SpeedPct,
			IntensityPct:     p.IntensityPct,
			DirectionForward: p.DirectionForward,
			LengthPct:        p.LengthPct,
			Paused:           p.Paused,
			Loop:             p.Loop,
			PaletteID:        p.PaletteID,
		}, p.Commit)

	case "device.setPalette":
		var p struct {
			DeviceID  string `json:"deviceId"`
			PaletteID int    `json:"paletteId"`
		}
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		return map[string]any{}, d.engine.SetPalette(ctx, p.DeviceID, p.PaletteID)

	case "device.setPreset":
		var p struct {
			DeviceID string `json:"deviceId"`
			PresetID int    `json:"presetId"`
		}
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		return map[string]any{}, d.engine.SetPreset(ctx, p.DeviceID, p.PresetID)

	case "device.setSegments":
		var p struct {
			DeviceID string `json:"deviceId"`
			All      bool   `json:"all"`
			IDs      []int  `json:"ids"`
		}
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		return map[string]any{}, d.engine.SetSegments(ctx, p.DeviceID, p.All, p.IDs)

	case "device.setHardwareMic":
		var p struct {
			DeviceID       string     `json:"deviceId"`
			Enabled        *bool      `json:"enabled"`
			NativeEffectID *int       `json:"nativeEffectId"`
			SensitivityPct *int       `json:"sensitivityPct"`
			PrimaryColor   *model.RGB `json:"primaryColor"`
			SecondaryColor *model.RGB `json:"secondaryColor"`
			PaletteID      *int       `json:"paletteId"`
			BrightnessPct  *int       `json:"brightnessPct"`
			Commit         *bool      `json:"commit"`
		}
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		return map[string]any{}, d.engine.SetHardwareMic(ctx, p.DeviceID, driver.MicReq{
			Enabled:        p.Enabled,
			NativeEffectID: p.NativeEffectID,
			SensitivityPct: p.SensitivityPct,
			PrimaryColor:   p.PrimaryColor,
			SecondaryColor: p.SecondaryColor,
			PaletteID:      p.PaletteID,
			BrightnessPct:  p.BrightnessPct,
		}, p.Commit)

	case "device.setConfig":
		var p struct {
			DeviceID string `json:"deviceId"`
			model.ConfigPatch
		}
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		cfg, err := d.engine.SetConfig(ctx, p.DeviceID, p.ConfigPatch)
		if err != nil {
			return nil, err
		}
		return map[string]any{"config": cfg}, nil

	case "device.probeRawChannel":
		var p core.ProbeRawChannelRequest
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		return d.engine.ProbeRawChannel(ctx, p)

	case "group.save":
		var p struct {
			GroupID string   `json:"groupId"`
			Name    string   `json:"name"`
			Members []string `json:"members"`
		}
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		return d.engine.SaveGroup(p.GroupID, p.Name, p.Members)

	case "group.delete":
		var p struct {
			GroupID string `json:"groupId"`
		}
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		return map[string]any{}, d.engine.DeleteGroup(p.GroupID)

	case "group.apply":
		var p core.GroupApplyRequest
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		failed, err := d.engine.ApplyGroup(ctx, p)
		if err != nil {
			return nil, err
		}
		return map[string]any{"failed": failed}, nil

	case "favorite.save":
		var p struct {
			Name   string               `json:"name"`
			Target model.FavoriteTarget `json:"target"`
		}
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		return d.engine.SaveFavorite(p.Name, p.Target)

	case "favorite.delete":
		var p struct {
			FavoriteID string `json:"favoriteId"`
		}
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		return map[string]any{}, d.engine.DeleteFavorite(p.FavoriteID)

	case "favorite.apply":
		var p struct {
			FavoriteID string `json:"favoriteId"`
		}
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		return map[string]any{}, d.engine.ApplyFavorite(ctx, p.FavoriteID)

	case "diag.captureDump":
		var p struct {
			DeviceID string `json:"deviceId"`
			Share    bool   `json:"share"`
		}
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		return d.engine.CaptureDump(ctx, p.DeviceID, p.Share)

	case "diag.openSession":
		var p struct {
			DeviceID string `json:"deviceId"`
			Address  string `json:"address"`
		}
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		addr := p.DeviceID
		if addr == "" {
			addr = p.Address
		}
		return d.engine.OpenDiagSession(ctx, addr)

	case "diag.closeSession":
		var p struct {
			DeviceID string `json:"deviceId"`
			Address  string `json:"address"`
		}
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		addr := p.DeviceID
		if addr == "" {
			addr = p.Address
		}
		return map[string]any{}, d.engine.CloseDiagSession(addr)

	case "diag.readChar":
		var p struct {
			DeviceID    string `json:"deviceId"`
			ServiceUUID string `json:"serviceUuid"`
			CharUUID    string `json:"charUuid"`
		}
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		return d.engine.ReadDiagChar(ctx, p.DeviceID, p.ServiceUUID, p.CharUUID)

	case "diag.probeWrite":
		var p core.ProbeWriteRequest
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		return d.engine.ProbeDiagWrite(ctx, p)

	case "diag.markReaction":
		var p core.MarkReactionRequest
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		return d.engine.MarkDiagReaction(p)

	case "diag.probeHttp":
		var p struct {
			Host string `json:"host"`
		}
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		return d.engine.ProbeDiagHTTP(ctx, p.Host)

	case "scenepack.get":
		var p struct {
			Share bool `json:"share"`
		}
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		return d.engine.GetScenePack(p.Share)

	case "scenepack.import":
		var p struct {
			JSON string `json:"json"`
		}
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		return d.engine.ImportScenePack(p.JSON)

	case "scenepack.updateUrl":
		var p struct {
			URL string `json:"url"`
		}
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		return d.engine.UpdateScenePackFromURL(ctx, p.URL)

	case "scenepack.reset":
		var p struct {
			KeepCustom *bool `json:"keepCustom"`
		}
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		keep := true
		if p.KeepCustom != nil {
			keep = *p.KeepCustom
		}
		return d.engine.ResetScenePack(keep)

	case "scenepack.savePalette":
		var p struct {
			ID     string   `json:"id"`
			Name   string   `json:"name"`
			Colors []string `json:"colors"`
		}
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		return d.engine.SaveCustomPalette(p.ID, p.Name, p.Colors)

	case "scenepack.deletePalette":
		var p struct {
			ID string `json:"id"`
		}
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		return d.engine.DeleteCustomPalette(p.ID)

	case "app.checkUpdate":
		var p struct {
			Force bool   `json:"force"`
			Repo  string `json:"repo"`
		}
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		return d.engine.CheckAppUpdate(ctx, p.Force, p.Repo)

	case "app.installUpdate":
		var p struct {
			ApkURL    string `json:"apkUrl"`
			SHA256URL string `json:"sha256Url"`
		}
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		return d.engine.InstallAppUpdate(ctx, p.ApkURL, p.SHA256URL)

	default:
		return nil, model.NewError(model.ErrInvalidParams, "unknown method "+method)
	}
}
