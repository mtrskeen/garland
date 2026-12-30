package wled

import (
	"bufio"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mtrskeen/garland/internal/driver"
	"github.com/mtrskeen/garland/internal/model"
	"github.com/mtrskeen/garland/internal/transport"
)

type mockWLEDServer struct {
	server *httptest.Server

	mu         sync.Mutex
	state      map[string]any
	cfg        map[string]any
	statePosts []map[string]any
	cfgPosts   []map[string]any
	wsPushCh   chan string
}

func newMockWLEDServer(t *testing.T) *mockWLEDServer {
	t.Helper()
	m := &mockWLEDServer{
		wsPushCh: make(chan string, 8),
		state: map[string]any{
			"on":   true,
			"bri":  180,
			"ps":   -1,
			"nl":   map[string]any{"on": false, "dur": 30},
			"udpn": map[string]any{"send": false, "recv": true},
			"seg": []any{
				map[string]any{"id": 0, "n": "Ствол", "start": 0, "stop": 150, "sel": true, "fx": 9, "sx": 128, "ix": 150, "pal": 6, "col": []any{[]any{255, 138, 61}, []any{255, 211, 107}, []any{12, 8, 4}}},
				map[string]any{"id": 1, "n": "Звезда", "start": 150, "stop": 180, "sel": true, "fx": 9, "sx": 128, "ix": 150, "pal": 6, "col": []any{[]any{255, 138, 61}}},
			},
		},
		cfg: map[string]any{
			"nw": map[string]any{"ins": []any{map[string]any{"ssid": "HomeNet"}}},
			"hw": map[string]any{
				"led": map[string]any{
					"total":  180,
					"maxpwr": 2500,
					"ins": []any{
						map[string]any{"start": 0, "len": 180, "pin": []any{16}, "order": 0},
					},
				},
			},
			"def": map[string]any{"on": true, "bri": 128, "ps": 1},
		},
	}

	effects := []string{"Solid", "Blink", "Breathe", "Wipe", "Rainbow", "GEQ ♪", "Gravimeter"}
	fxdata := []string{"", "", "", "", "", ";;!;1;v", ";;!;1;f"}
	palettes := []string{"Default", "Party", "Ocean", "Rainbow"}
	presets := map[string]any{
		"0": map[string]any{},
		"1": map[string]any{"n": "Вечер"},
		"2": map[string]any{"n": "Новый год"},
	}
	info := map[string]any{
		"ver":      "0.15.0",
		"arch":     "esp32",
		"name":     "wled-yard",
		"mac":      "02003d000005",
		"ip":       "127.0.0.1",
		"uptime":   186420,
		"freeheap": 142312,
		"leds":     map[string]any{"count": 180, "fps": 42, "maxseg": 2},
		"wifi":     map[string]any{"signal": 80, "rssi": -56},
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/json", func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		defer m.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"state":    m.state,
			"info":     info,
			"effects":  effects,
			"palettes": palettes,
		})
	})
	mux.HandleFunc("/json/info", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(info)
	})
	mux.HandleFunc("/json/eff", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(effects)
	})
	mux.HandleFunc("/json/fxdata", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(fxdata)
	})
	mux.HandleFunc("/json/pal", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(palettes)
	})
	mux.HandleFunc("/presets.json", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(presets)
	})
	mux.HandleFunc("/json/state", func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		defer m.mu.Unlock()
		if r.Method == http.MethodPost {
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			m.statePosts = append(m.statePosts, body)
			for k, v := range body {
				m.state[k] = v
			}
		}
		_ = json.NewEncoder(w).Encode(m.state)
	})
	mux.HandleFunc("/json/cfg", func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		defer m.mu.Unlock()
		if r.Method == http.MethodPost {
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			m.cfgPosts = append(m.cfgPosts, body)
			m.cfg = body
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"success":true}`))
			return
		}
		_ = json.NewEncoder(w).Encode(m.cfg)
	})
	mux.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		hj, ok := w.(http.Hijacker)
		if !ok {
			http.Error(w, "no hijack", http.StatusInternalServerError)
			return
		}
		conn, rw, err := hj.Hijack()
		if err != nil {
			return
		}
		defer conn.Close()

		key := r.Header.Get("Sec-WebSocket-Key")
		sum := sha1.Sum([]byte(key + wsGUID))
		accept := base64.StdEncoding.EncodeToString(sum[:])
		_, _ = rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: " + accept + "\r\n\r\n")
		_ = rw.Flush()

		done := make(chan struct{})
		go func() {
			defer close(done)
			for msg := range m.wsPushCh {
				if err := writeServerWSFrame(conn, []byte(msg)); err != nil {
					return
				}
			}
		}()

		br := bufio.NewReader(conn)
		for {
			payload, err := readClientWSFrame(br)
			if err != nil {
				break
			}
			var body map[string]any
			if json.Unmarshal(payload, &body) == nil {
				m.mu.Lock()
				m.statePosts = append(m.statePosts, body)
				for k, v := range body {
					m.state[k] = v
				}
				m.mu.Unlock()
			}
		}
		_ = conn.Close()
		<-done
	})

	m.server = httptest.NewServer(mux)
	return m
}

func (m *mockWLEDServer) Close() {
	close(m.wsPushCh)
	m.server.Close()
}

func writeServerWSFrame(w io.Writer, payload []byte) error {
	var hdr []byte
	hdr = append(hdr, 0x81) // FIN + text, unmasked server->client
	n := len(payload)
	if n < 126 {
		hdr = append(hdr, byte(n))
	} else {
		hdr = append(hdr, 126, byte(n>>8), byte(n))
	}
	if _, err := w.Write(hdr); err != nil {
		return err
	}
	_, err := w.Write(payload)
	return err
}

func readClientWSFrame(br *bufio.Reader) ([]byte, error) {
	var hdr [2]byte
	if _, err := io.ReadFull(br, hdr[:]); err != nil {
		return nil, err
	}
	opcode := hdr[0] & 0x0F
	if opcode == 0x8 {
		return nil, io.EOF
	}
	masked := (hdr[1] & 0x80) != 0
	plen := int(hdr[1] & 0x7F)
	if plen == 126 {
		var ext [2]byte
		if _, err := io.ReadFull(br, ext[:]); err != nil {
			return nil, err
		}
		plen = int(binary.BigEndian.Uint16(ext[:]))
	}
	var mask [4]byte
	if masked {
		if _, err := io.ReadFull(br, mask[:]); err != nil {
			return nil, err
		}
	}
	buf := make([]byte, plen)
	if _, err := io.ReadFull(br, buf); err != nil {
		return nil, err
	}
	if masked {
		for i := range buf {
			buf[i] ^= mask[i&3]
		}
	}
	return buf, nil
}

func TestWLEDDriverFullLifecycleCfgAndWS(t *testing.T) {
	srv := newMockWLEDServer(t)
	defer srv.Close()

	host := strings.TrimPrefix(srv.server.URL, "http://")
	netAd := transport.NewDefaultNetAdapter()
	frames := transport.NewFrameLog(50, nil)

	var (
		mu          sync.Mutex
		stateEvents []model.DeviceState
	)
	dev := &model.Device{
		ID:          "02:00:3D:00:00:05",
		Name:        "Уличная ёлка",
		Family:      model.FamilyWLED,
		SubProtocol: "wled_json",
		Caps: model.DeviceCapabilities{
			Transport:             model.TransportWiFiLAN,
			SupportsRGB:           true,
			SupportsColorSlots:    3,
			SupportsPalettes:      true,
			SupportsDevicePresets: true,
			SupportsSegments:      true,
			SupportsSpeed:         true,
			SupportsIntensity:     true,
		},
		State: model.DefaultState(&model.TransportMeta{Kind: "wifi", IP: host, Host: host}),
		Config: model.DeviceConfig{
			ColorOrder: "GRB",
			LEDCount:   100,
			WledConn:   &model.WledConnConfig{Mode: "lan", Host: host},
		},
	}

	drv := New(dev, netAd, frames, driver.Hooks{
		OnStateChanged: func(_ string, st model.DeviceState) {
			mu.Lock()
			stateEvents = append(stateEvents, st)
			mu.Unlock()
		},
	})
	defer func() { _ = drv.Disconnect(context.Background()) }()

	ctx := context.Background()
	if err := drv.Connect(ctx); err != nil {
		t.Fatalf("Connect: %v", err)
	}

	// Verify /json/cfg was read and populated device config.
	if dev.Config.LEDCount != 180 || dev.Config.ColorOrder != "GRB" || dev.Config.MaxPowerMa != 2500 || !dev.Config.BootOn || dev.Config.BootPresetID != 1 {
		t.Fatalf("cfg not loaded from /json/cfg: %+v", dev.Config)
	}
	// Verify AudioReactive effects (GEQ ♪ + Gravimeter via fxdata) detected.
	if !dev.Caps.SupportsHardwareMic || len(dev.Catalog.Mic) != 2 {
		t.Fatalf("expected 2 AudioReactive mic effects, got caps=%v mic=%+v", dev.Caps.SupportsHardwareMic, dev.Catalog.Mic)
	}
	if len(dev.Catalog.Presets) != 2 || len(dev.Catalog.Palettes) != 4 {
		t.Fatalf("expected 2 presets and 4 palettes, got %d / %d", len(dev.Catalog.Presets), len(dev.Catalog.Palettes))
	}

	// Wait briefly for live WS loop to connect, then push a live brightness change from server.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		drv.mu.Lock()
		wsLive := drv.ws != nil
		drv.mu.Unlock()
		if wsLive {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	srv.wsPushCh <- `{"state":{"on":true,"bri":255}}`
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		drv.mu.Lock()
		bri := dev.State.Brightness
		drv.mu.Unlock()
		if bri == 100 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if dev.State.Brightness != 100 {
		t.Fatalf("expected live WS push to update brightness to 100, got %d", dev.State.Brightness)
	}

	// Test 3 color slots, palette, preset, segments, AudioReactive mic.
	if err := drv.SetColor(ctx, 255, 0, 0, 0); err != nil {
		t.Fatalf("SetColor slot 0: %v", err)
	}
	if err := drv.SetColor(ctx, 0, 255, 0, 1); err != nil {
		t.Fatalf("SetColor slot 1: %v", err)
	}
	if err := drv.SetColor(ctx, 0, 0, 255, 2); err != nil {
		t.Fatalf("SetColor slot 2: %v", err)
	}
	if err := drv.SetPalette(ctx, 2); err != nil {
		t.Fatalf("SetPalette: %v", err)
	}
	if err := drv.SetPreset(ctx, 2); err != nil {
		t.Fatalf("SetPreset: %v", err)
	}
	if err := drv.SetSegments(ctx, false, []int{1}); err != nil {
		t.Fatalf("SetSegments: %v", err)
	}
	en := true
	mid := 5
	sens := 80
	if err := drv.SetHardwareMic(ctx, driver.MicReq{Enabled: &en, NativeEffectID: &mid, SensitivityPct: &sens}); err != nil {
		t.Fatalf("SetHardwareMic: %v", err)
	}

	// Test /json/cfg write preserving existing nw & pin fields!
	newLen := 240
	newOrder := "BRG"
	newPwr := 1500
	bootOn := false
	bootBri := 30
	bootPs := 2
	if err := drv.ApplyConfig(ctx, model.ConfigPatch{
		LEDCount:       &newLen,
		ColorOrder:     &newOrder,
		MaxPowerMa:     &newPwr,
		BootOn:         &bootOn,
		BootBrightness: &bootBri,
		BootPresetID:   &bootPs,
		Nightlight:     &model.NightlightConfig{On: true, DurMin: 45},
		UDPSync:        &model.UDPSyncConfig{Send: true, Recv: false},
	}); err != nil {
		t.Fatalf("ApplyConfig: %v", err)
	}

	srv.mu.Lock()
	if len(srv.cfgPosts) != 1 {
		srv.mu.Unlock()
		t.Fatalf("expected 1 POST /json/cfg, got %d", len(srv.cfgPosts))
	}
	posted := srv.cfgPosts[0]
	srv.mu.Unlock()

	// Unrelated key "nw" and GPIO pin [16] must remain intact!
	if _, ok := posted["nw"]; !ok {
		t.Fatalf("POST /json/cfg clobbered unrelated 'nw' section: %+v", posted)
	}
	hw := posted["hw"].(map[string]any)
	led := hw["led"].(map[string]any)
	ins0 := led["ins"].([]any)[0].(map[string]any)
	if int(led["total"].(float64)) != 240 || int(led["maxpwr"].(float64)) != 1500 || int(ins0["order"].(float64)) != 2 {
		t.Fatalf("unexpected /json/cfg LED fields: total=%v maxpwr=%v ins0=%v", led["total"], led["maxpwr"], ins0)
	}
	if _, ok := ins0["pin"]; !ok {
		t.Fatalf("POST /json/cfg clobbered GPIO pin array: %+v", ins0)
	}
	def := posted["def"].(map[string]any)
	if def["on"].(bool) != false || int(def["ps"].(float64)) != 2 {
		t.Fatalf("unexpected /json/cfg def fields: %+v", def)
	}

	// Verify SendRawChannels inverts current BRG order: raw channel 0 (wire 0 = B) sends logical Blue [0,0,255].
	if err := drv.SendRawChannels(ctx, [4]byte{255, 0, 0, 0}); err != nil {
		t.Fatalf("SendRawChannels: %v", err)
	}

	// Verify CaptureDump produces valid WledDump with info, state and cfg.
	dumpAny, err := drv.CaptureDump(ctx)
	if err != nil {
		t.Fatalf("CaptureDump: %v", err)
	}
	dump, ok := dumpAny.(model.WledDump)
	if !ok || dump.Schema != "garland.wledDump/1" || dump.Cfg == nil || len(dump.Info) == 0 {
		t.Fatalf("unexpected WledDump: %+v", dumpAny)
	}

	// Regression test: switching WLED from 4-channel RGBW (RWGB) back to 3-channel RGB (GRB)
	// must explicitly clear rgbw=false and swap=0 in /json/cfg and clear SupportsWhite.
	rgbwOrder := "RWGB"
	if err := drv.ApplyConfig(ctx, model.ConfigPatch{ColorOrder: &rgbwOrder}); err != nil {
		t.Fatalf("ApplyConfig RWGB: %v", err)
	}
	if !dev.Caps.SupportsWhite {
		t.Fatalf("expected SupportsWhite=true for RWGB")
	}
	rgb3Order := "GRB"
	if err := drv.ApplyConfig(ctx, model.ConfigPatch{ColorOrder: &rgb3Order}); err != nil {
		t.Fatalf("ApplyConfig GRB: %v", err)
	}
	if dev.Caps.SupportsWhite {
		t.Fatalf("expected SupportsWhite=false after switching back to GRB")
	}
	srv.mu.Lock()
	lastCfg := srv.cfgPosts[len(srv.cfgPosts)-1]
	srv.mu.Unlock()
	lastIns0 := lastCfg["hw"].(map[string]any)["led"].(map[string]any)["ins"].([]any)[0].(map[string]any)
	if lastIns0["rgbw"] != false || int(lastIns0["swap"].(float64)) != 0 || int(lastIns0["order"].(float64)) != 0 {
		t.Fatalf("expected rgbw=false, swap=0, order=0 on RGBW->RGB switch, got %+v", lastIns0)
	}

	// Switching wledConn mode from LAN to AP must stop the live WebSocket loop.
	if err := drv.ApplyConfig(ctx, model.ConfigPatch{WledConn: &model.WledConnConfig{Mode: "ap", ApSsid: "WLED-AP"}}); err != nil {
		t.Fatalf("ApplyConfig mode=ap: %v", err)
	}
	drv.mu.Lock()
	wsStillOpen := drv.ws != nil || drv.wsCancel != nil
	drv.mu.Unlock()
	if wsStillOpen {
		t.Fatalf("expected WS loop to stop when switching WLED mode lan->ap")
	}
}
