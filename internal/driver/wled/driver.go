// Package wled implements the HTTP JSON + live WebSocket driver for WLED
// controllers (ESP8266 / ESP32) in both home LAN and standalone WLED-AP modes.
package wled

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mtrskeen/garland/internal/colororder"
	"github.com/mtrskeen/garland/internal/driver"
	"github.com/mtrskeen/garland/internal/model"
	"github.com/mtrskeen/garland/internal/transport"
)

const (
	DefaultAPSSID = "WLED-AP"
	DefaultAPPass = "wled1234"
	PrimaryAPIP   = "4.3.2.1"
	FallbackAPIP  = "192.168.4.1"
)

// ProbeResult holds the response of probing a WLED host via GET /json.
type ProbeResult struct {
	Host     string
	IP       string
	Info     model.WledInfo
	RawInfo  map[string]any
	RawState map[string]any
	Effects  []string
	Palettes []string
	Name     string
}

// Driver manages HTTP JSON and live WebSocket communication with one WLED controller.
type Driver struct {
	mu      *sync.Mutex
	dev     *model.Device
	net     transport.NetAdapter
	frames  *transport.FrameLog
	hooks   driver.Hooks
	rawCfg  map[string]any
	rawInfo map[string]any
	rawSt   map[string]any

	wsCancel context.CancelFunc
	wsDone   chan struct{}
	ws       *wsConn
}

func New(dev *model.Device, netAdapter transport.NetAdapter, frames *transport.FrameLog, hooks driver.Hooks) *Driver {
	mu := hooks.Lock
	if mu == nil {
		mu = &sync.Mutex{}
	}
	return &Driver{
		mu:     mu,
		dev:    dev,
		net:    netAdapter,
		frames: frames,
		hooks:  hooks,
	}
}

// BaseURL builds the http:// URL for a WLED host/IP (preserving explicit scheme or port).
func BaseURL(host string) string {
	h := strings.TrimSpace(host)
	h = strings.TrimRight(h, "/")
	if strings.HasPrefix(h, "http://") || strings.HasPrefix(h, "https://") {
		return h
	}
	return "http://" + h
}

func wsURLFromHTTP(base string) string {
	if strings.HasPrefix(base, "https://") {
		return "wss://" + strings.TrimPrefix(base, "https://") + "/ws"
	}
	return "ws://" + strings.TrimPrefix(base, "http://") + "/ws"
}

// ProbeHost checks whether a WLED controller responds at host (which may be a
// comma-separated list of AP gateway candidates, plus primary+fallback AP IPs).
func ProbeHost(ctx context.Context, client *http.Client, host string, isAP bool) (*ProbeResult, error) {
	seen := make(map[string]bool)
	var candidates []string
	addCand := func(c string) {
		c = strings.TrimSpace(c)
		if c != "" && !seen[c] {
			seen[c] = true
			candidates = append(candidates, c)
		}
	}
	for _, part := range strings.Split(host, ",") {
		addCand(part)
	}
	if isAP {
		addCand(PrimaryAPIP)
		addCand(FallbackAPIP)
	}
	if len(candidates) == 0 {
		return nil, model.NewError(model.ErrInvalidParams, "WLED host is empty")
	}

	var lastErr error
	for _, cand := range candidates {
		if cand == "" {
			continue
		}
		candCtx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
		res, err := probeSingle(candCtx, client, cand)
		cancel()
		if err == nil {
			return res, nil
		}
		lastErr = err
	}
	if lastErr == nil {
		return nil, model.NewError(model.ErrWLEDHostUnreachable, "empty WLED host")
	}
	return nil, model.NewError(model.ErrWLEDHostUnreachable, fmt.Sprintf("checked %s: %v", strings.Join(candidates, ", "), lastErr))
}

func probeSingle(ctx context.Context, client *http.Client, host string) (*ProbeResult, error) {
	base := BaseURL(host)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/json", nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d from %s/json", resp.StatusCode, base)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if err != nil {
		return nil, err
	}

	var doc struct {
		State    map[string]any `json:"state"`
		Info     map[string]any `json:"info"`
		Effects  []string       `json:"effects"`
		Palettes []string       `json:"palettes"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("invalid WLED JSON: %w", err)
	}
	if doc.Info == nil && doc.State == nil {
		return nil, fmt.Errorf("response from %s is not WLED /json", host)
	}

	info := parseWledInfo(doc.Info)
	name := strField(doc.Info, "name")
	if name == "" {
		name = "WLED"
	}
	stripped := strings.TrimRight(strings.TrimPrefix(strings.TrimPrefix(host, "http://"), "https://"), "/")
	ip := strField(doc.Info, "ip")
	if ip == "" || strings.Contains(stripped, ":") {
		ip = stripped
	}
	return &ProbeResult{
		Host:     host,
		IP:       ip,
		Info:     info,
		RawInfo:  doc.Info,
		RawState: doc.State,
		Effects:  doc.Effects,
		Palettes: doc.Palettes,
		Name:     name,
	}, nil
}

func (d *Driver) endpoint() (base string, isAP bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	m := d.dev.State.TransportMeta
	cfg := d.dev.Config.WledConn
	if (m != nil && m.WledMode == "ap") || (cfg != nil && cfg.Mode == "ap") {
		ip := PrimaryAPIP
		if m != nil && m.IP != "" {
			ip = m.IP
		} else if cfg != nil && cfg.ApIP != "" {
			ip = cfg.ApIP
		}
		return BaseURL(ip), true
	}
	host := ""
	if m != nil && m.IP != "" {
		host = m.IP
	} else if m != nil && m.Host != "" {
		host = m.Host
	} else if cfg != nil && cfg.Host != "" {
		host = cfg.Host
	}
	return BaseURL(host), false
}

func (d *Driver) httpClient(isAP bool) *http.Client {
	if d.net != nil {
		return d.net.HTTPClient(isAP)
	}
	return &http.Client{Timeout: 5 * time.Second}
}

func (d *Driver) Connect(ctx context.Context) error {
	base, isAP := d.endpoint()
	host := strings.TrimPrefix(strings.TrimPrefix(base, "http://"), "https://")

	if isAP {
		d.mu.Lock()
		ssid := DefaultAPSSID
		pass := ""
		hasSavedConn := false
		if d.dev.Config.WledConn != nil {
			hasSavedConn = true
			if d.dev.Config.WledConn.ApSsid != "" {
				ssid = d.dev.Config.WledConn.ApSsid
			}
			pass = d.dev.Config.WledConn.ApPassphrase
		} else if d.dev.State.TransportMeta != nil && d.dev.State.TransportMeta.ApSsid != "" {
			ssid = d.dev.State.TransportMeta.ApSsid
		}
		if pass == "" && !hasSavedConn && strings.EqualFold(ssid, DefaultAPSSID) {
			pass = DefaultAPPass
		}
		apJoined := d.dev.State.TransportMeta != nil && d.dev.State.TransportMeta.ApJoined
		d.mu.Unlock()

		if !apJoined && d.net != nil {
			apIP, err := d.net.ConnectAP(ctx, ssid, pass)
			if err != nil {
				return model.NewError(model.ErrWLEDAPConnectFailed, err.Error())
			}
			if apIP != "" {
				host = apIP
			}
		}
	}

	res, err := ProbeHost(ctx, d.httpClient(isAP), host, isAP)
	if err != nil {
		d.mu.Lock()
		if isAP {
			d.dev.State.Connection = model.ConnDisconnected
		} else {
			d.dev.State.Connection = model.ConnUnreachableLAN
		}
		conn := d.dev.State.Connection
		d.mu.Unlock()
		if d.hooks.OnConnChanged != nil {
			d.hooks.OnConnChanged(d.dev.ID, conn)
		}
		return err
	}

	d.mu.Lock()
	if d.dev.State.TransportMeta == nil {
		d.dev.State.TransportMeta = &model.TransportMeta{Kind: "wifi"}
	}
	if isAP {
		d.dev.State.TransportMeta.WledMode = "ap"
		d.dev.State.TransportMeta.ApJoined = true
		d.dev.State.TransportMeta.IP = res.IP
	} else {
		d.dev.State.TransportMeta.IP = res.IP
		if d.dev.State.TransportMeta.Host == "" {
			d.dev.State.TransportMeta.Host = res.Host
		}
	}
	d.dev.Info = &res.Info
	d.rawInfo = res.RawInfo
	d.rawSt = res.RawState
	d.dev.State.Connection = model.ConnReady
	d.dev.State.LastSeenMs = time.Now().UnixMilli()
	d.mu.Unlock()

	if res.RawState != nil {
		d.applyWledStateMap(res.RawState)
	}

	// Load catalogs (/json/eff + /json/fxdata, /json/pal, /presets.json) and /json/cfg.
	d.loadCatalogsAndCfg(ctx, res.Effects, res.Palettes)

	// Start live WebSocket reader with auto-reconnect.
	d.startWSLoop()

	d.mu.Lock()
	st := d.dev.State.Clone()
	var info *model.WledInfo
	if d.dev.Info != nil {
		cp := *d.dev.Info
		info = &cp
	}
	d.mu.Unlock()
	if d.hooks.OnConnChanged != nil {
		d.hooks.OnConnChanged(d.dev.ID, model.ConnReady)
	}
	if d.hooks.OnInfoUpdated != nil && info != nil {
		d.hooks.OnInfoUpdated(d.dev.ID, info)
	}
	if d.hooks.OnStateChanged != nil {
		d.hooks.OnStateChanged(d.dev.ID, st)
	}
	return nil
}

func (d *Driver) Disconnect(_ context.Context) error {
	d.stopWSLoop()
	d.mu.Lock()
	d.dev.State.Connection = model.ConnDisconnected
	if d.dev.State.TransportMeta != nil {
		d.dev.State.TransportMeta.WS = false
	}
	d.mu.Unlock()
	if d.hooks.OnConnChanged != nil {
		d.hooks.OnConnChanged(d.dev.ID, model.ConnDisconnected)
	}
	return nil
}

func (d *Driver) startWSLoop() {
	d.stopWSLoop()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	d.mu.Lock()
	d.wsCancel = cancel
	d.wsDone = done
	d.mu.Unlock()

	go func() {
		defer close(done)
		backoff := 500 * time.Millisecond
		for {
			if ctx.Err() != nil {
				return
			}
			base, isAP := d.endpoint()
			wsURL := wsURLFromHTTP(base)
			var dialFn func(ctx context.Context, network, addr string) (net.Conn, error)
			if d.net != nil {
				dialFn = d.net.DialContext(isAP)
			}
			dialCtx, dialCancel := context.WithTimeout(ctx, 4*time.Second)
			conn, err := dialWS(dialCtx, wsURL, dialFn)
			dialCancel()
			if err != nil {
				d.setWSLive(false)
				select {
				case <-ctx.Done():
					return
				case <-time.After(backoff):
					if backoff < 10*time.Second {
						backoff *= 2
					}
				}
				continue
			}

			backoff = 500 * time.Millisecond
			d.mu.Lock()
			d.ws = conn
			d.mu.Unlock()
			d.setWSLive(true)

			// Close conn cleanly when context cancels.
			stopWatcher := make(chan struct{})
			go func() {
				select {
				case <-ctx.Done():
					_ = conn.Close()
				case <-stopWatcher:
				}
			}()

			for {
				msg, err := conn.ReadText()
				if err != nil {
					break
				}
				if d.frames != nil {
					d.frames.Record(d.dev.ID, "RX", "WS", msg, true, "WebSocket push")
				}
				d.handleWSMessage(msg)
			}
			close(stopWatcher)
			_ = conn.Close()
			d.mu.Lock()
			if d.ws == conn {
				d.ws = nil
			}
			d.mu.Unlock()
			d.setWSLive(false)

			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
			}
		}
	}()
}

func (d *Driver) stopWSLoop() {
	d.mu.Lock()
	cancel := d.wsCancel
	done := d.wsDone
	ws := d.ws
	d.wsCancel = nil
	d.wsDone = nil
	d.ws = nil
	d.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if ws != nil {
		_ = ws.Close()
	}
	if done != nil {
		<-done
	}
}

func (d *Driver) setWSLive(live bool) {
	d.mu.Lock()
	if d.dev.State.TransportMeta != nil {
		cp := *d.dev.State.TransportMeta
		cp.WS = live
		d.dev.State.TransportMeta = &cp
	}
	d.mu.Unlock()
}

func (d *Driver) handleWSMessage(raw []byte) {
	var doc struct {
		State map[string]any `json:"state"`
		Info  map[string]any `json:"info"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return
	}
	if doc.Info != nil {
		info := parseWledInfo(doc.Info)
		d.mu.Lock()
		d.dev.Info = &info
		d.rawInfo = doc.Info
		d.mu.Unlock()
		if d.hooks.OnInfoUpdated != nil {
			d.hooks.OnInfoUpdated(d.dev.ID, &info)
		}
	}
	if doc.State != nil {
		d.mu.Lock()
		d.rawSt = doc.State
		d.mu.Unlock()
		d.applyWledStateMap(doc.State)
		d.mu.Lock()
		st := d.dev.State.Clone()
		d.mu.Unlock()
		if d.hooks.OnStateChanged != nil {
			d.hooks.OnStateChanged(d.dev.ID, st)
		}
	}
}

func (d *Driver) loadCatalogsAndCfg(ctx context.Context, effects, palettes []string) {
	base, isAP := d.endpoint()
	client := d.httpClient(isAP)

	if len(effects) == 0 {
		_ = getJSON(ctx, client, base+"/json/eff", &effects)
	}
	if len(palettes) == 0 {
		_ = getJSON(ctx, client, base+"/json/pal", &palettes)
	}
	var fxdata []string
	_ = getJSON(ctx, client, base+"/json/fxdata", &fxdata)

	scenes, mics := buildEffectCatalog(effects, fxdata)
	pals := buildPaletteCatalog(palettes)

	var rawPresets map[string]map[string]any
	_ = getJSON(ctx, client, base+"/presets.json", &rawPresets)
	presets := buildPresetCatalog(rawPresets)

	d.mu.Lock()
	d.dev.Catalog.Scenes = scenes
	d.dev.Catalog.Mic = mics
	d.dev.Catalog.Palettes = pals
	d.dev.Catalog.Presets = presets
	d.dev.Caps.SupportsHardwareMic = len(mics) > 0
	d.dev.Caps.SupportsMicColor = len(mics) > 0
	d.dev.Caps.SupportsMicBrightness = len(mics) > 0
	d.mu.Unlock()

	if d.hooks.OnCatalogLoaded != nil {
		d.hooks.OnCatalogLoaded(d.dev.ID, "scenes", scenes)
		d.hooks.OnCatalogLoaded(d.dev.ID, "mic", mics)
		d.hooks.OnCatalogLoaded(d.dev.ID, "palettes", pals)
		d.hooks.OnCatalogLoaded(d.dev.ID, "presets", presets)
	}

	// Read /json/cfg to populate LED count, colorOrder, maxPowerMa, boot settings.
	var cfgMap map[string]any
	if err := getJSON(ctx, client, base+"/json/cfg", &cfgMap); err == nil && cfgMap != nil {
		d.mu.Lock()
		d.rawCfg = cfgMap
		d.parseCfgLocked(cfgMap)
		cfg := d.dev.Config
		d.mu.Unlock()
		if d.hooks.OnConfigSynced != nil {
			d.hooks.OnConfigSynced(d.dev.ID, cfg)
		}
	}
}

func (d *Driver) parseCfgLocked(cfg map[string]any) {
	if hw, ok := mapField(cfg, "hw"); ok {
		if led, ok := mapField(hw, "led"); ok {
			if total, ok := intField(led, "total"); ok && total > 0 {
				d.dev.Config.LEDCount = total
			}
			if maxpwr, ok := intField(led, "maxpwr"); ok {
				d.dev.Config.MaxPowerMa = maxpwr
			}
			if ins, ok := sliceField(led, "ins"); ok && len(ins) > 0 {
				if first, ok := ins[0].(map[string]any); ok {
					if l, ok := intField(first, "len"); ok && l > 0 {
						d.dev.Config.LEDCount = l
					}
					if ord, ok := intField(first, "order"); ok {
						isRGBW := boolField(first, "rgbw")
						swap, _ := intField(first, "swap")
						d.dev.Config.ColorOrder = colororder.FromWLEDCode(ord, isRGBW, swap)
						if isRGBW {
							d.dev.Caps.SupportsWhite = true
						}
					}
				}
			}
		}
	}
	if def, ok := mapField(cfg, "def"); ok {
		if on, has := boolFieldOk(def, "on"); has {
			d.dev.Config.BootOn = on
		}
		if bri, ok := intField(def, "bri"); ok {
			d.dev.Config.BootBrightness = int(math.Round(float64(bri) * 100.0 / 255.0))
		}
		if ps, ok := intField(def, "ps"); ok {
			d.dev.Config.BootPresetID = ps
		}
	}
}

func (d *Driver) applyWledStateMap(st map[string]any) {
	d.mu.Lock()
	defer d.mu.Unlock()

	if on, ok := boolFieldOk(st, "on"); ok {
		d.dev.State.Power = on
	}
	if bri, ok := intField(st, "bri"); ok {
		d.dev.State.Brightness = int(math.Round(float64(bri) * 100.0 / 255.0))
	}
	if ps, ok := intField(st, "ps"); ok {
		if ps > 0 {
			p := ps
			d.dev.State.ActivePresetID = &p
			d.dev.State.ActiveMode = model.ModePreset
		} else {
			d.dev.State.ActivePresetID = nil
		}
	}
	if nl, ok := mapField(st, "nl"); ok {
		on := boolField(nl, "on")
		dur, _ := intField(nl, "dur")
		if dur <= 0 {
			dur = 30
		}
		d.dev.Config.Nightlight = &model.NightlightConfig{On: on, DurMin: dur}
	}
	if udpn, ok := mapField(st, "udpn"); ok {
		d.dev.Config.UDPSync = &model.UDPSyncConfig{
			Send: boolField(udpn, "send"),
			Recv: boolField(udpn, "recv"),
		}
	}
	if segs, ok := sliceField(st, "seg"); ok && len(segs) > 0 {
		items := make([]model.SegmentItem, 0, len(segs))
		allSel := true
		for idx, raw := range segs {
			sm, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			id, ok := intField(sm, "id")
			if !ok {
				id = idx
			}
			start, _ := intField(sm, "start")
			stop, _ := intField(sm, "stop")
			sel := true
			if v, ok := boolFieldOk(sm, "sel"); ok {
				sel = v
			}
			if !sel {
				allSel = false
			}
			name := strField(sm, "n")
			if name == "" {
				name = fmt.Sprintf("Сегмент %d", id+1)
			}
			items = append(items, model.SegmentItem{ID: id, Name: name, Start: start, Stop: stop, Selected: sel})

			if idx == 0 {
				if cols, ok := sliceField(sm, "col"); ok && len(cols) > 0 {
					if c0, ok := parseRGBSlice(cols[0]); ok {
						d.dev.State.Color = c0
					}
					sec := make([]model.RGB, 0, 2)
					for si := 1; si < len(cols) && si < 3; si++ {
						if cs, ok := parseRGBSlice(cols[si]); ok {
							sec = append(sec, cs)
						}
					}
					if len(sec) > 0 {
						d.dev.State.SecondaryColors = sec
					}
				}
				if fx, ok := intField(sm, "fx"); ok {
					d.dev.State.Scene.NativeID = fx
					d.dev.State.Scene.SceneID = fmt.Sprintf("n%d", fx)
					if d.dev.State.ActivePresetID == nil {
						if fx == 0 {
							d.dev.State.ActiveMode = model.ModeColor
							d.dev.State.HardwareMic.Enabled = false
						} else if d.isMicEffectLocked(fx) {
							d.dev.State.ActiveMode = model.ModeHardwareMic
							d.dev.State.HardwareMic.Enabled = true
							d.dev.State.HardwareMic.NativeEffectID = fx
							d.dev.State.HardwareMic.EffectID = fmt.Sprintf("m%d", fx)
						} else {
							d.dev.State.ActiveMode = model.ModeScene
							d.dev.State.HardwareMic.Enabled = false
						}
					}
				}
				if sx, ok := intField(sm, "sx"); ok {
					d.dev.State.Scene.SpeedPct = int(math.Round(float64(sx) * 100.0 / 255.0))
				}
				if ix, ok := intField(sm, "ix"); ok {
					pct := int(math.Round(float64(ix) * 100.0 / 255.0))
					d.dev.State.Scene.IntensityPct = pct
					d.dev.State.HardwareMic.SensitivityPct = pct
				}
				if pal, ok := intField(sm, "pal"); ok {
					p := pal
					d.dev.State.PaletteID = &p
				}
			}
		}
		d.dev.State.Segments = &model.SegmentsState{All: allSel, Items: items}
	}
	d.dev.State.LastSeenMs = time.Now().UnixMilli()
}

func (d *Driver) isMicEffectLocked(fx int) bool {
	for _, m := range d.dev.Catalog.Mic {
		if m.NativeID == fx {
			return true
		}
	}
	return false
}

func (d *Driver) sendState(ctx context.Context, payload map[string]any, note string) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return model.NewError(model.ErrInvalidParams, err.Error())
	}

	// Prefer live WebSocket when available; fall back to HTTP POST /json/state.
	d.mu.Lock()
	ws := d.ws
	d.mu.Unlock()
	if ws != nil {
		if d.frames != nil {
			d.frames.Record(d.dev.ID, "TX", "WS", raw, true, note)
		}
		if err := ws.WriteText(raw); err == nil {
			return nil
		}
	}

	base, isAP := d.endpoint()
	if d.frames != nil {
		d.frames.Record(d.dev.ID, "TX", "HTTP", raw, true, note)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/json/state", bytes.NewReader(raw))
	if err != nil {
		return model.NewError(model.ErrWLEDHostUnreachable, err.Error())
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := d.httpClient(isAP).Do(req)
	if err != nil {
		return model.NewError(model.ErrWLEDHostUnreachable, err.Error())
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return model.NewError(model.ErrGATTWriteFailed, fmt.Sprintf("WLED HTTP %d", resp.StatusCode))
	}
	if len(respBody) > 0 && d.frames != nil {
		d.frames.Record(d.dev.ID, "RX", "HTTP", respBody, true, "POST /json/state")
	}
	return nil
}

func (d *Driver) segBody(body map[string]any) map[string]any {
	d.mu.Lock()
	sg := d.dev.State.Segments
	d.mu.Unlock()
	if sg == nil || sg.All || len(sg.Items) == 0 {
		return map[string]any{"seg": []map[string]any{body}}
	}
	var segs []map[string]any
	for _, it := range sg.Items {
		if !it.Selected {
			continue
		}
		cp := make(map[string]any, len(body)+1)
		cp["id"] = it.ID
		for k, v := range body {
			cp[k] = v
		}
		segs = append(segs, cp)
	}
	if len(segs) == 0 {
		return map[string]any{"seg": []map[string]any{body}}
	}
	return map[string]any{"seg": segs}
}

func (d *Driver) QueryState(ctx context.Context) error {
	base, isAP := d.endpoint()
	var st map[string]any
	if err := getJSON(ctx, d.httpClient(isAP), base+"/json/state", &st); err != nil {
		return model.NewError(model.ErrWLEDHostUnreachable, err.Error())
	}
	d.mu.Lock()
	d.rawSt = st
	d.mu.Unlock()
	d.applyWledStateMap(st)
	return nil
}

func (d *Driver) SetPower(ctx context.Context, on bool) error {
	if err := d.sendState(ctx, map[string]any{"on": on}, "Питание"); err != nil {
		return err
	}
	d.mu.Lock()
	d.dev.State.Power = on
	d.mu.Unlock()
	return nil
}

func (d *Driver) SetBrightness(ctx context.Context, pct int) error {
	pct = clampInt(pct, 0, 100)
	bri := int(math.Round(float64(pct) * 2.55))
	if err := d.sendState(ctx, map[string]any{"bri": bri}, fmt.Sprintf("Яркость %d%%", pct)); err != nil {
		return err
	}
	d.mu.Lock()
	d.dev.State.Brightness = pct
	d.mu.Unlock()
	return nil
}

func (d *Driver) SetColor(ctx context.Context, r, g, b byte, slot int) error {
	if slot < 0 || slot > 2 {
		return model.NewError(model.ErrInvalidParams, "WLED color slot must be 0..2")
	}
	d.mu.Lock()
	c0 := d.dev.State.Color
	sec := append([]model.RGB(nil), d.dev.State.SecondaryColors...)
	for len(sec) < 2 {
		sec = append(sec, model.RGB{})
	}
	inScene := d.dev.State.ActiveMode == model.ModeScene
	d.mu.Unlock()

	if slot == 0 {
		c0 = model.RGB{R: r, G: g, B: b}
	} else {
		sec[slot-1] = model.RGB{R: r, G: g, B: b}
	}

	cols := [][]int{
		{int(c0.R), int(c0.G), int(c0.B)},
		{int(sec[0].R), int(sec[0].G), int(sec[0].B)},
		{int(sec[1].R), int(sec[1].G), int(sec[1].B)},
	}
	seg := map[string]any{"col": cols[:slot+1]}
	if slot == 0 && !inScene {
		seg["fx"] = 0
	}
	payload := d.segBody(seg)
	payload["on"] = true

	if err := d.sendState(ctx, payload, fmt.Sprintf("Цвет, слот %d", slot+1)); err != nil {
		return err
	}
	d.mu.Lock()
	d.dev.State.Power = true
	d.dev.State.Color = c0
	d.dev.State.SecondaryColors = sec
	if slot == 0 && !inScene {
		d.dev.State.ActiveMode = model.ModeColor
		d.dev.State.ActivePresetID = nil
		d.dev.State.HardwareMic.Enabled = false
	}
	d.mu.Unlock()
	return nil
}

func (d *Driver) SetCCT(ctx context.Context, warmthPct, whiteLevelPct int) error {
	if !d.dev.Caps.SupportsCCT && !d.dev.Caps.SupportsWhite {
		return model.NewError(model.ErrUnsupportedCap, "white/CCT not supported by this WLED strip")
	}
	warmthPct = clampInt(warmthPct, 0, 100)
	whiteLevelPct = clampInt(whiteLevelPct, 0, 100)
	cctVal := int(math.Round(float64(100-warmthPct) * 2.55))
	wVal := int(math.Round(float64(whiteLevelPct) * 2.55))
	payload := d.segBody(map[string]any{
		"fx":  0,
		"cct": cctVal,
		"col": [][]int{{0, 0, 0, wVal}},
	})
	payload["on"] = true
	if err := d.sendState(ctx, payload, "Белый CCT"); err != nil {
		return err
	}
	d.mu.Lock()
	d.dev.State.Power = true
	d.dev.State.ActiveMode = model.ModeWhiteCCT
	d.dev.State.CCT = model.CCT{WarmthPct: warmthPct, WhiteLevelPct: whiteLevelPct}
	d.dev.State.HardwareMic.Enabled = false
	d.mu.Unlock()
	return nil
}

func (d *Driver) SetScene(ctx context.Context, req driver.SceneReq) error {
	d.mu.Lock()
	sc := d.dev.State.Scene
	palID := d.dev.State.PaletteID
	d.mu.Unlock()

	seg := map[string]any{}
	if req.NativeID != nil {
		sc.NativeID = *req.NativeID
		sc.SceneID = fmt.Sprintf("n%d", sc.NativeID)
		seg["fx"] = sc.NativeID
	}
	if req.SpeedPct != nil {
		sc.SpeedPct = clampInt(*req.SpeedPct, 0, 100)
		seg["sx"] = int(math.Round(float64(sc.SpeedPct) * 2.55))
	}
	if req.IntensityPct != nil {
		sc.IntensityPct = clampInt(*req.IntensityPct, 0, 100)
		seg["ix"] = int(math.Round(float64(sc.IntensityPct) * 2.55))
	}
	if req.PaletteID != nil {
		p := *req.PaletteID
		palID = &p
		seg["pal"] = p
	}
	if len(seg) == 0 {
		return nil
	}
	payload := d.segBody(seg)
	if req.NativeID != nil {
		payload["on"] = true
	}
	if err := d.sendState(ctx, payload, fmt.Sprintf("Эффект #%d", sc.NativeID)); err != nil {
		return err
	}
	d.mu.Lock()
	if req.NativeID != nil {
		d.dev.State.Power = true
		d.dev.State.ActiveMode = model.ModeScene
		d.dev.State.ActivePresetID = nil
		d.dev.State.HardwareMic.Enabled = false
	}
	d.dev.State.Scene = sc
	d.dev.State.PaletteID = palID
	d.mu.Unlock()
	return nil
}

func (d *Driver) SetPalette(ctx context.Context, paletteID int) error {
	payload := d.segBody(map[string]any{"pal": paletteID})
	if err := d.sendState(ctx, payload, fmt.Sprintf("Палитра #%d", paletteID)); err != nil {
		return err
	}
	d.mu.Lock()
	p := paletteID
	d.dev.State.PaletteID = &p
	d.mu.Unlock()
	return nil
}

func (d *Driver) SetPreset(ctx context.Context, presetID int) error {
	if err := d.sendState(ctx, map[string]any{"ps": presetID}, fmt.Sprintf("Пресет #%d", presetID)); err != nil {
		return err
	}
	d.mu.Lock()
	p := presetID
	d.dev.State.Power = true
	d.dev.State.ActiveMode = model.ModePreset
	d.dev.State.ActivePresetID = &p
	d.dev.State.HardwareMic.Enabled = false
	d.mu.Unlock()
	return nil
}

func (d *Driver) SetSegments(ctx context.Context, all bool, ids []int) error {
	d.mu.Lock()
	sg := d.dev.State.Segments
	if sg == nil {
		d.mu.Unlock()
		return model.NewError(model.ErrUnsupportedCap, "no segments reported by WLED")
	}
	idSet := make(map[int]bool, len(ids))
	for _, id := range ids {
		idSet[id] = true
	}
	items := append([]model.SegmentItem(nil), sg.Items...)
	anySel := false
	for i := range items {
		items[i].Selected = all || idSet[items[i].ID]
		if items[i].Selected {
			anySel = true
		}
	}
	if !anySel {
		all = true
		for i := range items {
			items[i].Selected = true
		}
	}
	segCmds := make([]map[string]any, 0, len(items))
	for _, it := range items {
		segCmds = append(segCmds, map[string]any{"id": it.ID, "sel": it.Selected})
	}
	d.mu.Unlock()

	if err := d.sendState(ctx, map[string]any{"seg": segCmds}, "Выбор сегментов"); err != nil {
		return err
	}
	d.mu.Lock()
	d.dev.State.Segments = &model.SegmentsState{All: all, Items: items}
	d.mu.Unlock()
	return nil
}

func (d *Driver) SetHardwareMic(ctx context.Context, req driver.MicReq) error {
	if !d.dev.Caps.SupportsHardwareMic {
		return model.NewError(model.ErrUnsupportedCap, "WLED controller has no AudioReactive effects")
	}
	d.mu.Lock()
	mic := d.dev.State.HardwareMic
	sc := d.dev.State.Scene
	palID := d.dev.State.PaletteID
	d.mu.Unlock()

	if req.Enabled != nil {
		mic.Enabled = *req.Enabled
	}
	if req.NativeEffectID != nil {
		mic.NativeEffectID = *req.NativeEffectID
		mic.EffectID = fmt.Sprintf("m%d", mic.NativeEffectID)
	}
	if mic.NativeEffectID == 0 && len(d.dev.Catalog.Mic) > 0 {
		mic.NativeEffectID = d.dev.Catalog.Mic[0].NativeID
		mic.EffectID = d.dev.Catalog.Mic[0].ID
	}
	if req.SensitivityPct != nil {
		mic.SensitivityPct = clampInt(*req.SensitivityPct, 0, 100)
	}
	if req.PaletteID != nil {
		p := *req.PaletteID
		palID = &p
	}

	seg := map[string]any{}
	if !mic.Enabled && req.Enabled != nil {
		restoreFx := sc.NativeID
		if restoreFx == 0 || d.isMicEffectLocked(restoreFx) {
			restoreFx = 0
		}
		seg["fx"] = restoreFx
	} else {
		seg["fx"] = mic.NativeEffectID
		seg["ix"] = int(math.Round(float64(mic.SensitivityPct) * 2.55))
		if palID != nil {
			seg["pal"] = *palID
		}
	}
	payload := d.segBody(seg)
	if mic.Enabled {
		payload["on"] = true
	}
	if err := d.sendState(ctx, payload, "AudioReactive ♪"); err != nil {
		return err
	}
	d.mu.Lock()
	d.dev.State.HardwareMic = mic
	d.dev.State.PaletteID = palID
	if mic.Enabled {
		d.dev.State.Power = true
		d.dev.State.ActiveMode = model.ModeHardwareMic
		d.dev.State.ActivePresetID = nil
	} else if d.dev.State.ActiveMode == model.ModeHardwareMic {
		d.dev.State.ActiveMode = model.ModeScene
	}
	d.mu.Unlock()
	return nil
}

// ApplyConfig writes hardware/boot fields to POST /json/cfg (preserving all
// existing keys) and nightlight/UDP sync fields to POST /json/state.
func (d *Driver) ApplyConfig(ctx context.Context, patch model.ConfigPatch) error {
	d.mu.Lock()
	cfg := d.dev.Config
	connected := d.dev.State.Connection == model.ConnReady
	d.mu.Unlock()

	needsCfgPost := false
	if patch.ColorOrder != nil {
		norm, err := colororder.Validate(*patch.ColorOrder)
		if err != nil {
			return model.NewError(model.ErrInvalidParams, err.Error())
		}
		cfg.ColorOrder = norm
		needsCfgPost = true
	}
	if patch.LEDCount != nil {
		cfg.LEDCount = clampInt(*patch.LEDCount, 1, 2000)
		needsCfgPost = true
	}
	if patch.MaxPowerMa != nil {
		cfg.MaxPowerMa = clampInt(*patch.MaxPowerMa, 0, 10000)
		needsCfgPost = true
	}
	if patch.BootOn != nil {
		cfg.BootOn = *patch.BootOn
		needsCfgPost = true
	}
	if patch.BootBrightness != nil {
		cfg.BootBrightness = clampInt(*patch.BootBrightness, 0, 100)
		needsCfgPost = true
	}
	if patch.BootPresetID != nil {
		cfg.BootPresetID = clampInt(*patch.BootPresetID, 0, 250)
		needsCfgPost = true
	}
	if patch.Nightlight != nil {
		nl := *patch.Nightlight
		nl.DurMin = clampInt(nl.DurMin, 1, 255)
		cfg.Nightlight = &nl
	}
	if patch.UDPSync != nil {
		u := *patch.UDPSync
		cfg.UDPSync = &u
	}
	if patch.WledConn != nil {
		wc := *patch.WledConn
		if wc.Mode == "ap" && wc.ApSsid == "" {
			wc.ApSsid = DefaultAPSSID
		}
		if wc.Mode == "ap" && wc.ApIP == "" {
			wc.ApIP = PrimaryAPIP
		}
		cfg.WledConn = &wc
	}

	if connected && needsCfgPost {
		if err := d.postCfg(ctx, cfg); err != nil {
			return err
		}
	}

	if connected && (patch.Nightlight != nil || patch.UDPSync != nil) {
		stPatch := map[string]any{}
		if cfg.Nightlight != nil && patch.Nightlight != nil {
			stPatch["nl"] = map[string]any{"on": cfg.Nightlight.On, "dur": cfg.Nightlight.DurMin}
		}
		if cfg.UDPSync != nil && patch.UDPSync != nil {
			stPatch["udpn"] = map[string]any{"send": cfg.UDPSync.Send, "recv": cfg.UDPSync.Recv}
		}
		if err := d.sendState(ctx, stPatch, "Ночник / UDP sync"); err != nil {
			return err
		}
	}

	var modeChanged bool
	d.mu.Lock()
	if patch.WledConn != nil {
		prevMode := "lan"
		if d.dev.Config.WledConn != nil && d.dev.Config.WledConn.Mode != "" {
			prevMode = d.dev.Config.WledConn.Mode
		}
		if patch.WledConn.Mode != prevMode {
			modeChanged = true
		}
	}
	d.dev.Config = cfg
	if patch.ColorOrder != nil {
		d.dev.Caps.SupportsWhite = colororder.IsRGBW(cfg.ColorOrder)
	}
	if d.dev.Info != nil && patch.LEDCount != nil {
		d.dev.Info.LEDs = cfg.LEDCount
	}
	if patch.WledConn != nil {
		d.applyWledConnMetaLocked(patch.WledConn)
	}
	d.mu.Unlock()
	if modeChanged {
		d.stopWSLoop()
	}
	return nil
}

func (d *Driver) applyWledConnMetaLocked(wc *model.WledConnConfig) {
	if d.dev.State.TransportMeta == nil {
		d.dev.State.TransportMeta = &model.TransportMeta{Kind: "wifi"}
	}
	m := d.dev.State.TransportMeta
	if wc.Mode == "ap" {
		m.WledMode = "ap"
		m.ApSsid = wc.ApSsid
		if m.ApSsid == "" {
			m.ApSsid = DefaultAPSSID
		}
		m.ApJoined = false
		m.IP = wc.ApIP
		if m.IP == "" {
			m.IP = PrimaryAPIP
		}
		m.WS = false
		d.dev.State.Connection = model.ConnDisconnected
	} else {
		m.WledMode = "lan"
		m.ApJoined = false
		if wc.Host != "" {
			m.Host = wc.Host
			m.IP = wc.Host
		}
	}
}

func (d *Driver) postCfg(ctx context.Context, cfg model.DeviceConfig) error {
	base, isAP := d.endpoint()
	client := d.httpClient(isAP)

	// Read current /json/cfg so we preserve unrelated keys (pins, Wi-Fi, usermods).
	cfgDoc := map[string]any{}
	_ = getJSON(ctx, client, base+"/json/cfg", &cfgDoc)
	if len(cfgDoc) == 0 {
		d.mu.Lock()
		if d.rawCfg != nil {
			for k, v := range d.rawCfg {
				cfgDoc[k] = v
			}
		}
		d.mu.Unlock()
	}

	hw := ensureMap(cfgDoc, "hw")
	led := ensureMap(hw, "led")
	led["total"] = cfg.LEDCount
	led["maxpwr"] = cfg.MaxPowerMa

	rgbCode, swap := colororder.WLEDCode(cfg.ColorOrder)
	isRGBW := colororder.IsRGBW(cfg.ColorOrder)

	ins, ok := sliceField(led, "ins")
	if !ok || len(ins) == 0 {
		ins = []any{map[string]any{"start": 0, "len": cfg.LEDCount, "order": rgbCode}}
	}
	first, ok := ins[0].(map[string]any)
	if !ok {
		first = map[string]any{"start": 0}
	}
	first["len"] = cfg.LEDCount
	first["order"] = rgbCode
	first["rgbw"] = isRGBW
	first["swap"] = swap
	ins[0] = first
	led["ins"] = ins

	def := ensureMap(cfgDoc, "def")
	def["on"] = cfg.BootOn
	def["bri"] = int(math.Round(float64(cfg.BootBrightness) * 2.55))
	def["ps"] = cfg.BootPresetID

	raw, err := json.Marshal(cfgDoc)
	if err != nil {
		return model.NewError(model.ErrInvalidParams, err.Error())
	}
	if d.frames != nil {
		d.frames.Record(d.dev.ID, "TX", "HTTP", raw, true, "POST /json/cfg")
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/json/cfg", bytes.NewReader(raw))
	if err != nil {
		return model.NewError(model.ErrWLEDHostUnreachable, err.Error())
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return model.NewError(model.ErrWLEDHostUnreachable, err.Error())
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return model.NewError(model.ErrGATTWriteFailed, fmt.Sprintf("POST /json/cfg HTTP %d", resp.StatusCode))
	}
	if len(body) > 0 && d.frames != nil {
		d.frames.Record(d.dev.ID, "RX", "HTTP", body, true, "POST /json/cfg")
	}
	d.mu.Lock()
	d.rawCfg = cfgDoc
	d.mu.Unlock()
	return nil
}

// SendRawChannels inverts WLED's current hardware colorOrder so physical wire
// channel raw[0..3] illuminates without modifying flash / triggering a reboot.
func (d *Driver) SendRawChannels(ctx context.Context, raw [4]byte) error {
	d.mu.Lock()
	order := d.dev.Config.ColorOrder
	is4 := colororder.IsRGBW(order)
	d.mu.Unlock()

	r, g, b, w := colororder.InverseToLogical(order, raw)
	var col []int
	if is4 || raw[3] > 0 {
		col = []int{int(r), int(g), int(b), int(w)}
	} else {
		col = []int{int(r), int(g), int(b)}
	}
	payload := map[string]any{
		"on":  true,
		"bri": 255,
		"seg": []map[string]any{{"fx": 0, "col": [][]int{col}}},
	}
	return d.sendState(ctx, payload, "Мастер профиля: сырой канал")
}

func (d *Driver) RestoreState(ctx context.Context, saved model.DeviceState) error {
	if !saved.Power {
		return d.SetPower(ctx, false)
	}
	_ = d.SetBrightness(ctx, saved.Brightness)
	switch saved.ActiveMode {
	case model.ModePreset:
		if saved.ActivePresetID != nil {
			return d.SetPreset(ctx, *saved.ActivePresetID)
		}
	case model.ModeScene:
		nid := saved.Scene.NativeID
		spd := saved.Scene.SpeedPct
		ix := saved.Scene.IntensityPct
		return d.SetScene(ctx, driver.SceneReq{NativeID: &nid, SpeedPct: &spd, IntensityPct: &ix, PaletteID: saved.PaletteID})
	case model.ModeWhiteCCT:
		return d.SetCCT(ctx, saved.CCT.WarmthPct, saved.CCT.WhiteLevelPct)
	case model.ModeHardwareMic:
		en := true
		nid := saved.HardwareMic.NativeEffectID
		sens := saved.HardwareMic.SensitivityPct
		return d.SetHardwareMic(ctx, driver.MicReq{Enabled: &en, NativeEffectID: &nid, SensitivityPct: &sens, PaletteID: saved.PaletteID})
	}
	return d.SetColor(ctx, saved.Color.R, saved.Color.G, saved.Color.B, 0)
}

func (d *Driver) CaptureDump(ctx context.Context) (any, error) {
	base, isAP := d.endpoint()
	client := d.httpClient(isAP)

	var infoMap, stateMap, cfgMap map[string]any
	_ = getJSON(ctx, client, base+"/json/info", &infoMap)
	_ = getJSON(ctx, client, base+"/json/state", &stateMap)
	_ = getJSON(ctx, client, base+"/json/cfg", &cfgMap)

	d.mu.Lock()
	if infoMap == nil {
		infoMap = d.rawInfo
	}
	if stateMap == nil {
		stateMap = d.rawSt
	}
	if cfgMap == nil {
		cfgMap = d.rawCfg
	}
	m := d.dev.State.TransportMeta
	host, ip, wsStr := "", "", "closed"
	if m != nil {
		host = m.Host
		ip = m.IP
		if m.WS {
			wsStr = "live"
		}
	}
	d.mu.Unlock()

	if infoMap == nil {
		infoMap = map[string]any{}
	}
	if stateMap == nil {
		stateMap = map[string]any{}
	}
	var frames []model.DiagFrame
	if d.frames != nil {
		frames = d.frames.ForDevice(d.dev.ID, 50)
	}
	return model.WledDump{
		Schema:     "garland.wledDump/1",
		CapturedAt: time.Now().UTC().Format(time.RFC3339),
		Device: model.WledDumpDevice{
			ID:        d.dev.ID,
			Name:      d.dev.Name,
			Family:    model.FamilyWLED,
			Host:      host,
			IP:        ip,
			WebSocket: wsStr,
		},
		Info:   infoMap,
		State:  stateMap,
		Cfg:    cfgMap,
		Frames: frames,
	}, nil
}

// --- JSON & catalog parsing helpers ---

func getJSON(ctx context.Context, client *http.Client, url string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 2*1024*1024)).Decode(out)
}

func parseWledInfo(m map[string]any) model.WledInfo {
	info := model.WledInfo{
		Ver:  strField(m, "ver"),
		Arch: strField(m, "arch"),
		MAC:  strField(m, "mac"),
	}
	if u, ok := int64Field(m, "uptime"); ok {
		info.UptimeS = u
	}
	if fh, ok := int64Field(m, "freeheap"); ok {
		info.FreeHeap = fh
	}
	if leds, ok := mapField(m, "leds"); ok {
		info.LEDs, _ = intField(leds, "count")
		info.FPS, _ = intField(leds, "fps")
		info.Segments, _ = intField(leds, "maxseg")
	}
	if wifi, ok := mapField(m, "wifi"); ok {
		if sig, ok := intField(wifi, "signal"); ok {
			info.WifiSignalPct = &sig
		}
		if rssi, ok := intField(wifi, "rssi"); ok {
			info.RSSI = &rssi
		}
	}
	return info
}

func buildEffectCatalog(effects, fxdata []string) ([]model.SceneItem, []model.MicItem) {
	scenes := make([]model.SceneItem, 0, len(effects))
	mics := make([]model.MicItem, 0)
	for id, rawName := range effects {
		name := strings.TrimSpace(rawName)
		if id == 0 || name == "" || name == "RSVD" {
			continue
		}
		isAudio := strings.Contains(name, "♪") || strings.Contains(name, "♫")
		if !isAudio && id < len(fxdata) {
			parts := strings.Split(fxdata[id], ";")
			if len(parts) >= 5 && (strings.Contains(parts[4], "v") || strings.Contains(parts[4], "f")) {
				isAudio = true
			}
		}
		if !isAudio && isKnownAudioReactiveName(name) {
			isAudio = true
		}
		cleanName := strings.TrimSpace(strings.TrimLeft(name, "♪♫ "))
		if isAudio {
			mics = append(mics, model.MicItem{
				ID:            fmt.Sprintf("m%d", id),
				NativeID:      id,
				Name:          cleanName,
				SupportsColor: true,
			})
			continue
		}
		cat, pal := categorizeWledEffect(cleanName)
		scenes = append(scenes, model.SceneItem{
			ID:       fmt.Sprintf("n%d", id),
			NativeID: id,
			Name:     cleanName,
			Category: cat,
			Palette:  pal,
		})
	}
	return scenes, mics
}

func isKnownAudioReactiveName(name string) bool {
	switch strings.ToLower(name) {
	case "geq", "gravimeter", "juggles", "waterfall", "ripple peak", "freqwave",
		"pixels", "pixelwave", "midnoise", "noisemeter", "plasmoid", "puddles",
		"freqmatrix", "rocktaves", "dj light", "waverly", "blurz", "funky plank",
		"freqpixels", "freqmap", "noisefire", "puddlepeak", "noisemove":
		return true
	default:
		return false
	}
}

func categorizeWledEffect(name string) (string, []string) {
	l := strings.ToLower(name)
	switch {
	case strings.Contains(l, "rainbow") || strings.Contains(l, "pride") || strings.Contains(l, "colorloop"):
		return "rainbow", []string{"#ff5f57", "#ffb347", "#ffe066", "#7ee081", "#5ec8f2", "#8f7cf6"}
	case strings.Contains(l, "fire") || strings.Contains(l, "lava") || strings.Contains(l, "meteor") || strings.Contains(l, "running") || strings.Contains(l, "chase"):
		return "dynamic", []string{"#ff4b2b", "#ff8c2b", "#ffd36b"}
	case strings.Contains(l, "glitter") || strings.Contains(l, "halloween") || strings.Contains(l, "christmas") || strings.Contains(l, "firework") || strings.Contains(l, "tetrix"):
		return "holiday", []string{"#e2453c", "#ffffff", "#3dbb6b"}
	default:
		return "calm", []string{"#2d7ff9", "#3fd0d4", "#7be0c3"}
	}
}

func buildPaletteCatalog(palettes []string) []model.PaletteItem {
	defaultColors := map[string][]string{
		"default": {"#ff8a3d", "#ffd36b"},
		"party":   {"#5b2bd6", "#e83f8b", "#ff9a3d", "#f6d32d"},
		"cloud":   {"#2d7ff9", "#9cc7ff", "#ffffff"},
		"lava":    {"#200000", "#c4210f", "#ff9a3d", "#fff2cf"},
		"ocean":   {"#06205e", "#1767c4", "#3fd0d4"},
		"forest":  {"#0f3d1e", "#3dbb6b", "#b8e07e"},
		"rainbow": {"#ff5f57", "#ffb347", "#ffe066", "#7ee081", "#5ec8f2", "#8f7cf6"},
		"sunset":  {"#3b1d6b", "#e2453c", "#ffb347"},
		"c9":      {"#e2453c", "#ffb347", "#3dbb6b", "#2d7ff9"},
	}
	out := make([]model.PaletteItem, 0, len(palettes))
	for id, name := range palettes {
		cols := defaultColors[strings.ToLower(strings.TrimSpace(name))]
		if cols == nil {
			cols = []string{"#ff8a3d", "#5ec8f2", "#8f7cf6"}
		}
		out = append(out, model.PaletteItem{ID: id, Name: name, Colors: cols})
	}
	return out
}

func buildPresetCatalog(raw map[string]map[string]any) []model.DevicePresetItem {
	if len(raw) == 0 {
		return nil
	}
	ids := make([]int, 0, len(raw))
	for k := range raw {
		id, err := strconv.Atoi(k)
		if err != nil || id <= 0 {
			continue
		}
		ids = append(ids, id)
	}
	sort.Ints(ids)
	out := make([]model.DevicePresetItem, 0, len(ids))
	for _, id := range ids {
		entry := raw[strconv.Itoa(id)]
		if len(entry) == 0 {
			continue
		}
		name := strField(entry, "n")
		if name == "" {
			name = fmt.Sprintf("Пресет %d", id)
		}
		out = append(out, model.DevicePresetItem{
			ID:      id,
			Name:    name,
			Palette: []string{"#ffb56b", "#ff9a4d", "#ffcf8f"},
		})
	}
	return out
}

func mapField(m map[string]any, key string) (map[string]any, bool) {
	if m == nil {
		return nil, false
	}
	v, ok := m[key].(map[string]any)
	return v, ok
}

func ensureMap(m map[string]any, key string) map[string]any {
	if sub, ok := m[key].(map[string]any); ok {
		return sub
	}
	sub := map[string]any{}
	m[key] = sub
	return sub
}

func sliceField(m map[string]any, key string) ([]any, bool) {
	if m == nil {
		return nil, false
	}
	v, ok := m[key].([]any)
	return v, ok
}

func strField(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	s, _ := m[key].(string)
	return s
}

func intField(m map[string]any, key string) (int, bool) {
	if m == nil {
		return 0, false
	}
	switch v := m[key].(type) {
	case float64:
		return int(v), true
	case int:
		return v, true
	case int64:
		return int(v), true
	default:
		return 0, false
	}
}

func int64Field(m map[string]any, key string) (int64, bool) {
	if m == nil {
		return 0, false
	}
	switch v := m[key].(type) {
	case float64:
		return int64(v), true
	case int64:
		return v, true
	case int:
		return int64(v), true
	default:
		return 0, false
	}
}

func boolField(m map[string]any, key string) bool {
	b, _ := boolFieldOk(m, key)
	return b
}

func boolFieldOk(m map[string]any, key string) (bool, bool) {
	if m == nil {
		return false, false
	}
	b, ok := m[key].(bool)
	return b, ok
}

func parseRGBSlice(v any) (model.RGB, bool) {
	arr, ok := v.([]any)
	if !ok || len(arr) < 3 {
		return model.RGB{}, false
	}
	r, _ := arr[0].(float64)
	g, _ := arr[1].(float64)
	b, _ := arr[2].(float64)
	return model.RGB{R: uint8(clampInt(int(r), 0, 255)), G: uint8(clampInt(int(g), 0, 255)), B: uint8(clampInt(int(b), 0, 255))}, true
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
