package colororder

import "testing"

func TestValidateAndPermutations(t *testing.T) {
	for _, ord := range RGBOrders {
		got, err := Validate(ord)
		if err != nil || got != ord {
			t.Fatalf("Validate(%q) = (%q, %v)", ord, got, err)
		}
	}
	rgbw := AllRGBWOrders()
	if len(rgbw) != 24 {
		t.Fatalf("expected 24 RGBW permutations, got %d", len(rgbw))
	}
	for _, ord := range rgbw {
		got, err := Validate(ord)
		if err != nil || got != ord {
			t.Fatalf("Validate(%q) = (%q, %v)", ord, got, err)
		}
	}
	for _, bad := range []string{"", "RG", "RRG", "RGW", "RGBX", "RGBWW", "RRGB"} {
		if _, err := Validate(bad); err == nil {
			t.Errorf("expected Validate(%q) to fail", bad)
		}
	}
}

func TestChannelCountAndNormalize(t *testing.T) {
	// lightType takes precedence so RGBW -> RGB does not stick at 4.
	if got := ChannelCount("GRBW", "RGB"); got != 3 {
		t.Fatalf("ChannelCount(GRBW, RGB) = %d, want 3", got)
	}
	if got := ChannelCount("GRB", "RGBW"); got != 4 {
		t.Fatalf("ChannelCount(GRB, RGBW) = %d, want 4", got)
	}
	if got := ChannelCount("GRBW", ""); got != 4 {
		t.Fatalf("ChannelCount(GRBW, '') = %d, want 4", got)
	}
	if got := Normalize("GRB", true); got != "GRBW" {
		t.Fatalf("Normalize(GRB, true) = %q, want GRBW", got)
	}
	if got := Normalize("GRBW", false); got != "GRB" {
		t.Fatalf("Normalize(GRBW, false) = %q, want GRB", got)
	}
}

func TestRemapAndInverseRoundTrip(t *testing.T) {
	// Logical red (255, 0, 0) on a GRB strip must drive wire 1 (index 1) = 255.
	w0, w1, w2 := RemapRGB("GRB", 255, 10, 20)
	if w0 != 10 || w1 != 255 || w2 != 20 {
		t.Fatalf("RemapRGB(GRB, 255,10,20) = (%d,%d,%d), want (10,255,20)", w0, w1, w2)
	}

	// Verify InverseToLogical is exact inverse of RemapRGBW across all 6 RGB and 24 RGBW orders.
	all := append(append([]string(nil), RGBOrders...), AllRGBWOrders()...)
	for _, ord := range all {
		for ch := 0; ch < len(ord); ch++ {
			var raw [4]byte
			raw[ch] = 255
			r, g, b, w := InverseToLogical(ord, raw)
			rebuilt := RemapRGBW(ord, r, g, b, w)
			if rebuilt != raw {
				t.Fatalf("order=%s ch=%d: inverse (%d,%d,%d,%d) remapped to %v, want %v",
					ord, ch, r, g, b, w, rebuilt, raw)
			}
		}
	}
}

func TestWLEDCodeRoundTrip(t *testing.T) {
	for _, ord := range RGBOrders {
		code, swap := WLEDCode(ord)
		if swap != 0 {
			t.Fatalf("3-ch %s should have swap=0, got %d", ord, swap)
		}
		if back := FromWLEDCode(code, false, swap); back != ord {
			t.Fatalf("WLED roundtrip %s -> (%d,%d) -> %s", ord, code, swap, back)
		}
	}
	for _, ord := range AllRGBWOrders() {
		code, swap := WLEDCode(ord)
		if back := FromWLEDCode(code, true, swap); back != ord {
			t.Fatalf("WLED RGBW roundtrip %s -> (%d,%d) -> %s", ord, code, swap, back)
		}
	}
}

func TestGammaAndWarmthCalibration(t *testing.T) {
	// Pure primaries and 0/255 endpoints stay unchanged.
	if r, g, b := GammaCorrectRGB(255, 0, 255); r != 255 || g != 0 || b != 255 {
		t.Fatalf("GammaCorrectRGB(255,0,255) = (%d,%d,%d)", r, g, b)
	}
	// Warm orange #ff8a3d -> rich linear orange ~(255, 52, 6) without blue/pink washout.
	r, g, b := GammaCorrectRGB(255, 138, 61)
	if r != 255 || g != 52 || b != 6 {
		t.Fatalf("GammaCorrectRGB(255,138,61) = (%d,%d,%d), want (255,52,6)", r, g, b)
	}
	// Warm white #ffb56b -> ~(255, 105, 27).
	r, g, b = GammaCorrectRGB(255, 181, 107)
	if r != 255 || g != 105 || b != 27 {
		t.Fatalf("GammaCorrectRGB(255,181,107) = (%d,%d,%d), want (255,105,27)", r, g, b)
	}
	// Calibrated 6500K .. 4200K .. 2700K white anchors (no 360-degree wraparound at warmth=100).
	if wr, wg, wb := WarmthToLinearRGB(0); wr != 235 || wg != 242 || wb != 255 {
		t.Fatalf("WarmthToLinearRGB(0) = (%d,%d,%d)", wr, wg, wb)
	}
	if wr, wg, wb := WarmthToLinearRGB(50); wr != 255 || wg != 175 || wb != 85 {
		t.Fatalf("WarmthToLinearRGB(50) = (%d,%d,%d)", wr, wg, wb)
	}
	if wr, wg, wb := WarmthToLinearRGB(100); wr != 255 || wg != 105 || wb != 12 {
		t.Fatalf("WarmthToLinearRGB(100) = (%d,%d,%d)", wr, wg, wb)
	}
}
