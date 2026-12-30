package bridge_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mtrskeen/garland/internal/bridge"
	"github.com/mtrskeen/garland/internal/core"
	"github.com/mtrskeen/garland/internal/model"
	bxproto "github.com/mtrskeen/garland/internal/protocol/banlanx"
	slproto "github.com/mtrskeen/garland/internal/protocol/starlight"
	zgproto "github.com/mtrskeen/garland/internal/protocol/zengge"
	"github.com/mtrskeen/garland/internal/transport"
)

func callRPC(t *testing.T, d *bridge.Dispatcher, method string, params any) (bool, map[string]any, *model.BridgeError) {
	t.Helper()
	if params == nil {
		params = map[string]any{}
	}
	reqBytes, err := json.Marshal(map[string]any{
		"id":     "req_test",
		"method": method,
		"params": params,
	})
	if err != nil {
		t.Fatal(err)
	}
	respStr := d.HandleJSON(context.Background(), string(reqBytes))
	var resp struct {
		ID    string             `json:"id"`
		OK    bool               `json:"ok"`
		Data  map[string]any     `json:"data"`
		Error *model.BridgeError `json:"error"`
	}
	if err := json.Unmarshal([]byte(respStr), &resp); err != nil {
		t.Fatalf("unmarshal response for %s: %v (%s)", method, err, respStr)
	}
	return resp.OK, resp.Data, resp.Error
}

func mustRPC(t *testing.T, d *bridge.Dispatcher, method string, params any) map[string]any {
	t.Helper()
	ok, data, berr := callRPC(t, d, method, params)
	if !ok {
		t.Fatalf("RPC %s failed: %+v", method, berr)
	}
	return data
}

// TestBridgeJSParity verifies 100% agreement between Go Bridge Dispatcher and ui/js/bridge.js.
func TestBridgeJSParity(t *testing.T) {
	raw, err := os.ReadFile("../../ui/js/bridge.js")
	if err != nil {
		t.Fatalf("read bridge.js: %v", err)
	}
	src := string(raw)
	quoted := regexp.MustCompile(`'([A-Za-z_.]+)'`)
	extract := func(name string) map[string]bool {
		idx := strings.Index(src, "var "+name+" = [")
		if idx < 0 {
			t.Fatalf("array %s missing in bridge.js", name)
		}
		end := strings.Index(src[idx:], "];")
		out := map[string]bool{}
		for _, m := range quoted.FindAllStringSubmatch(src[idx:idx+end], -1) {
			out[m[1]] = true
		}
		return out
	}
	checkEqual := func(label string, goList []string, jsSet map[string]bool) {
		goSet := map[string]bool{}
		for _, x := range goList {
			goSet[x] = true
			if !jsSet[x] {
				t.Errorf("%s: %s in Go but missing in bridge.js", label, x)
			}
		}
		for x := range jsSet {
			if !goSet[x] {
				t.Errorf("%s: %s in bridge.js but missing in Go", label, x)
			}
		}
	}
	checkEqual("METHODS", bridge.SupportedMethods, extract("METHODS"))
	checkEqual("EVENTS", bridge.SupportedEvents, extract("EVENTS"))
	checkEqual("ERROR_CODES", model.AllErrorCodes, extract("ERROR_CODES"))
}

func buildZenggeScanRecord(name string) []byte {
	var rec []byte
	rec = append(rec, byte(len(name)+1), 0x09)
	rec = append(rec, []byte(name)...)
	mfr := make([]byte, 29)
	mfr[0], mfr[1], mfr[2], mfr[3] = 0x01, 0x5A, 0x53, 6
	mfr[10], mfr[11] = 0x00, 0xA3 // Symphony
	rec = append(rec, byte(len(mfr)+1), 0xFF)
	rec = append(rec, mfr...)
	return rec
}

func buildMaskedGen4Status(power bool, r, g, b, chipOrder, key byte) []byte {
	frame := make([]byte, 53)
	frame[0], frame[1], frame[2], frame[3], frame[4], frame[5] = 0x53, 0x02, 0x00, 0x01, 0x00, 47
	copy(frame[11:18], "V2.1.05")
	frame[19] = 0x86
	if power {
		frame[29] = 0x01
	}
	frame[31] = chipOrder
	frame[32] = bxproto.Gen4ModeStaticColor
	frame[35] = 0xFF
	frame[37], frame[38], frame[39] = r, g, b
	frame[42], frame[43], frame[45] = 5, 60, 10
	masked, _ := bxproto.MaskGen4Frame(frame, key)
	return masked
}

func startTestWLEDServer(t *testing.T) *httptest.Server {
	t.Helper()
	var (
		mu  sync.Mutex
		cfg = map[string]any{
			"hw":  map[string]any{"led": map[string]any{"total": 100, "maxpwr": 850, "ins": []any{map[string]any{"start": 0, "len": 100, "order": 0}}}},
			"def": map[string]any{"on": true, "bri": 128, "ps": 0},
		}
		state = map[string]any{
			"on":  true,
			"bri": 180,
			"seg": []any{map[string]any{"id": 0, "start": 0, "stop": 100, "sel": true, "fx": 0, "col": []any{[]any{255, 170, 90}}}},
		}
	)
	mux := http.NewServeMux()
	mux.HandleFunc("/json", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"state":    state,
			"info":     map[string]any{"ver": "0.15.0", "arch": "esp32", "name": "Походная", "mac": "02003d000006", "leds": map[string]any{"count": 100, "fps": 60, "maxseg": 1}},
			"effects":  []string{"Solid", "Blink", "Breathe", "Rainbow", "GEQ ♪"},
			"palettes": []string{"Default", "Party", "Rainbow"},
		})
	})
	mux.HandleFunc("/json/info", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"ver": "0.15.0", "arch": "esp32", "mac": "02003d000006", "leds": map[string]any{"count": 100, "fps": 60}})
	})
	mux.HandleFunc("/json/state", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Method == http.MethodPost {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			for k, v := range body {
				state[k] = v
			}
		}
		_ = json.NewEncoder(w).Encode(state)
	})
	mux.HandleFunc("/json/cfg", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Method == http.MethodPost {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			cfg = body
		}
		_ = json.NewEncoder(w).Encode(cfg)
	})
	mux.HandleFunc("/json/eff", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]string{"Solid", "Blink", "Breathe", "Rainbow", "GEQ ♪"})
	})
	mux.HandleFunc("/json/pal", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]string{"Default", "Party", "Rainbow"})
	})
	mux.HandleFunc("/presets.json", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"1": map[string]any{"n": "Вечер"}})
	})
	return httptest.NewServer(mux)
}

func TestEndToEndAllFourDriversWizardGroupsAndPersistence(t *testing.T) {
	dataDir := t.TempDir()
	wledSrv := startTestWLEDServer(t)
	defer wledSrv.Close()
	wledHost := strings.TrimPrefix(wledSrv.URL, "http://")

	ble := transport.NewVirtualBLEAdapter()

	// 1. Virtual Zengge Symphony controller
	zgDev := &transport.VirtualBLEDevice{
		ScanEvent: transport.BLEScanEvent{
			MAC:        "02:00:5A:00:00:01",
			Name:       "LEDnetWF010203",
			RSSI:       -55,
			ScanRecord: buildZenggeScanRecord("LEDnetWF010203"),
		},
		MTU: 186,
		Services: []model.GattService{{
			UUID:  zgproto.ServiceUUID,
			Chars: []model.GattChar{{UUID: zgproto.WriteCharUUID, Props: []string{"W", "WNR"}}, {UUID: zgproto.NotifyCharUUID, Props: []string{"N"}}},
		}},
		OnWrite: func(_ *transport.VirtualBLEDevice, _, _ string, data []byte, emit func(string, []byte)) {
			_, _, payload, err := zgproto.ReassembleV0([][]byte{data})
			if err == nil && len(payload) >= 1 && payload[0] == 0x81 {
				st := []byte{0x81, 0xA3, 0x23, 0x61, 0xF0, 0x00, 0x10, 0x20, 0x30, 0x00, 0x09, 0x00, 0x00}
				st = append(st, zgproto.Checksum(st))
				resp, _ := zgproto.SegmentV0(1, zgproto.CmdWithResponse, st, 182)
				emit(zgproto.NotifyCharUUID, resp[0])
			}
		},
	}
	ble.AddDevice(zgDev)

	// 2. Virtual BanlanX Gen 4 (SP630E) with XOR-masked status response
	bxDev := &transport.VirtualBLEDevice{
		ScanEvent: transport.BLEScanEvent{
			MAC:        "02:00:B1:00:00:02",
			Name:       "SP630E",
			RSSI:       -62,
			ScanRecord: []byte{0x02, 0x01, 0x06, 0x05, 0xFF, 0x53, 0x50, 0x1F, 0x10},
		},
		MTU: 186,
		Services: []model.GattService{{
			UUID:  bxproto.PrimaryServiceUUID,
			Chars: []model.GattChar{{UUID: bxproto.PrimaryWriteNotifyUUID, Props: []string{"W", "WNR", "N"}}},
		}},
		OnWrite: func(_ *transport.VirtualBLEDevice, _, _ string, data []byte, emit func(string, []byte)) {
			if len(data) >= 2 && data[0] == 0x53 && data[1] == 0x02 {
				emit(bxproto.PrimaryWriteNotifyUUID, buildMaskedGen4Status(true, 0xAA, 0xBB, 0xCC, 0x02 /* GRB */, 0x3C))
			}
		},
	}
	ble.AddDevice(bxDev)

	// 3. Virtual Star Lighting controller
	slDev := &transport.VirtualBLEDevice{
		ScanEvent: transport.BLEScanEvent{
			MAC:        "02:00:57:00:00:03",
			Name:       "Star Lighting",
			RSSI:       -68,
			ScanRecord: []byte{0x02, 0x01, 0x06, 0x06, 0xFF, 0x15, 0x35, 0x01, 0x02, 0x03},
		},
		MTU: 23,
		Services: []model.GattService{{
			UUID:  slproto.ServiceUUID,
			Chars: []model.GattChar{{UUID: slproto.WriteCharUUID, Props: []string{"W", "WNR"}}, {UUID: slproto.NotifyCharUUID, Props: []string{"N"}}},
		}},
	}
	ble.AddDevice(slDev)

	// 4. Unknown BLE device (for 1-tap dump without adding)
	ble.AddDevice(&transport.VirtualBLEDevice{
		ScanEvent: transport.BLEScanEvent{
			MAC:        "02:00:00:00:00:99",
			Name:       "Mystery Strip",
			RSSI:       -75,
			ScanRecord: []byte{0x02, 0x01, 0x06, 0x05, 0xFF, 0x09, 0x0D, 0xAA, 0xBB},
		},
		Services: []model.GattService{{UUID: "0000ffd0-0000-1000-8000-00805f9b34fb", Chars: []model.GattChar{{UUID: "ffd1", Props: []string{"W"}}}}},
	})

	var sharedDump string
	var openedSettingsURL string
	netAd := transport.NewDefaultNetAdapter()
	netAd.OnConnectAP = func(_ context.Context, ssid, _ string) (string, error) {
		return wledHost, nil
	}
	netAd.OnOpenSettings = func(u string) error {
		openedSettingsURL = u
		return nil
	}
	netAd.OnShareText = func(_, text string) error {
		sharedDump = text
		return nil
	}

	var (
		evMu   sync.Mutex
		events []string
	)
	eng, err := core.New(core.Options{
		DataDir:          dataDir,
		BLE:              ble,
		Net:              netAd,
		MinWriteInterval: 5 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("core.New: %v", err)
	}
	defer eng.Close()

	disp := bridge.New(eng, func(msg string) {
		evMu.Lock()
		events = append(events, msg)
		evMu.Unlock()
	})

	// Discovery finds all 3 BLE families + unknown when includeUnknown=true.
	mustRPC(t, disp, "discovery.startScan", map[string]any{"includeUnknown": true})
	mustRPC(t, disp, "discovery.stopScan", map[string]any{})

	// Add Zengge, BanlanX, Star Lighting and WLED (via AP connectAp).
	mustRPC(t, disp, "device.add", map[string]any{"address": "02:00:5A:00:00:01"})
	mustRPC(t, disp, "device.add", map[string]any{"address": "02:00:B1:00:00:02"})
	mustRPC(t, disp, "device.add", map[string]any{"address": "02:00:57:00:00:03"})
	apData := mustRPC(t, disp, "wled.connectAp", map[string]any{"ssid": "WLED-AP", "passphrase": "wled1234", "add": true})
	wledID := apData["device"].(map[string]any)["id"].(string)

	// --- Test Zengge software colorOrder permutation (GRB), no double-dimming & hardware mic 0x27 ---
	mustRPC(t, disp, "device.setConfig", map[string]any{"deviceId": "02:00:5A:00:00:01", "colorOrder": "GRB", "ledCount": 150})
	zgDev.ClearWrites()
	// Set brightness to 50% (hardware 0x3B 01), then set logical Red (255,0,0).
	// Symphony/Unified must NOT double-dim RGB in 0x31: wire GRB must still receive (0, 255, 0)!
	mustRPC(t, disp, "device.setBrightness", map[string]any{"deviceId": "02:00:5A:00:00:01", "pct": 50, "commit": true})
	mustRPC(t, disp, "device.setColor", map[string]any{"deviceId": "02:00:5A:00:00:01", "r": 255, "g": 0, "b": 0, "commit": true})
	mustRPC(t, disp, "device.setHardwareMic", map[string]any{"deviceId": "02:00:5A:00:00:01", "enabled": true, "nativeEffectId": 1, "sensitivityPct": 80})

	var sawGrbRed, sawHwMic27 bool
	for _, w := range zgDev.Writes() {
		_, _, payload, err := zgproto.ReassembleV0([][]byte{w.Data})
		if err != nil {
			continue
		}
		// GRB red = wire (0, 255, 0) in 0x31 command
		if len(payload) == 9 && payload[0] == 0x31 && payload[1] == 0x00 && payload[2] == 0xFF && payload[3] == 0x00 {
			sawGrbRed = true
		}
		if len(payload) == 13 && payload[0] == 0x73 && payload[1] == 0x01 && payload[2] == zgproto.MicSourceDeviceHW {
			sawHwMic27 = true
		}
	}
	if !sawGrbRed {
		t.Fatalf("expected Zengge GRB software permutation to write (0,255,0) for logical Red")
	}
	if !sawHwMic27 {
		t.Fatalf("expected Zengge Symphony hardware mic to use MicSourceDeviceHW (0x27)")
	}

	// --- Test Star Lighting software colorOrder permutation (BRG) & brightness 3..1000 ---
	mustRPC(t, disp, "device.setConfig", map[string]any{"deviceId": "02:00:57:00:00:03", "colorOrder": "BRG", "ledCount": 120})
	slDev.ClearWrites()
	mustRPC(t, disp, "device.setColor", map[string]any{"deviceId": "02:00:57:00:00:03", "r": 255, "g": 0, "b": 0, "commit": true})
	mustRPC(t, disp, "device.setBrightness", map[string]any{"deviceId": "02:00:57:00:00:03", "pct": 50, "commit": true})
	mustRPC(t, disp, "device.setHardwareMic", map[string]any{"deviceId": "02:00:57:00:00:03", "enabled": true, "nativeEffectId": 2, "sensitivityPct": 75})

	var sawSlBrgRed, sawSlBri500, sawSlMic bool
	for _, w := range slDev.Writes() {
		// BRG red = wire (B=0, R=255, G=0) at bytes [9..11] of 0xBC 04 06 ... 55
		if len(w.Data) == 13 && w.Data[1] == 0x04 && w.Data[9] == 0 && w.Data[10] == 255 && w.Data[11] == 0 {
			sawSlBrgRed = true
		}
		if bytes.Equal(w.Data, slproto.Brightness(500)) {
			sawSlBri500 = true
		}
		if bytes.Equal(w.Data, slproto.HardwareMicSource(true)) {
			sawSlMic = true
		}
	}
	if !sawSlBrgRed || !sawSlBri500 || !sawSlMic {
		t.Fatalf("Star Lighting writes missing: brgRed=%v bri500=%v hwMic=%v", sawSlBrgRed, sawSlBri500, sawSlMic)
	}

	// --- Test Interactive Color Profile Wizard (device.probeRawChannel) ---
	// Zengge is currently in GRB software mode. Probing raw channel 0 MUST bypass GRB and send (255,0,0)!
	zgDev.ClearWrites()
	mustRPC(t, disp, "device.probeRawChannel", map[string]any{"deviceId": "02:00:5A:00:00:01", "channel": 0})
	mustRPC(t, disp, "device.probeRawChannel", map[string]any{"deviceId": "02:00:5A:00:00:01", "channel": 1})
	mustRPC(t, disp, "device.probeRawChannel", map[string]any{
		"deviceId":   "02:00:5A:00:00:01",
		"colorOrder": "BRG",
		"color":      map[string]any{"r": 0, "g": 0, "b": 255},
	})
	mustRPC(t, disp, "device.probeRawChannel", map[string]any{"deviceId": "02:00:5A:00:00:01", "restore": true})

	var sawRawCh0, sawRawCh1, sawVerifyBRGBlue, sawRestoredMic bool
	for _, w := range zgDev.Writes() {
		_, _, payload, err := zgproto.ReassembleV0([][]byte{w.Data})
		if err != nil {
			continue
		}
		if len(payload) == 9 && payload[0] == 0x31 {
			if payload[1] == 255 && payload[2] == 0 && payload[3] == 0 {
				// Both channel 0 and BRG blue (wire 0 = B = 255) produce (255, 0, 0).
				if !sawRawCh0 {
					sawRawCh0 = true
				} else {
					sawVerifyBRGBlue = true
				}
			}
			if payload[1] == 0 && payload[2] == 255 && payload[3] == 0 {
				sawRawCh1 = true
			}
		}
		if len(payload) == 13 && payload[0] == 0x73 && payload[1] == 0x01 {
			sawRestoredMic = true
		}
	}
	if !sawRawCh0 || !sawRawCh1 || !sawVerifyBRGBlue || !sawRestoredMic {
		t.Fatalf("color wizard sequence mismatch: ch0=%v ch1=%v verify=%v restored=%v", sawRawCh0, sawRawCh1, sawVerifyBRGBlue, sawRestoredMic)
	}

	// --- Test BanlanX single-connection busy error ---
	mustRPC(t, disp, "device.disconnect", map[string]any{"deviceId": "02:00:B1:00:00:02"})
	bxDev.Busy = true
	ok, _, berr := callRPC(t, disp, "device.connect", map[string]any{"deviceId": "02:00:B1:00:00:02"})
	if ok || berr == nil || berr.Code != model.ErrDeviceBusySingleConn {
		t.Fatalf("expected DEVICE_BUSY_SINGLE_CONN, got ok=%v err=%+v", ok, berr)
	}

	// --- Test Mixed BLE + WLED Synchronous Group Fan-Out & Partial Failure Isolation ---
	grp := mustRPC(t, disp, "group.save", map[string]any{
		"name":    "Ёлки",
		"members": []string{"02:00:5A:00:00:01", wledID, "02:00:B1:00:00:02"},
	})
	gid := grp["id"].(string)
	applyRes := mustRPC(t, disp, "group.apply", map[string]any{
		"groupId":  gid,
		"action":   "preset",
		"presetId": "p_rainbow",
	})
	failed := applyRes["failed"].([]any)
	if len(failed) != 1 || failed[0].(map[string]any)["deviceId"] != "02:00:B1:00:00:02" {
		t.Fatalf("expected exactly BanlanX in partial failure list, got %+v", failed)
	}

	// --- Test Favorites & WLED native /settings & One-Tap Diagnostics ---
	fav := mustRPC(t, disp, "favorite.save", map[string]any{
		"name":   "Вечер",
		"target": map[string]any{"kind": "group", "id": gid},
	})
	mustRPC(t, disp, "favorite.apply", map[string]any{"favoriteId": fav["id"]})

	mustRPC(t, disp, "wled.openNativeSettings", map[string]any{"deviceId": wledID})
	if !strings.HasSuffix(openedSettingsURL, "/settings") {
		t.Fatalf("expected /settings URL, got %q", openedSettingsURL)
	}

	unkDump := mustRPC(t, disp, "diag.captureDump", map[string]any{"deviceId": "02:00:00:00:00:99", "share": true})
	if unkDump["schema"] != "garland.gattDump/1" || sharedDump == "" {
		t.Fatalf("unexpected unknown BLE dump: %+v, shared=%d bytes", unkDump["schema"], len(sharedDump))
	}

	wledDump := mustRPC(t, disp, "diag.captureDump", map[string]any{"deviceId": wledID})
	if wledDump["schema"] != "garland.wledDump/1" {
		t.Fatalf("unexpected WLED dump schema: %v", wledDump["schema"])
	}

	// --- Test Persistence Across Engine Restart ---
	eng.Close()
	eng2, err := core.New(core.Options{DataDir: dataDir, BLE: ble, Net: netAd})
	if err != nil {
		t.Fatalf("core.New reload: %v", err)
	}
	defer eng2.Close()
	boot := eng2.Bootstrap()
	if len(boot.Devices) != 4 || len(boot.Groups) != 1 || len(boot.Favorites) != 1 {
		t.Fatalf("reloaded bootstrap mismatch: devices=%d groups=%d favs=%d", len(boot.Devices), len(boot.Groups), len(boot.Favorites))
	}
	var foundZg, foundSl bool
	for _, d := range boot.Devices {
		if d.ID == "02:00:5A:00:00:01" && d.Config.ColorOrder == "GRB" && d.Config.LEDCount == 150 {
			foundZg = true
		}
		if d.ID == "02:00:57:00:00:03" && d.Config.ColorOrder == "BRG" && d.Config.LEDCount == 120 {
			foundSl = true
		}
	}
	if !foundZg || !foundSl {
		t.Fatalf("saved per-garland colorOrder/ledCount did not persist across restart: %+v", boot.Devices)
	}
}
