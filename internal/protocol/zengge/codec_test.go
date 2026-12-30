package zengge

import (
	"bytes"
	"encoding/hex"
	"strings"
	"testing"
)

func mustHex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(strings.ReplaceAll(s, " ", ""))
	if err != nil {
		t.Fatalf("bad hex %q: %v", s, err)
	}
	return b
}

func TestCommandHexVectors(t *testing.T) {
	cases := []struct {
		name string
		got  []byte
		want string
	}{
		{"power_on_classic", PowerClassic(true), "71 23 0F A3"},
		{"power_off_classic", PowerClassic(false), "71 24 0F A4"},
		{"power_on_unified_500ms", PowerUnified(true, 0x32), "3B 23 00 00 00 00 00 00 00 32 00 00 90"},
		{"rgb_red_31", RGB(0xFF, 0x00, 0x00), "31 FF 00 00 00 00 F0 0F 2F"},
		{"rgbw_31", RGBW(0xFF, 0x00, 0x00, 0x80), "31 FF 00 00 80 00 0F BF"},
		{"cct_31", CCT(0x80, 0x80), "31 00 00 00 80 80 0F 0F 4F"},
		{"hsv_unified_red", HSVUnified(0, 100, 100, 0), "3B A1 00 64 64 00 00 00 00 00 00 00 A4"},
		{"brightness_unified_50", BrightnessUnified(50, 0), "3B 01 00 00 32 00 32 00 00 00 00 00 A0"},
		{"cct_unified_50_80", CCTUnified(50, 80, 0), "3B B1 00 00 00 32 50 00 00 00 00 00 6E"},
		{"query_state_81", QueryState(), "81 8A 8B 96"},
		{"query_state_v2_ea", QueryStateV2(), "EA 81 8A 8B"},
		{"simple_effect_37_fast", SimpleEffect(37, 100), "61 25 01 0F 96"},
		{"symphony_scene_1", SymphonyScene(1, 50, 100), "38 01 32 64 CF"},
		{"hw_mic_simple_50", HardwareMicSimple(true, 50), "73 01 32 0F B5"},
		{"hw_mic_symphony_dev", HardwareMicSymphony(true, 1, 255, 0, 0, 0, 0, 255, 80, 100), "73 01 27 01 FF 00 00 00 00 FF 50 64 4E"},
		{"iotbt_scene_e002", IOTBTScene(5, 80, 100), "E0 02 00 05 50 64"},
		{"iotbt_mic_e010", IOTBTMicE010(true, 2, 120), "E0 10 01 02 78 00 00 00 00 00 00 00"},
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

func TestTransportV0SingleAndSegmented(t *testing.T) {
	// Single-packet wrap of classic power ON (seq=4, cmdId=0x0B)
	pkts, err := SegmentV0(0x04, CmdNoResponse, PowerClassic(true), 182)
	if err != nil || len(pkts) != 1 {
		t.Fatalf("expected 1 v0 packet, got %d, err=%v", len(pkts), err)
	}
	wantSingle := mustHex(t, "00 04 80 00 00 04 05 0B 71 23 0F A3")
	if !bytes.Equal(pkts[0], wantSingle) {
		t.Fatalf("v0 single got % X, want % X", pkts[0], wantSingle)
	}
	seq, cmd, payload, err := ReassembleV0(pkts)
	if err != nil || seq != 0x04 || cmd != CmdNoResponse || !bytes.Equal(payload, PowerClassic(true)) {
		t.Fatalf("v0 single reassemble mismatch: seq=%d cmd=%x payload=% X err=%v", seq, cmd, payload, err)
	}

	// Multi-segment round-trip with small MTU (maxSegment = 20, payload = 35 bytes)
	bigPayload := make([]byte, 35)
	for i := range bigPayload {
		bigPayload[i] = byte(i + 1)
	}
	segPkts, err := SegmentV0(0x11, CmdWithResponse, bigPayload, 20)
	if err != nil || len(segPkts) != 3 {
		t.Fatalf("expected 3 segments (12 + 15 + 8 bytes), got %d, err=%v", len(segPkts), err)
	}
	if segPkts[0][0] != 0x40 || segPkts[1][2] != 0x00 || segPkts[1][3] != 0x01 || segPkts[2][2] != 0x80 || segPkts[2][3] != 0x02 {
		t.Fatalf("unexpected segment headers: % X / % X / % X", segPkts[0][:8], segPkts[1][:5], segPkts[2][:5])
	}
	seq, cmd, out, err := ReassembleV0(segPkts)
	if err != nil || seq != 0x11 || cmd != CmdWithResponse || !bytes.Equal(out, bigPayload) {
		t.Fatalf("v0 multi-segment round-trip failed: seq=%d cmd=%x err=%v", seq, cmd, err)
	}

	// Transport v1 (BLE v8+): 9-byte single header with ctrl=0x01
	v1Pkts, err := SegmentV1(0x02, CmdNoResponse, PowerClassic(true), 256)
	if err != nil || len(v1Pkts) != 1 {
		t.Fatalf("expected 1 v1 packet, got %d, err=%v", len(v1Pkts), err)
	}
	wantV1 := mustHex(t, "01 02 80 00 00 04 00 05 0B 71 23 0F A3")
	if !bytes.Equal(v1Pkts[0], wantV1) {
		t.Fatalf("v1 single got % X, want % X", v1Pkts[0], wantV1)
	}
}

func TestParseAdvAndState81(t *testing.T) {
	// Build a valid ScanRecord matching ZGHBDevice.newDevice(): AD 0x09 + AD 0xFF (29 bytes, bleVer=6)
	name := "LEDnetWF010203"
	var rec []byte
	rec = append(rec, byte(len(name)+1), 0x09)
	rec = append(rec, []byte(name)...)
	mfr := make([]byte, 29)
	mfr[0] = 0x01                   // sta
	mfr[1], mfr[2] = 0x5A, 0x53     // manufacturer 0x5A53 (23123)
	mfr[3] = 6                      // bleVersion
	copy(mfr[4:10], []byte{0xE4, 0x98, 0xBB, 0x31, 0xB5, 0x61})
	mfr[10], mfr[11] = 0x00, 0xA3   // productId 0x00A3 (Symphony)
	mfr[12] = 0x05                  // fw low
	mfr[13] = 0x09                  // ledVersion
	mfr[14] = (0x01 << 2) | 0x01    // fw high=1, checkKeyFlag=1
	mfr[15] = 0x03                  // firmwareFlag
	copy(mfr[16:27], []byte{0x23, 0x61, 0xF0, 0x00, 0xFF, 0x00, 0x00, 0x00, 0x09, 0x00, 0x00})
	rec = append(rec, byte(len(mfr)+1), 0xFF)
	rec = append(rec, mfr...)

	adv, err := ParseAdv(rec)
	if err != nil {
		t.Fatalf("ParseAdv failed: %v", err)
	}
	if adv.LocalName != name || adv.Manufacturer != 0x5A53 || adv.ProductID != 0x00A3 || adv.FirmwareVer != 0x0105 || len(adv.LiveState) != 11 {
		t.Fatalf("unexpected adv: %+v", adv)
	}

	// 14-byte 0x81 state notify
	rawState := []byte{0x81, 0xA3, 0x23, 0x61, 0xF0, 0x00, 0xFF, 0x80, 0x00, 0x00, 0x09, 0x00, 0x00}
	rawState = append(rawState, Checksum(rawState))
	st, err := ParseState81(rawState)
	if err != nil {
		t.Fatalf("ParseState81 failed: %v", err)
	}
	if !st.Power || st.ProductIDLo != 0xA3 || st.R != 0xFF || st.G != 0x80 || st.LEDVersion != 0x09 {
		t.Fatalf("unexpected state81: %+v", st)
	}

	// Corrupted checksum must fail
	bad := append([]byte(nil), rawState...)
	bad[13] ^= 0xFF
	if _, err := ParseState81(bad); err == nil {
		t.Fatalf("expected checksum error")
	}
}
