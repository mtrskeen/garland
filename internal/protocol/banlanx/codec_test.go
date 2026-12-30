package banlanx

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

func TestDetectGeneration(t *testing.T) {
	cases := []struct {
		companyID uint16
		mfr       string
		wantGen   Generation
		wantModel string
	}{
		{ManufacturerID, "01 02", Gen1AA, "SP601E"},
		{ManufacturerID, "02 02", Gen1b88, "SP602E"},
		{ManufacturerID, "05 02", Gen1b88, "SP608E"},
		{ManufacturerID, "10 00", Gen2A0, "SP611E"},
		{ManufacturerIDLegacyDec, "04 00", Gen2A0, "SP611E"},
		{ManufacturerID, "17 10", Gen2A0, "SP617E"},
		{ManufacturerID, "0D 00", Gen2A0, "SP621E"},
		{ManufacturerID, "0A 21", Gen3PWM, "SP614E"},
		{ManufacturerID, "1F 10", Gen4S53, "SP630E"},
		{ManufacturerID, "27 10", Gen4S53, "SP638E"},
		{ManufacturerID, "33 10", Gen4S53, "SP648E"},
		{0x5A50, "01 02", GenUnknown, ""},
	}
	for _, tc := range cases {
		gen, model := DetectGeneration(tc.companyID, mustHex(t, tc.mfr))
		if gen != tc.wantGen || model != tc.wantModel {
			t.Errorf("DetectGeneration(0x%04X, %s) = (%s, %s), want (%s, %s)",
				tc.companyID, tc.mfr, gen, model, tc.wantGen, tc.wantModel)
		}
	}
}

func TestCommandHexVectors(t *testing.T) {
	cases := []struct {
		name string
		got  []byte
		want string
	}{
		// Gen 2 (0xA0)
		{"gen2_query", Gen2QueryState(), "A0 70 00"},
		{"gen2_power_on", Gen2Power(true), "A0 62 01 01"},
		{"gen2_power_off", Gen2Power(false), "A0 62 01 00"},
		{"gen2_effect_solid", Gen2Effect(0xBE), "A0 63 01 BE"},
		{"gen2_effect_music_spectrum", Gen2Effect(0xC9), "A0 63 01 C9"},
		{"gen2_color_order_grb", Gen2ColorOrder(0x02), "A0 64 01 02"},
		{"gen2_brightness_ff", Gen2Brightness(0xFF), "A0 66 01 FF"},
		{"gen2_speed_7", Gen2Speed(7), "A0 67 01 07"},
		{"gen2_length_30", Gen2Length(30), "A0 68 01 1E"},
		{"gen2_rgb_red", Gen2RGB(0xFF, 0x00, 0x00, 0xFF), "A0 69 04 FF 00 00 FF"},
		{"gen2_light_mode_auto_sound", Gen2LightMode(0x02), "A0 6A 01 02"},
		{"gen2_mic_sens_12", Gen2MicSensitivity(12), "A0 6B 01 0C"},
		{"gen2_audio_internal_mic", Gen2AudioInput(AudioInputInternalMic), "A0 6C 01 00"},
		{"gen2_white_128", Gen2WhiteBrightness(0x80), "A0 76 02 80 00"},

		// Gen 4 (0x53)
		{"gen4_query", Gen4QueryState(), "53 02 00 01 00 01 01"},
		{"gen4_power_on", Gen4Power(true), "53 50 00 01 00 01 01"},
		{"gen4_power_off", Gen4Power(false), "53 50 00 01 00 01 00"},
		{"gen4_brightness_color_80", Gen4Brightness(false, 0xCC), "53 51 00 01 00 02 00 CC"},
		{"gen4_static_rgb", Gen4StaticRGB(0xFF, 0x40, 0x00, 0xFF), "53 52 00 01 00 04 FF 40 00 FF"},
		{"gen4_mode_dynamic_rainbow", Gen4ModeEffect(Gen4ModeDynamicColor, 0x01), "53 53 00 01 00 02 03 01"},
		{"gen4_mode_sound_spectrum", Gen4ModeEffect(Gen4ModeSoundColor, 0x01), "53 53 00 01 00 02 05 01"},
		{"gen4_speed_6", Gen4Speed(6), "53 54 00 01 00 01 06"},
		{"gen4_length_32", Gen4Length(32), "53 55 00 01 00 01 20"},
		{"gen4_direction_fwd", Gen4Direction(true), "53 56 00 01 00 01 01"},
		{"gen4_fx_rgb", Gen4EffectRGB(0x00, 0xFF, 0x80), "53 57 00 01 00 03 00 FF 80"},
		{"gen4_loop_on", Gen4Loop(true), "53 58 00 01 00 01 01"},
		{"gen4_audio_internal_mic", Gen4AudioInput(AudioInputInternalMic), "53 59 00 01 00 01 00"},
		{"gen4_mic_sens_10", Gen4MicSensitivity(10), "53 5A 00 01 00 01 0A"},
		{"gen4_play", Gen4Play(true), "53 5D 00 01 00 01 01"},
		{"gen4_static_cct", Gen4StaticCCT(0xC0, 0x40), "53 61 00 01 00 02 C0 40"},
		{"gen4_light_type_spi_rgb", Gen4LightType(0x86), "53 6A 00 01 00 02 01 06"},
		{"gen4_color_order_grb", Gen4ColorOrder(0x02), "53 6B 00 01 00 01 02"},

		// Gen 1 / Gen 1b / Gen 3
		{"gen1_query", Gen1QueryState(), "AA 2F 00"},
		{"gen1_power_ch0", Gen1Power(0, true), "AA 22 02 00 01"},
		{"gen1b_query", Gen1bQueryState(), "88 8F 00"},
		{"gen1b_power_all", Gen1bPower(0xFF, false), "88 82 02 FF 00"},
		{"gen3_query", Gen3QueryState(), "1D 00"},
		{"gen3_power_on", Gen3Power(true), "0F 01 01"},
		{"gen3_audio_internal_mic", Gen3AudioInput(AudioInputInternalMic), "19 01 00"},
		{"gen3_mic_sens_16", Gen3MicSensitivity(16), "17 01 10"},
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

func TestReassembleSCAndParseGen2Status(t *testing.T) {
	// Real SP617E/SP611E 25-byte status split across two "SC" notify chunks (15 + 10 bytes)
	chunk1 := mustHex(t, "53 43 01 19 0F 01 00 BE 08 FF 05 4A FF 00 00 00 10 09 04 0B")
	chunk2 := mustHex(t, "53 43 02 19 0A 14 1A 32 37 50 53 73 00 40 40")

	payload, err := ReassembleSC([][]byte{chunk1, chunk2})
	if err != nil {
		t.Fatalf("ReassembleSC failed: %v", err)
	}
	st, err := ParseGen2Status(payload, true)
	if err != nil {
		t.Fatalf("ParseGen2Status failed: %v", err)
	}
	if !st.Power || st.Effect != 0xBE || st.Brightness != 0xFF || st.Speed != 5 || st.Length != 0x4A {
		t.Fatalf("unexpected gen2 status: %+v", st)
	}
	if st.R != 0xFF || st.G != 0x00 || st.B != 0x00 || st.AudioInput != AudioInputInternalMic || st.Sensitivity != 16 || st.WhiteCold != 0x40 {
		t.Fatalf("unexpected gen2 color/mic/white: %+v", st)
	}
}

func TestParseGen4Status(t *testing.T) {
	// Construct a valid 53-byte unmasked Gen4 status packet (6-byte header + 47-byte payload)
	frame := make([]byte, 53)
	frame[0] = 0x53
	frame[1] = 0x02
	frame[2] = 0x00 // unmasked
	frame[3] = 0x01
	frame[4] = 0x00
	frame[5] = 47
	copy(frame[11:18], "V2.1.05")
	frame[19] = 0x86 // SPI RGB
	frame[20] = 0x01 // Flow Forward
	frame[21] = 0x02 // Medium
	frame[22] = 0x00
	frame[23] = 0x96 // 150 pixels
	frame[24] = 0x01 // coexistence
	frame[25] = 0x02 // last state
	frame[29] = 0x01 // power ON
	frame[30] = 0x00 // loop OFF
	frame[31] = 0x02 // GRB
	frame[32] = Gen4ModeSoundColor
	frame[33] = 0x02 // Rhythm Spectrum Single
	frame[34] = 0x01 // playing
	frame[35] = 0xE0 // color level
	frame[36] = 0x80 // white level
	frame[37], frame[38], frame[39] = 0xFF, 0x20, 0x10
	frame[40], frame[41] = 0xC0, 0x40
	frame[42] = 8    // speed
	frame[43] = 60   // length
	frame[44] = 1    // forward
	frame[45] = 12   // sensitivity
	frame[46] = 0x00 // internal mic
	frame[47], frame[48], frame[49] = 0x00, 0xFF, 0xAA

	st, err := ParseGen4Status(frame)
	if err != nil {
		t.Fatalf("ParseGen4Status failed: %v", err)
	}
	if st.Firmware != "V2.1.05" || !st.Power || st.Mode != Gen4ModeSoundColor || st.Effect != 0x02 || st.AudioInput != AudioInputInternalMic || st.Sensitivity != 12 || st.OnOffPixels != 150 || st.FxG != 0xFF {
		t.Fatalf("unexpected gen4 status: %+v", st)
	}

	// XOR-masked Gen 4 frame (key != 0x00) must unmask transparently.
	masked, err := MaskGen4Frame(frame, 0x5A)
	if err != nil {
		t.Fatalf("MaskGen4Frame failed: %v", err)
	}
	if masked[2] != 0x5A || bytes.Equal(masked[6:], frame[6:]) {
		t.Fatalf("expected masked payload with key 0x5A")
	}
	stMasked, err := ParseGen4Status(masked)
	if err != nil {
		t.Fatalf("ParseGen4Status(masked) failed: %v", err)
	}
	if stMasked.Firmware != st.Firmware || stMasked.Power != st.Power || stMasked.ChipOrder != st.ChipOrder || stMasked.FxG != st.FxG {
		t.Fatalf("masked parse mismatch: got %+v want %+v", stMasked, st)
	}
}
