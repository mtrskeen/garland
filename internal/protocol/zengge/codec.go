// Package zengge implements the byte-level BLE GATT codec for Zengge controllers
// (BLEv2 / LEDnetWF / IOTBT / MagicHome2, official APK com.zengge.blev2 v1.5.7
// and com.zengge.wifi v1.9.9).
package zengge

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

const (
	ServiceUUID       = "0000ffff-0000-1000-8000-00805f9b34fb"
	WriteCharUUID     = "0000ff01-0000-1000-8000-00805f9b34fb"
	NotifyCharUUID    = "0000ff02-0000-1000-8000-00805f9b34fb"
	LegacyWriteSvc    = "0000ffe5-0000-1000-8000-00805f9b34fb"
	LegacyWriteChar   = "0000ffe9-0000-1000-8000-00805f9b34fb"
	LegacyNotifySvc   = "0000ffe0-0000-1000-8000-00805f9b34fb"
	LegacyNotifyChar  = "0000ffe4-0000-1000-8000-00805f9b34fb"
	CmdWithResponse   = 0x0A
	CmdNoResponse     = 0x0B
	MicSourceApp      = 0x26
	MicSourceDeviceHW = 0x27
)

// Checksum calculates the Zengge modulo-256 sum over data.
func Checksum(data []byte) byte {
	var sum uint32
	for _, b := range data {
		sum += uint32(b)
	}
	return byte(sum & 0xFF)
}

func appendChecksum(data []byte) []byte {
	out := make([]byte, len(data)+1)
	copy(out, data)
	out[len(data)] = Checksum(data)
	return out
}

// IsZenggeManufacturer checks ZGHBDevice/LEDNetWFDevice manufacturer ID ranges.
func IsZenggeManufacturer(id uint16) bool {
	if id >= 23120 && id <= 23133 { // 0x5A50..0x5A5D
		return true
	}
	if id >= 23072 && id <= 23087 { // 0x5A20..0x5A2F
		return true
	}
	if id >= 23136 && id <= 23183 { // 0x5A60..0x5A8F
		return true
	}
	return false
}

// AdvInfo holds parsed fields from a Zengge BLE ScanRecord (ZGHBDevice.newDevice).
type AdvInfo struct {
	LocalName    string
	Sta          byte
	Manufacturer uint16
	BLEVersion   byte
	MAC          [6]byte
	ProductID    uint16
	FirmwareVer  uint16
	LEDVersion   byte
	CheckKeyFlag byte
	FirmwareFlag byte
	LiveState    []byte
}

// ParseAdv parses a raw BLE ScanRecord per ZGHBDevice.newDevice().
func ParseAdv(scanRecord []byte) (*AdvInfo, error) {
	if len(scanRecord) < 32 {
		return nil, errors.New("zengge: scan record too short")
	}
	var name string
	var ad16, adFF []byte
	for i := 0; i < len(scanRecord); {
		l := int(scanRecord[i])
		if l == 0 {
			break
		}
		if i+1+l > len(scanRecord) {
			return nil, errors.New("zengge: truncated AD element")
		}
		adType := scanRecord[i+1]
		val := scanRecord[i+2 : i+1+l]
		switch adType {
		case 0x09:
			name = string(val)
		case 0x16:
			ad16 = val
		case 0xFF:
			adFF = val
		}
		i += l + 1
	}
	if name == "" {
		return nil, errors.New("zengge: missing AD 0x09 local name")
	}

	var base []byte
	if len(ad16) > 0 && len(adFF) > 0 {
		if len(ad16) != 16 && len(ad16) != 29 {
			return nil, fmt.Errorf("zengge: unexpected AD 0x16 length %d", len(ad16))
		}
		base = ad16
	} else if len(adFF) == 29 {
		base = adFF
	} else {
		return nil, errors.New("zengge: missing matching AD 0x16/0xFF payload")
	}

	mfr := binary.BigEndian.Uint16(base[1:3])
	if !IsZenggeManufacturer(mfr) {
		return nil, fmt.Errorf("zengge: unknown manufacturer 0x%04X", mfr)
	}

	info := &AdvInfo{
		LocalName:    name,
		Sta:          base[0],
		Manufacturer: mfr,
		BLEVersion:   base[3],
		ProductID:    binary.BigEndian.Uint16(base[10:12]),
		FirmwareVer:  uint16(base[12]),
		LEDVersion:   base[13],
	}
	copy(info.MAC[:], base[4:10])
	if info.BLEVersion >= 6 && len(base) >= 15 {
		info.FirmwareVer = (uint16(base[14]>>2) << 8) | uint16(base[12])
	}
	if info.BLEVersion >= 5 && len(base) >= 16 {
		info.CheckKeyFlag = base[14] & 0x03
		if len(ad16) > 0 {
			info.FirmwareFlag = base[15]
			if info.BLEVersion >= 7 && len(adFF) >= 27 {
				info.LiveState = append([]byte(nil), adFF[3:27]...)
			} else if len(adFF) > 3 {
				info.LiveState = append([]byte(nil), adFF[3:]...)
			}
		} else {
			info.FirmwareFlag = base[15] & 0x1F
			if len(base) >= 27 {
				info.LiveState = append([]byte(nil), base[16:27]...)
			}
		}
	}
	return info, nil
}

// --- LowerTransportLayerEncoder / Decoder (0xFFFF / 0xFF01 / 0xFF02) ---

// SegmentV0 encodes a payload into one or more v0 transport packets (bleVersion < 8).
func SegmentV0(seq, cmdID byte, payload []byte, maxSegment int) ([][]byte, error) {
	if maxSegment <= 8 || maxSegment > 255 {
		return nil, fmt.Errorf("zengge: invalid v0 maxSegment %d", maxSegment)
	}
	total := len(payload)
	firstCap := maxSegment - 8
	if total <= firstCap {
		pkt := make([]byte, 8+total)
		pkt[0] = 0x00 // unsegmented, v0
		pkt[1] = seq
		pkt[2] = 0x80 // final segment flag
		pkt[3] = 0x00
		binary.BigEndian.PutUint16(pkt[4:6], uint16(total))
		pkt[6] = byte((total + 1) & 0xFF)
		pkt[7] = cmdID
		copy(pkt[8:], payload)
		return [][]byte{pkt}, nil
	}

	var pkts [][]byte
	first := make([]byte, maxSegment)
	first[0] = 0x40 // segmented, v0
	first[1] = seq
	first[2] = 0x00
	first[3] = 0x00
	binary.BigEndian.PutUint16(first[4:6], uint16(total))
	first[6] = byte((firstCap + 1) & 0xFF)
	first[7] = cmdID
	copy(first[8:], payload[:firstCap])
	pkts = append(pkts, first)

	step := maxSegment - 5
	for segIdx, off := uint16(1), firstCap; off < total; segIdx, off = segIdx+1, off+step {
		end := off + step
		if end > total {
			end = total
		}
		chunk := payload[off:end]
		frag := segIdx
		if end == total {
			frag |= 0x8000
		}
		pkt := make([]byte, 5+len(chunk))
		pkt[0] = 0x40
		pkt[1] = seq
		binary.BigEndian.PutUint16(pkt[2:4], frag)
		pkt[4] = byte(len(chunk))
		copy(pkt[5:], chunk)
		pkts = append(pkts, pkt)
	}
	return pkts, nil
}

// SegmentV1 encodes a payload into one or more v1 transport packets (bleVersion >= 8).
func SegmentV1(seq, cmdID byte, payload []byte, maxSegment int) ([][]byte, error) {
	if maxSegment <= 9 || maxSegment > 512 {
		return nil, fmt.Errorf("zengge: invalid v1 maxSegment %d", maxSegment)
	}
	total := len(payload)
	firstCap := maxSegment - 9
	if total <= firstCap {
		pkt := make([]byte, 9+total)
		pkt[0] = 0x01 // unsegmented, v1
		pkt[1] = seq
		pkt[2] = 0x80
		pkt[3] = 0x00
		binary.BigEndian.PutUint16(pkt[4:6], uint16(total))
		binary.BigEndian.PutUint16(pkt[6:8], uint16(total+1))
		pkt[8] = cmdID
		copy(pkt[9:], payload)
		return [][]byte{pkt}, nil
	}

	var pkts [][]byte
	first := make([]byte, maxSegment)
	first[0] = 0x41 // segmented, v1
	first[1] = seq
	first[2] = 0x00
	first[3] = 0x00
	binary.BigEndian.PutUint16(first[4:6], uint16(total))
	binary.BigEndian.PutUint16(first[6:8], uint16(firstCap+1))
	first[8] = cmdID
	copy(first[9:], payload[:firstCap])
	pkts = append(pkts, first)

	step := maxSegment - 6
	for segIdx, off := uint16(1), firstCap; off < total; segIdx, off = segIdx+1, off+step {
		end := off + step
		if end > total {
			end = total
		}
		chunk := payload[off:end]
		frag := segIdx
		if end == total {
			frag |= 0x8000
		}
		pkt := make([]byte, 6+len(chunk))
		pkt[0] = 0x41
		pkt[1] = seq
		binary.BigEndian.PutUint16(pkt[2:4], frag)
		binary.BigEndian.PutUint16(pkt[4:6], uint16(len(chunk)))
		copy(pkt[6:], chunk)
		pkts = append(pkts, pkt)
	}
	return pkts, nil
}

// ReassembleV0 decodes a sequence of v0 transport packets back into (seq, cmdID, payload).
func ReassembleV0(packets [][]byte) (byte, byte, []byte, error) {
	if len(packets) == 0 {
		return 0, 0, nil, errors.New("zengge: no packets")
	}
	p0 := packets[0]
	if len(p0) < 8 {
		return 0, 0, nil, errors.New("zengge: short initial packet")
	}
	seq := p0[1]
	cmdID := p0[7]
	totalLen := int(binary.BigEndian.Uint16(p0[4:6]))
	if (p0[0] & 0x40) == 0 {
		if binary.BigEndian.Uint16(p0[2:4]) != 0x8000 {
			return 0, 0, nil, errors.New("zengge: invalid unsegmented frag ctrl")
		}
		if len(p0) < 8+totalLen {
			return 0, 0, nil, errors.New("zengge: truncated unsegmented payload")
		}
		return seq, cmdID, append([]byte(nil), p0[8:8+totalLen]...), nil
	}
	if binary.BigEndian.Uint16(p0[2:4]) != 0x0000 {
		return 0, 0, nil, errors.New("zengge: first segment must have frag=0x0000")
	}
	firstLen := int(p0[6]) - 1
	if firstLen < 0 || len(p0) < 8+firstLen {
		return 0, 0, nil, errors.New("zengge: invalid first segment length")
	}
	buf := make([]byte, 0, totalLen)
	buf = append(buf, p0[8:8+firstLen]...)
	finished := false
	for i := 1; i < len(packets); i++ {
		p := packets[i]
		if len(p) < 5 || p[1] != seq {
			return 0, 0, nil, fmt.Errorf("zengge: invalid continuation packet %d", i)
		}
		frag := binary.BigEndian.Uint16(p[2:4])
		if int(frag&0x7FFF) != i {
			return 0, 0, nil, fmt.Errorf("zengge: out-of-order segment %d", frag&0x7FFF)
		}
		clen := int(p[4])
		if len(p) < 5+clen {
			return 0, 0, nil, fmt.Errorf("zengge: truncated continuation packet %d", i)
		}
		buf = append(buf, p[5:5+clen]...)
		if (frag & 0x8000) != 0 {
			finished = true
			break
		}
	}
	if !finished || len(buf) != totalLen {
		return 0, 0, nil, fmt.Errorf("zengge: incomplete assembly (%d/%d, finished=%v)", len(buf), totalLen, finished)
	}
	return seq, cmdID, buf, nil
}

// --- Command Payload Builders (raw payloads, before transport wrapping) ---

func PowerClassic(on bool) []byte {
	st := byte(0x24)
	if on {
		st = 0x23
	}
	return appendChecksum([]byte{0x71, st, 0x0F})
}

func PowerUnified(on bool, delay10ms uint32) []byte {
	st := byte(0x24)
	if on {
		st = 0x23
	}
	if delay10ms > 0xFFFFFF {
		delay10ms = 0xFFFFFF
	}
	return appendChecksum([]byte{
		0x3B, st, 0x00, 0x00, 0x00, 0x00, 0x00,
		byte(delay10ms >> 16), byte(delay10ms >> 8), byte(delay10ms),
		0x00, 0x00,
	})
}

func RGB(r, g, b byte) []byte {
	return appendChecksum([]byte{0x31, r, g, b, 0x00, 0x00, 0xF0, 0x0F})
}

func RGBW(r, g, b, w byte) []byte {
	return appendChecksum([]byte{0x31, r, g, b, w, 0x00, 0x0F})
}

func CCT(ww, cw byte) []byte {
	return appendChecksum([]byte{0x31, 0x00, 0x00, 0x00, ww, cw, 0x0F, 0x0F})
}

func HSVUnified(hueDeg uint16, satPct, valPct byte, delay10ms uint32) []byte {
	if hueDeg > 360 {
		hueDeg = 360
	}
	if satPct > 100 {
		satPct = 100
	}
	if valPct > 100 {
		valPct = 100
	}
	hs := (hueDeg << 7) | uint16(satPct)
	return appendChecksum([]byte{
		0x3B, 0xA1,
		byte(hs >> 8), byte(hs & 0xFF),
		valPct, 0x00, 0x00,
		byte(delay10ms >> 16), byte(delay10ms >> 8), byte(delay10ms),
		0x00, 0x00,
	})
}

func BrightnessUnified(valPct byte, delay10ms uint32) []byte {
	if valPct > 100 {
		valPct = 100
	}
	return appendChecksum([]byte{
		0x3B, 0x01, 0x00, 0x00, valPct, 0x00, valPct,
		byte(delay10ms >> 16), byte(delay10ms >> 8), byte(delay10ms),
		0x00, 0x00,
	})
}

func CCTUnified(tempPct, brightPct byte, delay10ms uint32) []byte {
	if tempPct > 100 {
		tempPct = 100
	}
	if brightPct > 100 {
		brightPct = 100
	}
	return appendChecksum([]byte{
		0x3B, 0xB1, 0x00, 0x00, 0x00, tempPct, brightPct,
		byte(delay10ms >> 16), byte(delay10ms >> 8), byte(delay10ms),
		0x00, 0x00,
	})
}

func QueryState() []byte   { return appendChecksum([]byte{0x81, 0x8A, 0x8B}) }
func QueryStateV2() []byte { return []byte{0xEA, 0x81, 0x8A, 0x8B} }

// SimpleEffect builds a 0x61 classic mode command (IDs 37..56, inverted speed 1..31).
func SimpleEffect(effectID byte, speedPct byte) []byte {
	if speedPct > 100 {
		speedPct = 100
	}
	invSpeed := byte(31 - int(math.Round(float64(speedPct)*30.0/100.0)))
	if invSpeed < 1 {
		invSpeed = 1
	}
	return appendChecksum([]byte{0x61, effectID, invSpeed, 0x0F})
}

// SymphonyScene builds a 0x38 named scene command (IDs 1..44).
func SymphonyScene(sceneID, speedPct, brightPct byte) []byte {
	return appendChecksum([]byte{0x38, sceneID, speedPct, brightPct})
}

// HardwareMicSimple builds the 5-byte 0x73 controller microphone command (0x08/0x48).
func HardwareMicSimple(enable bool, sensitivity byte) []byte {
	var en byte
	if enable {
		en = 0x01
	}
	if sensitivity < 1 {
		sensitivity = 1
	}
	if sensitivity > 100 {
		sensitivity = 100
	}
	return appendChecksum([]byte{0x73, en, sensitivity, 0x0F})
}

// HardwareMicSymphony builds the 13-byte 0x73 Symphony hardware microphone command
// using MicSourceDeviceHW (0x27) explicitly separated from phone mic (0x26).
func HardwareMicSymphony(enable bool, effectID byte, fgR, fgG, fgB, bgR, bgG, bgB, sensitivity, brightness byte) []byte {
	var en byte
	if enable {
		en = 0x01
	}
	return appendChecksum([]byte{
		0x73, en, MicSourceDeviceHW, effectID,
		fgR, fgG, fgB, bgR, bgG, bgB,
		sensitivity, brightness,
	})
}

// IOTBTScene builds the 0xE0 0x02 scene command (no internal checksum).
func IOTBTScene(effectID, speedPct, brightPct byte) []byte {
	return []byte{0xE0, 0x02, 0x00, effectID, speedPct, brightPct}
}

// IOTBTMicE010 builds the 12-byte 0xE0 0x10 controller mic command (no internal checksum).
func IOTBTMicE010(enable bool, mode, sensitivity byte) []byte {
	var en byte
	if enable {
		en = 0x01
	}
	return []byte{0xE0, 0x10, en, mode, sensitivity, 0, 0, 0, 0, 0, 0, 0}
}

// ReassembleV1 decodes a sequence of v1 transport packets (bleVersion >= 8).
func ReassembleV1(packets [][]byte) (byte, byte, []byte, error) {
	if len(packets) == 0 {
		return 0, 0, nil, errors.New("zengge: no v1 packets")
	}
	p0 := packets[0]
	if len(p0) < 9 {
		return 0, 0, nil, errors.New("zengge: short initial v1 packet")
	}
	seq := p0[1]
	cmdID := p0[8]
	totalLen := int(binary.BigEndian.Uint16(p0[4:6]))
	if (p0[0] & 0x40) == 0 {
		if binary.BigEndian.Uint16(p0[2:4]) != 0x8000 {
			return 0, 0, nil, errors.New("zengge: invalid unsegmented v1 frag ctrl")
		}
		if len(p0) < 9+totalLen {
			return 0, 0, nil, errors.New("zengge: truncated unsegmented v1 payload")
		}
		return seq, cmdID, append([]byte(nil), p0[9:9+totalLen]...), nil
	}
	firstLen := int(binary.BigEndian.Uint16(p0[6:8])) - 1
	if firstLen < 0 || len(p0) < 9+firstLen {
		return 0, 0, nil, errors.New("zengge: invalid first v1 segment length")
	}
	buf := make([]byte, 0, totalLen)
	buf = append(buf, p0[9:9+firstLen]...)
	finished := false
	for i := 1; i < len(packets); i++ {
		p := packets[i]
		if len(p) < 6 || p[1] != seq {
			return 0, 0, nil, fmt.Errorf("zengge: invalid v1 continuation packet %d", i)
		}
		frag := binary.BigEndian.Uint16(p[2:4])
		if int(frag&0x7FFF) != i {
			return 0, 0, nil, fmt.Errorf("zengge: out-of-order v1 segment %d", frag&0x7FFF)
		}
		clen := int(binary.BigEndian.Uint16(p[4:6]))
		if len(p) < 6+clen {
			return 0, 0, nil, fmt.Errorf("zengge: truncated v1 continuation packet %d", i)
		}
		buf = append(buf, p[6:6+clen]...)
		if (frag & 0x8000) != 0 {
			finished = true
			break
		}
	}
	if !finished || len(buf) != totalLen {
		return 0, 0, nil, fmt.Errorf("zengge: incomplete v1 assembly (%d/%d, finished=%v)", len(buf), totalLen, finished)
	}
	return seq, cmdID, buf, nil
}

// SymphonyDirection builds the 13-byte 0x41 Symphony effect/direction command.
func SymphonyDirection(mode, fgR, fgG, fgB, bgR, bgG, bgB, speedPct byte, forward bool) []byte {
	var dir byte = 0x01
	if forward {
		dir = 0x00
	}
	return appendChecksum([]byte{0x41, mode, fgR, fgG, fgB, bgR, bgG, bgB, speedPct, dir, 0x00, 0xF0})
}

// SymphonyPixelCount builds the 0x62 strip length/configuration command.
func SymphonyPixelCount(count uint16, icType, colorOrderCode byte) []byte {
	if count < 1 {
		count = 1
	}
	if count > 2048 {
		count = 2048
	}
	return appendChecksum([]byte{0x62, byte(count >> 8), byte(count & 0xFF), icType, colorOrderCode, 0xF0})
}

// IOTBTMicE105 builds the 54-byte 0xE1 0x05 IOTBT/BLEv2 hardware microphone command.
func IOTBTMicE105(brightness, modeID, dir, sensitivity byte, h, s, v byte) []byte {
	buf := make([]byte, 54)
	buf[0] = 0xE1
	buf[1] = 0x05
	buf[2] = 0x01
	buf[3] = brightness
	buf[4] = modeID
	buf[6] = dir
	buf[7] = sensitivity
	buf[25] = 0xA1
	buf[29] = 0x06
	for i := 0; i < 6; i++ {
		off := 30 + i*4
		buf[off] = 0xA1
		buf[off+1] = h
		buf[off+2] = s
		buf[off+3] = v
	}
	return buf
}

// IOTBTMicEC04 returns the 2-byte activation command for EC-series hardware mic.
func IOTBTMicEC04() []byte { return []byte{0xEC, 0x04} }

// IOTBTMicEC03 builds the 0xEC 0x03 hardware mic mode command.
func IOTBTMicEC03(brightness, mode, sensitivity byte, h, s, v byte) []byte {
	return []byte{0xEC, 0x03, 0x00, brightness, mode, 0x00, sensitivity, 0x01, h, s, v, 0x00, 0x00}
}

// Legacy BLE (0xFFE5/0xFFE9) raw commands (no 0xFFFF transport wrapper).
func LegacyPower(on bool) []byte {
	if on {
		return []byte{0xCC, 0x23, 0x33}
	}
	return []byte{0xCC, 0x24, 0x33}
}
func LegacyRGB(r, g, b byte) []byte        { return []byte{0x56, r, g, b, 0x00, 0xF0, 0xAA} }
func LegacyWhite(w byte) []byte            { return []byte{0x56, 0x00, 0x00, 0x00, w, 0x0F, 0xAA} }
func LegacyEffect(mode, speed byte) []byte { return []byte{0xBB, mode, speed, 0x44} }
func LegacyQueryState() []byte             { return []byte{0xEF, 0x01, 0x77} }

// State81 represents a parsed 14-byte 0x81 Notify state response.
type State81 struct {
	ProductIDLo byte
	Power       bool
	ModeType    byte
	SubMode     byte
	Value1      byte
	R, G, B     byte
	WW          byte
	LEDVersion  byte
	CW          byte
	Flag        byte
}

func ParseState81(data []byte) (*State81, error) {
	if len(data) < 14 || data[0] != 0x81 {
		return nil, errors.New("zengge: invalid 0x81 state header or length")
	}
	if Checksum(data[:13]) != data[13] {
		return nil, fmt.Errorf("zengge: bad 0x81 checksum got 0x%02X want 0x%02X", data[13], Checksum(data[:13]))
	}
	return &State81{
		ProductIDLo: data[1],
		Power:       data[2] == 0x23,
		ModeType:    data[3],
		SubMode:     data[4],
		Value1:      data[5],
		R:           data[6],
		G:           data[7],
		B:           data[8],
		WW:          data[9],
		LEDVersion:  data[10],
		CW:          data[11],
		Flag:        data[12],
	}, nil
}
