// Package transport defines abstract BLE and network interfaces, the per-device
// coalescing command queue, diagnostic frame ring buffer, and BLE scan classifier.
package transport

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/mtrskeen/garland/internal/model"
	"github.com/mtrskeen/garland/internal/protocol/banlanx"
	"github.com/mtrskeen/garland/internal/protocol/starlight"
	"github.com/mtrskeen/garland/internal/protocol/zengge"
)

// BLEScanEvent represents a raw advertisement packet delivered by the platform scanner.
type BLEScanEvent struct {
	MAC        string
	Name       string
	RSSI       int
	ScanRecord []byte
}

// GattSession describes an active BLE connection's negotiated MTU and discovered tree.
type GattSession struct {
	MAC      string
	MTU      int
	Services []model.GattService
}

// BLEAdapter is the platform-independent BLE GATT transport implemented by the
// Android JNI bridge on device and by VirtualBLEAdapter in unit/contract tests.
type BLEAdapter interface {
	AdapterState() string // "on" | "off" | "permissions_missing"
	StartScan(ctx context.Context, onResult func(BLEScanEvent)) error
	StopScan() error
	Connect(ctx context.Context, mac string, requestMTU int) (*GattSession, error)
	Disconnect(mac string) error
	Write(ctx context.Context, mac, serviceUUID, charUUID string, data []byte, withResponse bool) error
	Subscribe(ctx context.Context, mac, serviceUUID, charUUID string, cb func(charUUID string, data []byte)) error
	InspectGatt(ctx context.Context, mac string) (*model.GattTree, error)
}

// HasService reports whether a GATT service UUID (short 4-hex or full 128-bit) exists in tree.
func HasService(services []model.GattService, uuid string) bool {
	want := strings.ToLower(uuid)
	for _, sv := range services {
		got := strings.ToLower(sv.UUID)
		if got == want || strings.Contains(got, want) {
			return true
		}
	}
	return false
}

// HasChar reports whether a GATT characteristic UUID exists under a service.
func HasChar(services []model.GattService, svcUUID, charUUID string) bool {
	wantSvc := strings.ToLower(svcUUID)
	wantChr := strings.ToLower(charUUID)
	for _, sv := range services {
		gotSvc := strings.ToLower(sv.UUID)
		if wantSvc != "" && gotSvc != wantSvc && !strings.Contains(gotSvc, wantSvc) {
			continue
		}
		for _, ch := range sv.Chars {
			gotChr := strings.ToLower(ch.UUID)
			if gotChr == wantChr || strings.Contains(gotChr, wantChr) {
				return true
			}
		}
	}
	return false
}

// FormatHex formats bytes as uppercase space-separated hex ("AA BB CC").
func FormatHex(data []byte) string {
	if len(data) == 0 {
		return ""
	}
	h := strings.ToUpper(hex.EncodeToString(data))
	var b strings.Builder
	b.Grow(len(h) + len(data) - 1)
	for i := 0; i < len(h); i += 2 {
		if i > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(h[i : i+2])
	}
	return b.String()
}

// ParseADFields extracts local name, AD 0x16 service data and AD 0xFF manufacturer data.
func ParseADFields(scanRecord []byte) (name string, serviceData []byte, mfrData []byte) {
	for i := 0; i < len(scanRecord); {
		l := int(scanRecord[i])
		if l == 0 || i+1+l > len(scanRecord) {
			break
		}
		adType := scanRecord[i+1]
		val := scanRecord[i+2 : i+1+l]
		switch adType {
		case 0x09, 0x08:
			if name == "" {
				name = string(val)
			}
		case 0x16:
			serviceData = append([]byte(nil), val...)
		case 0xFF:
			mfrData = append([]byte(nil), val...)
		}
		i += l + 1
	}
	return name, serviceData, mfrData
}

// ClassifyBLEScan identifies Zengge, BanlanX, Star Lighting or unknown devices
// from raw BLE advertisement fields and builds diagnostic metadata.
func ClassifyBLEScan(ev BLEScanEvent) model.DiscoveredDevice {
	adName, svcData, mfrData := ParseADFields(ev.ScanRecord)
	name := strings.TrimSpace(ev.Name)
	if name == "" {
		name = strings.TrimSpace(adName)
	}

	companyIDStr := "—"
	var companyID uint16
	var mfrPayload []byte
	if len(mfrData) >= 2 {
		companyID = binary.LittleEndian.Uint16(mfrData[0:2])
		companyIDStr = fmt.Sprintf("0x%04X", companyID)
		mfrPayload = mfrData[2:]
	}
	svcDataStr := "—"
	if len(svcData) >= 2 {
		svcID := binary.LittleEndian.Uint16(svcData[0:2])
		svcDataStr = fmt.Sprintf("%04X: %s", svcID, FormatHex(svcData[2:]))
	}

	diag := &model.AdvInfoDiag{
		MAC:              strings.ToUpper(ev.MAC),
		Name:             name,
		RSSI:             ev.RSSI,
		CompanyID:        companyIDStr,
		ServiceData:      svcDataStr,
		ManufacturerData: FormatHex(mfrData),
		ScanRecordHex:    FormatHex(ev.ScanRecord),
	}
	if diag.ManufacturerData == "" {
		diag.ManufacturerData = "—"
	}

	out := model.DiscoveredDevice{
		Address:   strings.ToUpper(ev.MAC),
		Name:      name,
		Family:    model.FamilyUnknown,
		Transport: model.TransportBLE,
		RSSI:      ev.RSSI,
		AdvDiag:   diag,
	}

	// 1. Zengge modern ZGHB / LEDnetWF / IOTBT
	if adv, err := zengge.ParseAdv(ev.ScanRecord); err == nil {
		out.Family = model.FamilyZengge
		out.Compatible = true
		out.BLEVersion = adv.BLEVersion
		out.ProductID = adv.ProductID
		out.SubProtocol, out.Model = classifyZenggeProduct(adv)
		diag.CompanyID = fmt.Sprintf("0x%04X", adv.Manufacturer)
		diag.Classifier = fmt.Sprintf("Имя %s + производитель 0x%04X (BLE v%d, productId 0x%04X) → Zengge (%s)",
			adv.LocalName, adv.Manufacturer, adv.BLEVersion, adv.ProductID, out.Model)
		return out
	}

	// 2. BanlanX (Company ID 0x5053 or legacy 5053)
	if len(mfrData) >= 3 {
		if gen, mod := banlanx.DetectGeneration(companyID, mfrPayload); gen != banlanx.GenUnknown {
			out.Family = model.FamilyBanlanX
			out.Compatible = true
			out.Model = mod
			out.SubProtocol = banlanxSubProtocol(gen)
			diag.Classifier = fmt.Sprintf("Company ID 0x%04X + префикс %s → BanlanX %s (%s)",
				companyID, FormatHex(mfrPayload[:min(2, len(mfrPayload))]), mod, out.SubProtocol)
			return out
		}
		// Some Android stacks report big-endian 0x5053 in mfrData[0:2]
		beID := binary.BigEndian.Uint16(mfrData[0:2])
		if gen, mod := banlanx.DetectGeneration(beID, mfrPayload); gen != banlanx.GenUnknown {
			out.Family = model.FamilyBanlanX
			out.Compatible = true
			out.Model = mod
			out.SubProtocol = banlanxSubProtocol(gen)
			diag.CompanyID = fmt.Sprintf("0x%04X", beID)
			diag.Classifier = fmt.Sprintf("Company ID 0x%04X + префикс %s → BanlanX %s (%s)",
				beID, FormatHex(mfrPayload[:min(2, len(mfrPayload))]), mod, out.SubProtocol)
			return out
		}
	}

	// 3. Star Lighting (LenzeTech ST17Hxx): non-empty name + 0x15 0x35 signature
	if starlight.MatchScanRecord(name, ev.ScanRecord) || (name != "" && len(mfrData) >= 2 && mfrData[0] == starlight.AdvSignatureByte && mfrData[1] == starlight.AdvSignatureNext) {
		out.Family = model.FamilyStarlight
		out.Compatible = true
		out.Model = "ST17H66"
		out.SubProtocol = "starlight_v1"
		diag.Classifier = "Непустое имя + сигнатура 0x15 0x35 в ScanRecord → Star Lighting (LenzeTech ST17Hxx)"
		return out
	}

	// 4. Legacy Zengge (MagicBlue / Triones) by known prefix
	upperName := strings.ToUpper(name)
	for _, pfx := range []string{"LEDBLE-", "TRIONES-", "QHM-", "LEDBLUE-"} {
		if strings.HasPrefix(upperName, pfx) {
			out.Family = model.FamilyZengge
			out.Compatible = true
			out.Model = "MagicBlue · Legacy"
			out.SubProtocol = "zengge_legacy"
			diag.Classifier = fmt.Sprintf("Префикс имени %s → Zengge Legacy (0xFFE5/0xFFE0)", pfx)
			return out
		}
	}

	diag.Classifier = fmt.Sprintf("Совпадений не найдено: Company ID %s, имя %q", companyIDStr, name)
	return out
}

func classifyZenggeProduct(adv *zengge.AdvInfo) (subProtocol, modelName string) {
	upper := strings.ToUpper(adv.LocalName)
	lo := byte(adv.ProductID & 0xFF)
	switch {
	case strings.HasPrefix(upper, "IOTBT") || strings.HasPrefix(upper, "IOTWF") || lo == 0x00:
		return "zengge_iotbt", "LEDnetWF · IOTBT"
	case (lo >= 0xA1 && lo <= 0xA9) || lo == 0x56 || lo == 0x80:
		return "zengge_symphony", "LEDnetWF · Symphony"
	case adv.BLEVersion >= 5:
		return "zengge_unified", "LEDnetWF · Unified"
	default:
		return "zengge_classic", "LEDnetWF · Classic"
	}
}

func banlanxSubProtocol(gen banlanx.Generation) string {
	switch gen {
	case banlanx.Gen1AA:
		return "banlanx_gen1"
	case banlanx.Gen1b88:
		return "banlanx_gen1b"
	case banlanx.Gen2A0:
		return "banlanx_gen2"
	case banlanx.Gen3PWM:
		return "banlanx_gen3"
	case banlanx.Gen4S53:
		return "banlanx_gen4"
	default:
		return "banlanx_gen2"
	}
}
