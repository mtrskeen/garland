// Package zengge implements the BLE GATT driver for Zengge controllers
// (LEDnetWF / BLEv2 / IOTBT / MagicHome2 / Legacy MagicBlue).
package zengge

import (
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"sync"
	"time"

	"github.com/mtrskeen/garland/internal/colororder"
	"github.com/mtrskeen/garland/internal/driver"
	"github.com/mtrskeen/garland/internal/model"
	proto "github.com/mtrskeen/garland/internal/protocol/zengge"
	"github.com/mtrskeen/garland/internal/transport"
)

type Driver struct {
	mu       *sync.Mutex
	dev      *model.Device
	bleVer   byte
	prodID   uint16
	advDiag  *model.AdvInfoDiag
	ble      transport.BLEAdapter
	frames   *transport.FrameLog
	hooks    driver.Hooks
	seq      byte
	mtu      int
	legacy   bool
	writeSvc string
	writeChr string
	notSvc   string
	notChr   string

	// Reassembly buffer for segmented 0xFF02 notifications.
	rxPackets [][]byte
	rxSeq     byte
	rxActive  bool
}

func New(dev *model.Device, bleVer byte, prodID uint16, advDiag *model.AdvInfoDiag, ble transport.BLEAdapter, frames *transport.FrameLog, hooks driver.Hooks) *Driver {
	mu := hooks.Lock
	if mu == nil {
		mu = &sync.Mutex{}
	}
	return &Driver{
		mu:       mu,
		dev:      dev,
		bleVer:   bleVer,
		prodID:   prodID,
		advDiag:  advDiag,
		ble:      ble,
		frames:   frames,
		hooks:    hooks,
		mtu:      186,
		legacy:   dev.SubProtocol == "zengge_legacy",
		writeSvc: proto.ServiceUUID,
		writeChr: proto.WriteCharUUID,
		notSvc:   proto.ServiceUUID,
		notChr:   proto.NotifyCharUUID,
	}
}

func (d *Driver) Connect(ctx context.Context) error {
	sess, err := d.ble.Connect(ctx, d.dev.ID, 186)
	if err != nil {
		return model.AsBridgeError(err, model.ErrGATTDiscoveryFailed)
	}

	d.mu.Lock()
	if sess.MTU > 23 {
		d.mtu = sess.MTU
	}
	if transport.HasService(sess.Services, "ffff") || transport.HasChar(sess.Services, "", "ff01") {
		d.legacy = false
		d.writeSvc = proto.ServiceUUID
		d.writeChr = proto.WriteCharUUID
		d.notSvc = proto.ServiceUUID
		d.notChr = proto.NotifyCharUUID
	} else if transport.HasService(sess.Services, "ffe5") || transport.HasChar(sess.Services, "", "ffe9") {
		d.legacy = true
		d.writeSvc = proto.LegacyWriteSvc
		d.writeChr = proto.LegacyWriteChar
		d.notSvc = proto.LegacyNotifySvc
		d.notChr = proto.LegacyNotifyChar
		d.dev.SubProtocol = "zengge_legacy"
	} else {
		d.mu.Unlock()
		_ = d.ble.Disconnect(d.dev.ID)
		return model.NewError(model.ErrGATTDiscoveryFailed, "Zengge GATT service (0xFFFF or 0xFFE5) not found")
	}
	notSvc, notChr := d.notSvc, d.notChr
	d.mu.Unlock()

	if err := d.ble.Subscribe(ctx, d.dev.ID, notSvc, notChr, d.onNotify); err != nil {
		return model.AsBridgeError(err, model.ErrGATTDiscoveryFailed)
	}

	d.mu.Lock()
	d.dev.State.Connection = model.ConnReady
	d.dev.State.LastSeenMs = time.Now().UnixMilli()
	st := d.dev.State.Clone()
	d.mu.Unlock()

	if d.hooks.OnConnChanged != nil {
		d.hooks.OnConnChanged(d.dev.ID, model.ConnReady)
	}
	if d.hooks.OnStateChanged != nil {
		d.hooks.OnStateChanged(d.dev.ID, st)
	}

	_ = d.QueryState(ctx)
	return nil
}

func (d *Driver) Disconnect(_ context.Context) error {
	err := d.ble.Disconnect(d.dev.ID)
	d.mu.Lock()
	d.dev.State.Connection = model.ConnDisconnected
	d.mu.Unlock()
	if d.hooks.OnConnChanged != nil {
		d.hooks.OnConnChanged(d.dev.ID, model.ConnDisconnected)
	}
	return err
}

func (d *Driver) writePayload(ctx context.Context, cmdID byte, payload []byte, note string) error {
	d.mu.Lock()
	legacy := d.legacy
	bleVer := d.bleVer
	mtu := d.mtu
	svc, chr := d.writeSvc, d.writeChr
	seq := d.seq
	d.seq++
	d.mu.Unlock()

	if legacy {
		if d.frames != nil {
			d.frames.Record(d.dev.ID, "TX", "FFE9", payload, false, note)
		}
		if err := d.ble.Write(ctx, d.dev.ID, svc, chr, payload, false); err != nil {
			return model.AsBridgeError(err, model.ErrGATTWriteFailed)
		}
		return nil
	}

	maxSeg := mtu - 4
	if maxSeg < 20 {
		maxSeg = 20
	}
	var pkts [][]byte
	var err error
	if bleVer >= 8 {
		if maxSeg > 512 {
			maxSeg = 512
		}
		pkts, err = proto.SegmentV1(seq, cmdID, payload, maxSeg)
	} else {
		if maxSeg > 255 {
			maxSeg = 255
		}
		pkts, err = proto.SegmentV0(seq, cmdID, payload, maxSeg)
	}
	if err != nil {
		return model.NewError(model.ErrGATTWriteFailed, err.Error())
	}
	for _, pkt := range pkts {
		if d.frames != nil {
			d.frames.Record(d.dev.ID, "TX", "FF01", pkt, false, note)
		}
		if err := d.ble.Write(ctx, d.dev.ID, svc, chr, pkt, cmdID == proto.CmdWithResponse); err != nil {
			return model.AsBridgeError(err, model.ErrGATTWriteFailed)
		}
	}
	return nil
}

func (d *Driver) onNotify(_ string, data []byte) {
	d.mu.Lock()
	legacy := d.legacy
	bleVer := d.bleVer
	charLabel := "FF02"
	if legacy {
		charLabel = "FFE4"
	}
	d.mu.Unlock()

	if d.frames != nil {
		d.frames.Record(d.dev.ID, "RX", charLabel, data, false, "Notify")
	}

	payload := data
	if !legacy && len(data) >= 5 {
		reassembled, ok := d.feedTransportPacket(data, bleVer)
		if !ok {
			return
		}
		payload = reassembled
	}
	d.parseStatePayload(payload)
}

func (d *Driver) feedTransportPacket(pkt []byte, bleVer byte) ([]byte, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()

	// Unsegmented packet
	if (pkt[0] & 0x40) == 0 {
		var err error
		var payload []byte
		if (pkt[0]&0x03) == 1 || bleVer >= 8 {
			_, _, payload, err = proto.ReassembleV1([][]byte{pkt})
		} else {
			_, _, payload, err = proto.ReassembleV0([][]byte{pkt})
		}
		if err != nil {
			return nil, false
		}
		return payload, true
	}

	// Segmented packet
	frag := binary.BigEndian.Uint16(pkt[2:4])
	idx := frag & 0x7FFF
	isFinal := (frag & 0x8000) != 0
	if idx == 0 {
		d.rxPackets = [][]byte{append([]byte(nil), pkt...)}
		d.rxSeq = pkt[1]
		d.rxActive = true
	} else if d.rxActive && pkt[1] == d.rxSeq {
		d.rxPackets = append(d.rxPackets, append([]byte(nil), pkt...))
	} else {
		d.rxActive = false
		d.rxPackets = nil
		return nil, false
	}

	if !isFinal {
		return nil, false
	}
	pkts := d.rxPackets
	d.rxPackets = nil
	d.rxActive = false
	var payload []byte
	var err error
	if (pkts[0][0]&0x03) == 1 || bleVer >= 8 {
		_, _, payload, err = proto.ReassembleV1(pkts)
	} else {
		_, _, payload, err = proto.ReassembleV0(pkts)
	}
	if err != nil {
		return nil, false
	}
	return payload, true
}

func (d *Driver) parseStatePayload(payload []byte) {
	if len(payload) >= 14 && payload[0] == 0x81 {
		st81, err := proto.ParseState81(payload)
		if err != nil {
			return
		}
		d.mu.Lock()
		d.dev.State.Power = st81.Power
		if st81.ModeType == 0x61 {
			if st81.SubMode == 0x0F {
				d.dev.State.ActiveMode = model.ModeWhiteCCT
			} else {
				d.dev.State.ActiveMode = model.ModeColor
				d.dev.State.Color = model.RGB{R: st81.R, G: st81.G, B: st81.B}
			}
		} else if st81.ModeType >= 37 && st81.ModeType <= 56 {
			d.dev.State.ActiveMode = model.ModeScene
			d.dev.State.Scene.NativeID = int(st81.ModeType)
			d.dev.State.Scene.SceneID = fmt.Sprintf("n%d", st81.ModeType)
		}
		d.dev.State.LastSeenMs = time.Now().UnixMilli()
		st := d.dev.State.Clone()
		d.mu.Unlock()
		if d.hooks.OnStateChanged != nil {
			d.hooks.OnStateChanged(d.dev.ID, st)
		}
		return
	}
	if len(payload) >= 7 && payload[0] == 0xEA && payload[1] == 0x81 {
		d.mu.Lock()
		d.dev.State.Power = payload[6] == 0x23
		d.dev.State.LastSeenMs = time.Now().UnixMilli()
		st := d.dev.State.Clone()
		d.mu.Unlock()
		if d.hooks.OnStateChanged != nil {
			d.hooks.OnStateChanged(d.dev.ID, st)
		}
	}
}

func (d *Driver) QueryState(ctx context.Context) error {
	d.mu.Lock()
	sub := d.dev.SubProtocol
	legacy := d.legacy
	d.mu.Unlock()

	if legacy {
		return d.writePayload(ctx, proto.CmdWithResponse, proto.LegacyQueryState(), "Запрос состояния (legacy)")
	}
	if sub == "zengge_iotbt" {
		return d.writePayload(ctx, proto.CmdWithResponse, proto.QueryStateV2(), "Запрос состояния (0xEA 0x81)")
	}
	return d.writePayload(ctx, proto.CmdWithResponse, proto.QueryState(), "Запрос состояния (0x81)")
}

func (d *Driver) SetPower(ctx context.Context, on bool) error {
	d.mu.Lock()
	sub := d.dev.SubProtocol
	legacy := d.legacy
	bleVer := d.bleVer
	d.mu.Unlock()

	var payload []byte
	var note string
	switch {
	case legacy:
		payload = proto.LegacyPower(on)
		note = "Питание (legacy)"
	case sub == "zengge_unified" || sub == "zengge_symphony" || bleVer >= 5:
		payload = proto.PowerUnified(on, 0)
		note = "Питание (0x3B)"
	default:
		payload = proto.PowerClassic(on)
		note = "Питание (0x71)"
	}
	if err := d.writePayload(ctx, proto.CmdNoResponse, payload, note); err != nil {
		return err
	}
	d.mu.Lock()
	d.dev.State.Power = on
	d.mu.Unlock()
	return nil
}

func (d *Driver) SetBrightness(ctx context.Context, pct int) error {
	pct = clampInt(pct, 0, 100)
	d.mu.Lock()
	sub := d.dev.SubProtocol
	legacy := d.legacy
	col := d.dev.State.Color
	order := d.dev.Config.ColorOrder
	bleVer := d.bleVer
	d.mu.Unlock()

	var err error
	if !legacy && (sub == "zengge_unified" || sub == "zengge_symphony" || bleVer >= 5) {
		err = d.writePayload(ctx, proto.CmdNoResponse, proto.BrightnessUnified(byte(pct), 0), fmt.Sprintf("Яркость %d%% (0x3B 01)", pct))
	} else {
		cr, cg, cb := col.R, col.G, col.B
		if !colororder.IsRGBW(order) {
			cr, cg, cb = colororder.GammaCorrectRGB(cr, cg, cb)
		}
		scale := float64(pct) / 100.0
		r := byte(math.Round(float64(cr) * scale))
		g := byte(math.Round(float64(cg) * scale))
		b := byte(math.Round(float64(cb) * scale))
		wr, wg, wb := colororder.RemapRGB(order, r, g, b)
		if legacy {
			err = d.writePayload(ctx, proto.CmdNoResponse, proto.LegacyRGB(wr, wg, wb), fmt.Sprintf("Яркость %d%% (legacy RGB)", pct))
		} else {
			err = d.writePayload(ctx, proto.CmdNoResponse, proto.RGB(wr, wg, wb), fmt.Sprintf("Яркость %d%% (0x31)", pct))
		}
	}
	if err != nil {
		return err
	}
	d.mu.Lock()
	d.dev.State.Brightness = pct
	d.mu.Unlock()
	return nil
}

func (d *Driver) SetColor(ctx context.Context, r, g, b byte, _ int) error {
	d.mu.Lock()
	legacy := d.legacy
	sub := d.dev.SubProtocol
	bleVer := d.bleVer
	order := d.dev.Config.ColorOrder
	pct := d.dev.State.Brightness
	d.mu.Unlock()

	// Unified/Symphony (bleVer >= 5) use dedicated hardware brightness (0x3B 0x01);
	// do not software-scale RGB on those models to avoid double-dimming.
	sr, sg, sb := r, g, b
	if !colororder.IsRGBW(order) {
		sr, sg, sb = colororder.GammaCorrectRGB(r, g, b)
	}
	hasHwBrightness := !legacy && (sub == "zengge_unified" || sub == "zengge_symphony" || bleVer >= 5)
	if !hasHwBrightness {
		scale := float64(clampInt(pct, 1, 100)) / 100.0
		sr = byte(math.Round(float64(sr) * scale))
		sg = byte(math.Round(float64(sg) * scale))
		sb = byte(math.Round(float64(sb) * scale))
	}
	wr, wg, wb := colororder.RemapRGB(order, sr, sg, sb)

	var payload []byte
	var note string
	if legacy {
		payload = proto.LegacyRGB(wr, wg, wb)
		note = fmt.Sprintf("Цвет RGB %s (legacy)", colororder.Normalize(order, false))
	} else if colororder.IsRGBW(order) {
		raw := colororder.RemapRGBW(order, sr, sg, sb, 0)
		payload = proto.RGBW(raw[0], raw[1], raw[2], raw[3])
		note = fmt.Sprintf("Цвет RGBW %s (0x31)", colororder.Normalize(order, true))
	} else {
		payload = proto.RGB(wr, wg, wb)
		note = fmt.Sprintf("Цвет RGB %s (0x31)", colororder.Normalize(order, false))
	}

	if err := d.writePayload(ctx, proto.CmdNoResponse, payload, note); err != nil {
		return err
	}
	d.mu.Lock()
	d.dev.State.Power = true
	d.dev.State.ActiveMode = model.ModeColor
	d.dev.State.Color = model.RGB{R: r, G: g, B: b}
	d.dev.State.HardwareMic.Enabled = false
	d.mu.Unlock()
	return nil
}

// StreamSoftColor streams a software animation RGB color without changing ActiveMode.
func (d *Driver) StreamSoftColor(ctx context.Context, r, g, b byte) error {
	d.mu.Lock()
	legacy := d.legacy
	sub := d.dev.SubProtocol
	bleVer := d.bleVer
	order := d.dev.Config.ColorOrder
	pct := d.dev.State.Brightness
	d.mu.Unlock()

	sr, sg, sb := r, g, b
	if !colororder.IsRGBW(order) {
		sr, sg, sb = colororder.GammaCorrectRGB(r, g, b)
	}
	hasHwBrightness := !legacy && (sub == "zengge_unified" || sub == "zengge_symphony" || bleVer >= 5)
	if !hasHwBrightness {
		scale := float64(clampInt(pct, 1, 100)) / 100.0
		sr = byte(math.Round(float64(sr) * scale))
		sg = byte(math.Round(float64(sg) * scale))
		sb = byte(math.Round(float64(sb) * scale))
	}
	wr, wg, wb := colororder.RemapRGB(order, sr, sg, sb)
	if legacy {
		return d.writePayload(ctx, proto.CmdNoResponse, proto.LegacyRGB(wr, wg, wb), "Плавная сцена")
	}
	if colororder.IsRGBW(order) {
		raw := colororder.RemapRGBW(order, sr, sg, sb, 0)
		return d.writePayload(ctx, proto.CmdNoResponse, proto.RGBW(raw[0], raw[1], raw[2], raw[3]), "Плавная сцена")
	}
	return d.writePayload(ctx, proto.CmdNoResponse, proto.RGB(wr, wg, wb), "Плавная сцена")
}

func (d *Driver) PreparePhoneMic(context.Context) error { return nil }

func (d *Driver) StreamPhoneMicColor(ctx context.Context, r, g, b byte) error {
	return d.StreamSoftColor(ctx, r, g, b)
}

func (d *Driver) SetCCT(ctx context.Context, warmthPct, whiteLevelPct int) error {
	if !d.dev.Caps.SupportsCCT && !d.dev.Caps.SupportsWhite {
		return model.NewError(model.ErrUnsupportedCap, "CCT/white not supported by this Zengge controller")
	}
	warmthPct = clampInt(warmthPct, 0, 100)
	whiteLevelPct = clampInt(whiteLevelPct, 0, 100)

	d.mu.Lock()
	legacy := d.legacy
	bleVer := d.bleVer
	d.mu.Unlock()

	var payload []byte
	if legacy {
		payload = proto.LegacyWhite(byte(math.Round(float64(whiteLevelPct) * 2.55)))
	} else if bleVer >= 5 {
		// Zengge 0x3B B1: tempPct 0=warm..100=cool (inverse of UI warmthPct 0=cool..100=warm)
		payload = proto.CCTUnified(byte(100-warmthPct), byte(whiteLevelPct), 0)
	} else {
		ww := byte(math.Round(float64(warmthPct) * float64(whiteLevelPct) * 255.0 / 10000.0))
		cw := byte(math.Round(float64(100-warmthPct) * float64(whiteLevelPct) * 255.0 / 10000.0))
		payload = proto.CCT(ww, cw)
	}
	if err := d.writePayload(ctx, proto.CmdNoResponse, payload, "Белый CCT"); err != nil {
		return err
	}
	d.mu.Lock()
	d.dev.State.Power = true
	d.dev.State.ActiveMode = model.ModeWhiteCCT
	d.dev.State.CCT = model.CCT{WarmthPct: warmthPct, WhiteLevelPct: whiteLevelPct}
	d.dev.State.HardwareMic.Enabled = false
	d.mu.Unlock()
	return nil
}

func (d *Driver) SetScene(ctx context.Context, req driver.SceneReq) error {
	d.mu.Lock()
	sub := d.dev.SubProtocol
	legacy := d.legacy
	sc := d.dev.State.Scene
	bri := d.dev.State.Brightness
	col := d.dev.State.Color
	d.mu.Unlock()

	if req.NativeID != nil {
		sc.NativeID = *req.NativeID
		sc.SceneID = fmt.Sprintf("n%d", sc.NativeID)
	}
	if req.SpeedPct != nil {
		sc.SpeedPct = clampInt(*req.SpeedPct, 1, 100)
	}
	if req.DirectionForward != nil {
		sc.DirectionForward = *req.DirectionForward
	}
	if sc.NativeID == 0 {
		if len(d.dev.Catalog.Scenes) > 0 {
			sc.NativeID = d.dev.Catalog.Scenes[0].NativeID
			sc.SceneID = d.dev.Catalog.Scenes[0].ID
		} else {
			sc.NativeID = 1
			sc.SceneID = "n1"
		}
	}

	var err error
	if req.DirectionForward != nil && req.NativeID == nil && sub == "zengge_symphony" {
		payload := proto.SymphonyDirection(1, col.R, col.G, col.B, 0, 0, 0, byte(sc.SpeedPct), sc.DirectionForward)
		err = d.writePayload(ctx, proto.CmdNoResponse, payload, "Направление Symphony (0x41)")
	} else {
		switch {
		case legacy:
			inv := byte(31 - int(math.Round(float64(sc.SpeedPct)*30.0/100.0)))
			if inv < 1 {
				inv = 1
			}
			err = d.writePayload(ctx, proto.CmdNoResponse, proto.LegacyEffect(byte(sc.NativeID), inv), fmt.Sprintf("Сцена #%d (legacy)", sc.NativeID))
		case sub == "zengge_symphony":
			err = d.writePayload(ctx, proto.CmdNoResponse, proto.SymphonyScene(byte(sc.NativeID), byte(sc.SpeedPct), byte(clampInt(bri, 1, 100))), fmt.Sprintf("Сцена #%d (0x38)", sc.NativeID))
		case sub == "zengge_iotbt":
			err = d.writePayload(ctx, proto.CmdWithResponse, proto.IOTBTScene(byte(sc.NativeID), byte(sc.SpeedPct), byte(clampInt(bri, 1, 100))), fmt.Sprintf("Сцена #%d (0xE0 02)", sc.NativeID))
		default:
			err = d.writePayload(ctx, proto.CmdNoResponse, proto.SimpleEffect(byte(sc.NativeID), byte(sc.SpeedPct)), fmt.Sprintf("Сцена #%d (0x61)", sc.NativeID))
		}
	}
	if err != nil {
		return err
	}
	d.mu.Lock()
	d.dev.State.Power = true
	d.dev.State.ActiveMode = model.ModeScene
	d.dev.State.Scene = sc
	d.dev.State.HardwareMic.Enabled = false
	d.mu.Unlock()
	return nil
}

func (d *Driver) SetPalette(context.Context, int) error {
	return model.NewError(model.ErrUnsupportedCap, "palettes are not supported by Zengge")
}

func (d *Driver) SetPreset(context.Context, int) error {
	return model.NewError(model.ErrUnsupportedCap, "device presets are not supported by Zengge")
}

func (d *Driver) SetSegments(context.Context, bool, []int) error {
	return model.NewError(model.ErrUnsupportedCap, "segments are not supported by Zengge")
}

func (d *Driver) SetHardwareMic(ctx context.Context, req driver.MicReq) error {
	if !d.dev.Caps.SupportsHardwareMic {
		return model.NewError(model.ErrUnsupportedCap, "controller has no hardware microphone")
	}
	d.mu.Lock()
	sub := d.dev.SubProtocol
	mic := d.dev.State.HardwareMic
	bri := d.dev.State.Brightness
	order := d.dev.Config.ColorOrder
	d.mu.Unlock()

	if req.Enabled != nil {
		mic.Enabled = *req.Enabled
	}
	if req.NativeEffectID != nil {
		mic.NativeEffectID = *req.NativeEffectID
		mic.EffectID = fmt.Sprintf("m%d", mic.NativeEffectID)
	}
	if mic.NativeEffectID == 0 {
		mic.NativeEffectID = 1
		mic.EffectID = "m1"
	}
	if req.SensitivityPct != nil {
		mic.SensitivityPct = clampInt(*req.SensitivityPct, 1, 100)
	}
	if req.PrimaryColor != nil {
		c := *req.PrimaryColor
		mic.PrimaryColor = &c
	}
	if req.SecondaryColor != nil {
		c := *req.SecondaryColor
		mic.SecondaryColor = &c
	}
	if req.BrightnessPct != nil {
		bri = clampInt(*req.BrightnessPct, 1, 100)
	}

	fg := model.RGB{R: 255, G: 95, B: 87}
	if mic.PrimaryColor != nil {
		fg = *mic.PrimaryColor
	}
	bg := model.RGB{R: 94, G: 200, B: 242}
	if mic.SecondaryColor != nil {
		bg = *mic.SecondaryColor
	}
	fgR, fgG, fgB := colororder.RemapRGB(order, fg.R, fg.G, fg.B)
	bgR, bgG, bgB := colororder.RemapRGB(order, bg.R, bg.G, bg.B)

	var err error
	switch sub {
	case "zengge_symphony":
		// Explicitly uses MicSourceDeviceHW (0x27) for autonomous controller microphone.
		payload := proto.HardwareMicSymphony(mic.Enabled, byte(mic.NativeEffectID), fgR, fgG, fgB, bgR, bgG, bgB, byte(mic.SensitivityPct), byte(clampInt(bri, 1, 100)))
		err = d.writePayload(ctx, proto.CmdNoResponse, payload, "Микрофон контроллера Symphony (0x73 src=0x27)")
	case "zengge_iotbt":
		if mic.Enabled {
			if err = d.writePayload(ctx, proto.CmdWithResponse, proto.IOTBTMicEC04(), "Активация микрофона IOTBT (0xEC 04)"); err == nil {
				h, s, v := rgbToByteHSV(fgR, fgG, fgB)
				err = d.writePayload(ctx, proto.CmdWithResponse, proto.IOTBTMicE105(byte(clampInt(bri, 1, 100)), byte(mic.NativeEffectID), 0, byte(mic.SensitivityPct), h, s, v), "Микрофон IOTBT (0xE1 05)")
			}
		} else {
			err = d.writePayload(ctx, proto.CmdNoResponse, proto.IOTBTMicE010(false, byte(mic.NativeEffectID), byte(mic.SensitivityPct)), "Выкл микрофона IOTBT (0xE0 10)")
		}
	default:
		payload := proto.HardwareMicSimple(mic.Enabled, byte(mic.SensitivityPct))
		err = d.writePayload(ctx, proto.CmdNoResponse, payload, "Микрофон контроллера (0x73)")
	}
	if err != nil {
		return err
	}

	d.mu.Lock()
	d.dev.State.HardwareMic = mic
	d.dev.State.Brightness = bri
	if mic.Enabled {
		d.dev.State.Power = true
		d.dev.State.ActiveMode = model.ModeHardwareMic
	} else if d.dev.State.ActiveMode == model.ModeHardwareMic {
		d.dev.State.ActiveMode = model.ModeScene
	}
	d.mu.Unlock()
	return nil
}

func (d *Driver) ApplyConfig(ctx context.Context, patch model.ConfigPatch) error {
	d.mu.Lock()
	sub := d.dev.SubProtocol
	cfg := d.dev.Config
	connected := d.dev.State.Connection == model.ConnReady
	d.mu.Unlock()

	if patch.ColorOrder != nil {
		norm, err := colororder.Validate(*patch.ColorOrder)
		if err != nil {
			return model.NewError(model.ErrInvalidParams, err.Error())
		}
		cfg.ColorOrder = norm
	}
	if patch.LEDCount != nil {
		cfg.LEDCount = clampInt(*patch.LEDCount, 1, 2000)
	}
	if patch.OnPowerState != nil {
		cfg.OnPowerState = *patch.OnPowerState
	}

	// For Symphony controllers, write strip length (0x62) when connected; channel order
	// is applied deterministically in software so every Zengge model works identically.
	if connected && sub == "zengge_symphony" && patch.LEDCount != nil {
		payload := proto.SymphonyPixelCount(uint16(cfg.LEDCount), 0x01, 0x00)
		if err := d.writePayload(ctx, proto.CmdNoResponse, payload, fmt.Sprintf("Длина Symphony %d (0x62)", cfg.LEDCount)); err != nil {
			return err
		}
	}

	d.mu.Lock()
	d.dev.Config = cfg
	d.mu.Unlock()
	return nil
}

// SendRawChannels drives physical wire outputs directly, bypassing software colorOrder.
func (d *Driver) SendRawChannels(ctx context.Context, raw [4]byte) error {
	d.mu.Lock()
	legacy := d.legacy
	is4 := colororder.IsRGBW(d.dev.Config.ColorOrder)
	d.mu.Unlock()

	var payload []byte
	if legacy {
		payload = proto.LegacyRGB(raw[0], raw[1], raw[2])
	} else if is4 || raw[3] > 0 {
		payload = proto.RGBW(raw[0], raw[1], raw[2], raw[3])
	} else {
		payload = proto.RGB(raw[0], raw[1], raw[2])
	}
	return d.writePayload(ctx, proto.CmdNoResponse, payload, "Мастер профиля: сырой канал")
}

func (d *Driver) RestoreState(ctx context.Context, saved model.DeviceState) error {
	if !saved.Power {
		return d.SetPower(ctx, false)
	}
	switch saved.ActiveMode {
	case model.ModeScene:
		nid := saved.Scene.NativeID
		spd := saved.Scene.SpeedPct
		return d.SetScene(ctx, driver.SceneReq{NativeID: &nid, SpeedPct: &spd})
	case model.ModeWhiteCCT:
		return d.SetCCT(ctx, saved.CCT.WarmthPct, saved.CCT.WhiteLevelPct)
	case model.ModeHardwareMic:
		en := true
		nid := saved.HardwareMic.NativeEffectID
		sens := saved.HardwareMic.SensitivityPct
		return d.SetHardwareMic(ctx, driver.MicReq{Enabled: &en, NativeEffectID: &nid, SensitivityPct: &sens})
	default:
		d.mu.Lock()
		d.dev.State.Brightness = saved.Brightness
		d.mu.Unlock()
		return d.SetColor(ctx, saved.Color.R, saved.Color.G, saved.Color.B, 0)
	}
}

func (d *Driver) CaptureDump(ctx context.Context) (any, error) {
	d.mu.Lock()
	ready := d.dev.State.Connection == model.ConnReady
	mtu := d.mtu
	id, name, fam, sub, mod := d.dev.ID, d.dev.Name, d.dev.Family, d.dev.SubProtocol, d.dev.Model
	d.mu.Unlock()

	if ready {
		_ = d.QueryState(ctx)
	}
	gatt, err := d.ble.InspectGatt(ctx, id)
	if err != nil || gatt == nil {
		gatt = &model.GattTree{MTU: mtu, Services: []model.GattService{}}
	}
	adv := model.AdvInfoDiag{MAC: id, Name: name, CompanyID: "0x5A50", ServiceData: "—", ManufacturerData: "—"}
	if d.advDiag != nil {
		adv = *d.advDiag
	}
	var frames []model.DiagFrame
	if d.frames != nil {
		frames = d.frames.ForDevice(id, 50)
	}
	return model.BleDump{
		Schema:     "garland.gattDump/1",
		CapturedAt: time.Now().UTC().Format(time.RFC3339),
		Device: model.BleDumpDevice{
			ID:          id,
			Name:        name,
			Family:      fam,
			SubProtocol: sub,
			Model:       mod,
		},
		Advertisement: adv,
		Gatt:          *gatt,
		Frames:        frames,
	}, nil
}

func rgbToByteHSV(r, g, b byte) (byte, byte, byte) {
	rf, gf, bf := float64(r)/255.0, float64(g)/255.0, float64(b)/255.0
	mx := math.Max(rf, math.Max(gf, bf))
	mn := math.Min(rf, math.Min(gf, bf))
	d := mx - mn
	var h float64
	if d > 0 {
		switch mx {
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
	}
	var s float64
	if mx > 0 {
		s = (d / mx) * 100.0
	}
	return byte(math.Round(h * 255.0 / 360.0)), byte(math.Round(s)), byte(math.Round(mx * 100.0))
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
