// Package core implements the Garland native application engine: device
// lifecycle, simultaneous BLE+mDNS+AP discovery, per-device coalescing queues,
// interactive color calibration wizard, mixed-brand synchronous groups,
// favorites, and one-tap diagnostics.
package core

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/mtrskeen/garland/internal/colororder"
	"github.com/mtrskeen/garland/internal/driver"
	"github.com/mtrskeen/garland/internal/driver/wled"
	"github.com/mtrskeen/garland/internal/model"
	"github.com/mtrskeen/garland/internal/store"
	"github.com/mtrskeen/garland/internal/transport"
)

const appVersion = "1.2.1"

// EventFunc receives asynchronous push events emitted by the engine.
type EventFunc func(event string, payload any)

type deviceRuntime struct {
	mu              sync.Mutex
	dev             *model.Device
	drv             driver.Driver
	queue           *transport.DeviceQueue
	bleVer          byte
	prodID          uint16
	advDiag         *model.AdvInfoDiag
	probeSaved      *model.DeviceState
	animCancel      context.CancelFunc
	phoneMicActive  bool
	phoneMicPending bool
	strobeUntil     time.Time
	pastelIdx       int
}

type scanEmitRecord struct {
	at         time.Time
	name       string
	family     string
	compatible bool
	rssi       int
}

func (rt *deviceRuntime) snapshot() model.Device {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.dev.Clone()
}

// Engine coordinates storage, drivers, queues, discovery and group fan-out.
type Engine struct {
	mu           sync.RWMutex
	store        *store.Store
	dataDir      string
	ble          transport.BLEAdapter
	net          transport.NetAdapter
	audio        transport.AudioAdapter
	frames       *transport.FrameLog
	onEvent      EventFunc
	minWritePace time.Duration

	scenePack         *model.ScenePack
	scenePackURL      string
	customPalettes    []model.CustomPalette
	releaseRepo       string
	lastUpdateCheckMs int64
	cachedUpdate      *AppUpdateInfo

	devices          map[string]*deviceRuntime
	order            []string
	groups           map[string]model.Group
	groupOrder       []string
	favorites        []model.Favorite
	presets          []model.CrossPreset
	discovered       map[string]model.DiscoveredDevice
	scanEmit         map[string]scanEmitRecord
	scanCancel       context.CancelFunc
	activeDiag       *diagSession
	wifiProbes       map[string]*wifiProbeSession
	probeDial        ProbeDialFunc
	probeLookup      ProbeLookupFunc
	engineCtx        context.Context
	engineCancel     context.CancelFunc
	autoConnWg       sync.WaitGroup
	autoConnMu       sync.Mutex
	autoConnClosed   bool
	autoConnInFlight map[string]bool
	bleConnSem       chan struct{}
}

// Options configures a new Engine instance.
type Options struct {
	DataDir          string
	BLE              transport.BLEAdapter
	Net              transport.NetAdapter
	Audio            transport.AudioAdapter
	OnEvent          EventFunc
	MinWriteInterval time.Duration
}

// New creates and initializes an Engine, restoring saved garlands, groups and favorites.
func New(opts Options) (*Engine, error) {
	st, err := store.Open(opts.DataDir)
	if err != nil {
		return nil, err
	}
	netAd := opts.Net
	if netAd == nil {
		netAd = transport.NewDefaultNetAdapter()
	}
	bleAd := opts.BLE
	if bleAd == nil {
		bleAd = transport.NewVirtualBLEAdapter()
	}
	audioAd := opts.Audio
	if audioAd == nil {
		audioAd = &transport.NoopAudioAdapter{}
	}
	pace := opts.MinWriteInterval
	if pace <= 0 {
		pace = transport.DefaultMinWriteInterval
	}

	snap := st.Snapshot()
	pack := model.LoadScenePackFromDir(opts.DataDir, snap.CustomPalettes)

	engineCtx, engineCancel := context.WithCancel(context.Background())
	e := &Engine{
		store:             st,
		dataDir:           opts.DataDir,
		ble:               bleAd,
		net:               netAd,
		audio:             audioAd,
		onEvent:           opts.OnEvent,
		minWritePace:      pace,
		scenePack:         pack,
		scenePackURL:      snap.ScenePackURL,
		customPalettes:    pack.CustomPalettes(),
		releaseRepo:       snap.ReleaseRepo,
		lastUpdateCheckMs: snap.LastUpdateCheckMs,
		devices:           make(map[string]*deviceRuntime),
		groups:            make(map[string]model.Group),
		presets:           pack.CrossPresets(),
		discovered:        make(map[string]model.DiscoveredDevice),
		scanEmit:          make(map[string]scanEmitRecord),
		wifiProbes:        make(map[string]*wifiProbeSession),
		engineCtx:         engineCtx,
		engineCancel:      engineCancel,
		autoConnInFlight:  make(map[string]bool),
		bleConnSem:        make(chan struct{}, 2),
	}
	e.frames = transport.NewFrameLog(200, func(fr model.DiagFrame) {
		e.emit("diag.frame", fr)
	})

	for _, sd := range snap.Devices {
		dev := deviceFromSaved(sd, pack)
		rt := &deviceRuntime{
			dev:    dev,
			bleVer: sd.BLEVersion,
			prodID: sd.ProductID,
			queue:  transport.NewDeviceQueue(e.paceForDevice(dev)),
		}
		rt.drv = e.makeDriver(rt)
		e.devices[dev.ID] = rt
		e.order = append(e.order, dev.ID)
	}
	for _, g := range snap.Groups {
		e.groups[g.ID] = g
		e.groupOrder = append(e.groupOrder, g.ID)
	}
	e.favorites = append([]model.Favorite(nil), snap.Favorites...)
	return e, nil
}

func (e *Engine) paceForDevice(dev *model.Device) time.Duration {
	if e.minWritePace != transport.DefaultMinWriteInterval {
		return e.minWritePace
	}
	if dev.Caps.MinWriteIntervalMs >= 50 {
		return time.Duration(dev.Caps.MinWriteIntervalMs) * time.Millisecond
	}
	return transport.DefaultMinWriteInterval
}

// Close shuts down active scans, background auto-connects, diagnostic sessions, WebSocket loops, and per-device command queues.
func (e *Engine) Close() {
	e.autoConnMu.Lock()
	e.autoConnClosed = true
	e.autoConnMu.Unlock()
	if e.engineCancel != nil {
		e.engineCancel()
	}
	_ = e.StopScan()
	_ = e.CloseDiagSession("")
	e.autoConnWg.Wait()
	e.mu.Lock()
	rts := make([]*deviceRuntime, 0, len(e.devices))
	for _, rt := range e.devices {
		rts = append(rts, rt)
	}
	e.mu.Unlock()
	for _, rt := range rts {
		e.stopSoftEffects(rt)
		if rt.drv != nil {
			_ = rt.drv.Disconnect(context.Background())
		}
		if rt.queue != nil {
			rt.queue.Close()
		}
	}
	if e.audio != nil {
		_ = e.audio.Stop()
	}
}

func (e *Engine) emit(event string, payload any) {
	e.mu.RLock()
	fn := e.onEvent
	e.mu.RUnlock()
	if fn != nil {
		fn(event, payload)
	}
}

// SetEventHandler updates the push-event callback.
func (e *Engine) SetEventHandler(fn EventFunc) {
	e.mu.Lock()
	e.onEvent = fn
	e.mu.Unlock()
}

// NotifyBLEAdapterState propagates an Android adapter state change to UI and BLE devices.
func (e *Engine) NotifyBLEAdapterState(adapter string) {
	e.emit("ble.adapterState", map[string]any{"adapter": adapter})
	if adapter != "on" {
		e.mu.RLock()
		var changed []string
		for _, id := range e.order {
			rt := e.devices[id]
			rt.mu.Lock()
			if rt.dev.Caps.Transport == model.TransportBLE && rt.dev.State.Connection != model.ConnDisconnected {
				rt.dev.State.Connection = model.ConnDisconnected
				changed = append(changed, id)
			}
			rt.mu.Unlock()
		}
		e.mu.RUnlock()
		for _, id := range changed {
			e.emit("device.connectionChanged", map[string]any{"deviceId": id, "connection": model.ConnDisconnected})
		}
	} else {
		e.AutoConnectSaved("ble")
	}
}

// NotifyLANState propagates Android Wi-Fi / AP state changes to UI and WLED devices.
func (e *Engine) NotifyLANState(network, ssid, apSsid string) {
	var apPtr *string
	if apSsid != "" {
		s := apSsid
		apPtr = &s
	}
	e.emit("lan.networkState", map[string]any{"network": network, "ssid": ssid, "apSsid": apPtr})
	if network == "wifi" && apSsid == "" {
		e.AutoConnectSaved("lan")
	}
}

// AutoConnectSaved idempotently polls/connects saved disconnected garlands in the background
// (mode: "all" | "ble" | "lan") without blocking Bootstrap or popping error toasts.
// Concurrent BLE GATT connects are capped at 2 to prevent Android BLE status 133 storms.
func (e *Engine) AutoConnectSaved(mode string) {
	e.autoConnMu.Lock()
	closed := e.autoConnClosed
	e.autoConnMu.Unlock()
	if closed || e.engineCtx == nil || e.engineCtx.Err() != nil {
		return
	}
	bleState := "off"
	if e.ble != nil {
		bleState = e.ble.AdapterState()
	}
	lanNet, _, _ := "unavailable", "", ""
	if e.net != nil {
		lanNet, _, _ = e.net.NetworkState()
	}

	e.mu.RLock()
	targets := make([]*deviceRuntime, 0, len(e.order))
	for _, id := range e.order {
		if rt := e.devices[id]; rt != nil {
			targets = append(targets, rt)
		}
	}
	e.mu.RUnlock()

	for _, rt := range targets {
		rt.mu.Lock()
		id := rt.dev.ID
		fam := rt.dev.Family
		tr := rt.dev.Caps.Transport
		conn := rt.dev.State.Connection
		isAP := rt.dev.State.TransportMeta != nil && rt.dev.State.TransportMeta.WledMode == "ap"
		rt.mu.Unlock()

		if conn == model.ConnReady || conn == model.ConnConnecting {
			continue
		}
		if tr == model.TransportBLE {
			if mode == "lan" || bleState != "on" {
				continue
			}
		} else if fam == model.FamilyWLED {
			if mode == "ble" || isAP || lanNet != "wifi" {
				continue
			}
		} else {
			continue
		}

		e.autoConnMu.Lock()
		if e.autoConnClosed || e.autoConnInFlight[id] {
			e.autoConnMu.Unlock()
			continue
		}
		e.autoConnInFlight[id] = true
		e.autoConnWg.Add(1)
		e.autoConnMu.Unlock()

		go func(devID string, devRT *deviceRuntime, isBLE bool) {
			defer e.autoConnWg.Done()
			defer func() {
				e.autoConnMu.Lock()
				delete(e.autoConnInFlight, devID)
				e.autoConnMu.Unlock()
			}()

			if isBLE {
				select {
				case e.bleConnSem <- struct{}{}:
					defer func() { <-e.bleConnSem }()
				case <-e.engineCtx.Done():
					return
				}
			}
			if e.engineCtx.Err() != nil {
				return
			}
			e.mu.RLock()
			stillPresent := e.devices[devID] == devRT
			e.mu.RUnlock()
			if !stillPresent {
				return
			}
			devRT.mu.Lock()
			if devRT.dev.State.Connection == model.ConnReady || devRT.dev.State.Connection == model.ConnConnecting {
				devRT.mu.Unlock()
				return
			}
			devRT.dev.State.Connection = model.ConnConnecting
			devRT.mu.Unlock()

			e.emit("device.connectionChanged", map[string]any{"deviceId": devID, "connection": model.ConnConnecting})
			cctx, cancel := context.WithTimeout(e.engineCtx, 12*time.Second)
			err := devRT.queue.EnqueueOrdered(cctx, func(c context.Context) error {
				return devRT.drv.Connect(c)
			})
			cancel()
			if err != nil {
				e.mu.RLock()
				stillPresent = e.devices[devID] == devRT
				e.mu.RUnlock()
				if !stillPresent {
					return
				}
				devRT.mu.Lock()
				curConn := devRT.dev.State.Connection
				if curConn == model.ConnConnecting {
					devRT.dev.State.Connection = model.ConnDisconnected
					curConn = model.ConnDisconnected
				}
				devRT.mu.Unlock()
				e.emit("device.connectionChanged", map[string]any{"deviceId": devID, "connection": curConn})
			}
		}(id, rt, tr == model.TransportBLE)
	}
}

// Bootstrap returns the initial state payload for app.getBootstrap.
func (e *Engine) Bootstrap() model.BootstrapPayload {
	e.mu.RLock()
	devs := make([]model.Device, 0, len(e.order))
	for _, id := range e.order {
		if rt := e.devices[id]; rt != nil {
			devs = append(devs, rt.snapshot())
		}
	}
	groups := make([]model.Group, 0, len(e.groupOrder))
	for _, gid := range e.groupOrder {
		if g, ok := e.groups[gid]; ok {
			groups = append(groups, g)
		}
	}
	favs := append([]model.Favorite(nil), e.favorites...)
	presets := append([]model.CrossPreset(nil), e.presets...)
	e.mu.RUnlock()

	bleState := "on"
	if e.ble != nil {
		bleState = e.ble.AdapterState()
	}
	lanNet, lanSSID, apSSID := "wifi", "", ""
	if e.net != nil {
		lanNet, lanSSID, apSSID = e.net.NetworkState()
	}
	var apPtr *string
	if apSSID != "" {
		s := apSSID
		apPtr = &s
	}

	payload := model.BootstrapPayload{
		App:       model.AppInfo{Version: appVersion, Simulator: false},
		BLE:       model.BLEStatus{Adapter: bleState},
		LAN:       model.LANStatus{Network: lanNet, SSID: lanSSID, ApSsid: apPtr},
		Devices:   devs,
		Groups:    groups,
		Favorites: favs,
		Presets:   presets,
	}
	if len(devs) > 0 {
		e.AutoConnectSaved("all")
	}
	return payload
}

// StartScan runs BLE and mDNS _wled._tcp discovery concurrently.
// Always calls ble.StartScan even when permissions are missing or Bluetooth is off
// so the Android bridge triggers its runtime permission / Bluetooth enable dialog.
func (e *Engine) StartScan(ctx context.Context, includeUnknown bool) (map[string]any, error) {
	_ = e.StopScan()

	bleState := e.ble.AdapterState()
	lanNet, _, _ := e.net.NetworkState()

	scanCtx, cancel := context.WithCancel(context.Background())
	e.mu.Lock()
	e.scanCancel = cancel
	e.discovered = make(map[string]model.DiscoveredDevice)
	e.scanEmit = make(map[string]scanEmitRecord)
	e.mu.Unlock()

	bleErr := e.ble.StartScan(scanCtx, func(ev transport.BLEScanEvent) {
		disc := transport.ClassifyBLEScan(ev)
		if !disc.Compatible && !includeUnknown {
			return
		}
		now := time.Now()
		e.mu.Lock()
		_, alreadySaved := e.devices[disc.Address]
		e.discovered[disc.Address] = disc
		shouldEmit := !alreadySaved
		if shouldEmit {
			if prev, ok := e.scanEmit[disc.Address]; ok {
				drssi := disc.RSSI - prev.rssi
				if drssi < 0 {
					drssi = -drssi
				}
				if now.Sub(prev.at) < 1500*time.Millisecond &&
					prev.name == disc.Name &&
					prev.family == disc.Family &&
					prev.compatible == disc.Compatible &&
					drssi < 4 {
					shouldEmit = false
				}
			}
			if shouldEmit {
				e.scanEmit[disc.Address] = scanEmitRecord{
					at:         now,
					name:       disc.Name,
					family:     disc.Family,
					compatible: disc.Compatible,
					rssi:       disc.RSSI,
				}
			}
		}
		e.mu.Unlock()
		if shouldEmit {
			e.emit("scan.discovered", disc)
		}
	})

	if bleState != "on" {
		e.emit("ble.adapterState", map[string]any{"adapter": bleState})
	}

	if bleState != "on" && lanNet != "wifi" {
		if bleErr != nil {
			return nil, bleErr
		}
		if bleState == "permissions_missing" {
			return nil, model.NewError(model.ErrBLEPermissionsDenied, "BLE permissions denied")
		}
		return nil, model.NewError(model.ErrBLEAdapterOff, "Bluetooth is off and Wi-Fi is unavailable")
	}

	if lanNet == "wifi" {
		_ = e.net.StartMDNS(scanCtx, func(ev transport.MDNSEvent) {
			host := ev.Host
			if host == "" {
				host = ev.IP
			}
			addr := "wled:" + strings.ToLower(strings.TrimSpace(host))
			if ev.IP != "" {
				addr = "wled:" + ev.IP
			}
			disc := model.DiscoveredDevice{
				Address:     addr,
				Name:        ev.Name,
				Family:      model.FamilyWLED,
				Model:       "WLED",
				SubProtocol: "wled_json",
				Transport:   model.TransportWiFiLAN,
				IP:          ev.IP,
				Host:        host,
				RSSI:        -55,
				Compatible:  true,
			}
			if disc.Name == "" {
				disc.Name = host
			}
			e.mu.Lock()
			// Skip if a saved WLED already points to this IP/host.
			dup := false
			for _, rt := range e.devices {
				if rt.dev.Family == model.FamilyWLED && rt.dev.State.TransportMeta != nil {
					if (ev.IP != "" && rt.dev.State.TransportMeta.IP == ev.IP) || (host != "" && strings.EqualFold(rt.dev.State.TransportMeta.Host, host)) {
						dup = true
						break
					}
				}
			}
			e.discovered[disc.Address] = disc
			e.mu.Unlock()
			if !dup {
				e.emit("scan.discovered", disc)
			}
		})
	}

	return map[string]any{"ble": bleState, "lan": lanNet}, nil
}

// StopScan halts both BLE and mDNS discovery.
func (e *Engine) StopScan() error {
	e.mu.Lock()
	cancel := e.scanCancel
	e.scanCancel = nil
	e.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if e.ble != nil {
		_ = e.ble.StopScan()
	}
	if e.net != nil {
		_ = e.net.StopMDNS()
	}
	return nil
}

// ProbeWLEDHost checks a LAN WLED controller by IP/hostname and optionally adds it.
func (e *Engine) ProbeWLEDHost(ctx context.Context, rawHost string, add bool) (map[string]any, error) {
	lanNet, _, _ := e.net.NetworkState()
	if lanNet != "wifi" {
		return nil, model.NewError(model.ErrLANUnavailable, "Wi-Fi network unavailable")
	}
	host := strings.TrimSpace(rawHost)
	if host == "" {
		return nil, model.NewError(model.ErrInvalidParams, "host is required")
	}

	res, err := wled.ProbeHost(ctx, e.net.HTTPClient(false), host, false)
	if err != nil {
		return nil, err
	}

	id := wledDeviceID(res.Info.MAC, res.IP, host)

	e.mu.RLock()
	existing := e.findWLEDByIDOrIPLocked(id, res.IP, host)
	e.mu.RUnlock()
	if existing != nil {
		return map[string]any{
			"added":  false,
			"device": existing.snapshot(),
			"info":   res.Info,
		}, nil
	}

	infoCopy := res.Info
	dev := buildWLEDDevice(id, res.Name, host, res.IP, false, "", &infoCopy)
	if !add {
		return map[string]any{"added": false, "device": *dev, "info": res.Info}, nil
	}

	rt := e.registerDevice(dev, 0, 0, nil)
	if err := e.persistDevices(); err != nil {
		return nil, model.NewError(model.ErrGATTWriteFailed, err.Error())
	}
	if err := rt.queue.EnqueueOrdered(ctx, func(c context.Context) error {
		return rt.drv.Connect(c)
	}); err != nil {
		return nil, err
	}
	return map[string]any{
		"added":  true,
		"device": rt.snapshot(),
		"info":   res.Info,
	}, nil
}

// ConnectWLEDAP joins a controller's standalone Wi-Fi AP (e.g. WLED-AP -> 4.3.2.1),
// binds process/socket traffic to it without requiring internet, and connects or adds the device.
func (e *Engine) ConnectWLEDAP(ctx context.Context, deviceID, ssid, passphrase string, add bool) (map[string]any, error) {
	ssid = strings.TrimSpace(ssid)
	if ssid == "" {
		ssid = wled.DefaultAPSSID
	}

	// Mark any other AP WLED disconnected since Android holds one AP specifier at a time.
	e.mu.RLock()
	var existing *deviceRuntime
	if deviceID != "" {
		existing = e.devices[deviceID]
		if existing == nil {
			e.mu.RUnlock()
			return nil, model.NewError(model.ErrDeviceNotFound, "device not found")
		}
		existing.mu.Lock()
		if passphrase == "" && existing.dev.Config.WledConn != nil && existing.dev.Config.WledConn.ApPassphrase != "" {
			passphrase = existing.dev.Config.WledConn.ApPassphrase
		}
		existing.mu.Unlock()
	}
	if passphrase == "" && strings.EqualFold(ssid, wled.DefaultAPSSID) {
		passphrase = wled.DefaultAPPass
	}
	var disconnEvents []struct {
		id string
		st model.DeviceState
	}
	for _, rt := range e.devices {
		if rt == existing {
			continue
		}
		rt.mu.Lock()
		if rt.dev.Family == model.FamilyWLED && rt.dev.State.TransportMeta != nil && rt.dev.State.TransportMeta.WledMode == "ap" && rt.dev.State.TransportMeta.ApJoined {
			cp := *rt.dev.State.TransportMeta
			cp.ApJoined = false
			rt.dev.State.TransportMeta = &cp
			rt.dev.State.Connection = model.ConnDisconnected
			disconnEvents = append(disconnEvents, struct {
				id string
				st model.DeviceState
			}{rt.dev.ID, rt.dev.State.Clone()})
		}
		rt.mu.Unlock()
	}
	e.mu.RUnlock()
	for _, ev := range disconnEvents {
		e.emit("device.stateChanged", map[string]any{"deviceId": ev.id, "state": ev.st})
	}

	apIP, err := e.net.ConnectAP(ctx, ssid, passphrase)
	if err != nil {
		return nil, model.NewError(model.ErrWLEDAPConnectFailed, err.Error())
	}
	if apIP == "" {
		apIP = wled.PrimaryAPIP
	}

	res, err := wled.ProbeHost(ctx, e.net.HTTPClient(true), apIP, true)
	if err != nil {
		_ = e.net.DisconnectAP(ctx)
		return nil, model.NewError(model.ErrWLEDHostUnreachable, err.Error())
	}

	added := false
	var target *deviceRuntime
	if existing != nil {
		target = existing
		target.mu.Lock()
		tm := &model.TransportMeta{Kind: "wifi"}
		if target.dev.State.TransportMeta != nil {
			cp := *target.dev.State.TransportMeta
			tm = &cp
		}
		tm.WledMode = "ap"
		tm.ApSsid = ssid
		tm.ApJoined = true
		tm.IP = res.IP
		target.dev.State.TransportMeta = tm
		if target.dev.Config.WledConn == nil {
			target.dev.Config.WledConn = &model.WledConnConfig{}
		}
		target.dev.Config.WledConn.Mode = "ap"
		target.dev.Config.WledConn.ApSsid = ssid
		target.dev.Config.WledConn.ApPassphrase = passphrase
		target.dev.Config.WledConn.ApIP = res.IP
		target.mu.Unlock()
	} else {
		id := wledDeviceID(res.Info.MAC, res.IP, ssid)
		e.mu.RLock()
		found := e.devices[id]
		e.mu.RUnlock()
		if found != nil {
			target = found
			target.mu.Lock()
			if target.dev.State.TransportMeta != nil {
				cp := *target.dev.State.TransportMeta
				cp.WledMode = "ap"
				cp.ApSsid = ssid
				cp.ApJoined = true
				cp.IP = res.IP
				target.dev.State.TransportMeta = &cp
			}
			target.mu.Unlock()
		} else {
			infoCopy := res.Info
			dev := buildWLEDDevice(id, res.Name, "", res.IP, true, ssid, &infoCopy)
			dev.Config.WledConn.ApPassphrase = passphrase
			dev.State.TransportMeta.ApJoined = true
			if add {
				target = e.registerDevice(dev, 0, 0, nil)
				added = true
			} else {
				e.emitLANState()
				return map[string]any{"ip": res.IP, "added": false, "device": *dev}, nil
			}
		}
	}

	if err := target.queue.EnqueueOrdered(ctx, func(c context.Context) error {
		return target.drv.Connect(c)
	}); err != nil {
		return nil, model.AsBridgeError(err, model.ErrWLEDHostUnreachable)
	}
	_ = e.persistDevices()
	e.emitLANState()

	return map[string]any{
		"ip":     res.IP,
		"added":  added,
		"device": target.snapshot(),
	}, nil
}

// DisconnectWLEDAP releases the active WLED-AP network binding.
func (e *Engine) DisconnectWLEDAP(ctx context.Context) error {
	_ = e.net.DisconnectAP(ctx)
	e.mu.RLock()
	var affected []*deviceRuntime
	for _, rt := range e.devices {
		rt.mu.Lock()
		if rt.dev.Family == model.FamilyWLED && rt.dev.State.TransportMeta != nil && rt.dev.State.TransportMeta.WledMode == "ap" && rt.dev.State.TransportMeta.ApJoined {
			cp := *rt.dev.State.TransportMeta
			cp.ApJoined = false
			rt.dev.State.TransportMeta = &cp
			rt.dev.State.Connection = model.ConnDisconnected
			affected = append(affected, rt)
		}
		rt.mu.Unlock()
	}
	e.mu.RUnlock()
	for _, rt := range affected {
		_ = rt.drv.Disconnect(ctx)
		e.emitState(rt)
	}
	e.emitLANState()
	return nil
}

// OpenWLEDNativeSettings opens the controller's built-in /settings page.
func (e *Engine) OpenWLEDNativeSettings(deviceID string) (map[string]any, error) {
	rt, err := e.getDevice(deviceID)
	if err != nil {
		return nil, err
	}
	rt.mu.Lock()
	fam := rt.dev.Family
	host := ""
	if rt.dev.State.TransportMeta != nil {
		host = rt.dev.State.TransportMeta.IP
		if host == "" {
			host = rt.dev.State.TransportMeta.Host
		}
	}
	if host == "" && rt.dev.Config.WledConn != nil {
		if rt.dev.Config.WledConn.Mode == "ap" {
			host = wled.PrimaryAPIP
		} else {
			host = rt.dev.Config.WledConn.Host
		}
	}
	rt.mu.Unlock()
	if fam != model.FamilyWLED {
		return nil, model.NewError(model.ErrUnsupportedCap, "native /settings is only available for WLED")
	}
	if host == "" {
		return nil, model.NewError(model.ErrWLEDHostUnreachable, "WLED address is empty")
	}
	url := wled.BaseURL(host) + "/settings"
	if err := e.net.OpenNativeSettings(url); err != nil {
		return nil, model.NewError(model.ErrWLEDHostUnreachable, err.Error())
	}
	return map[string]any{"opened": true, "url": url}, nil
}

// AddDevice adds a discovered BLE or mDNS device to the persistent store and connects to it.
func (e *Engine) AddDevice(ctx context.Context, address string) (*model.Device, error) {
	key := address
	e.mu.RLock()
	disc, ok := e.discovered[key]
	if !ok {
		disc, ok = e.discovered[strings.ToUpper(address)]
	}
	e.mu.RUnlock()
	if !ok || !disc.Compatible {
		return nil, model.NewError(model.ErrDeviceNotFound, "device not found in scan results")
	}

	if disc.Family == model.FamilyWLED {
		host := disc.IP
		if host == "" {
			host = disc.Host
		}
		res, err := e.ProbeWLEDHost(ctx, host, true)
		if err != nil {
			return nil, err
		}
		dev := res["device"].(model.Device)
		return &dev, nil
	}

	dev := buildDeviceFromDiscovered(disc, e.activeScenePack())
	rt := e.registerDevice(dev, disc.BLEVersion, disc.ProductID, disc.AdvDiag)
	if err := rt.queue.EnqueueOrdered(ctx, func(c context.Context) error {
		return rt.drv.Connect(c)
	}); err != nil {
		e.removeRuntime(dev.ID)
		return nil, err
	}
	if err := e.persistDevices(); err != nil {
		return nil, model.NewError(model.ErrGATTWriteFailed, err.Error())
	}
	cp := rt.snapshot()
	return &cp, nil
}

// RemoveDevice disconnects and deletes a device from persistent storage, groups and favorites.
func (e *Engine) RemoveDevice(ctx context.Context, deviceID string) error {
	rt, err := e.getDevice(deviceID)
	if err != nil {
		return err
	}
	e.stopSoftEffects(rt)
	_ = rt.drv.Disconnect(ctx)
	e.removeRuntime(deviceID)

	e.mu.Lock()
	for gid, g := range e.groups {
		filtered := make([]string, 0, len(g.Members))
		for _, m := range g.Members {
			if m != deviceID {
				filtered = append(filtered, m)
			}
		}
		g.Members = filtered
		e.groups[gid] = g
	}
	favs := make([]model.Favorite, 0, len(e.favorites))
	for _, f := range e.favorites {
		if f.Target.Kind == "device" && f.Target.ID == deviceID {
			continue
		}
		favs = append(favs, f)
	}
	e.favorites = favs
	e.mu.Unlock()
	return e.persistAll()
}

// RenameDevice updates a saved garland's display name.
func (e *Engine) RenameDevice(deviceID, name string) (string, error) {
	rt, err := e.getDevice(deviceID)
	if err != nil {
		return "", err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return "", model.NewError(model.ErrInvalidParams, "name must not be empty")
	}
	if len([]rune(name)) > 40 {
		name = string([]rune(name)[:40])
	}
	rt.mu.Lock()
	rt.dev.Name = name
	rt.mu.Unlock()
	_ = e.persistDevices()
	return name, nil
}

// Connect connects a saved garland via its driver queue.
func (e *Engine) Connect(ctx context.Context, deviceID string) error {
	rt, err := e.getDevice(deviceID)
	if err != nil {
		return err
	}
	e.emit("device.connectionChanged", map[string]any{"deviceId": deviceID, "connection": model.ConnConnecting})
	return rt.queue.EnqueueOrdered(ctx, func(c context.Context) error {
		return rt.drv.Connect(c)
	})
}

// Disconnect disconnects a saved garland.
func (e *Engine) Disconnect(ctx context.Context, deviceID string) error {
	if rt, err := e.getDevice(deviceID); err != nil {
		// Also clean up an active raw diagnostic session if disconnected externally.
		if ds := e.getActiveDiag(strings.ToUpper(deviceID)); ds != nil {
			_ = e.CloseDiagSession(deviceID)
			return nil
		}
		return err
	} else {
		e.stopSoftEffects(rt)
		return rt.queue.EnqueueOrdered(ctx, func(c context.Context) error {
			return rt.drv.Disconnect(c)
		})
	}
}

// SetPower switches a garland on or off (Ordered queue).
func (e *Engine) SetPower(ctx context.Context, deviceID string, on bool) error {
	rt, err := e.requireReady(deviceID)
	if err != nil {
		return err
	}
	if !on {
		e.stopSoftEffects(rt)
	}
	if err := rt.queue.EnqueueOrdered(ctx, func(c context.Context) error {
		return rt.drv.SetPower(c, on)
	}); err != nil {
		return err
	}
	e.emitState(rt)
	_ = e.persistDevices()
	return nil
}

// SetBrightness updates brightness via the coalescing queue (flushed immediately on commit).
func (e *Engine) SetBrightness(ctx context.Context, deviceID string, pct int, commit bool) error {
	rt, err := e.requireReady(deviceID)
	if err != nil {
		return err
	}
	err = rt.queue.EnqueueCoalesced(ctx, "brightness", commit, func(c context.Context) error {
		return rt.drv.SetBrightness(c, pct)
	})
	if err != nil {
		return err
	}
	if commit {
		e.emitState(rt)
		_ = e.persistDevices()
	}
	return nil
}

// SetColor updates static RGB (and optional WLED slot 0..2) via the coalescing queue.
func (e *Engine) SetColor(ctx context.Context, deviceID string, r, g, b byte, slot int, commit bool) error {
	rt, err := e.requireReady(deviceID)
	if err != nil {
		return err
	}
	if slot > 0 && slot >= rt.dev.Caps.SupportsColorSlots {
		return model.NewError(model.ErrUnsupportedCap, "color slot not supported")
	}
	// If soft custom-color strobe (906) is active, update its color without stopping the strobe!
	rt.mu.Lock()
	inSoftStrobe := slot == 0 && rt.dev.State.ActiveMode == model.ModeScene && rt.dev.State.Scene.NativeID == model.SoftSceneStrobe
	if inSoftStrobe {
		rt.dev.State.Color = model.RGB{R: r, G: g, B: b}
	}
	rt.mu.Unlock()
	if inSoftStrobe {
		if commit {
			e.emitState(rt)
			_ = e.persistDevices()
		}
		return nil
	}
	e.stopSoftEffects(rt)
	key := fmt.Sprintf("color:%d", slot)
	err = rt.queue.EnqueueCoalesced(ctx, key, commit, func(c context.Context) error {
		return rt.drv.SetColor(c, r, g, b, slot)
	})
	if err != nil {
		return err
	}
	if commit {
		e.emitState(rt)
		_ = e.persistDevices()
	}
	return nil
}

// SetCCT updates white temperature and level via the coalescing queue.
func (e *Engine) SetCCT(ctx context.Context, deviceID string, warmthPct, brightnessPct int, commit bool) error {
	rt, err := e.requireReady(deviceID)
	if err != nil {
		return err
	}
	e.stopSoftEffects(rt)
	err = rt.queue.EnqueueCoalesced(ctx, "cct", commit, func(c context.Context) error {
		return rt.drv.SetCCT(c, warmthPct, brightnessPct)
	})
	if err != nil {
		return err
	}
	if commit {
		e.emitState(rt)
		_ = e.persistDevices()
	}
	return nil
}

// SetScene switches scene or adjusts scene parameters (slider-only calls coalesce).
func (e *Engine) SetScene(ctx context.Context, deviceID string, req driver.SceneReq, commit *bool) error {
	rt, err := e.requireReady(deviceID)
	if err != nil {
		return err
	}
	if req.NativeID != nil && IsSoftScene(*req.NativeID) {
		return e.startSoftScene(ctx, rt, req)
	}
	rt.mu.Lock()
	inSoft := rt.dev.State.ActiveMode == model.ModeScene && IsSoftScene(rt.dev.State.Scene.NativeID)
	rt.mu.Unlock()
	if req.NativeID == nil && inSoft {
		rt.mu.Lock()
		if req.SpeedPct != nil {
			rt.dev.State.Scene.SpeedPct = clampIntCore(*req.SpeedPct, 1, 100)
		}
		if req.Paused != nil {
			rt.dev.State.Scene.Paused = *req.Paused
		}
		if req.DirectionForward != nil {
			rt.dev.State.Scene.DirectionForward = *req.DirectionForward
		}
		rt.mu.Unlock()
		if commit == nil || *commit {
			e.emitState(rt)
		}
		return nil
	}
	e.stopSoftEffects(rt)
	isSliderOnly := req.NativeID == nil && req.DirectionForward == nil && req.Paused == nil && req.Loop == nil && req.PaletteID == nil
	if isSliderOnly {
		cFlag := true
		if commit != nil {
			cFlag = *commit
		}
		key := "scene:param"
		if req.SpeedPct != nil {
			key = "scene:speed"
		} else if req.IntensityPct != nil {
			key = "scene:intensity"
		} else if req.LengthPct != nil {
			key = "scene:length"
		}
		if err := rt.queue.EnqueueCoalesced(ctx, key, cFlag, func(c context.Context) error {
			return rt.drv.SetScene(c, req)
		}); err != nil {
			return err
		}
		if cFlag {
			e.emitState(rt)
			_ = e.persistDevices()
		}
		return nil
	}
	if err := rt.queue.EnqueueOrdered(ctx, func(c context.Context) error {
		return rt.drv.SetScene(c, req)
	}); err != nil {
		return err
	}
	e.emitState(rt)
	_ = e.persistDevices()
	return nil
}

// SetPalette sets a WLED palette.
func (e *Engine) SetPalette(ctx context.Context, deviceID string, paletteID int) error {
	rt, err := e.requireReady(deviceID)
	if err != nil {
		return err
	}
	e.stopSoftEffects(rt)
	if err := rt.queue.EnqueueOrdered(ctx, func(c context.Context) error {
		return rt.drv.SetPalette(c, paletteID)
	}); err != nil {
		return err
	}
	e.emitState(rt)
	return nil
}

// SetPreset applies an onboard WLED controller preset.
func (e *Engine) SetPreset(ctx context.Context, deviceID string, presetID int) error {
	rt, err := e.requireReady(deviceID)
	if err != nil {
		return err
	}
	e.stopSoftEffects(rt)
	if err := rt.queue.EnqueueOrdered(ctx, func(c context.Context) error {
		return rt.drv.SetPreset(c, presetID)
	}); err != nil {
		return err
	}
	e.emitState(rt)
	return nil
}

// SetSegments updates active WLED segments.
func (e *Engine) SetSegments(ctx context.Context, deviceID string, all bool, ids []int) error {
	rt, err := e.requireReady(deviceID)
	if err != nil {
		return err
	}
	if err := rt.queue.EnqueueOrdered(ctx, func(c context.Context) error {
		return rt.drv.SetSegments(c, all, ids)
	}); err != nil {
		return err
	}
	e.emitState(rt)
	return nil
}

// SetHardwareMic controls controller-side autonomous sound reactivity and phone-mic color modes.
func (e *Engine) SetHardwareMic(ctx context.Context, deviceID string, req driver.MicReq, commit *bool) error {
	rt, err := e.requireReady(deviceID)
	if err != nil {
		return err
	}
	rt.mu.Lock()
	curEff := rt.dev.State.HardwareMic.NativeEffectID
	inPhone := rt.phoneMicActive || rt.phoneMicPending
	rt.mu.Unlock()

	wantPhone := (req.NativeEffectID != nil && IsPhoneMicEffect(*req.NativeEffectID)) ||
		(req.NativeEffectID == nil && (inPhone || IsPhoneMicEffect(curEff)))
	if wantPhone {
		return e.setPhoneMic(ctx, rt, req)
	}

	e.stopSoftEffects(rt)
	sensOnly := req.SensitivityPct != nil && req.Enabled == nil && req.NativeEffectID == nil && req.PrimaryColor == nil && req.SecondaryColor == nil && req.PaletteID == nil && req.BrightnessPct == nil
	if sensOnly {
		cFlag := true
		if commit != nil {
			cFlag = *commit
		}
		if err := rt.queue.EnqueueCoalesced(ctx, "mic:sens", cFlag, func(c context.Context) error {
			return rt.drv.SetHardwareMic(c, req)
		}); err != nil {
			return err
		}
		if cFlag {
			e.emitState(rt)
		}
		return nil
	}
	if err := rt.queue.EnqueueOrdered(ctx, func(c context.Context) error {
		return rt.drv.SetHardwareMic(c, req)
	}); err != nil {
		return err
	}
	e.emitState(rt)
	return nil
}

// SetConfig persists and applies device configuration (colorOrder, ledCount, WLED /json/cfg, etc.).
func (e *Engine) SetConfig(ctx context.Context, deviceID string, patch model.ConfigPatch) (model.DeviceConfig, error) {
	rt, err := e.getDevice(deviceID)
	if err != nil {
		return model.DeviceConfig{}, err
	}
	if patch.ColorOrder != nil {
		if _, err := colororder.Validate(*patch.ColorOrder); err != nil {
			return model.DeviceConfig{}, model.NewError(model.ErrInvalidParams, err.Error())
		}
	}
	if err := rt.queue.EnqueueOrdered(ctx, func(c context.Context) error {
		return rt.drv.ApplyConfig(c, patch)
	}); err != nil {
		return model.DeviceConfig{}, err
	}
	_ = e.persistDevices()
	e.emitState(rt)
	rt.mu.Lock()
	cfg := rt.dev.Config
	rt.mu.Unlock()
	return cfg, nil
}

// ProbeRawChannelRequest matches the 3 modes of device.probeRawChannel:
//  1. {channel: 0..3} — light single raw wire output channel;
//  2. {colorOrder, color} — verify candidate profile by displaying logical color;
//  3. {restore: true} — finish wizard and restore original state.
type ProbeRawChannelRequest struct {
	DeviceID   string      `json:"deviceId"`
	Channel    *int        `json:"channel,omitempty"`
	ColorOrder string      `json:"colorOrder,omitempty"`
	Color      *model.RGBW `json:"color,omitempty"`
	Restore    bool        `json:"restore,omitempty"`
}

// ProbeRawChannel drives the interactive color profile calibration wizard.
func (e *Engine) ProbeRawChannel(ctx context.Context, req ProbeRawChannelRequest) (map[string]any, error) {
	rt, err := e.requireReady(req.DeviceID)
	if err != nil {
		return nil, err
	}
	e.stopSoftEffects(rt)

	if req.Restore {
		rt.mu.Lock()
		saved := rt.probeSaved
		rt.probeSaved = nil
		rt.mu.Unlock()
		if saved == nil {
			return map[string]any{}, nil
		}
		if err := rt.queue.EnqueueOrdered(ctx, func(c context.Context) error {
			return rt.drv.RestoreState(c, *saved)
		}); err != nil {
			return nil, err
		}
		e.emitState(rt)
		return map[string]any{"restored": true}, nil
	}

	rt.mu.Lock()
	if rt.probeSaved == nil {
		cp := rt.dev.State.Clone()
		rt.probeSaved = &cp
	}
	chCount := colororder.ChannelCount(rt.dev.Config.ColorOrder, rt.dev.Config.LightType)
	rt.mu.Unlock()

	var raw [4]byte
	switch {
	case req.Channel != nil:
		ch := *req.Channel
		if ch < 0 || ch >= chCount {
			return nil, model.NewError(model.ErrInvalidParams, fmt.Sprintf("channel %d out of range [0..%d]", ch, chCount-1))
		}
		raw[ch] = 255
	case req.ColorOrder != "" && req.Color != nil:
		cand, err := colororder.Validate(req.ColorOrder)
		if err != nil {
			return nil, model.NewError(model.ErrInvalidParams, err.Error())
		}
		var w byte
		if req.Color.W != nil {
			w = *req.Color.W
		}
		raw = colororder.CandidateRaw(cand, req.Color.R, req.Color.G, req.Color.B, w)
	default:
		return nil, model.NewError(model.ErrInvalidParams, "channel, colorOrder+color, or restore is required")
	}

	if err := rt.queue.EnqueueOrdered(ctx, func(c context.Context) error {
		return rt.drv.SendRawChannels(c, raw)
	}); err != nil {
		return nil, err
	}
	return map[string]any{}, nil
}

// SaveGroup creates or updates an optional synchronous group.
func (e *Engine) SaveGroup(groupID, name string, members []string) (model.Group, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(members) == 0 {
		return model.Group{}, model.NewError(model.ErrInvalidParams, "group name and members are required")
	}
	e.mu.Lock()
	if groupID == "" {
		groupID = fmt.Sprintf("g_%x", time.Now().UnixNano())
	}
	validMembers := make([]string, 0, len(members))
	seen := make(map[string]bool, len(members))
	for _, mid := range members {
		if _, ok := e.devices[mid]; ok && !seen[mid] {
			seen[mid] = true
			validMembers = append(validMembers, mid)
		}
	}
	g := model.Group{ID: groupID, Name: name, Members: validMembers}
	if _, exists := e.groups[groupID]; !exists {
		e.groupOrder = append(e.groupOrder, groupID)
	}
	e.groups[groupID] = g
	e.mu.Unlock()
	if err := e.persistAll(); err != nil {
		return model.Group{}, model.NewError(model.ErrGATTWriteFailed, err.Error())
	}
	return g, nil
}

// DeleteGroup deletes a group and any favorites targeting it (leaving garlands intact).
func (e *Engine) DeleteGroup(groupID string) error {
	e.mu.Lock()
	delete(e.groups, groupID)
	order := make([]string, 0, len(e.groupOrder))
	for _, id := range e.groupOrder {
		if id != groupID {
			order = append(order, id)
		}
	}
	e.groupOrder = order
	favs := make([]model.Favorite, 0, len(e.favorites))
	for _, f := range e.favorites {
		if f.Target.Kind == "group" && f.Target.ID == groupID {
			continue
		}
		favs = append(favs, f)
	}
	e.favorites = favs
	e.mu.Unlock()
	return e.persistAll()
}

// GroupApplyRequest describes a synchronous fan-out command to a group.
type GroupApplyRequest struct {
	GroupID        string `json:"groupId"`
	Action         string `json:"action"` // power | brightness | color | cct | preset | hardwareMic
	On             *bool  `json:"on,omitempty"`
	Pct            *int   `json:"pct,omitempty"`
	R              *uint8 `json:"r,omitempty"`
	G              *uint8 `json:"g,omitempty"`
	B              *uint8 `json:"b,omitempty"`
	WarmthPct      *int   `json:"warmthPct,omitempty"`
	BrightnessPct  *int   `json:"brightnessPct,omitempty"`
	PresetID       string `json:"presetId,omitempty"`
	SpeedPct       *int   `json:"speedPct,omitempty"`
	Enabled        *bool  `json:"enabled,omitempty"`
	SensitivityPct *int   `json:"sensitivityPct,omitempty"`
	Commit         *bool  `json:"commit,omitempty"`
}

// ApplyGroup executes a parallel fan-out across all members of a group, isolating
// individual device failures and emitting group.partialFailure when needed.
func (e *Engine) ApplyGroup(ctx context.Context, req GroupApplyRequest) ([]model.GroupFailure, error) {
	e.mu.RLock()
	g, ok := e.groups[req.GroupID]
	var preset *model.CrossPreset
	if req.PresetID != "" {
		for i := range e.presets {
			if e.presets[i].ID == req.PresetID {
				cp := e.presets[i]
				preset = &cp
				break
			}
		}
	}
	e.mu.RUnlock()
	if !ok {
		return nil, model.NewError(model.ErrDeviceNotFound, "group not found")
	}

	commit := true
	if req.Commit != nil {
		commit = *req.Commit
	}

	var (
		wg       sync.WaitGroup
		failMu   sync.Mutex
		failures []model.GroupFailure
	)
	for _, memberID := range g.Members {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			err := e.applyGroupToMember(ctx, id, req, preset, commit)
			if err != nil {
				be := model.AsBridgeError(err, model.ErrGATTWriteFailed)
				failMu.Lock()
				failures = append(failures, model.GroupFailure{DeviceID: id, Code: be.Code, Message: be.Message})
				failMu.Unlock()
			}
		}(memberID)
	}
	wg.Wait()

	if len(failures) > 0 {
		e.emit("group.partialFailure", map[string]any{
			"groupId": req.GroupID,
			"action":  req.Action,
			"failed":  failures,
		})
	}
	if failures == nil {
		failures = []model.GroupFailure{}
	}
	return failures, nil
}

func (e *Engine) applyGroupToMember(ctx context.Context, deviceID string, req GroupApplyRequest, preset *model.CrossPreset, commit bool) error {
	rt, err := e.requireReady(deviceID)
	if err != nil {
		return err
	}
	switch req.Action {
	case "power":
		on := req.On != nil && *req.On
		return e.SetPower(ctx, deviceID, on)
	case "brightness":
		if rt.dev.State.ActiveMode == model.ModeHardwareMic && !rt.dev.Caps.SupportsMicBrightness {
			return nil
		}
		pct := 0
		if req.Pct != nil {
			pct = *req.Pct
		}
		return e.SetBrightness(ctx, deviceID, pct, commit)
	case "color":
		var r, g, b byte
		if req.R != nil {
			r = *req.R
		}
		if req.G != nil {
			g = *req.G
		}
		if req.B != nil {
			b = *req.B
		}
		return e.SetColor(ctx, deviceID, r, g, b, 0, commit)
	case "cct":
		w, l := 50, 80
		if req.WarmthPct != nil {
			w = *req.WarmthPct
		}
		if req.BrightnessPct != nil {
			l = *req.BrightnessPct
		}
		return e.SetCCT(ctx, deviceID, w, l, commit)
	case "preset":
		var sreq driver.SceneReq
		if preset != nil {
			if nid, ok := preset.Map[rt.dev.Family]; ok {
				sreq.NativeID = &nid
			}
			rt.mu.Lock()
			rt.dev.State.GroupPreset = preset.ID
			rt.mu.Unlock()
		}
		if req.SpeedPct != nil {
			sreq.SpeedPct = req.SpeedPct
		}
		return e.SetScene(ctx, deviceID, sreq, req.Commit)
	case "hardwareMic":
		if !rt.dev.Caps.SupportsHardwareMic {
			return nil
		}
		mreq := driver.MicReq{
			Enabled:        req.Enabled,
			SensitivityPct: req.SensitivityPct,
		}
		if preset != nil {
			if nid, ok := preset.Map[rt.dev.Family]; ok {
				mreq.NativeEffectID = &nid
			}
		}
		return e.SetHardwareMic(ctx, deviceID, mreq, req.Commit)
	default:
		return model.NewError(model.ErrInvalidParams, "unknown group action "+req.Action)
	}
}

// SaveFavorite captures a one-tap favorite from the current device or group state.
func (e *Engine) SaveFavorite(name string, target model.FavoriteTarget) (model.Favorite, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return model.Favorite{}, model.NewError(model.ErrInvalidParams, "favorite name is required")
	}
	var fav model.Favorite
	e.mu.Lock()
	switch target.Kind {
	case "device":
		rt := e.devices[target.ID]
		if rt == nil {
			e.mu.Unlock()
			return model.Favorite{}, model.NewError(model.ErrDeviceNotFound, "device not found")
		}
		rt.mu.Lock()
		st := rt.dev.State.Clone()
		scenes := append([]model.SceneItem(nil), rt.dev.Catalog.Scenes...)
		rt.mu.Unlock()
		bri := st.Brightness
		col := st.Color
		snap := &model.FavoriteSnapshot{
			ActiveMode: st.ActiveMode,
			Color:      &col,
			Brightness: &bri,
		}
		preview := []string{fmt.Sprintf("#%02x%02x%02x", col.R, col.G, col.B)}
		switch st.ActiveMode {
		case model.ModeScene:
			nid := st.Scene.NativeID
			snap.SceneNativeID = &nid
			for _, sc := range scenes {
				if sc.NativeID == nid && len(sc.Palette) > 0 {
					preview = append([]string(nil), sc.Palette...)
					break
				}
			}
		case model.ModePreset:
			if st.ActivePresetID != nil {
				pid := *st.ActivePresetID
				snap.PresetID = &pid
			}
		case model.ModeWhiteCCT:
			w, l := st.CCT.WarmthPct, st.CCT.WhiteLevelPct
			snap.WarmthPct = &w
			snap.WhiteLevelPct = &l
			preview = []string{"#ffcf8f"}
		case model.ModeHardwareMic:
			mid := st.HardwareMic.NativeEffectID
			snap.MicEffectID = &mid
			preview = []string{"#ff6fae", "#8f7cf6", "#5ec8f2"}
		}
		fav = model.Favorite{
			ID:       fmt.Sprintf("f_%x", time.Now().UnixNano()),
			Name:     name,
			Target:   target,
			Preview:  preview,
			Snapshot: snap,
		}
	case "group":
		g, ok := e.groups[target.ID]
		if !ok {
			e.mu.Unlock()
			return model.Favorite{}, model.NewError(model.ErrDeviceNotFound, "group not found")
		}
		presetID := "p_warm"
		bri := 70
		if len(g.Members) > 0 {
			if rt := e.devices[g.Members[0]]; rt != nil {
				rt.mu.Lock()
				if rt.dev.State.GroupPreset != "" {
					presetID = rt.dev.State.GroupPreset
				}
				bri = rt.dev.State.Brightness
				rt.mu.Unlock()
			}
		}
		preview := []string{"#ffb56b", "#ff9a4d", "#ffcf8f"}
		for _, p := range e.presets {
			if p.ID == presetID && len(p.Palette) > 0 {
				preview = append([]string(nil), p.Palette...)
				break
			}
		}
		fav = model.Favorite{
			ID:       fmt.Sprintf("f_%x", time.Now().UnixNano()),
			Name:     name,
			Target:   target,
			Preview:  preview,
			Snapshot: &model.FavoriteSnapshot{Preset: presetID, Brightness: &bri},
		}
	default:
		e.mu.Unlock()
		return model.Favorite{}, model.NewError(model.ErrInvalidParams, "invalid favorite target kind")
	}
	e.favorites = append(e.favorites, fav)
	e.mu.Unlock()
	if err := e.persistAll(); err != nil {
		return model.Favorite{}, model.NewError(model.ErrGATTWriteFailed, err.Error())
	}
	return fav, nil
}

// DeleteFavorite removes a saved favorite.
func (e *Engine) DeleteFavorite(favoriteID string) error {
	e.mu.Lock()
	out := make([]model.Favorite, 0, len(e.favorites))
	for _, f := range e.favorites {
		if f.ID != favoriteID {
			out = append(out, f)
		}
	}
	e.favorites = out
	e.mu.Unlock()
	return e.persistAll()
}

// ApplyFavorite recalls a saved favorite onto its target device or group.
func (e *Engine) ApplyFavorite(ctx context.Context, favoriteID string) error {
	e.mu.RLock()
	var fav *model.Favorite
	for i := range e.favorites {
		if e.favorites[i].ID == favoriteID {
			cp := e.favorites[i]
			fav = &cp
			break
		}
	}
	e.mu.RUnlock()
	if fav == nil {
		return model.NewError(model.ErrDeviceNotFound, "favorite not found")
	}

	snap := fav.Snapshot
	if fav.Target.Kind == "group" {
		on := true
		if _, err := e.ApplyGroup(ctx, GroupApplyRequest{GroupID: fav.Target.ID, Action: "power", On: &on}); err != nil {
			return err
		}
		if snap != nil && snap.Preset != "" {
			action := "preset"
			if snap.Preset == "p_rhythm" || snap.Preset == "p_energy" {
				action = "hardwareMic"
			}
			en := true
			if _, err := e.ApplyGroup(ctx, GroupApplyRequest{GroupID: fav.Target.ID, Action: action, PresetID: snap.Preset, Enabled: &en}); err != nil {
				return err
			}
		}
		if snap != nil && snap.Brightness != nil {
			commit := true
			_, err := e.ApplyGroup(ctx, GroupApplyRequest{GroupID: fav.Target.ID, Action: "brightness", Pct: snap.Brightness, Commit: &commit})
			return err
		}
		return nil
	}

	if snap == nil {
		return e.SetPower(ctx, fav.Target.ID, true)
	}
	switch snap.ActiveMode {
	case model.ModeScene:
		if snap.SceneNativeID != nil {
			if err := e.SetScene(ctx, fav.Target.ID, driver.SceneReq{NativeID: snap.SceneNativeID}, nil); err != nil {
				return err
			}
		}
	case model.ModePreset:
		if snap.PresetID != nil {
			if err := e.SetPreset(ctx, fav.Target.ID, *snap.PresetID); err != nil {
				return err
			}
		}
	case model.ModeWhiteCCT:
		w, l := 70, 80
		if snap.WarmthPct != nil {
			w = *snap.WarmthPct
		}
		if snap.WhiteLevelPct != nil {
			l = *snap.WhiteLevelPct
		}
		if err := e.SetCCT(ctx, fav.Target.ID, w, l, true); err != nil {
			return err
		}
	case model.ModeHardwareMic:
		en := true
		if err := e.SetHardwareMic(ctx, fav.Target.ID, driver.MicReq{Enabled: &en, NativeEffectID: snap.MicEffectID}, nil); err != nil {
			return err
		}
	default:
		if snap.Color != nil {
			if err := e.SetColor(ctx, fav.Target.ID, snap.Color.R, snap.Color.G, snap.Color.B, 0, true); err != nil {
				return err
			}
		}
	}
	if snap.Brightness != nil {
		return e.SetBrightness(ctx, fav.Target.ID, *snap.Brightness, true)
	}
	return nil
}

// --- internal helpers ---

func (e *Engine) registerDevice(dev *model.Device, bleVer byte, prodID uint16, advDiag *model.AdvInfoDiag) *deviceRuntime {
	rt := &deviceRuntime{
		dev:     dev,
		bleVer:  bleVer,
		prodID:  prodID,
		advDiag: advDiag,
		queue:   transport.NewDeviceQueue(e.paceForDevice(dev)),
	}
	rt.drv = e.makeDriver(rt)
	e.mu.Lock()
	if _, exists := e.devices[dev.ID]; !exists {
		e.order = append(e.order, dev.ID)
	}
	e.devices[dev.ID] = rt
	e.mu.Unlock()
	return rt
}

func (e *Engine) removeRuntime(id string) {
	e.mu.Lock()
	rt := e.devices[id]
	delete(e.devices, id)
	order := make([]string, 0, len(e.order))
	for _, x := range e.order {
		if x != id {
			order = append(order, x)
		}
	}
	e.order = order
	e.mu.Unlock()
	if rt != nil && rt.queue != nil {
		rt.queue.Close()
	}
}

func (e *Engine) getDevice(id string) (*deviceRuntime, error) {
	e.mu.RLock()
	rt := e.devices[id]
	e.mu.RUnlock()
	if rt == nil {
		return nil, model.NewError(model.ErrDeviceNotFound, "device not found")
	}
	return rt, nil
}

func (e *Engine) requireReady(id string) (*deviceRuntime, error) {
	rt, err := e.getDevice(id)
	if err != nil {
		return nil, err
	}
	rt.mu.Lock()
	conn := rt.dev.State.Connection
	fam := rt.dev.Family
	rt.mu.Unlock()
	if conn != model.ConnReady {
		if conn == model.ConnBusyOtherApp {
			return nil, model.NewError(model.ErrDeviceBusySingleConn, "controller busy with another app")
		}
		if conn == model.ConnUnreachableLAN {
			return nil, model.NewError(model.ErrWLEDHostUnreachable, "WLED controller unreachable")
		}
		if fam != model.FamilyWLED && e.ble.AdapterState() == "off" {
			return nil, model.NewError(model.ErrBLEAdapterOff, "Bluetooth is off")
		}
		return nil, model.NewError(model.ErrDeviceDisconnected, "device is not connected")
	}
	return rt, nil
}

func (e *Engine) emitState(rt *deviceRuntime) {
	rt.mu.Lock()
	id := rt.dev.ID
	st := rt.dev.State.Clone()
	rt.mu.Unlock()
	e.emit("device.stateChanged", map[string]any{"deviceId": id, "state": st})
}

func (e *Engine) emitLANState() {
	lanNet, ssid, apSsid := e.net.NetworkState()
	e.NotifyLANState(lanNet, ssid, apSsid)
}

func (e *Engine) findWLEDByIDOrIPLocked(id, ip, host string) *deviceRuntime {
	if rt := e.devices[id]; rt != nil {
		return rt
	}
	for _, rt := range e.devices {
		rt.mu.Lock()
		isWled := rt.dev.Family == model.FamilyWLED && rt.dev.State.TransportMeta != nil
		var tmIP, tmHost string
		if isWled {
			tmIP = rt.dev.State.TransportMeta.IP
			tmHost = rt.dev.State.TransportMeta.Host
		}
		rt.mu.Unlock()
		if !isWled {
			continue
		}
		if ip != "" && tmIP == ip {
			return rt
		}
		if host != "" && strings.EqualFold(tmHost, host) {
			return rt
		}
	}
	return nil
}

func (e *Engine) persistDevices() error {
	return e.persistAll()
}

func (e *Engine) persistAll() error {
	e.mu.RLock()
	savedDevs := make([]store.SavedDevice, 0, len(e.order))
	for _, id := range e.order {
		if rt := e.devices[id]; rt != nil {
			cp := rt.snapshot()
			savedDevs = append(savedDevs, savedFromDevice(&cp, rt.bleVer, rt.prodID))
		}
	}
	groups := make([]model.Group, 0, len(e.groupOrder))
	for _, gid := range e.groupOrder {
		if g, ok := e.groups[gid]; ok {
			groups = append(groups, g)
		}
	}
	favs := append([]model.Favorite(nil), e.favorites...)
	e.mu.RUnlock()

	return e.store.Update(func(snap *store.Snapshot) error {
		snap.Devices = savedDevs
		snap.Groups = groups
		snap.Favorites = favs
		return nil
	})
}

func wledDeviceID(mac, ip, host string) string {
	clean := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(mac), ":", ""))
	if len(clean) == 12 {
		return fmt.Sprintf("%s:%s:%s:%s:%s:%s", clean[0:2], clean[2:4], clean[4:6], clean[6:8], clean[8:10], clean[10:12])
	}
	if ip != "" {
		return "wled:" + ip
	}
	return "wled:" + strings.ToLower(strings.TrimSpace(host))
}
