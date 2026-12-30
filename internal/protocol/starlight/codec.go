// Package starlight implements the byte-level BLE GATT codec for Star Lighting
// controllers (LenzeTech ST17Hxx, official APK com.lenzetech.rainbowglow v1.0.6).
package starlight

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"time"
)

const (
	ServiceUUID      = "0000fff0-0000-1000-8000-00805f9b34fb"
	WriteCharUUID    = "0000fff3-0000-1000-8000-00805f9b34fb"
	NotifyCharUUID   = "0000fff4-0000-1000-8000-00805f9b34fb"
	FrameHeader      = 0xBC
	FrameTail        = 0x55
	AdvSignatureByte = 0x15
	AdvSignatureNext = 0x35
	MinBrightness    = 3
	MaxBrightness    = 1000
	MinPixelCount    = 8
	MaxPixelCount    = 200
)

// HardwareMicMode selects the autonomous controller-side sound effect (cmd 0x11).
type HardwareMicMode byte

const (
	MicModeEnergy   HardwareMicMode = 0x01 // rb_classic / mic_energy
	MicModeRhythm   HardwareMicMode = 0x02 // rb_soft / mic_rhythm
	MicModeSpectrum HardwareMicMode = 0x03 // rb_dynamic / mic_spectrum
	MicModeScroll   HardwareMicMode = 0x04 // rb_disco / mic_scroll
)

// ColorOrder defines LED channel wiring order (cmd 0x02).
type ColorOrder byte

const (
	OrderRGB ColorOrder = 1
	OrderRBG ColorOrder = 2
	OrderGRB ColorOrder = 3
	OrderGBR ColorOrder = 4
	OrderBRG ColorOrder = 5
	OrderBGR ColorOrder = 6
)

// MatchScanRecord mirrors MyApplication.startScan() scanRecord filter:
// non-empty name and scanRecord[b+3] == 0x15 && scanRecord[b+4] == 0x35 where b = scanRecord[0].
func MatchScanRecord(name string, scanRecord []byte) bool {
	if name == "" || len(scanRecord) < 5 {
		return false
	}
	b := int(scanRecord[0])
	if b+4 >= len(scanRecord) {
		return false
	}
	return scanRecord[b+3] == AdvSignatureByte && scanRecord[b+4] == AdvSignatureNext
}

func Handshake() []byte   { return []byte{FrameHeader, 0x50, 0x01, 0x01, FrameTail} }
func Ready() []byte       { return []byte{FrameHeader, 0x0E, 0x01, 0x00, FrameTail} }
func QueryTimers() []byte { return []byte{FrameHeader, 0x0C, 0x01, 0x01, FrameTail} }

func Power(on bool) []byte {
	v := byte(0x00)
	if on {
		v = 0x01
	}
	return []byte{FrameHeader, 0x01, 0x01, v, FrameTail}
}

func SetColorOrder(order ColorOrder) ([]byte, error) {
	if order < OrderRGB || order > OrderBGR {
		return nil, fmt.Errorf("starlight: invalid color order %d", order)
	}
	return []byte{FrameHeader, 0x02, 0x01, byte(order), FrameTail}, nil
}

func SetPixelCount(count uint16) ([]byte, error) {
	if count < MinPixelCount || count > MaxPixelCount {
		return nil, fmt.Errorf("starlight: pixel count %d out of [%d..%d]", count, MinPixelCount, MaxPixelCount)
	}
	return []byte{FrameHeader, 0x03, 0x02, byte(count >> 8), byte(count & 0xFF), FrameTail}, nil
}

// RGBToHSV converts 8-bit RGB to Star Lighting hue (0..360) and saturation
// permille (0..1000). Pure white (r==g==b) produces saturation 0.
func RGBToHSV(r, g, b byte) (hueDeg uint16, satPermille uint16) {
	rf, gf, bf := float64(r)/255.0, float64(g)/255.0, float64(b)/255.0
	maxC := math.Max(rf, math.Max(gf, bf))
	minC := math.Min(rf, math.Min(gf, bf))
	d := maxC - minC
	if maxC == 0 || d == 0 {
		return 0, 0
	}
	var h float64
	switch maxC {
	case rf:
		h = 60 * math.Mod((gf-bf)/d, 6)
	case gf:
		h = 60 * ((bf-rf)/d + 2)
	default:
		h = 60 * ((rf-gf)/d + 4)
	}
	if h < 0 {
		h += 360
	}
	s := (d / maxC) * 1000.0
	return uint16(math.Round(h)), uint16(math.Round(s))
}

// ColorHSVRGB builds the 13-byte static color frame (cmd 0x04).
// Note: the firmware declares len=0x06 despite carrying 9 payload bytes.
func ColorHSVRGB(hueDeg uint16, satPermille uint16, r, g, b byte) []byte {
	if hueDeg > 360 {
		hueDeg = 360
	}
	if satPermille > 1000 {
		satPermille = 1000
	}
	return []byte{
		FrameHeader, 0x04, 0x06,
		byte(hueDeg >> 8), byte(hueDeg & 0xFF),
		byte(satPermille >> 8), byte(satPermille & 0xFF),
		0x00, 0x00,
		r, g, b,
		FrameTail,
	}
}

// PhoneMicColor builds the 13-byte phone-microphone streaming color frame (cmd 0x09),
// used after HardwareMicSource(false) (0x0F=00) for real-time audio-reactive color effects.
func PhoneMicColor(hueDeg uint16, satPermille uint16, r, g, b byte) []byte {
	if hueDeg > 360 {
		hueDeg = 360
	}
	if satPermille > 1000 {
		satPermille = 1000
	}
	return []byte{
		FrameHeader, 0x09, 0x06,
		byte(hueDeg >> 8), byte(hueDeg & 0xFF),
		byte(satPermille >> 8), byte(satPermille & 0xFF),
		0x00, 0x00,
		r, g, b,
		FrameTail,
	}
}

// Brightness builds cmd 0x05 with the official app's lower clamp at 3 (range 3..1000).
func Brightness(level uint16) []byte {
	if level < MinBrightness {
		level = MinBrightness
	}
	if level > MaxBrightness {
		level = MaxBrightness
	}
	return []byte{FrameHeader, 0x05, 0x06, byte(level >> 8), byte(level & 0xFF), 0x00, 0x00, 0x00, 0x00, FrameTail}
}

// Scene builds cmd 0x06 using the official APK's index shift (112->113, >=113->+2)
// and modulo-255 division.
func Scene(index int) ([]byte, error) {
	if index < 1 || index > 500 {
		return nil, fmt.Errorf("starlight: invalid scene index %d", index)
	}
	wire := index
	if wire == 112 {
		wire = 113
	} else if wire >= 113 {
		wire += 2
	}
	return []byte{FrameHeader, 0x06, 0x02, byte(wire / 255), byte(wire % 255), FrameTail}, nil
}

func Direction(forward bool) []byte {
	v := byte(0x01)
	if forward {
		v = 0x00
	}
	return []byte{FrameHeader, 0x07, 0x01, v, FrameTail}
}

func Speed(pct uint8) []byte {
	if pct > 100 {
		pct = 100
	}
	return []byte{FrameHeader, 0x08, 0x01, pct, FrameTail}
}

func CCT(theta uint16) []byte {
	if theta > 360 {
		theta = 360
	}
	return []byte{FrameHeader, 0x13, 0x02, byte(theta >> 8), byte(theta & 0xFF), FrameTail}
}

// HardwareMicSource switches between controller hardware mic (true -> 0x01)
// and phone mic streaming mode (false -> 0x00).
func HardwareMicSource(controllerMic bool) []byte {
	v := byte(0x00)
	if controllerMic {
		v = 0x01
	}
	return []byte{FrameHeader, 0x0F, 0x01, v, FrameTail}
}

func HardwareMicModeCmd(mode HardwareMicMode) ([]byte, error) {
	if mode < MicModeEnergy || mode > MicModeScroll {
		return nil, fmt.Errorf("starlight: invalid mic mode 0x%02X", byte(mode))
	}
	return []byte{FrameHeader, 0x11, 0x01, byte(mode), FrameTail}, nil
}

func HardwareMicSensitivity(pct uint8) []byte {
	if pct > 100 {
		pct = 100
	}
	return []byte{FrameHeader, 0x12, 0x01, pct, FrameTail}
}

// SyncTime builds cmd 0x0B (Monday=1 .. Sunday=7).
func SyncTime(t time.Time) []byte {
	y := uint16(t.Year())
	dow := byte(t.Weekday())
	if dow == 0 {
		dow = 7
	}
	return []byte{
		FrameHeader, 0x0B, 0x07,
		byte(y >> 8), byte(y & 0xFF),
		byte(t.Month()), byte(t.Day()),
		byte(t.Hour()), byte(t.Minute()), byte(t.Second()),
		dow,
		FrameTail,
	}
}

func SetTimer(isOnTimer, enabled bool, weekMask, hour, minute byte) []byte {
	var onByte, enByte byte
	if isOnTimer {
		onByte = 0x01
	}
	if enabled {
		enByte = 0x01
	}
	return []byte{FrameHeader, 0x0D, 0x06, 0x01, onByte, enByte, weekMask, hour, minute, FrameTail}
}

// NotifyEvent represents a decoded notification frame from 0xFFF4.
type NotifyEvent struct {
	Cmd            byte
	Brightness     *uint16
	Speed          *uint8
	MicSensitivity *uint8
	Timer          *TimerState
}

type TimerState struct {
	IsOnTimer bool
	Enabled   bool
	WeekMask  byte
	Hour      byte
	Minute    byte
}

func ParseNotify(frame []byte) (*NotifyEvent, error) {
	if len(frame) < 5 || frame[0] != FrameHeader || frame[len(frame)-1] != FrameTail {
		return nil, errors.New("starlight: invalid frame framing")
	}
	ev := &NotifyEvent{Cmd: frame[1]}
	switch frame[1] {
	case 0x05:
		if len(frame) < 6 {
			return nil, errors.New("starlight: short brightness notify")
		}
		v := binary.BigEndian.Uint16(frame[3:5])
		ev.Brightness = &v
	case 0x08:
		v := frame[3]
		ev.Speed = &v
	case 0x10:
		v := frame[3]
		ev.MicSensitivity = &v
	case 0x0D:
		if len(frame) < 10 {
			return nil, errors.New("starlight: short timer notify")
		}
		ev.Timer = &TimerState{
			IsOnTimer: frame[4] == 0x01,
			Enabled:   frame[5] == 0x01,
			WeekMask:  frame[6],
			Hour:      frame[7],
			Minute:    frame[8],
		}
	default:
		return nil, fmt.Errorf("starlight: unsupported notify cmd 0x%02X", frame[1])
	}
	return ev, nil
}
