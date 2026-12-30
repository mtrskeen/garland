// Package banlanx implements the byte-level BLE GATT codecs for Shenzhen Sperll
// BanlanX controllers (SP5xxE / SP6xxE, official APK com.spled.scenex v3.3.8).
package banlanx

import (
	"encoding/binary"
	"errors"
	"fmt"
)

const (
	ManufacturerID          uint16 = 0x5053 // 20563 ("SP" LE)
	ManufacturerIDLegacyDec uint16 = 5053   // 0x13BD on some early SP611E units
	PrimaryServiceUUID             = "0000ffe0-0000-1000-8000-00805f9b34fb"
	PrimaryWriteNotifyUUID         = "0000ffe1-0000-1000-8000-00805f9b34fb"
	PrimaryAltNotifyUUID           = "0000ffe2-0000-1000-8000-00805f9b34fb"
	ExtendedServiceUUID            = "5833ff01-9b8b-5191-6142-22a4536ef123"
	ExtendedWriteUUID              = "5833ff02-9b8b-5191-6142-22a4536ef123"
	ExtendedNotifyUUID             = "5833ff03-9b8b-5191-6142-22a4536ef123"
	ExtendedStreamUUID             = "5833ff04-9b8b-5191-6142-22a4536ef123"
)

// Generation identifies the wire protocol family inside BanlanX.
type Generation string

const (
	GenUnknown Generation = "unknown"
	Gen1AA     Generation = "gen1_aa"  // SP601E
	Gen1b88    Generation = "gen1b_88" // SP602E, SP608E
	Gen2A0     Generation = "gen2_a0"  // SP611E, SP617E, SP620E, SP621E
	Gen3PWM    Generation = "gen3_pwm" // SP613E, SP614E, SP623E, SP624E
	Gen4S53    Generation = "gen4_53"  // SP630E..SP64AE, SP530E..SP54AE
)

// AudioInput selects the sound source across all BanlanX generations.
type AudioInput byte

const (
	AudioInputInternalMic AudioInput = 0x00 // Hardware controller microphone
	AudioInputPhonePlayer AudioInput = 0x01 // Phone player / phone mic stream
	AudioInputExternalMic AudioInput = 0x02 // External mic / AUX-in
)

// DetectGeneration classifies a Sperll controller from BLE Manufacturer Data.
func DetectGeneration(companyID uint16, mfrData []byte) (Generation, string) {
	if (companyID != ManufacturerID && companyID != ManufacturerIDLegacyDec) || len(mfrData) < 1 {
		return GenUnknown, ""
	}
	b0 := mfrData[0]
	var b1 byte
	if len(mfrData) >= 2 {
		b1 = mfrData[1]
	}

	if len(mfrData) >= 2 && b1 == 0x10 {
		switch {
		case b0 == 0x1F:
			return Gen4S53, "SP630E"
		case b0 >= 0x20 && b0 <= 0x29:
			return Gen4S53, fmt.Sprintf("SP63%XE", b0-0x1F)
		case b0 >= 0x2C && b0 <= 0x35:
			return Gen4S53, fmt.Sprintf("SP64%XE", b0-0x2B)
		}
	}

	switch b0 {
	case 0x01:
		return Gen1AA, "SP601E"
	case 0x02:
		if b1 == 0x02 {
			return Gen1b88, "SP602E"
		}
	case 0x05:
		if b1 == 0x02 {
			return Gen1b88, "SP608E"
		}
	case 0x04, 0x10, 0x11, 0x12, 0x13, 0x14, 0x15:
		return Gen2A0, "SP611E"
	case 0x17:
		return Gen2A0, "SP617E"
	case 0x1B:
		return Gen2A0, "SP620E"
	case 0x0D, 0x16:
		return Gen2A0, "SP621E"
	case 0x09:
		return Gen3PWM, "SP613E"
	case 0x0A:
		return Gen3PWM, "SP614E"
	case 0x0E:
		return Gen3PWM, "SP623E"
	case 0x0F:
		return Gen3PWM, "SP624E"
	}
	return GenUnknown, ""
}

// --- Gen 2 (0xA0): SP611E / SP617E / SP620E / SP621E ---

func Gen2Frame(opcode byte, payload ...byte) []byte {
	out := make([]byte, 3+len(payload))
	out[0] = 0xA0
	out[1] = opcode
	out[2] = byte(len(payload))
	copy(out[3:], payload)
	return out
}

func Gen2QueryState() []byte                { return Gen2Frame(0x70) }
func Gen2Power(on bool) []byte              { return Gen2Frame(0x62, boolByte(on)) }
func Gen2Effect(effectID byte) []byte       { return Gen2Frame(0x63, effectID) }
func Gen2ColorOrder(order byte) []byte      { return Gen2Frame(0x64, order) }
func Gen2Brightness(level byte) []byte      { return Gen2Frame(0x66, level) }
func Gen2Speed(speed byte) []byte           { return Gen2Frame(0x67, clamp(speed, 1, 10)) }
func Gen2Length(length byte) []byte         { return Gen2Frame(0x68, clamp(length, 1, 150)) }
func Gen2RGB(r, g, b, level byte) []byte    { return Gen2Frame(0x69, r, g, b, level) }
func Gen2LightMode(mode byte) []byte        { return Gen2Frame(0x6A, mode) }
func Gen2MicSensitivity(gain byte) []byte   { return Gen2Frame(0x6B, clamp(gain, 1, 16)) }
func Gen2AudioInput(in AudioInput) []byte   { return Gen2Frame(0x6C, byte(in)) }
func Gen2WhiteBrightness(white byte) []byte { return Gen2Frame(0x76, white, 0x00) }

// Gen2Status represents a decoded SC... multi-fragment notification from SP611E/SP617E/SP620E/SP621E.
type Gen2Status struct {
	Power       bool
	LightMode   byte
	Effect      byte
	ChipOrder   byte
	Brightness  byte
	Speed       byte
	Length      byte
	R, G, B     byte
	AudioInput  AudioInput
	Sensitivity byte
	WhiteCold   byte
	WhiteWarm   byte
}

// ReassembleSC reassembles one or more "SC" (0x53 0x43) notification chunks into the raw status payload.
func ReassembleSC(chunks [][]byte) ([]byte, error) {
	if len(chunks) == 0 {
		return nil, errors.New("banlanx: empty chunks")
	}
	var totalLen int
	var assembled []byte
	for idx, ch := range chunks {
		if len(ch) < 6 || ch[0] != 0x53 || ch[1] != 0x43 {
			return nil, fmt.Errorf("banlanx: invalid SC header in chunk %d", idx)
		}
		pktNum := int(ch[2])
		if pktNum != idx+1 {
			return nil, fmt.Errorf("banlanx: out-of-sequence packet %d (expected %d)", pktNum, idx+1)
		}
		msgLen := int(ch[3])
		chunkLen := int(ch[4])
		if idx == 0 {
			totalLen = msgLen
		} else if msgLen != totalLen {
			return nil, errors.New("banlanx: mismatched total message length")
		}
		if len(ch)-5 < chunkLen {
			return nil, fmt.Errorf("banlanx: truncated SC chunk %d", idx)
		}
		assembled = append(assembled, ch[5:5+chunkLen]...)
	}
	if len(assembled) != totalLen {
		return nil, fmt.Errorf("banlanx: incomplete SC payload %d != %d", len(assembled), totalLen)
	}
	return assembled, nil
}

func ParseGen2Status(payload []byte, hasWhite bool) (*Gen2Status, error) {
	if len(payload) < 12 {
		return nil, fmt.Errorf("banlanx: short gen2 status payload (%d bytes)", len(payload))
	}
	st := &Gen2Status{
		Power:       payload[0] == 0x01,
		LightMode:   payload[1],
		Effect:      payload[2],
		ChipOrder:   payload[3],
		Brightness:  payload[4],
		Speed:       payload[5],
		Length:      payload[6],
		R:           payload[7],
		G:           payload[8],
		B:           payload[9],
		AudioInput:  AudioInput(payload[10]),
		Sensitivity: payload[11],
	}
	if hasWhite && len(payload) >= 25 {
		st.WhiteCold = payload[len(payload)-2]
		st.WhiteWarm = payload[len(payload)-1]
	}
	return st, nil
}

// --- Gen 4 (0x53): SP630E..SP64AE / SP530E..SP54AE ---

const (
	Gen4ModeStaticColor  byte = 0x01
	Gen4ModeStaticWhite  byte = 0x02
	Gen4ModeDynamicColor byte = 0x03
	Gen4ModeDynamicWhite byte = 0x04
	Gen4ModeSoundColor   byte = 0x05
	Gen4ModeSoundWhite   byte = 0x06
	Gen4ModeCustomColor  byte = 0x07
)

func Gen4Frame(cmd byte, payload ...byte) []byte {
	out := make([]byte, 6+len(payload))
	out[0] = 0x53
	out[1] = cmd
	out[2] = 0x00 // unmasked key
	out[3] = 0x01
	out[4] = 0x00
	out[5] = byte(len(payload))
	copy(out[6:], payload)
	return out
}

func Gen4QueryState() []byte                     { return Gen4Frame(0x02, 0x01) }
func Gen4Power(on bool) []byte                   { return Gen4Frame(0x50, boolByte(on)) }
func Gen4Brightness(white bool, lvl byte) []byte { return Gen4Frame(0x51, boolByte(white), lvl) }
func Gen4StaticRGB(r, g, b, lvl byte) []byte     { return Gen4Frame(0x52, r, g, b, lvl) }
func Gen4ModeEffect(mode, fx byte) []byte        { return Gen4Frame(0x53, mode, fx) }
func Gen4Speed(speed byte) []byte                { return Gen4Frame(0x54, clamp(speed, 1, 10)) }
func Gen4Length(length byte) []byte              { return Gen4Frame(0x55, clamp(length, 1, 150)) }
func Gen4Direction(forward bool) []byte          { return Gen4Frame(0x56, boolByte(forward)) }
func Gen4EffectRGB(r, g, b byte) []byte          { return Gen4Frame(0x57, r, g, b) }
func Gen4Loop(enabled bool) []byte               { return Gen4Frame(0x58, boolByte(enabled)) }
func Gen4AudioInput(in AudioInput) []byte        { return Gen4Frame(0x59, byte(in)) }
func Gen4MicSensitivity(gain byte) []byte        { return Gen4Frame(0x5A, clamp(gain, 1, 16)) }
func Gen4Play(playing bool) []byte               { return Gen4Frame(0x5D, boolByte(playing)) }
func Gen4StaticCCT(cold, warm byte) []byte       { return Gen4Frame(0x61, cold, warm) }
func Gen4EffectCCT(cold, warm byte) []byte       { return Gen4Frame(0x60, cold, warm) }
func Gen4Coexistence(enabled bool) []byte        { return Gen4Frame(0x0A, boolByte(enabled)) }
func Gen4OnPowerState(state byte) []byte         { return Gen4Frame(0x0B, state) }
func Gen4LightType(lightType byte) []byte        { return Gen4Frame(0x6A, 0x01, lightType&0x7F) }
func Gen4ColorOrder(order byte) []byte           { return Gen4Frame(0x6B, order) }

// Gen4Status represents a decoded 0x53 0x02 status frame (unmasked, key == 0x00).
type Gen4Status struct {
	Firmware                  string
	LightType                 byte
	OnOffEffect               byte
	OnOffSpeed                byte
	OnOffPixels               uint16
	Coexistence               bool
	OnPowerState              byte
	Power                     bool
	Loop                      bool
	ChipOrder                 byte
	Mode                      byte
	Effect                    byte
	Playing                   bool
	ColorBrightness           byte
	WhiteBrightness           byte
	StaticR, StaticG, StaticB byte
	StaticCW, StaticWW        byte
	Speed                     byte
	Length                    byte
	Direction                 bool
	Sensitivity               byte
	AudioInput                AudioInput
	FxR, FxG, FxB             byte
	FxCW, FxWW                byte
}

// UnmaskGen4Frame returns an unmasked copy of a 0x53 frame when key (byte[2]) != 0x00.
// Each byte in the payload (from offset 6 onward) is XORed with key.
func UnmaskGen4Frame(frame []byte) ([]byte, error) {
	if len(frame) < 6 || frame[0] != 0x53 {
		return nil, errors.New("banlanx: invalid gen4 frame header")
	}
	expected := 6 + int(frame[5])
	if len(frame) < expected {
		return nil, fmt.Errorf("banlanx: truncated gen4 frame %d < %d", len(frame), expected)
	}
	out := make([]byte, expected)
	copy(out, frame[:expected])
	key := out[2]
	if key != 0x00 {
		for i := 6; i < expected; i++ {
			out[i] ^= key
		}
		out[2] = 0x00
	}
	return out, nil
}

// MaskGen4Frame applies XOR masking with key to a Gen4 frame payload (for tests/protocol roundtrips).
func MaskGen4Frame(frame []byte, key byte) ([]byte, error) {
	if len(frame) < 6 || frame[0] != 0x53 {
		return nil, errors.New("banlanx: invalid gen4 frame header")
	}
	out := append([]byte(nil), frame...)
	out[2] = key
	if key != 0x00 {
		for i := 6; i < len(out); i++ {
			out[i] ^= key
		}
	}
	return out, nil
}

func ParseGen4Status(frame []byte) (*Gen4Status, error) {
	if len(frame) < 53 {
		return nil, fmt.Errorf("banlanx: short gen4 status frame (%d bytes)", len(frame))
	}
	if frame[0] != 0x53 || frame[1] != 0x02 {
		return nil, errors.New("banlanx: invalid gen4 status header")
	}
	expected := 6 + int(frame[5])
	if len(frame) != expected {
		return nil, fmt.Errorf("banlanx: gen4 frame size mismatch %d != %d", len(frame), expected)
	}
	unmasked, err := UnmaskGen4Frame(frame)
	if err != nil {
		return nil, err
	}
	frame = unmasked
	return &Gen4Status{
		Firmware:        string(frame[11:18]),
		LightType:       frame[19],
		OnOffEffect:     frame[20],
		OnOffSpeed:      frame[21],
		OnOffPixels:     binary.BigEndian.Uint16(frame[22:24]),
		Coexistence:     frame[24] != 0,
		OnPowerState:    frame[25],
		Power:           frame[29] > 0,
		Loop:            frame[30] != 0,
		ChipOrder:       frame[31],
		Mode:            frame[32],
		Effect:          frame[33],
		Playing:         frame[34] != 0,
		ColorBrightness: frame[35],
		WhiteBrightness: frame[36],
		StaticR:         frame[37],
		StaticG:         frame[38],
		StaticB:         frame[39],
		StaticCW:        frame[40],
		StaticWW:        frame[41],
		Speed:           frame[42],
		Length:          frame[43],
		Direction:       frame[44] != 0,
		Sensitivity:     frame[45],
		AudioInput:      AudioInput(frame[46]),
		FxR:             frame[47],
		FxG:             frame[48],
		FxB:             frame[49],
		FxCW:            frame[50],
		FxWW:            frame[51],
	}, nil
}

// --- Gen 1 (0xAA), Gen 1b (0x88) and Gen 3 (PWM raw) builders ---

func Gen1Power(channel byte, on bool) []byte    { return []byte{0xAA, 0x22, 0x02, channel, boolByte(on)} }
func Gen1QueryState() []byte                    { return []byte{0xAA, 0x2F, 0x00} }
func Gen1Effect(channel, fx byte) []byte        { return []byte{0xAA, 0x23, 0x02, channel, fx} }
func Gen1Brightness(channel, level byte) []byte { return []byte{0xAA, 0x25, 0x02, channel, level} }
func Gen1Speed(channel, speed byte) []byte {
	return []byte{0xAA, 0x26, 0x02, channel, clamp(speed, 1, 10)}
}
func Gen1Length(channel, length byte) []byte {
	return []byte{0xAA, 0x27, 0x02, channel, clamp(length, 1, 150)}
}
func Gen1AudioInput(channel byte, in AudioInput) []byte {
	return []byte{0xAA, 0x28, 0x02, channel, byte(in)}
}
func Gen1RGB(channel, r, g, b byte) []byte { return []byte{0xAA, 0x29, 0x05, channel, r, g, b, 0xFF} }
func Gen1Direction(channel byte, fwd bool) []byte {
	return []byte{0xAA, 0x2A, 0x02, channel, boolByte(fwd)}
}
func Gen1MicSensitivity(channel, gain byte) []byte {
	return []byte{0xAA, 0x2B, 0x02, channel, clamp(gain, 1, 16)}
}
func Gen1Loop(enabled bool) []byte { return []byte{0xAA, 0x30, 0x01, boolByte(enabled)} }

func Gen1bPower(chMask byte, on bool) []byte    { return []byte{0x88, 0x82, 0x02, chMask, boolByte(on)} }
func Gen1bQueryState() []byte                   { return []byte{0x88, 0x8F, 0x00} }
func Gen1bEffect(chMask, fx byte) []byte        { return []byte{0x88, 0x83, 0x02, chMask, fx} }
func Gen1bBrightness(chMask, level byte) []byte { return []byte{0x88, 0x85, 0x02, chMask, level} }
func Gen1bSpeed(chMask, speed byte) []byte {
	return []byte{0x88, 0x86, 0x02, chMask, clamp(speed, 1, 10)}
}
func Gen1bLength(chMask byte, length uint16) []byte {
	if length < 1 {
		length = 1
	}
	if length > 240 {
		length = 240
	}
	return []byte{0x88, 0x87, 0x03, chMask, byte(length >> 8), byte(length & 0xFF)}
}
func Gen1bAudioInput(chMask byte, in AudioInput) []byte {
	return []byte{0x88, 0x88, 0x02, chMask, byte(in)}
}
func Gen1bRGB(chMask, r, g, b byte) []byte { return []byte{0x88, 0x89, 0x05, chMask, r, g, b, 0xFF} }
func Gen1bDirection(chMask byte, fwd bool) []byte {
	return []byte{0x88, 0x8A, 0x02, chMask, boolByte(fwd)}
}
func Gen1bMicSensitivity(chMask, gain byte) []byte {
	return []byte{0x88, 0x8B, 0x02, chMask, clamp(gain, 1, 16)}
}
func Gen1bLoop(enabled bool) []byte { return []byte{0x88, 0x90, 0x01, boolByte(enabled)} }

func Gen3Power(on bool) []byte              { return []byte{0x0F, 0x01, boolByte(on)} }
func Gen3QueryState() []byte                { return []byte{0x1D, 0x00} }
func Gen3Brightness(level byte) []byte      { return []byte{0x12, 0x01, level} }
func Gen3RGB(r, g, b, level byte) []byte    { return []byte{0x13, 0x04, r, g, b, level} }
func Gen3Speed(speed byte) []byte           { return []byte{0x14, 0x01, clamp(speed, 1, 10)} }
func Gen3Effect(fx byte) []byte             { return []byte{0x15, 0x01, fx} }
func Gen3LightMode(mode byte) []byte        { return []byte{0x16, 0x01, mode} }
func Gen3MicSensitivity(gain byte) []byte   { return []byte{0x17, 0x01, clamp(gain, 1, 16)} }
func Gen3AudioInput(in AudioInput) []byte   { return []byte{0x19, 0x01, byte(in)} }
func Gen3WhiteBrightness(white byte) []byte { return []byte{0x21, 0x02, white, 0xFF} }

func boolByte(v bool) byte {
	if v {
		return 0x01
	}
	return 0x00
}

func clamp(v, lo, hi byte) byte {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
