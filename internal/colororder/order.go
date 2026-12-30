// Package colororder handles 3-channel RGB (6 permutations) and 4-channel RGBW
// (24 permutations) LED channel ordering, validation, software channel remapping,
// and controller-specific wire order codes.
package colororder

import (
	"fmt"
	"strings"
)

// RGBOrders lists all 6 valid 3-channel permutations.
var RGBOrders = []string{"RGB", "RBG", "GRB", "GBR", "BRG", "BGR"}

// Validate checks that order is a valid 3-channel (RGB) or 4-channel (RGBW)
// permutation and returns its canonical uppercase form.
func Validate(order string) (string, error) {
	s := strings.ToUpper(strings.TrimSpace(order))
	if len(s) != 3 && len(s) != 4 {
		return "", fmt.Errorf("colororder: invalid length %q", order)
	}
	var seen [4]bool // R, G, B, W
	for i := 0; i < len(s); i++ {
		idx := channelIndex(s[i])
		if idx < 0 || (len(s) == 3 && idx == 3) {
			return "", fmt.Errorf("colororder: invalid channel %q in %q", s[i], order)
		}
		if seen[idx] {
			return "", fmt.Errorf("colororder: duplicate channel %q in %q", s[i], order)
		}
		seen[idx] = true
	}
	return s, nil
}

func channelIndex(c byte) int {
	switch c {
	case 'R':
		return 0
	case 'G':
		return 1
	case 'B':
		return 2
	case 'W':
		return 3
	default:
		return -1
	}
}

// IsRGBW reports whether order is a 4-channel profile containing W.
func IsRGBW(order string) bool {
	return strings.Contains(strings.ToUpper(order), "W")
}

// ChannelCount determines whether a strip has 3 or 4 channels, prioritizing
// lightType when specified so switching RGBW -> RGB does not stick at 4.
func ChannelCount(order, lightType string) int {
	if strings.TrimSpace(lightType) != "" {
		if strings.Contains(strings.ToUpper(lightType), "RGBW") {
			return 4
		}
		return 3
	}
	if IsRGBW(order) {
		return 4
	}
	return 3
}

// Normalize coerces a color order to 3 or 4 channels, falling back to RGB/RGBW
// if input is malformed.
func Normalize(order string, want4 bool) string {
	s := strings.ToUpper(strings.TrimSpace(order))
	if want4 {
		if v, err := Validate(s); err == nil {
			if len(v) == 4 {
				return v
			}
			return v + "W"
		}
		var b strings.Builder
		for i := 0; i < len(s); i++ {
			if channelIndex(s[i]) >= 0 && !strings.ContainsRune(b.String(), rune(s[i])) {
				b.WriteByte(s[i])
			}
		}
		if v, err := Validate(b.String()); err == nil {
			if len(v) == 4 {
				return v
			}
			return v + "W"
		}
		return "RGBW"
	}
	stripped := strings.ReplaceAll(s, "W", "")
	if v, err := Validate(stripped); err == nil && len(v) == 3 {
		return v
	}
	return "RGB"
}

// RemapRGB converts logical (r, g, b) into wire channel bytes (ch0, ch1, ch2)
// for a strip whose physical wire order is order (e.g. "GRB" puts g on wire 0,
// r on wire 1, b on wire 2).
func RemapRGB(order string, r, g, b byte) (byte, byte, byte) {
	norm := Normalize(order, false)
	logical := [3]byte{r, g, b}
	return logical[channelIndex(norm[0])],
		logical[channelIndex(norm[1])],
		logical[channelIndex(norm[2])]
}

// RemapRGBW converts logical (r, g, b, w) into 4 wire channel bytes for a strip
// with 4-channel physical wiring order (or 3-channel if order has 3 letters).
func RemapRGBW(order string, r, g, b, w byte) [4]byte {
	logical := [4]byte{r, g, b, w}
	if IsRGBW(order) {
		norm := Normalize(order, true)
		return [4]byte{
			logical[channelIndex(norm[0])],
			logical[channelIndex(norm[1])],
			logical[channelIndex(norm[2])],
			logical[channelIndex(norm[3])],
		}
	}
	norm := Normalize(order, false)
	return [4]byte{
		logical[channelIndex(norm[0])],
		logical[channelIndex(norm[1])],
		logical[channelIndex(norm[2])],
		w,
	}
}

// InverseToLogical computes the logical (R, G, B, W) values to send to a
// controller whose hardware color order is currentOrder so that its physical
// wire outputs produce exact raw channels raw[0..3].
func InverseToLogical(currentOrder string, raw [4]byte) (r, g, b, w byte) {
	want4 := IsRGBW(currentOrder)
	norm := Normalize(currentOrder, want4)
	var logical [4]byte
	for i := 0; i < len(norm); i++ {
		logical[channelIndex(norm[i])] = raw[i]
	}
	if !want4 {
		logical[3] = raw[3]
	}
	return logical[0], logical[1], logical[2], logical[3]
}

// CandidateRaw computes the physical wire channels raw[0..3] corresponding to
// logical (r, g, b, w) under candidateOrder (used in the verification step of
// the interactive color calibration wizard).
func CandidateRaw(candidateOrder string, r, g, b, w byte) [4]byte {
	return RemapRGBW(candidateOrder, r, g, b, w)
}

// AllRGBWOrders returns all 24 permutations of R, G, B, W.
func AllRGBWOrders() []string {
	var out []string
	var permute func(prefix, rem string)
	permute = func(prefix, rem string) {
		if len(rem) == 0 {
			out = append(out, prefix)
			return
		}
		for i := 0; i < len(rem); i++ {
			permute(prefix+string(rem[i]), rem[:i]+rem[i+1:])
		}
	}
	permute("", "RGBW")
	return out
}

// BanlanXCode maps a 3-letter color order to the BanlanX chip order byte (0..5).
func BanlanXCode(order string) byte {
	switch Normalize(order, false) {
	case "RGB":
		return 0
	case "RBG":
		return 1
	case "GRB":
		return 2
	case "GBR":
		return 3
	case "BRG":
		return 4
	case "BGR":
		return 5
	default:
		return 0
	}
}

// FromBanlanXCode decodes a BanlanX chip order byte (0..5) into a 3-letter order.
func FromBanlanXCode(code byte) string {
	switch code {
	case 0:
		return "RGB"
	case 1:
		return "RBG"
	case 2:
		return "GRB"
	case 3:
		return "GBR"
	case 4:
		return "BRG"
	case 5:
		return "BGR"
	default:
		return "RGB"
	}
}

// StarlightCode maps a 3-letter color order to Star Lighting cmd 0x02 byte (1..6).
func StarlightCode(order string) byte {
	return BanlanXCode(order) + 1
}

// WLEDCode maps a color order to WLED /json/cfg hw.led.ins[].order (0..5 for RGB
// order) and white-channel swap position (0..3, where 0 is default RGBW with W
// last, 1=W first / WRGB, 2=W after first, 3=W after second).
func WLEDCode(order string) (rgbCode int, swap int) {
	base3 := Normalize(order, false)
	switch base3 {
	case "GRB":
		rgbCode = 0
	case "RGB":
		rgbCode = 1
	case "BRG":
		rgbCode = 2
	case "RBG":
		rgbCode = 3
	case "BGR":
		rgbCode = 4
	case "GBR":
		rgbCode = 5
	default:
		rgbCode = 0
	}
	if IsRGBW(order) {
		norm4 := Normalize(order, true)
		switch strings.IndexByte(norm4, 'W') {
		case 0:
			swap = 1 // W...
		case 1:
			swap = 2 // .W..
		case 2:
			swap = 3 // ..W.
		default:
			swap = 0 // ...W
		}
	}
	return rgbCode, swap
}

// FromWLEDCode decodes WLED hw.led.ins[].order (0..5), optional rgbw flag and
// white swap position (0..3) into a canonical color order string.
func FromWLEDCode(rgbCode int, isRGBW bool, swap int) string {
	var base string
	switch rgbCode {
	case 0:
		base = "GRB"
	case 1:
		base = "RGB"
	case 2:
		base = "BRG"
	case 3:
		base = "RBG"
	case 4:
		base = "BGR"
	case 5:
		base = "GBR"
	default:
		base = "GRB"
	}
	if !isRGBW {
		return base
	}
	switch swap {
	case 1:
		return "W" + base
	case 2:
		return base[:1] + "W" + base[1:]
	case 3:
		return base[:2] + "W" + base[2:]
	default:
		return base + "W"
	}
}
