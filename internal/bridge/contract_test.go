package bridge_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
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

	// --- Test Star Lighting hardware colorOrder (0x02 BRG) & brightness 3..1000 ---
	slDev.ClearWrites()
	mustRPC(t, disp, "device.setConfig", map[string]any{"deviceId": "02:00:57:00:00:03", "colorOrder": "BRG", "ledCount": 120})
	mustRPC(t, disp, "device.setColor", map[string]any{"deviceId": "02:00:57:00:00:03", "r": 255, "g": 0, "b": 0, "commit": true})
	mustRPC(t, disp, "device.setBrightness", map[string]any{"deviceId": "02:00:57:00:00:03", "pct": 50, "commit": true})
	mustRPC(t, disp, "device.setHardwareMic", map[string]any{"deviceId": "02:00:57:00:00:03", "enabled": true, "nativeEffectId": 2, "sensitivityPct": 75})

	ordBrg, _ := slproto.SetColorOrder(slproto.OrderBRG)
	var sawSlBrgOrder, sawSlRed04, sawSlBri500, sawSlMic bool
	for _, w := range slDev.Writes() {
		if bytes.Equal(w.Data, ordBrg) {
			sawSlBrgOrder = true
		}
		// With hardware 0x02 BRG set on controller, 0x04 carries logical red (255,0,0) directly.
		if len(w.Data) == 13 && w.Data[1] == 0x04 && w.Data[9] == 255 && w.Data[10] == 0 && w.Data[11] == 0 {
			sawSlRed04 = true
		}
		if bytes.Equal(w.Data, slproto.Brightness(500)) {
			sawSlBri500 = true
		}
		if bytes.Equal(w.Data, slproto.HardwareMicSource(true)) {
			sawSlMic = true
		}
	}
	if !sawSlBrgOrder || !sawSlRed04 || !sawSlBri500 || !sawSlMic {
		t.Fatalf("Star Lighting writes missing: brgOrder=%v red04=%v bri500=%v hwMic=%v", sawSlBrgOrder, sawSlRed04, sawSlBri500, sawSlMic)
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

func TestDiagInteractiveInterceptBLEAndWiFi(t *testing.T) {
	ble := transport.NewVirtualBLEAdapter()
	netAd := transport.NewDefaultNetAdapter()

	// Unknown ELK-BLEDOM peripheral with 0x1800, 0x180A, READ, WRITE, NOTIFY and INDICATE.
	unkMAC := "02:00:00:00:01:08"
	unkDev := &transport.VirtualBLEDevice{
		ScanEvent: transport.BLEScanEvent{
			MAC:        unkMAC,
			Name:       "ELK-BLEDOM0C",
			RSSI:       -61,
			ScanRecord: []byte{0x02, 0x01, 0x06, 0x03, 0x03, 0xF0, 0xFF, 0x0D, 0x09, 'E', 'L', 'K', '-', 'B', 'L', 'E', 'D', 'O', 'M', '0', 'C'},
		},
		MTU: 185,
		Services: []model.GattService{
			{UUID: "00001800-0000-1000-8000-00805f9b34fb", Chars: []model.GattChar{{UUID: "2a00", Props: []string{"R"}}}},
			{UUID: "0000180a-0000-1000-8000-00805f9b34fb", Chars: []model.GattChar{
				{UUID: "2a29", Props: []string{"R"}},
				{UUID: "2a24", Props: []string{"R"}},
				{UUID: "2a26", Props: []string{"R"}},
			}},
			{UUID: "0000fff0-0000-1000-8000-00805f9b34fb", Chars: []model.GattChar{
				{UUID: "fff3", Props: []string{"W", "WNR"}},
				{UUID: "fff4", Props: []string{"R", "N"}, Desc: []string{"2902"}},
				{UUID: "fff5", Props: []string{"I"}, Desc: []string{"2902"}},
			}},
		},
		CharValues: map[string][]byte{
			"2a00": []byte("ELK-BLEDOM0C"),
			"2a29": []byte("ELK-Tech"),
			"2a24": []byte("BLEDOM-RGB"),
			"2a26": []byte("1.4.2"),
			"fff4": {0x7E, 0x00, 0x04, 0x80, 0x00, 0x01, 0x00, 0x00, 0xEF},
		},
		OnWrite: func(_ *transport.VirtualBLEDevice, _, _ string, data []byte, emit func(string, []byte)) {
			if len(data) > 0 && data[0] == 0x7E {
				emit("fff4", []byte{0x7E, 0x00, 0x04, 0x80, 0x00, 0x01, 0x00, 0x00, 0xEF})
			}
		},
	}
	ble.AddDevice(unkDev)

	// Saved Starlight device to verify diag session on an already-connected saved device preserves its link & notify callback.
	slMAC := "02:00:57:00:00:11"
	slDev := &transport.VirtualBLEDevice{
		ScanEvent: transport.BLEScanEvent{
			MAC:        slMAC,
			Name:       "Star Saved",
			RSSI:       -60,
			ScanRecord: []byte{0x02, 0x01, 0x06, 0x06, 0xFF, 0x15, 0x35, 0x01, 0x02, 0x03},
		},
		MTU: 64,
		Services: []model.GattService{{
			UUID: slproto.ServiceUUID,
			Chars: []model.GattChar{
				{UUID: slproto.WriteCharUUID, Props: []string{"W", "WNR"}},
				{UUID: slproto.NotifyCharUUID, Props: []string{"N"}, Desc: []string{"2902"}},
			},
		}},
	}
	ble.AddDevice(slDev)

	eng, err := core.New(core.Options{
		DataDir:          t.TempDir(),
		BLE:              ble,
		Net:              netAd,
		MinWriteInterval: 50 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("core.New: %v", err)
	}
	defer eng.Close()

	var (
		evMu       sync.Mutex
		diagFrames []map[string]any
		discovered []map[string]any
	)
	disp := bridge.New(eng, func(raw string) {
		var ev struct {
			Event   string         `json:"event"`
			Payload map[string]any `json:"payload"`
		}
		if json.Unmarshal([]byte(raw), &ev) == nil {
			evMu.Lock()
			if ev.Event == "diag.frame" {
				diagFrames = append(diagFrames, ev.Payload)
			} else if ev.Event == "scan.discovered" {
				discovered = append(discovered, ev.Payload)
			}
			evMu.Unlock()
		}
	})

	// 1. Scan with includeUnknown=true discovers ELK-BLEDOM0C with serviceUuids & hint.
	mustRPC(t, disp, "discovery.startScan", map[string]any{"includeUnknown": true})
	mustRPC(t, disp, "discovery.stopScan", nil)
	evMu.Lock()
	var sawUnk bool
	for _, d := range discovered {
		if d["address"] == unkMAC && d["compatible"] == false && strings.Contains(d["hint"].(string), "ELK-BLEDOM") {
			sawUnk = true
		}
	}
	evMu.Unlock()
	if !sawUnk {
		t.Fatalf("expected unknown ELK-BLEDOM0C in scan.discovered with hint, got %+v", discovered)
	}

	// 2. Open raw diagnostic session WITHOUT device.add.
	sess := mustRPC(t, disp, "diag.openSession", map[string]any{"deviceId": unkMAC})
	if sess["connected"] != true {
		t.Fatalf("expected connected=true, got %+v", sess["connected"])
	}
	devInfo := sess["deviceInfo"].(map[string]any)
	if devInfo["manufacturer"] != "ELK-Tech" || devInfo["modelNumber"] != "BLEDOM-RGB" || devInfo["firmwareRev"] != "1.4.2" {
		t.Fatalf("unexpected auto-read deviceInfo: %+v", devInfo)
	}
	subs := sess["subscribed"].([]any)
	if len(subs) != 2 {
		t.Fatalf("expected 2 subscribed NOTIFY/INDICATE chars (fff4, fff5), got %+v", subs)
	}
	cls := sess["classification"].(map[string]any)
	if !strings.Contains(cls["guessedFamily"].(string), "ELK-BLEDOM") {
		t.Fatalf("unexpected classification: %+v", cls)
	}

	// 3. Manual readChar on fff4.
	rd := mustRPC(t, disp, "diag.readChar", map[string]any{"deviceId": unkMAC, "serviceUuid": "fff0", "charUuid": "fff4"})
	if rd["hex"] != "7E 00 04 80 00 01 00 00 EF" {
		t.Fatalf("unexpected readChar hex: %+v", rd)
	}

	// 4. Built-in probeWrite + custom HEX probeWrite with >=50ms pacing.
	t0 := time.Now()
	mustRPC(t, disp, "diag.probeWrite", map[string]any{"deviceId": unkMAC, "probeId": "elk_bledom", "action": "red"})
	mustRPC(t, disp, "diag.probeWrite", map[string]any{"deviceId": unkMAC, "charUuid": "fff3", "hex": "7E 00 04 F0 00 01 FF 00 EF"})
	if elapsed := time.Since(t0); elapsed < 45*time.Millisecond {
		t.Fatalf("expected >= 50ms pacing between diagnostic probe writes, got %v", elapsed)
	}
	if len(unkDev.Writes()) != 2 {
		t.Fatalf("expected 2 BLE writes to unknown peripheral, got %d", len(unkDev.Writes()))
	}

	// 5. Mark user reaction and verify it binds to TX frame + recent RX frames.
	rxRes := mustRPC(t, disp, "diag.markReaction", map[string]any{
		"deviceId": unkMAC,
		"reaction": "changed_color",
		"note":     "Загорелась красным",
	})
	rec := rxRes["reaction"].(map[string]any)
	if rec["txHex"] != "7E 00 04 F0 00 01 FF 00 EF" || len(rec["recentRx"].([]any)) == 0 {
		t.Fatalf("unexpected recorded reaction: %+v", rec)
	}

	// 6. Export full BLE passport JSON.
	dump := mustRPC(t, disp, "diag.captureDump", map[string]any{"deviceId": unkMAC})
	if dump["schema"] != "garland.gattDump/1" {
		t.Fatalf("unexpected schema: %v", dump["schema"])
	}
	if dump["deviceInfo"] == nil || dump["classification"] == nil || len(dump["reactions"].([]any)) != 1 {
		t.Fatalf("incomplete BLE passport dump: %+v", dump)
	}

	// 7. Close diagnostic session and verify raw GATT connection is disconnected.
	mustRPC(t, disp, "diag.closeSession", map[string]any{"deviceId": unkMAC})
	if unkDev.IsConnected() {
		t.Fatal("expected unknown BLE peripheral to be disconnected on diag.closeSession")
	}

	// 8. Verify opening/closing diag session on an already-connected saved device keeps it connected
	// and preserves its driver's live notify callback.
	mustRPC(t, disp, "device.add", map[string]any{"address": slMAC})
	if !slDev.IsConnected() {
		t.Fatal("expected saved starlight device to be connected")
	}
	mustRPC(t, disp, "diag.openSession", map[string]any{"deviceId": slMAC})
	mustRPC(t, disp, "diag.closeSession", map[string]any{"deviceId": slMAC})
	if !slDev.IsConnected() {
		t.Fatal("diag.closeSession must NOT disconnect an already-connected saved device")
	}
	// Emit Starlight brightness notify (500/1000 = 50%) and confirm driver still handles it.
	slDev.EmitNotify(slproto.NotifyCharUUID, []byte{0xBC, 0x05, 0x06, 0x01, 0xF4, 0x00, 0x00, 0x00, 0x00, 0x55})
	boot := eng.Bootstrap()
	if len(boot.Devices) != 1 || boot.Devices[0].State.Brightness != 50 {
		t.Fatalf("saved device driver notify callback lost after diag session: %+v", boot.Devices)
	}

	// 9. Local Wi-Fi probe security checks: loopback & public IPs strictly forbidden.
	for _, forbidden := range []string{"127.0.0.1", "::1", "localhost", "8.8.8.8", "1.1.1.1", "example.com", "0.0.0.0", "224.0.0.1"} {
		ok, _, berr := callRPC(t, disp, "diag.probeHttp", map[string]any{"host": forbidden})
		if ok || berr == nil || berr.Code != model.ErrInvalidParams {
			t.Errorf("diag.probeHttp(%q) expected INVALID_PARAMS, got ok=%v err=%+v", forbidden, ok, berr)
		}
	}
	// .local resolving to loopback or public IP must also be rejected.
	if _, _, verr := core.ValidateLocalProbeHost(context.Background(), "evil.local", func(context.Context, string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("127.0.0.1")}, nil
	}); verr == nil {
		t.Error("ValidateLocalProbeHost must reject .local resolving to 127.0.0.1")
	}
	if _, _, verr := core.ValidateLocalProbeHost(context.Background(), "ext.local", func(context.Context, string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("8.8.8.8")}, nil
	}); verr == nil {
		t.Error("ValidateLocalProbeHost must reject .local resolving to public IP")
	}
	for _, allowed := range []string{"192.168.1.95", "10.0.0.5", "172.16.4.2", "169.254.1.10", "4.3.2.1"} {
		if !core.IsAllowedLocalProbeIP(net.ParseIP(allowed)) {
			t.Errorf("expected IsAllowedLocalProbeIP(%q) == true", allowed)
		}
	}

	// 10. End-to-end local Wi-Fi probe with redirect-to-public blocked.
	wifiMux := http.NewServeMux()
	wifiMux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Server", "HF-LPB100")
		_, _ = w.Write([]byte("<html><title>MagicHome LED</title></html>"))
	})
	wifiMux.HandleFunc("/json/info", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://8.8.8.8/secret", http.StatusFound)
	})
	wifiMux.HandleFunc("/cm", func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	})
	wifiSrv := httptest.NewServer(wifiMux)
	defer wifiSrv.Close()
	srvAddr := strings.TrimPrefix(wifiSrv.URL, "http://")

	eng.SetProbeTestHooks(func(ctx context.Context, network, addr string) (net.Conn, error) {
		_, port, _ := net.SplitHostPort(addr)
		if port == "80" || port == "5577" {
			var d net.Dialer
			return d.DialContext(ctx, network, srvAddr)
		}
		return nil, net.ErrClosed
	}, nil)

	httpRes := mustRPC(t, disp, "diag.probeHttp", map[string]any{"host": "192.168.1.95"})
	if httpRes["resolvedIp"] != "192.168.1.95" {
		t.Fatalf("unexpected resolvedIp: %+v", httpRes)
	}
	clsWifi := httpRes["classification"].(map[string]any)
	if !strings.Contains(clsWifi["guessedFamily"].(string), "MagicHome") {
		t.Fatalf("expected MagicHome Wi-Fi classification (port 5577 open), got %+v", clsWifi)
	}
	// Verify redirect to 8.8.8.8 on /json/info was blocked with error.
	probes := httpRes["httpProbes"].([]any)
	if probes[1].(map[string]any)["error"] == nil || probes[1].(map[string]any)["error"] == "" {
		t.Fatalf("expected redirect to public IP 8.8.8.8 to be blocked, got %+v", probes[1])
	}

	mustRPC(t, disp, "diag.markReaction", map[string]any{"deviceId": "wifi:192.168.1.95", "reaction": "turned_on"})
	wifiDump := mustRPC(t, disp, "diag.captureDump", map[string]any{"deviceId": "wifi:192.168.1.95"})
	if wifiDump["schema"] != "garland.wifiProbeDump/1" || len(wifiDump["reactions"].([]any)) != 1 {
		t.Fatalf("unexpected Wi-Fi probe dump: %+v", wifiDump)
	}
}

func TestFieldFixesPermissionsThrottleCalibrationPastelAndPhoneMic(t *testing.T) {
	ble := transport.NewVirtualBLEAdapter()
	netAd := transport.NewDefaultNetAdapter()

	var (
		audioMu      sync.Mutex
		audioStarts  int
		audioStops   int
		audioPermErr bool
	)
	aud := &transport.NoopAudioAdapter{
		OnStart: func() error {
			audioMu.Lock()
			defer audioMu.Unlock()
			audioStarts++
			if audioPermErr {
				return model.NewError(model.ErrMicPermissionDenied, "mic perm needed")
			}
			return nil
		},
		OnStop: func() error {
			audioMu.Lock()
			defer audioMu.Unlock()
			audioStops++
			return nil
		},
	}

	slMAC := "02:00:57:00:00:22"
	slDev := &transport.VirtualBLEDevice{
		ScanEvent: transport.BLEScanEvent{
			MAC:        slMAC,
			Name:       "SL-Fairy",
			RSSI:       -62,
			ScanRecord: []byte{0x02, 0x01, 0x06, 0x06, 0xFF, 0x15, 0x35, 0x01, 0x02, 0x03},
		},
		MTU: 64,
		Services: []model.GattService{{
			UUID: slproto.ServiceUUID,
			Chars: []model.GattChar{
				{UUID: slproto.WriteCharUUID, Props: []string{"W", "WNR"}},
				{UUID: slproto.NotifyCharUUID, Props: []string{"N"}, Desc: []string{"2902"}},
			},
		}},
	}
	ble.AddDevice(slDev)

	eng, err := core.New(core.Options{
		DataDir:          t.TempDir(),
		BLE:              ble,
		Net:              netAd,
		Audio:            aud,
		MinWriteInterval: 10 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("core.New: %v", err)
	}
	defer eng.Close()

	var (
		evMu      sync.Mutex
		discCount int
		bleStates []string
	)
	disp := bridge.New(eng, func(raw string) {
		var ev struct {
			Event   string         `json:"event"`
			Payload map[string]any `json:"payload"`
		}
		if json.Unmarshal([]byte(raw), &ev) == nil {
			evMu.Lock()
			if ev.Event == "scan.discovered" && ev.Payload["address"] == slMAC {
				discCount++
			}
			if ev.Event == "ble.adapterState" {
				if a, ok := ev.Payload["adapter"].(string); ok {
					bleStates = append(bleStates, a)
				}
			}
			evMu.Unlock()
		}
	})

	// 1. Permissions missing with Wi-Fi enabled must STILL invoke ble.StartScan to trigger Android dialog.
	ble.SetAdapterState("permissions_missing")
	scanRes := mustRPC(t, disp, "discovery.startScan", map[string]any{"includeUnknown": true})
	if scanRes["ble"] != "permissions_missing" || ble.StartScanCalls() != 1 {
		t.Fatalf("expected ble.StartScan to be called when permissions_missing (with Wi-Fi on), calls=%d res=%+v", ble.StartScanCalls(), scanRes)
	}

	// 2. Rapid Star Lighting advertisements (10 packets in <50ms with +-2 dBm jitter) are throttled to 1 scan.discovered.
	ble.SetAdapterState("on")
	mustRPC(t, disp, "discovery.startScan", map[string]any{"includeUnknown": true})
	for i := 0; i < 10; i++ {
		ev := slDev.ScanEvent
		ev.RSSI = -62 + (i % 3) - 1
		ble.EmitScan(ev)
	}
	mustRPC(t, disp, "discovery.stopScan", nil)
	evMu.Lock()
	gotDisc := discCount
	evMu.Unlock()
	if gotDisc != 1 {
		t.Fatalf("expected rapid Star Lighting advertisements to throttle to 1 scan.discovered, got %d", gotDisc)
	}

	// 3. Star Lighting Connect writes saved ColorOrder to hardware 0x02, queries 0x0C, applies gamma
	// on SetColor (without double-remapping), and synthesizes calibrated 2700K white via 0x04+0x05.
	mustRPC(t, disp, "device.add", map[string]any{"address": slMAC})
	ordRGB, _ := slproto.SetColorOrder(slproto.OrderRGB)
	var sawOrderRGB, sawQuery0C bool
	for _, w := range slDev.Writes() {
		if bytes.Equal(w.Data, ordRGB) {
			sawOrderRGB = true
		}
		if bytes.Equal(w.Data, slproto.QueryTimers()) {
			sawQuery0C = true
		}
	}
	if !sawOrderRGB || !sawQuery0C {
		t.Fatalf("Star Lighting Connect must write 0x02 order and query 0x0C: order=%v q0C=%v", sawOrderRGB, sawQuery0C)
	}

	slDev.ClearWrites()
	mustRPC(t, disp, "device.setConfig", map[string]any{"deviceId": slMAC, "colorOrder": "GRB"})
	ordGRB, _ := slproto.SetColorOrder(slproto.OrderGRB)
	var sawHwGrb bool
	for _, w := range slDev.Writes() {
		if bytes.Equal(w.Data, ordGRB) {
			sawHwGrb = true
		}
	}
	if !sawHwGrb {
		t.Fatalf("Star Lighting ApplyConfig(GRB) must write hardware order 0x02 03 (GRB)")
	}

	slDev.ClearWrites()
	mustRPC(t, disp, "device.setColor", map[string]any{"deviceId": slMAC, "r": 255, "g": 138, "b": 61, "commit": true})
	var sawGammaRGB bool
	for _, w := range slDev.Writes() {
		// Gamma(255,138,61) = (255,52,6); controller hardware 0x02 handles GRB permutation.
		if len(w.Data) == 13 && w.Data[1] == 0x04 && w.Data[9] == 255 && w.Data[10] == 52 && w.Data[11] == 6 {
			sawGammaRGB = true
		}
	}
	if !sawGammaRGB {
		t.Fatalf("expected gamma-corrected (255,52,6) on Star Lighting, got writes=%+v", slDev.Writes())
	}

	// First entry into White mode sends 0x04 (calibrated 2700K) + 0x05 (brightness 800).
	slDev.ClearWrites()
	mustRPC(t, disp, "device.setCct", map[string]any{"deviceId": slMAC, "warmthPct": 100, "brightnessPct": 80, "commit": true})
	var sawWarm04, sawBri800, sawBad13 bool
	for _, w := range slDev.Writes() {
		if len(w.Data) >= 2 && w.Data[1] == 0x13 {
			sawBad13 = true
		}
		if len(w.Data) == 13 && w.Data[1] == 0x04 && w.Data[9] == 255 && w.Data[10] == 105 && w.Data[11] == 12 {
			sawWarm04 = true
		}
		if bytes.Equal(w.Data, slproto.Brightness(800)) {
			sawBri800 = true
		}
	}
	if sawBad13 || !sawWarm04 || !sawBri800 {
		t.Fatalf("Star Lighting SetCCT(100,80) expected 0x04(255,105,12)+0x05(800) without 0x13, got warm=%v bri=%v bad13=%v", sawWarm04, sawBri800, sawBad13)
	}

	// Moving ONLY the Warmth slider while already in White mode sends ONLY 0x04 (no extra 0x05).
	slDev.ClearWrites()
	mustRPC(t, disp, "device.setCct", map[string]any{"deviceId": slMAC, "warmthPct": 50, "brightnessPct": 80, "commit": true})
	if len(slDev.Writes()) != 1 || slDev.Writes()[0].Data[1] != 0x04 {
		t.Fatalf("warmth-only SetCCT update must send single 0x04 frame without redundant 0x05, got %d writes", len(slDev.Writes()))
	}

	// 4. Software pastel animation (901) streams 0x04 frames and stops cleanly on SetPower(false).
	slDev.ClearWrites()
	mustRPC(t, disp, "device.setScene", map[string]any{"deviceId": slMAC, "nativeId": model.SoftSceneSunset, "speedPct": 70})
	time.Sleep(240 * time.Millisecond)
	mustRPC(t, disp, "device.setPower", map[string]any{"deviceId": slMAC, "on": false})
	animWrites := 0
	for _, w := range slDev.Writes() {
		if len(w.Data) == 13 && w.Data[1] == 0x04 {
			animWrites++
		}
	}
	if animWrites < 2 {
		t.Fatalf("expected >=2 streamed 0x04 frames from software pastel scene, got %d", animWrites)
	}

	// 5. Phone-mic strobe (951): pending permission -> OnMicPermissionResult(true) -> 0x0F 00 + 0x09 strobe flash
	//    + Power(false) blackout (NEVER 0x09 with S=0 white!) -> audio.Stop on exit.
	mustRPC(t, disp, "device.setPower", map[string]any{"deviceId": slMAC, "on": true})
	audioMu.Lock()
	audioPermErr = true
	audioMu.Unlock()
	ok, _, berr := callRPC(t, disp, "device.setHardwareMic", map[string]any{
		"deviceId":       slMAC,
		"enabled":        true,
		"nativeEffectId": model.PhoneMicStrobe,
		"primaryColor":   map[string]any{"r": 0, "g": 255, "b": 0},
		"sensitivityPct": 80,
	})
	if ok || berr == nil || berr.Code != model.ErrMicPermissionDenied {
		t.Fatalf("expected MIC_PERMISSION_DENIED when RECORD_AUDIO missing, got ok=%v err=%+v", ok, berr)
	}

	slDev.ClearWrites()
	audioMu.Lock()
	audioPermErr = false
	audioMu.Unlock()
	eng.OnMicPermissionResult(true)
	eng.OnPhoneAudioFrame(900, true)
	time.Sleep(140 * time.Millisecond)
	eng.OnPhoneAudioFrame(0, false)
	time.Sleep(40 * time.Millisecond)

	var sawPhoneSrc, sawStrobeOn, sawBlankPowerOff, sawWhiteZero09 bool
	for _, w := range slDev.Writes() {
		if bytes.Equal(w.Data, slproto.HardwareMicSource(false)) {
			sawPhoneSrc = true
		}
		// True green (0,255,0) in cmd 0x09 (hardware 0x02 handles GRB)
		if len(w.Data) == 13 && w.Data[1] == 0x09 && w.Data[9] == 0 && w.Data[10] == 255 && w.Data[11] == 0 {
			sawStrobeOn = true
		}
		if bytes.Equal(w.Data, slproto.Power(false)) {
			sawBlankPowerOff = true
		}
		// ST17Hxx treats 0x09 with (0,0,0) / S=0 as 100% pure white — must NEVER be sent!
		if len(w.Data) == 13 && w.Data[1] == 0x09 && w.Data[9] == 0 && w.Data[10] == 0 && w.Data[11] == 0 {
			sawWhiteZero09 = true
		}
	}
	if !sawPhoneSrc || !sawStrobeOn || !sawBlankPowerOff || sawWhiteZero09 {
		t.Fatalf("expected 0x0F 00 + 0x09 green flash + Power(false) blackout without 0x09(0,0,0), got src=%v on=%v blankOff=%v badWhite09=%v",
			sawPhoneSrc, sawStrobeOn, sawBlankPowerOff, sawWhiteZero09)
	}

	slDev.ClearWrites()
	mustRPC(t, disp, "device.setHardwareMic", map[string]any{"deviceId": slMAC, "enabled": false})
	var sawUnblankPowerOn, sawRestoreColor04 bool
	for _, w := range slDev.Writes() {
		if bytes.Equal(w.Data, slproto.Power(true)) {
			sawUnblankPowerOn = true
		}
		if len(w.Data) == 13 && w.Data[1] == 0x04 {
			sawRestoreColor04 = true
		}
	}
	if !sawUnblankPowerOn || !sawRestoreColor04 {
		t.Fatalf("exiting blanked phone-mic strobe must unblank via Power(true)+0x04, got powerOn=%v color04=%v", sawUnblankPowerOn, sawRestoreColor04)
	}
	audioMu.Lock()
	stops := audioStops
	startsBeforeTweak := audioStarts
	audioMu.Unlock()
	if stops < 1 {
		t.Fatalf("expected audio.Stop() when leaving phone-mic mode, got %d", stops)
	}

	// Regression 1: tweaking color or sensitivity while phone-mic is OFF must NOT restart AudioRecord or stream 0x09.
	slDev.ClearWrites()
	mustRPC(t, disp, "device.setHardwareMic", map[string]any{
		"deviceId":       slMAC,
		"primaryColor":   map[string]any{"r": 255, "g": 0, "b": 0},
		"sensitivityPct": 60,
	})
	eng.OnPhoneAudioFrame(950, true)
	time.Sleep(25 * time.Millisecond)
	audioMu.Lock()
	startsAfterTweak := audioStarts
	audioMu.Unlock()
	if startsAfterTweak != startsBeforeTweak {
		t.Fatalf("adjusting color/sensitivity while phone-mic OFF must not call audio.Start(): %d -> %d", startsBeforeTweak, startsAfterTweak)
	}
	for _, w := range slDev.Writes() {
		if len(w.Data) == 13 && w.Data[1] == 0x09 {
			t.Fatalf("unexpected 0x09 frame streamed while phone-mic is OFF: % X", w.Data)
		}
	}

	// Regression 2: OnMicPermissionResult(true) failing audio.Start() must clear phoneMicPending
	// so stopping phone-mic on another device still calls audio.Stop().
	slMAC2 := "02:00:57:00:00:23"
	slDev2 := &transport.VirtualBLEDevice{
		ScanEvent: transport.BLEScanEvent{
			MAC:        slMAC2,
			Name:       "SL-Fairy-2",
			RSSI:       -64,
			ScanRecord: []byte{0x02, 0x01, 0x06, 0x06, 0xFF, 0x15, 0x35, 0x01, 0x02, 0x04},
		},
		MTU: 64,
		Services: []model.GattService{{
			UUID: slproto.ServiceUUID,
			Chars: []model.GattChar{
				{UUID: slproto.WriteCharUUID, Props: []string{"W", "WNR"}},
				{UUID: slproto.NotifyCharUUID, Props: []string{"N"}, Desc: []string{"2902"}},
			},
		}},
	}
	ble.AddDevice(slDev2)
	mustRPC(t, disp, "discovery.startScan", map[string]any{"includeUnknown": false})
	mustRPC(t, disp, "discovery.stopScan", nil)
	mustRPC(t, disp, "device.add", map[string]any{"address": slMAC2})

	audioMu.Lock()
	audioPermErr = true
	audioMu.Unlock()
	_, _, _ = callRPC(t, disp, "device.setHardwareMic", map[string]any{
		"deviceId":       slMAC,
		"enabled":        true,
		"nativeEffectId": model.PhoneMicStrobe,
	})
	// Keep audio.Start() failing when permission result arrives (e.g. mic busy).
	eng.OnMicPermissionResult(true)

	// Now allow audio.Start() on device B, enable and disable phone-mic, and verify audio.Stop() fires.
	audioMu.Lock()
	audioPermErr = false
	audioMu.Unlock()
	mustRPC(t, disp, "device.setHardwareMic", map[string]any{
		"deviceId":       slMAC2,
		"enabled":        true,
		"nativeEffectId": model.PhoneMicPulse,
	})
	audioMu.Lock()
	stopsBeforeB := audioStops
	audioMu.Unlock()
	mustRPC(t, disp, "device.setHardwareMic", map[string]any{"deviceId": slMAC2, "enabled": false})
	audioMu.Lock()
	stopsAfterB := audioStops
	audioMu.Unlock()
	if stopsAfterB <= stopsBeforeB {
		t.Fatalf("expected audio.Stop() after device B exits phone-mic (stale pending on A must be cleared): before=%d after=%d", stopsBeforeB, stopsAfterB)
	}
}

func TestV120AutoConnectLastStateMultiGatewayAPAndCollapsedProfiles(t *testing.T) {
	dataDir := t.TempDir()
	ble := transport.NewVirtualBLEAdapter()
	wledSrv := startTestWLEDServer(t)
	defer wledSrv.Close()
	wledHost := strings.TrimPrefix(wledSrv.URL, "http://")

	// Star Lighting that replies to 0x0C/0x0E with brightness Notify 420/1000 (42%).
	slMAC := "02:00:57:00:00:77"
	slDev := &transport.VirtualBLEDevice{
		ScanEvent: transport.BLEScanEvent{
			MAC:        slMAC,
			Name:       "SL-Auto",
			RSSI:       -59,
			ScanRecord: []byte{0x02, 0x01, 0x06, 0x06, 0xFF, 0x15, 0x35, 0x01, 0x02, 0x07},
		},
		MTU: 64,
		Services: []model.GattService{{
			UUID: slproto.ServiceUUID,
			Chars: []model.GattChar{
				{UUID: slproto.WriteCharUUID, Props: []string{"W", "WNR"}},
				{UUID: slproto.NotifyCharUUID, Props: []string{"N"}, Desc: []string{"2902"}},
			},
		}},
		OnWrite: func(_ *transport.VirtualBLEDevice, _, _ string, data []byte, emit func(string, []byte)) {
			if len(data) >= 2 && data[1] == 0x0C {
				// Emit brightness 420/1000 (42%) notify on 0xFFF4.
				emit(slproto.NotifyCharUUID, []byte{0xBC, 0x05, 0x06, 0x01, 0xA4, 0x00, 0x00, 0x00, 0x00, 0x55})
			}
		},
	}
	ble.AddDevice(slDev)

	// Custom AP gateway candidate list ("192.168.4.1,4.3.2.1") where WLED responds on second candidate (mocked as wledHost).
	netAd := transport.NewDefaultNetAdapter()
	netAd.OnConnectAP = func(_ context.Context, ssid, pass string) (string, error) {
		if ssid != "Wled-bedroom" || pass != "custompass123" {
			return "", model.NewError(model.ErrWLEDAPConnectFailed, "unexpected ssid/pass")
		}
		return "192.0.2.1," + wledHost, nil
	}

	eng, err := core.New(core.Options{DataDir: dataDir, BLE: ble, Net: netAd, MinWriteInterval: 10 * time.Millisecond})
	if err != nil {
		t.Fatalf("core.New: %v", err)
	}
	disp := bridge.New(eng, nil)

	// 1. Add Star Lighting, verify connect readback sets brightness=42% (not default 70%) and catalog has collapsed Profiles.
	mustRPC(t, disp, "discovery.startScan", map[string]any{"includeUnknown": false})
	mustRPC(t, disp, "discovery.stopScan", nil)
	devData := mustRPC(t, disp, "device.add", map[string]any{"address": slMAC})
	st := devData["state"].(map[string]any)
	if int(st["brightness"].(float64)) != 42 {
		t.Fatalf("expected Starlight Connect 0x0C notify readback brightness=42, got %v", st["brightness"])
	}
	cat := devData["catalog"].(map[string]any)
	scenes := cat["scenes"].([]any)
	var sawGradientProfiles, sawFlowProfiles bool
	for _, item := range scenes {
		m := item.(map[string]any)
		if m["name"] == "Бегущий градиент" && len(m["profiles"].([]any)) >= 5 {
			sawGradientProfiles = true
		}
		if m["name"] == "Поток с белым" && len(m["profiles"].([]any)) >= 6 {
			sawFlowProfiles = true
		}
	}
	if !sawGradientProfiles || !sawFlowProfiles {
		t.Fatalf("expected collapsed Starlight scenes with color profiles: grad=%v flow=%v", sawGradientProfiles, sawFlowProfiles)
	}

	// Set brightness to 33% and persist; test custom WLED-AP with comma-separated gateway candidates.
	mustRPC(t, disp, "device.setBrightness", map[string]any{"deviceId": slMAC, "pct": 33, "commit": true})
	apRes := mustRPC(t, disp, "wled.connectAp", map[string]any{
		"ssid":       "Wled-bedroom",
		"passphrase": "custompass123",
		"add":        true,
	})
	if apRes["added"] != true {
		t.Fatalf("expected custom WLED-AP with multi-gateway candidate list to succeed, got %+v", apRes)
	}

	// 2. Restart engine: verify LastState restores brightness=33% (not 70%) and Bootstrap() auto-connects saved BLE device!
	eng.Close()
	slDev.OnWrite = nil // disable notify so brightness must come from LastState
	if slDev.IsConnected() {
		t.Fatal("expected BLE device disconnected after Close")
	}

	eng2, err := core.New(core.Options{DataDir: dataDir, BLE: ble, Net: netAd, MinWriteInterval: 10 * time.Millisecond})
	if err != nil {
		t.Fatalf("core.New reload: %v", err)
	}
	defer eng2.Close()

	boot := eng2.Bootstrap()
	var restoredBri int
	for _, d := range boot.Devices {
		if d.ID == slMAC {
			restoredBri = d.State.Brightness
		}
	}
	if restoredBri != 33 {
		t.Fatalf("expected LastState brightness=33 restored on restart, got %d", restoredBri)
	}

	// Wait briefly for background AutoConnectSaved triggered by Bootstrap().
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if slDev.IsConnected() {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !slDev.IsConnected() {
		t.Fatal("expected Bootstrap() to auto-connect saved BLE garland in background")
	}
}

func TestV120RegressionsDimmedBrightnessRestoreAndAutoConnectCloseRace(t *testing.T) {
	// Regression 1: Star Lighting PhoneMicPulse (952) dims hardware 0x05 without setting hwBlanked.
	// Leaving pulse into SetColor or SetScene MUST restore user's 80% brightness (0x05 800/1000).
	dataDir := t.TempDir()
	ble := transport.NewVirtualBLEAdapter()
	slMAC := "02:00:57:00:00:88"
	slDev := &transport.VirtualBLEDevice{
		ScanEvent: transport.BLEScanEvent{
			MAC:        slMAC,
			Name:       "SL-Pulse",
			RSSI:       -60,
			ScanRecord: []byte{0x02, 0x01, 0x06, 0x06, 0xFF, 0x15, 0x35, 0x01, 0x02, 0x08},
		},
		MTU: 64,
		Services: []model.GattService{{
			UUID: slproto.ServiceUUID,
			Chars: []model.GattChar{
				{UUID: slproto.WriteCharUUID, Props: []string{"W", "WNR"}},
				{UUID: slproto.NotifyCharUUID, Props: []string{"N"}, Desc: []string{"2902"}},
			},
		}},
	}
	ble.AddDevice(slDev)

	audio := &transport.NoopAudioAdapter{}
	eng, err := core.New(core.Options{DataDir: dataDir, BLE: ble, Net: transport.NewDefaultNetAdapter(), Audio: audio, MinWriteInterval: 10 * time.Millisecond})
	if err != nil {
		t.Fatalf("core.New: %v", err)
	}
	disp := bridge.New(eng, nil)

	mustRPC(t, disp, "discovery.startScan", map[string]any{"includeUnknown": false})
	mustRPC(t, disp, "discovery.stopScan", nil)
	mustRPC(t, disp, "device.add", map[string]any{"address": slMAC})
	mustRPC(t, disp, "device.setBrightness", map[string]any{"deviceId": slMAC, "pct": 80, "commit": true})

	// Enter PhoneMicPulse (952) and send quiet frame so hardware brightness 0x05 dims way below 80%.
	mustRPC(t, disp, "device.setHardwareMic", map[string]any{
		"deviceId":       slMAC,
		"enabled":        true,
		"nativeEffectId": model.PhoneMicPulse,
		"primaryColor":   map[string]any{"r": 255, "g": 80, "b": 40},
		"sensitivityPct": 50,
	})
	slDev.ClearWrites()
	eng.OnPhoneAudioFrame(20, false)
	time.Sleep(80 * time.Millisecond)

	var sawDimmed05 bool
	for _, w := range slDev.Writes() {
		if len(w.Data) == 10 && w.Data[1] == 0x05 {
			lvl := int(w.Data[3])<<8 | int(w.Data[4])
			if lvl < 400 {
				sawDimmed05 = true
			}
		}
	}
	if !sawDimmed05 {
		t.Fatalf("expected PhoneMicPulse quiet frame to dim hardware 0x05 below 400/1000, writes=%+v", slDev.Writes())
	}

	// Exit directly into SetScene (without hwBlanked being true): hardware 0x05 MUST restore to 800/1000.
	slDev.ClearWrites()
	mustRPC(t, disp, "device.setScene", map[string]any{"deviceId": slMAC, "nativeId": 57})
	var sawRestored800 bool
	for _, w := range slDev.Writes() {
		if bytes.Equal(w.Data, slproto.Brightness(800)) {
			sawRestored800 = true
		}
	}
	if !sawRestored800 {
		t.Fatalf("leaving dimmed PhoneMicPulse into SetScene must restore 0x05 brightness to 800/1000, writes=%+v", slDev.Writes())
	}

	// Repeat for SoftSceneCandle -> SetColor restore check.
	mustRPC(t, disp, "device.setHardwareMic", map[string]any{
		"deviceId":       slMAC,
		"enabled":        true,
		"nativeEffectId": model.PhoneMicPulse,
		"primaryColor":   map[string]any{"r": 40, "g": 120, "b": 255},
		"sensitivityPct": 50,
	})
	eng.OnPhoneAudioFrame(10, false)
	time.Sleep(80 * time.Millisecond)
	slDev.ClearWrites()
	mustRPC(t, disp, "device.setColor", map[string]any{"deviceId": slMAC, "r": 255, "g": 100, "b": 50, "commit": true})
	sawRestored800 = false
	for _, w := range slDev.Writes() {
		if bytes.Equal(w.Data, slproto.Brightness(800)) {
			sawRestored800 = true
		}
	}
	if !sawRestored800 {
		t.Fatalf("leaving dimmed PhoneMicPulse into SetColor must restore 0x05 brightness to 800/1000, writes=%+v", slDev.Writes())
	}
	eng.Close()

	// Regression 2: Concurrent Bootstrap()/AutoConnectSaved() + Close() must never race on WaitGroup under -race.
	for i := 0; i < 15; i++ {
		e2, err := core.New(core.Options{DataDir: dataDir, BLE: ble, Net: transport.NewDefaultNetAdapter(), MinWriteInterval: 5 * time.Millisecond})
		if err != nil {
			t.Fatalf("core.New iter %d: %v", i, err)
		}
		done := make(chan struct{})
		go func() {
			defer close(done)
			_ = e2.Bootstrap()
			e2.AutoConnectSaved("all")
			e2.NotifyBLEAdapterState("on")
			e2.NotifyLANState("wifi", "", "")
		}()
		e2.Close()
		<-done
	}
}

func TestV121WledApRoutingScenePackAndAppUpdater(t *testing.T) {
	// --- 1. transport.IsLocalAddr classification ---
	for _, local := range []string{"4.3.2.1:80", "192.168.4.1", "10.0.0.5:80", "172.16.1.2", "169.254.1.9", "wled.local:80", "[fe80::1]:80", "[fd00::1]:80"} {
		if !transport.IsLocalAddr(local) {
			t.Errorf("IsLocalAddr(%q) = false, want true", local)
		}
	}
	for _, pub := range []string{"api.github.com:443", "mtrskeen.github.io:443", "8.8.8.8:443", "1.1.1.1", "172.32.0.1", ""} {
		if transport.IsLocalAddr(pub) {
			t.Errorf("IsLocalAddr(%q) = true, want false", pub)
		}
	}

	// --- 2. Open custom WLED-AP passphrase & WLED_HOST_UNREACHABLE separation ---
	dataDir := t.TempDir()
	ble := transport.NewVirtualBLEAdapter()
	slMAC := "02:00:57:00:00:99"
	slDev := &transport.VirtualBLEDevice{
		ScanEvent: transport.BLEScanEvent{
			MAC:        slMAC,
			Name:       "SL-Sym",
			RSSI:       -60,
			ScanRecord: []byte{0x02, 0x01, 0x06, 0x06, 0xFF, 0x15, 0x35, 0x01, 0x02, 0x03},
		},
		MTU: 64,
		Services: []model.GattService{{
			UUID: slproto.ServiceUUID,
			Chars: []model.GattChar{
				{UUID: slproto.WriteCharUUID, Props: []string{"W", "WNR"}},
				{UUID: slproto.NotifyCharUUID, Props: []string{"N"}},
			},
		}},
	}
	ble.AddDevice(slDev)

	var seenApSSID, seenApPass string
	var apFailProbe bool
	netAd := transport.NewDefaultNetAdapter()
	netAd.OnConnectAP = func(_ context.Context, ssid, pass string) (string, error) {
		seenApSSID = ssid
		seenApPass = pass
		if apFailProbe {
			// Return an unreachable local port so ProbeHost fails after Wi-Fi binds.
			return "127.0.0.1:1", nil
		}
		return "4.3.2.1", nil
	}

	var (
		evMu          sync.Mutex
		catalogEvents int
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

	disp := bridge.New(eng, func(raw string) {
		if strings.Contains(raw, `"device.catalogLoaded"`) {
			evMu.Lock()
			catalogEvents++
			evMu.Unlock()
		}
	})

	// Custom AP SSID without password must NOT substitute default "wled1234", and when Wi-Fi
	// binds but WLED /json does not answer, error MUST be WLED_HOST_UNREACHABLE with checked IPs.
	apFailProbe = true
	ok, _, berr := callRPC(t, disp, "wled.connectAp", map[string]any{"ssid": "Wled-bedroom", "passphrase": "", "add": true})
	if ok || berr == nil || berr.Code != model.ErrWLEDHostUnreachable {
		t.Fatalf("expected WLED_HOST_UNREACHABLE when AP joins but /json fails, got ok=%v err=%+v", ok, berr)
	}
	if seenApSSID != "Wled-bedroom" || seenApPass != "" {
		t.Fatalf("open custom AP must keep empty passphrase, got ssid=%q pass=%q", seenApSSID, seenApPass)
	}
	if !strings.Contains(berr.Message, "checked") {
		t.Fatalf("WLED_HOST_UNREACHABLE message should list checked IPs, got %q", berr.Message)
	}

	// Default "WLED-AP" with empty passphrase MUST still fall back to "wled1234".
	_, _, _ = callRPC(t, disp, "wled.connectAp", map[string]any{"ssid": "WLED-AP", "passphrase": "", "add": true})
	if seenApSSID != "WLED-AP" || seenApPass != "wled1234" {
		t.Fatalf("default WLED-AP must fallback to wled1234, got ssid=%q pass=%q", seenApSSID, seenApPass)
	}

	// --- 3. Symphony profiles + Custom Palettes + Scene Pack HTTPS / JSON import / reset ---
	mustRPC(t, disp, "discovery.startScan", map[string]any{"includeUnknown": false})
	mustRPC(t, disp, "discovery.stopScan", nil)
	devData := mustRPC(t, disp, "device.add", map[string]any{"address": slMAC})
	scenes := devData["catalog"].(map[string]any)["scenes"].([]any)
	var symProfiles int
	for _, item := range scenes {
		sc := item.(map[string]any)
		if sc["name"] == "Симфония" {
			symProfiles = len(sc["profiles"].([]any))
		}
	}
	if symProfiles < 10 {
		t.Fatalf("expected Star Lighting Symphony to have >=10 color profiles, got %d", symProfiles)
	}

	// Save a custom palette (3 HEX colors) -> must appear in Symphony profiles and drive soft animation.
	cpRes := mustRPC(t, disp, "scenepack.savePalette", map[string]any{
		"name":   "Неоновый вечер",
		"colors": []string{"#FF4FD8", "#3FD0FF", "#6E5BFF"},
	})
	cp := cpRes["palette"].(map[string]any)
	cpID := cp["id"].(string)
	cpNativeID := int(cp["nativeId"].(float64))
	if cpNativeID < model.CustomPaletteMinID || cpNativeID > model.CustomPaletteMaxID {
		t.Fatalf("unexpected custom palette nativeId: %d", cpNativeID)
	}

	// Activating the custom palette nativeId must run soft animation & write RGB frames.
	slDev.ClearWrites()
	mustRPC(t, disp, "device.setScene", map[string]any{"deviceId": slMAC, "nativeId": cpNativeID})
	time.Sleep(120 * time.Millisecond)
	if len(slDev.Writes()) == 0 {
		t.Fatal("expected custom palette soft scene to emit RGB frames")
	}

	// Reject non-HTTPS scene-pack URL and malformed JSON.
	ok, _, berr = callRPC(t, disp, "scenepack.updateUrl", map[string]any{"url": "http://example.com/scene-pack.json"})
	if ok || berr == nil || berr.Code != model.ErrInvalidParams {
		t.Fatalf("expected INVALID_PARAMS for http:// scene pack URL, got ok=%v err=%+v", ok, berr)
	}
	ok, _, berr = callRPC(t, disp, "scenepack.import", map[string]any{"json": `{"schema":"bad/1","version":1}`})
	if ok || berr == nil || berr.Code != model.ErrInvalidParams {
		t.Fatalf("expected INVALID_PARAMS for invalid scene pack schema, got ok=%v err=%+v", ok, berr)
	}

	// HTTPS -> HTTP downgrade redirect MUST be rejected by scenepack.updateUrl.
	downgradeSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://example.com/scene-pack.json", http.StatusFound)
	}))
	defer downgradeSrv.Close()
	netAd.PublicClient = downgradeSrv.Client()
	ok, _, berr = callRPC(t, disp, "scenepack.updateUrl", map[string]any{"url": downgradeSrv.URL + "/scene-pack.json"})
	if ok || berr == nil {
		t.Fatalf("expected HTTPS->HTTP redirect rejection in scenepack.updateUrl, got ok=%v err=%+v", ok, berr)
	}

	// HTTPS scene pack download via PublicHTTPClient (never HTTPClient(true)).
	// Include a customPalette with the SAME nativeId as the existing user palette to verify
	// CompileScenePack assigns unique non-colliding nativeIds in 920..949.
	packPayload := fmt.Sprintf(`{
		"schema": "garland.scenePack/1",
		"version": 7,
		"name": "Test HTTPS Pack",
		"palettes": [{"id": "custom_test", "name": "Тест", "colors": ["#112233", "#445566"]}],
		"customPalettes": [{"id": "cp_imported_collide", "name": "Импорт", "nativeId": %d, "colors": ["#22aa44", "#4488ff"]}]
	}`, cpNativeID)
	packSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(packPayload))
	}))
	defer packSrv.Close()
	netAd.PublicClient = packSrv.Client()

	updPack := mustRPC(t, disp, "scenepack.updateUrl", map[string]any{"url": packSrv.URL + "/scene-pack.json"})
	if int(updPack["version"].(float64)) != 7 || updPack["source"] != "local" {
		t.Fatalf("unexpected updated scene pack info: %+v", updPack)
	}
	cpsAfterImport := updPack["customPalettes"].([]any)
	if len(cpsAfterImport) != 2 {
		t.Fatalf("expected 2 custom palettes after import, got %+v", cpsAfterImport)
	}
	nid0 := int(cpsAfterImport[0].(map[string]any)["nativeId"].(float64))
	nid1 := int(cpsAfterImport[1].(map[string]any)["nativeId"].(float64))
	if nid0 != cpNativeID || nid1 == nid0 || nid1 < model.CustomPaletteMinID || nid1 > model.CustomPaletteMaxID {
		t.Fatalf("expected unique non-colliding nativeIds (orig=%d), got nid0=%d nid1=%d", cpNativeID, nid0, nid1)
	}
	evMu.Lock()
	ce := catalogEvents
	evMu.Unlock()
	if ce == 0 {
		t.Fatal("expected device.catalogLoaded events after scene pack update")
	}

	// Reset reverts to built-in version 1 while keeping custom palettes.
	resetRes := mustRPC(t, disp, "scenepack.reset", map[string]any{"keepCustom": true})
	if resetRes["source"] != "builtin" || len(resetRes["customPalettes"].([]any)) != 2 {
		t.Fatalf("reset should revert to builtin and keep custom palettes, got %+v", resetRes)
	}

	// Delete both custom palettes.
	mustRPC(t, disp, "scenepack.deletePalette", map[string]any{"id": "cp_imported_collide"})
	delRes := mustRPC(t, disp, "scenepack.deletePalette", map[string]any{"id": cpID})
	if len(delRes["customPalettes"].([]any)) != 0 {
		t.Fatalf("expected 0 custom palettes after delete, got %+v", delRes["customPalettes"])
	}

	// --- 4. App Self-Update (GitHub Releases + SHA-256 verification + PackageInstaller) ---
	if !core.IsNewerVersion("v1.3.0", "1.2.1") || core.IsNewerVersion("v1.2.1", "1.2.1") || core.IsNewerVersion("1.2.0", "1.2.1") {
		t.Fatal("IsNewerVersion semver comparison failed")
	}
	if _, err := core.ValidateGitHubAssetURL("https://github.com/mtrskeen/garland/releases/download/v1.3.0/garland-release.apk"); err != nil {
		t.Fatalf("expected github.com asset URL valid: %v", err)
	}
	if _, err := core.ValidateGitHubAssetURL("https://objects.githubusercontent.com/garland-release.apk"); err != nil {
		t.Fatalf("expected githubusercontent.com asset URL valid: %v", err)
	}
	for _, badURL := range []string{"http://github.com/a.apk", "https://evil.example/a.apk", "https://github.com.evil.com/a.apk"} {
		if _, err := core.ValidateGitHubAssetURL(badURL); err == nil {
			t.Errorf("ValidateGitHubAssetURL(%q) must fail", badURL)
		}
	}

	apkBytes := []byte("PK\x03\x04fake-signed-garland-apk-payload-for-sha256-test")
	sum := sha256.Sum256(apkBytes)
	goodSHA := hex.EncodeToString(sum[:])
	serveBadSHA := false

	relMux := http.NewServeMux()
	relMux.HandleFunc("/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"tag_name": "v1.3.0",
			"name":     "Garland v1.3.0",
			"body":     "New effects and fixes",
			"html_url": "https://github.com/mtrskeen/garland/releases/tag/v1.3.0",
			"assets": []any{
				map[string]any{
					"name":                 "garland-release.apk",
					"browser_download_url": "https://github.com/mtrskeen/garland/releases/download/v1.3.0/garland-release.apk",
					"size":                 len(apkBytes),
				},
				map[string]any{
					"name":                 "garland-release.apk.sha256",
					"browser_download_url": "https://github.com/mtrskeen/garland/releases/download/v1.3.0/garland-release.apk.sha256",
					"size":                 80,
				},
			},
		})
	})
	relMux.HandleFunc("/mtrskeen/garland/releases/download/v1.3.0/garland-release.apk", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(apkBytes)
	})
	relMux.HandleFunc("/mtrskeen/garland/releases/download/v1.3.0/garland-release.apk.sha256", func(w http.ResponseWriter, r *http.Request) {
		h := goodSHA
		if serveBadSHA {
			h = strings.Repeat("0", 64)
		}
		// Flush headers before body arrives to ensure checksum request context is NOT canceled prematurely.
		w.WriteHeader(http.StatusOK)
		if fl, ok := w.(http.Flusher); ok {
			fl.Flush()
		}
		time.Sleep(25 * time.Millisecond)
		_, _ = fmt.Fprintf(w, "%s  garland-release.apk\n", h)
	})
	relSrv := httptest.NewTLSServer(relMux)
	defer relSrv.Close()

	// Route github.com TLS requests to relSrv via custom transport on PublicClient.
	relURL, _ := url.Parse(relSrv.URL)
	baseTr := relSrv.Client().Transport.(*http.Transport).Clone()
	baseTr.TLSClientConfig.InsecureSkipVerify = true
	baseTr.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, network, relURL.Host)
	}
	netAd.PublicClient = &http.Client{Transport: baseTr}

	var installedPath string
	var permRequired bool
	netAd.OnInstallAPK = func(apkPath string) error {
		installedPath = apkPath
		if permRequired {
			return errors.New("PENDING_PERMISSION:grant unknown sources")
		}
		return nil
	}

	// HTTPS -> HTTP downgrade redirect in CheckAppUpdate MUST be rejected.
	netAd.PublicClient = downgradeSrv.Client()
	ok, _, berr = callRPC(t, disp, "app.checkUpdate", map[string]any{"force": true, "repo": downgradeSrv.URL + "/releases/latest"})
	if ok || berr == nil {
		t.Fatalf("expected HTTPS->HTTP redirect rejection in app.checkUpdate, got ok=%v err=%+v", ok, berr)
	}
	netAd.PublicClient = &http.Client{Transport: baseTr}

	// Missing SHA-256 checksum asset MUST refuse installation (fail closed).
	ok, _, berr = callRPC(t, disp, "app.installUpdate", map[string]any{
		"apkUrl":    "https://github.com/mtrskeen/garland/releases/download/v1.3.0/garland-release.apk",
		"sha256Url": "",
	})
	if ok || berr == nil || berr.Code != model.ErrInvalidParams || installedPath != "" {
		t.Fatalf("expected INVALID_PARAMS when sha256Url is missing, ok=%v err=%+v installed=%q", ok, berr, installedPath)
	}

	chk := mustRPC(t, disp, "app.checkUpdate", map[string]any{"force": true, "repo": relSrv.URL + "/releases/latest"})
	if chk["available"] != true || chk["latestVersion"] != "1.3.0" {
		t.Fatalf("unexpected app.checkUpdate result: %+v", chk)
	}

	// Mismatched SHA-256 MUST fail before calling InstallAPK.
	serveBadSHA = true
	ok, _, berr = callRPC(t, disp, "app.installUpdate", map[string]any{})
	if ok || berr == nil || !strings.Contains(berr.Message, "checksum") || installedPath != "" {
		t.Fatalf("expected checksum mismatch error without InstallAPK call, ok=%v err=%+v installed=%q", ok, berr, installedPath)
	}

	// Matching SHA-256 with PENDING_PERMISSION returns status=permission_required.
	serveBadSHA = false
	permRequired = true
	instPerm := mustRPC(t, disp, "app.installUpdate", map[string]any{})
	if instPerm["status"] != "permission_required" || instPerm["verified"] != true {
		t.Fatalf("expected permission_required status, got %+v", instPerm)
	}

	// Matching SHA-256 with permission granted returns status=installing and valid APK file.
	permRequired = false
	instOK := mustRPC(t, disp, "app.installUpdate", map[string]any{})
	if instOK["status"] != "installing" || instOK["sha256"] != goodSHA || installedPath == "" {
		t.Fatalf("expected installing status with matching sha256, got %+v path=%q", instOK, installedPath)
	}
	if gotBytes, rerr := os.ReadFile(installedPath); rerr != nil || !bytes.Equal(gotBytes, apkBytes) {
		t.Fatalf("installed APK payload mismatch: err=%v len=%d", rerr, len(gotBytes))
	}
}
