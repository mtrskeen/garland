package starlight

import (
	"bytes"
	"encoding/hex"
	"strings"
	"testing"
	"time"
)

func mustHex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(strings.ReplaceAll(s, " ", ""))
	if err != nil {
		t.Fatalf("bad hex %q: %v", s, err)
	}
	return b
}

func TestMatchScanRecord(t *testing.T) {
	// AD0: Flags (len=2: 01 06), AD1: MfrData starting with 0x15 0x35
	valid := []byte{0x02, 0x01, 0x06, 0x07, 0xFF, 0x15, 0x35, 0x01, 0x02, 0x03, 0x04}
	if !MatchScanRecord("Star Lighting", valid) {
		t.Fatalf("expected valid Star Lighting scan record to match")
	}
	if MatchScanRecord("", valid) {
		t.Fatalf("empty name must be rejected")
	}
	wrongSig := []byte{0x02, 0x01, 0x06, 0x07, 0xFF, 0x53, 0x50, 0x01, 0x02}
	if MatchScanRecord("SP630E", wrongSig) {
		t.Fatalf("BanlanX scan record must not match Star Lighting")
	}
}

func TestCommandHexVectors(t *testing.T) {
	scene1, _ := Scene(1)
	scene35, _ := Scene(35)
	scene112, _ := Scene(112)
	scene113, _ := Scene(113)
	orderGRB, _ := SetColorOrder(OrderGRB)
	pixels100, _ := SetPixelCount(100)
	micEnergy, _ := HardwareMicModeCmd(MicModeEnergy)
	micScroll, _ := HardwareMicModeCmd(MicModeScroll)

	cases := []struct {
		name string
		got  []byte
		want string
	}{
		{"handshake", Handshake(), "BC 50 01 01 55"},
		{"ready", Ready(), "BC 0E 01 00 55"},
		{"power_on", Power(true), "BC 01 01 01 55"},
		{"power_off", Power(false), "BC 01 01 00 55"},
		{"color_order_grb", orderGRB, "BC 02 01 03 55"},
		{"pixel_count_100", pixels100, "BC 03 02 00 64 55"},
		{"color_red", ColorHSVRGB(0, 1000, 255, 0, 0), "BC 04 06 00 00 03 E8 00 00 FF 00 00 55"},
		{"color_blue", ColorHSVRGB(240, 1000, 0, 0, 255), "BC 04 06 00 F0 03 E8 00 00 00 00 FF 55"},
		{"color_white_s0", ColorHSVRGB(0, 0, 255, 255, 255), "BC 04 06 00 00 00 00 00 00 FF FF FF 55"},
		{"brightness_1000", Brightness(1000), "BC 05 06 03 E8 00 00 00 00 55"},
		{"brightness_500", Brightness(500), "BC 05 06 01 F4 00 00 00 00 55"},
		{"brightness_min_clamp", Brightness(1), "BC 05 06 00 03 00 00 00 00 55"},
		{"scene_1", scene1, "BC 06 02 00 01 55"},
		{"scene_35", scene35, "BC 06 02 00 23 55"},
		{"scene_112_shift", scene112, "BC 06 02 00 71 55"},
		{"scene_113_shift", scene113, "BC 06 02 00 73 55"},
		{"dir_forward", Direction(true), "BC 07 01 00 55"},
		{"dir_backward", Direction(false), "BC 07 01 01 55"},
		{"speed_80", Speed(80), "BC 08 01 50 55"},
		{"cct_180", CCT(180), "BC 13 02 00 B4 55"},
		{"hw_mic_on", HardwareMicSource(true), "BC 0F 01 01 55"},
		{"phone_mic", HardwareMicSource(false), "BC 0F 01 00 55"},
		{"hw_mic_energy", micEnergy, "BC 11 01 01 55"},
		{"hw_mic_scroll", micScroll, "BC 11 01 04 55"},
		{"hw_mic_sens_75", HardwareMicSensitivity(75), "BC 12 01 4B 55"},
		{"query_timers", QueryTimers(), "BC 0C 01 01 55"},
		{"set_timer_on", SetTimer(true, true, 0x9F, 18, 0), "BC 0D 06 01 01 01 9F 12 00 55"},
		{"sync_time", SyncTime(time.Date(2026, 12, 30, 12, 30, 0, 0, time.UTC)), "BC 0B 07 07 EA 0C 1E 0C 1E 00 03 55"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			want := mustHex(t, tc.want)
			if !bytes.Equal(tc.got, want) {
				t.Fatalf("got % X, want % X", tc.got, want)
			}
		})
	}
}

func TestParseNotify(t *testing.T) {
	evBri, err := ParseNotify(mustHex(t, "BC 05 06 01 F4 00 00 00 00 55"))
	if err != nil || evBri.Brightness == nil || *evBri.Brightness != 500 {
		t.Fatalf("unexpected brightness notify: %+v, err=%v", evBri, err)
	}

	evSpd, err := ParseNotify(mustHex(t, "BC 08 01 50 55"))
	if err != nil || evSpd.Speed == nil || *evSpd.Speed != 80 {
		t.Fatalf("unexpected speed notify: %+v, err=%v", evSpd, err)
	}

	evMic, err := ParseNotify(mustHex(t, "BC 10 01 4B 55"))
	if err != nil || evMic.MicSensitivity == nil || *evMic.MicSensitivity != 75 {
		t.Fatalf("unexpected mic notify: %+v, err=%v", evMic, err)
	}

	evTimer, err := ParseNotify(mustHex(t, "BC 0D 06 01 01 01 9F 12 00 55"))
	if err != nil || evTimer.Timer == nil || !evTimer.Timer.IsOnTimer || !evTimer.Timer.Enabled || evTimer.Timer.Hour != 18 || evTimer.Timer.WeekMask != 0x9F {
		t.Fatalf("unexpected timer notify: %+v, err=%v", evTimer, err)
	}

	if _, err := ParseNotify([]byte{0x00, 0x05, 0x01, 0x00, 0x55}); err == nil {
		t.Fatalf("expected error on bad header")
	}
}
