package colororder

import "math"

// DefaultLEDGamma is the perceptual sRGB-to-linear-PWM gamma exponent for
// 3-wire RGB fairy lights and addressables so warm tones do not wash out.
const DefaultLEDGamma = 2.6

var gammaLUT [256]byte

func init() {
	gammaLUT[0] = 0
	gammaLUT[255] = 255
	for i := 1; i < 255; i++ {
		v := math.Pow(float64(i)/255.0, DefaultLEDGamma) * 255.0
		iv := int(math.Round(v))
		if iv < 1 {
			iv = 1
		}
		if iv > 255 {
			iv = 255
		}
		gammaLUT[i] = byte(iv)
	}
}

// GammaCorrectChannel maps an 8-bit sRGB channel value to linear LED PWM using gamma 2.6.
// Pure 0 stays 0 and pure 255 stays 255.
func GammaCorrectChannel(v byte) byte {
	return gammaLUT[v]
}

// GammaCorrectRGB maps an sRGB color into linear LED PWM values for 3-wire RGB strips.
// Never apply this to raw channel calibration wizard probes (SendRawChannels).
func GammaCorrectRGB(r, g, b byte) (byte, byte, byte) {
	return gammaLUT[r], gammaLUT[g], gammaLUT[b]
}

// WarmthToLinearRGB synthesizes calibrated linear LED PWM white values for
// 3-wire RGB strips across 0% (6500K cool daylight) .. 50% (4200K neutral-warm)
// .. 100% (2700K warm amber-white). Returned values are already linear PWM
// and must not be gamma-corrected again.
func WarmthToLinearRGB(warmthPct int) (byte, byte, byte) {
	if warmthPct < 0 {
		warmthPct = 0
	}
	if warmthPct > 100 {
		warmthPct = 100
	}
	const (
		rCool, gCool, bCool = 235.0, 242.0, 255.0 // 0% (6500K)
		rMid, gMid, bMid    = 255.0, 175.0, 85.0  // 50% (~4200K)
		rWarm, gWarm, bWarm = 255.0, 105.0, 12.0  // 100% (2700K)
	)
	var r, g, b float64
	if warmthPct <= 50 {
		t := float64(warmthPct) / 50.0
		r = rCool + (rMid-rCool)*t
		g = gCool + (gMid-gCool)*t
		b = bCool + (bMid-bCool)*t
	} else {
		t := float64(warmthPct-50) / 50.0
		r = rMid + (rWarm-rMid)*t
		g = gMid + (gWarm-gMid)*t
		b = bMid + (bWarm-bMid)*t
	}
	return byte(math.Round(r)), byte(math.Round(g)), byte(math.Round(b))
}
