// Package banlanx implements the BLE GATT driver for Shenzhen Sperll BanlanX
// controllers (SP5xxE / SP6xxE, Generations 1, 1b, 2, 3, and 4).
package banlanx

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/mtrskeen/garland/internal/colororder"
	"github.com/mtrskeen/garland/internal/driver"
	"github.com/mtrskeen/garland/internal/model"
	proto "github.com/mtrskeen/garland/internal/protocol/banlanx"
	"github.com/mtrskeen/garland/internal/transport"
)

type Driver struct {
	mu       *sync.Mutex
	dev      *model.Device
	advDiag  *model.AdvInfoDiag
	ble      transport.BLEAdapter
	frames   *transport.FrameLog
	hooks    driver.Hooks
	mtu      int
	writeSvc string
	writeChr string
	notSvc   string
	notChr   string
	txLabel  string
	rxLabel  string

	// Multi-chunk SC... reassembly buffer for Gen 1/2.
	scChunks [][]byte
	scTotal  int
}

func New(dev *model.Device, advDiag *model.AdvInfoDiag, ble transport.BLEAdapter, frames *transport.FrameLog, hooks driver.Hooks) *Driver {
	mu := hooks.Lock
	if mu == nil {
		mu = &sync.Mutex{}
	}
	return &Driver{
		mu:       mu,
		dev:      dev,
		advDiag:  advDiag,
		ble:      ble,
		frames:   frames,
		hooks:    hooks,
		mtu:      186,
		writeSvc: proto.PrimaryServiceUUID,
		writeChr: proto.PrimaryWriteNotifyUUID,
		notSvc:   proto.PrimaryServiceUUID,
		notChr:   proto.PrimaryWriteNotifyUUID,
		txLabel:  "FFE1",
		rxLabel:  "FFE1",
	}
}

func (d *Driver) Connect(ctx context.Context) error {
	sess, err := d.ble.Connect(ctx, d.dev.ID, 186)
	if err != nil {
		be := model.AsBridgeError(err, model.ErrGATTDiscoveryFailed)
		if be.Code == model.ErrDeviceBusySingleConn {
			d.mu.Lock()
			d.dev.State.Connection = model.ConnBusyOtherApp
			d.mu.Unlock()
			if d.hooks.OnConnChanged != nil {
				d.hooks.OnConnChanged(d.dev.ID, model.ConnBusyOtherApp)
			}
		}
		return be
	}

	d.mu.Lock()
	if sess.MTU > 0 {
		d.mtu = sess.MTU
	}
	// Select Extended service (5833ff01) when present, otherwise primary 0xFFE0.
	if transport.HasService(sess.Services, "5833ff01") || transport.HasChar(sess.Services, "", "5833ff02") {
		d.writeSvc = proto.ExtendedServiceUUID
		d.writeChr = proto.ExtendedWriteUUID
		d.notSvc = proto.ExtendedServiceUUID
		d.notChr = proto.ExtendedNotifyUUID
		d.txLabel = "FF02"
		d.rxLabel = "FF03"
	} else if transport.HasService(sess.Services, "ffe0") || transport.HasChar(sess.Services, "", "ffe1") {
		d.writeSvc = proto.PrimaryServiceUUID
		d.writeChr = proto.PrimaryWriteNotifyUUID
		d.notSvc = proto.PrimaryServiceUUID
		if transport.HasChar(sess.Services, "ffe0", "ffe2") {
			d.notChr = proto.PrimaryAltNotifyUUID
			d.rxLabel = "FFE2"
		} else {
			d.notChr = proto.PrimaryWriteNotifyUUID
			d.rxLabel = "FFE1"
		}
		d.txLabel = "FFE1"
	} else {
		d.mu.Unlock()
		_ = d.ble.Disconnect(d.dev.ID)
		return model.NewError(model.ErrGATTDiscoveryFailed, "BanlanX GATT service (0xFFE0 or 5833ff01) not found")
	}
	notSvc, notChr := d.notSvc, d.notChr
	d.mu.Unlock()

	if err := d.ble.Subscribe(ctx, d.dev.ID, notSvc, notChr, d.onNotify); err != nil {
		return model.AsBridgeError(err, model.ErrGATTDiscoveryFailed)
	}
	// Also subscribe to FFE1 if FFE2 was chosen as alternate notify.
	if notChr == proto.PrimaryAltNotifyUUID {
		_ = d.ble.Subscribe(ctx, d.dev.ID, proto.PrimaryServiceUUID, proto.PrimaryWriteNotifyUUID, d.onNotify)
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

func (d *Driver) writeFrame(ctx context.Context, frame []byte, note string) error {
	d.mu.Lock()
	svc, chr, lbl := d.writeSvc, d.writeChr, d.txLabel
	d.mu.Unlock()

	if d.frames != nil {
		d.frames.Record(d.dev.ID, "TX", lbl, frame, false, note)
	}
	if err := d.ble.Write(ctx, d.dev.ID, svc, chr, frame, false); err != nil {
		be := model.AsBridgeError(err, model.ErrGATTWriteFailed)
		if be.Code == model.ErrDeviceBusySingleConn {
			d.mu.Lock()
			d.dev.State.Connection = model.ConnBusyOtherApp
			d.mu.Unlock()
			if d.hooks.OnConnChanged != nil {
				d.hooks.OnConnChanged(d.dev.ID, model.ConnBusyOtherApp)
			}
		}
		return be
	}
	return nil
}

func (d *Driver) onNotify(_ string, data []byte) {
	d.mu.Lock()
	rxLbl := d.rxLabel
	sub := d.dev.SubProtocol
	d.mu.Unlock()

	if d.frames != nil {
		d.frames.Record(d.dev.ID, "RX", rxLbl, data, false, "Notify")
	}
	if len(data) < 6 {
		return
	}

	// Gen 4 status frame (0x53 0x02 ...), handles both unmasked (key==0) and XOR-masked (key!=0).
	if data[0] == 0x53 && data[1] == 0x02 {
		st4, err := proto.ParseGen4Status(data)
		if err != nil {
			return
		}
		d.mu.Lock()
		d.dev.State.Power = st4.Power
		d.dev.State.Brightness = int(math.Round(float64(st4.ColorBrightness) * 100.0 / 255.0))
		d.dev.State.Color = model.RGB{R: st4.StaticR, G: st4.StaticG, B: st4.StaticB}
		d.dev.State.Scene.SpeedPct = clampInt(int(st4.Speed)*10, 10, 100)
		d.dev.State.Scene.LengthPct = clampInt(int(math.Round(float64(st4.Length)*100.0/150.0)), 1, 100)
		d.dev.State.Scene.DirectionForward = st4.Direction
		d.dev.State.Scene.Paused = !st4.Playing
		d.dev.State.Scene.Loop = st4.Loop
		d.dev.State.HardwareMic.SensitivityPct = clampInt(int(math.Round(float64(st4.Sensitivity)*100.0/16.0)), 1, 100)
		d.dev.State.HardwareMic.PrimaryColor = &model.RGB{R: st4.FxR, G: st4.FxG, B: st4.FxB}
		switch st4.Mode {
		case proto.Gen4ModeStaticColor:
			d.dev.State.ActiveMode = model.ModeColor
			d.dev.State.HardwareMic.Enabled = false
		case proto.Gen4ModeStaticWhite:
			d.dev.State.ActiveMode = model.ModeWhiteCCT
			d.dev.State.HardwareMic.Enabled = false
		case proto.Gen4ModeDynamicColor, proto.Gen4ModeDynamicWhite, proto.Gen4ModeCustomColor:
			d.dev.State.ActiveMode = model.ModeScene
			d.dev.State.Scene.NativeID = int(st4.Effect)
			d.dev.State.Scene.SceneID = fmt.Sprintf("n%d", st4.Effect)
			d.dev.State.HardwareMic.Enabled = false
		case proto.Gen4ModeSoundColor, proto.Gen4ModeSoundWhite:
			d.dev.State.ActiveMode = model.ModeHardwareMic
			d.dev.State.HardwareMic.Enabled = true
			d.dev.State.HardwareMic.NativeEffectID = int(st4.Effect)
			d.dev.State.HardwareMic.EffectID = fmt.Sprintf("m%d", st4.Effect)
		}
		d.dev.Config.ColorOrder = colororder.Normalize(colororder.FromBanlanXCode(st4.ChipOrder), colororder.ChannelCount(d.dev.Config.ColorOrder, d.dev.Config.LightType) == 4)
		switch st4.OnPowerState {
		case 0:
			d.dev.Config.OnPowerState = "off"
		case 1:
			d.dev.Config.OnPowerState = "on"
		case 2:
			d.dev.Config.OnPowerState = "last"
		}
		d.dev.State.LastSeenMs = time.Now().UnixMilli()
		st := d.dev.State.Clone()
		cfg := d.dev.Config
		d.mu.Unlock()
		if d.hooks.OnConfigSynced != nil {
			d.hooks.OnConfigSynced(d.dev.ID, cfg)
		}
		if d.hooks.OnStateChanged != nil {
			d.hooks.OnStateChanged(d.dev.ID, st)
		}
		return
	}

	// Gen 2 / Gen 1 multi-chunk "SC" (0x53 0x43) status.
	if data[0] == 0x53 && data[1] == 0x43 {
		d.mu.Lock()
		pktNum := int(data[2])
		totalLen := int(data[3])
		if pktNum == 1 {
			d.scChunks = [][]byte{append([]byte(nil), data...)}
			d.scTotal = totalLen
		} else {
			d.scChunks = append(d.scChunks, append([]byte(nil), data...))
		}
		chunks := append([][]byte(nil), d.scChunks...)
		d.mu.Unlock()

		payload, err := proto.ReassembleSC(chunks)
		if err != nil {
			return
		}
		d.mu.Lock()
		d.scChunks = nil
		hasWhite := strings.EqualFold(d.dev.Model, "SP617E") || (sub == "banlanx_gen2" && d.dev.Caps.SupportsWhite)
		d.mu.Unlock()

		st2, err := proto.ParseGen2Status(payload, hasWhite)
		if err != nil {
			return
		}
		d.mu.Lock()
		d.dev.State.Power = st2.Power
		d.dev.State.Brightness = int(math.Round(float64(st2.Brightness) * 100.0 / 255.0))
		d.dev.State.Color = model.RGB{R: st2.R, G: st2.G, B: st2.B}
		d.dev.State.Scene.SpeedPct = clampInt(int(st2.Speed)*10, 10, 100)
		d.dev.State.Scene.LengthPct = clampInt(int(math.Round(float64(st2.Length)*100.0/150.0)), 1, 100)
		d.dev.State.HardwareMic.SensitivityPct = clampInt(int(math.Round(float64(st2.Sensitivity)*100.0/16.0)), 1, 100)
		switch {
		case st2.Effect == 0xBE:
			d.dev.State.ActiveMode = model.ModeColor
			d.dev.State.HardwareMic.Enabled = false
		case st2.Effect == 0xBF:
			d.dev.State.ActiveMode = model.ModeWhiteCCT
			d.dev.State.HardwareMic.Enabled = false
		case st2.Effect >= 0xC9 && st2.Effect <= 0xDA:
			d.dev.State.ActiveMode = model.ModeHardwareMic
			d.dev.State.HardwareMic.Enabled = true
			d.dev.State.HardwareMic.NativeEffectID = int(st2.Effect)
			d.dev.State.HardwareMic.EffectID = fmt.Sprintf("m%d", st2.Effect)
		default:
			d.dev.State.ActiveMode = model.ModeScene
			d.dev.State.Scene.NativeID = int(st2.Effect)
			d.dev.State.Scene.SceneID = fmt.Sprintf("n%d", st2.Effect)
			d.dev.State.HardwareMic.Enabled = false
		}
		want4 := colororder.ChannelCount(d.dev.Config.ColorOrder, d.dev.Config.LightType) == 4
		d.dev.Config.ColorOrder = colororder.Normalize(colororder.FromBanlanXCode(st2.ChipOrder), want4)
		d.dev.State.LastSeenMs = time.Now().UnixMilli()
		st := d.dev.State.Clone()
		cfg := d.dev.Config
		d.mu.Unlock()
		if d.hooks.OnConfigSynced != nil {
			d.hooks.OnConfigSynced(d.dev.ID, cfg)
		}
		if d.hooks.OnStateChanged != nil {
			d.hooks.OnStateChanged(d.dev.ID, st)
		}
	}
}

func (d *Driver) QueryState(ctx context.Context) error {
	switch d.dev.SubProtocol {
	case "banlanx_gen1":
		return d.writeFrame(ctx, proto.Gen1QueryState(), "Запрос состояния Gen 1 (0xAA 2F)")
	case "banlanx_gen1b":
		return d.writeFrame(ctx, proto.Gen1bQueryState(), "Запрос состояния Gen 1b (0x88 8F)")
	case "banlanx_gen3":
		return d.writeFrame(ctx, proto.Gen3QueryState(), "Запрос состояния Gen 3 (0x1D)")
	case "banlanx_gen4":
		return d.writeFrame(ctx, proto.Gen4QueryState(), "Запрос состояния Gen 4 (0x53 02)")
	default:
		return d.writeFrame(ctx, proto.Gen2QueryState(), "Запрос состояния Gen 2 (0xA0 70)")
	}
}

func (d *Driver) SetPower(ctx context.Context, on bool) error {
	var frame []byte
	switch d.dev.SubProtocol {
	case "banlanx_gen1":
		frame = proto.Gen1Power(0x00, on)
	case "banlanx_gen1b":
		frame = proto.Gen1bPower(0xFF, on)
	case "banlanx_gen3":
		frame = proto.Gen3Power(on)
	case "banlanx_gen4":
		frame = proto.Gen4Power(on)
	default:
		frame = proto.Gen2Power(on)
	}
	if err := d.writeFrame(ctx, frame, "Питание"); err != nil {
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
	inMic := d.dev.State.ActiveMode == model.ModeHardwareMic
	supportsMicBri := d.dev.Caps.SupportsMicBrightness
	isWhite := d.dev.State.ActiveMode == model.ModeWhiteCCT
	d.mu.Unlock()

	if inMic && !supportsMicBri {
		return model.NewError(model.ErrUnsupportedCap, "brightness is fixed in BanlanX hardware mic mode")
	}

	lvl := pctTo255(pct)
	var frame []byte
	switch d.dev.SubProtocol {
	case "banlanx_gen1":
		frame = proto.Gen1Brightness(0x00, lvl)
	case "banlanx_gen1b":
		frame = proto.Gen1bBrightness(0xFF, lvl)
	case "banlanx_gen3":
		if isWhite {
			frame = proto.Gen3WhiteBrightness(lvl)
		} else {
			frame = proto.Gen3Brightness(lvl)
		}
	case "banlanx_gen4":
		frame = proto.Gen4Brightness(isWhite, lvl)
	default:
		if isWhite {
			frame = proto.Gen2WhiteBrightness(lvl)
		} else {
			frame = proto.Gen2Brightness(lvl)
		}
	}
	if err := d.writeFrame(ctx, frame, fmt.Sprintf("Яркость %d%%", pct)); err != nil {
		return err
	}
	d.mu.Lock()
	d.dev.State.Brightness = pct
	d.mu.Unlock()
	return nil
}

func (d *Driver) SetColor(ctx context.Context, r, g, b byte, _ int) error {
	d.mu.Lock()
	bri := pctTo255(d.dev.State.Brightness)
	hasW := colororder.IsRGBW(d.dev.Config.ColorOrder) || strings.Contains(strings.ToUpper(d.dev.Config.LightType), "W") || strings.Contains(strings.ToUpper(d.dev.Config.LightType), "CCT")
	d.mu.Unlock()

	gr, gg, gb := r, g, b
	if !hasW {
		gr, gg, gb = colororder.GammaCorrectRGB(r, g, b)
	}

	var err error
	switch d.dev.SubProtocol {
	case "banlanx_gen1":
		if err = d.writeFrame(ctx, proto.Gen1Effect(0x00, 0x19), "Режим Solid Gen 1"); err == nil {
			err = d.writeFrame(ctx, proto.Gen1RGB(0x00, gr, gg, gb), "Цвет RGB Gen 1")
		}
	case "banlanx_gen1b":
		if err = d.writeFrame(ctx, proto.Gen1bEffect(0xFF, 0x19), "Режим Solid Gen 1b"); err == nil {
			err = d.writeFrame(ctx, proto.Gen1bRGB(0xFF, gr, gg, gb), "Цвет RGB Gen 1b")
		}
	case "banlanx_gen3":
		if err = d.writeFrame(ctx, proto.Gen3Effect(0x63), "Режим Solid Gen 3"); err == nil {
			err = d.writeFrame(ctx, proto.Gen3RGB(gr, gg, gb, bri), "Цвет RGB Gen 3")
		}
	case "banlanx_gen4":
		if err = d.writeFrame(ctx, proto.Gen4ModeEffect(proto.Gen4ModeStaticColor, 0x01), "Режим Static Color (0x53 01)"); err == nil {
			err = d.writeFrame(ctx, proto.Gen4StaticRGB(gr, gg, gb, bri), "Цвет RGB (0x52)")
		}
	default:
		if err = d.writeFrame(ctx, proto.Gen2Effect(0xBE), "Режим Solid (0x63 BE)"); err == nil {
			err = d.writeFrame(ctx, proto.Gen2RGB(gr, gg, gb, bri), "Цвет RGB (0x69)")
		}
	}
	if err != nil {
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

// StreamSoftColor sends a single RGB frame for software animations without changing ActiveMode.
func (d *Driver) StreamSoftColor(ctx context.Context, r, g, b byte) error {
	d.mu.Lock()
	bri := pctTo255(d.dev.State.Brightness)
	hasW := colororder.IsRGBW(d.dev.Config.ColorOrder) || strings.Contains(strings.ToUpper(d.dev.Config.LightType), "W") || strings.Contains(strings.ToUpper(d.dev.Config.LightType), "CCT")
	d.mu.Unlock()

	gr, gg, gb := r, g, b
	if !hasW {
		gr, gg, gb = colororder.GammaCorrectRGB(r, g, b)
	}
	switch d.dev.SubProtocol {
	case "banlanx_gen1":
		return d.writeFrame(ctx, proto.Gen1RGB(0x00, gr, gg, gb), "Плавная сцена")
	case "banlanx_gen1b":
		return d.writeFrame(ctx, proto.Gen1bRGB(0xFF, gr, gg, gb), "Плавная сцена")
	case "banlanx_gen3":
		return d.writeFrame(ctx, proto.Gen3RGB(gr, gg, gb, bri), "Плавная сцена")
	case "banlanx_gen4":
		return d.writeFrame(ctx, proto.Gen4StaticRGB(gr, gg, gb, bri), "Плавная сцена")
	default:
		return d.writeFrame(ctx, proto.Gen2RGB(gr, gg, gb, bri), "Плавная сцена")
	}
}

func (d *Driver) PreparePhoneMic(ctx context.Context) error {
	switch d.dev.SubProtocol {
	case "banlanx_gen1":
		return d.writeFrame(ctx, proto.Gen1Effect(0x00, 0x19), "Режим светомузыки телефона")
	case "banlanx_gen1b":
		return d.writeFrame(ctx, proto.Gen1bEffect(0xFF, 0x19), "Режим светомузыки телефона")
	case "banlanx_gen3":
		return d.writeFrame(ctx, proto.Gen3Effect(0x63), "Режим светомузыки телефона")
	case "banlanx_gen4":
		return d.writeFrame(ctx, proto.Gen4ModeEffect(proto.Gen4ModeStaticColor, 0x01), "Режим светомузыки телефона")
	default:
		return d.writeFrame(ctx, proto.Gen2Effect(0xBE), "Режим светомузыки телефона")
	}
}

func (d *Driver) StreamPhoneMicColor(ctx context.Context, r, g, b byte) error {
	return d.StreamSoftColor(ctx, r, g, b)
}

func (d *Driver) SetCCT(ctx context.Context, warmthPct, whiteLevelPct int) error {
	if !d.dev.Caps.SupportsCCT && !d.dev.Caps.SupportsWhite {
		return model.NewError(model.ErrUnsupportedCap, "white/CCT not supported by this BanlanX model")
	}
	warmthPct = clampInt(warmthPct, 0, 100)
	whiteLevelPct = clampInt(whiteLevelPct, 0, 100)
	ww := pctTo255(warmthPct)
	cw := pctTo255(100 - warmthPct)
	lvl := pctTo255(whiteLevelPct)

	var err error
	switch d.dev.SubProtocol {
	case "banlanx_gen4":
		if err = d.writeFrame(ctx, proto.Gen4ModeEffect(proto.Gen4ModeStaticWhite, 0x01), "Режим Static White (0x53 02)"); err == nil {
			if err = d.writeFrame(ctx, proto.Gen4StaticCCT(cw, ww), "Белый CCT (0x61)"); err == nil {
				err = d.writeFrame(ctx, proto.Gen4Brightness(true, lvl), "Яркость белого (0x51)")
			}
		}
	case "banlanx_gen3":
		if err = d.writeFrame(ctx, proto.Gen3Effect(0xCC), "Режим White Gen 3"); err == nil {
			err = d.writeFrame(ctx, proto.Gen3WhiteBrightness(lvl), "Яркость белого Gen 3")
		}
	default:
		if err = d.writeFrame(ctx, proto.Gen2Effect(0xBF), "Режим White Gen 2"); err == nil {
			err = d.writeFrame(ctx, proto.Gen2WhiteBrightness(lvl), "Яркость белого (0x76)")
		}
	}
	if err != nil {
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
	sc := d.dev.State.Scene
	d.mu.Unlock()

	if req.NativeID != nil {
		sc.NativeID = *req.NativeID
		sc.SceneID = fmt.Sprintf("n%d", sc.NativeID)
		var frame []byte
		switch d.dev.SubProtocol {
		case "banlanx_gen1":
			frame = proto.Gen1Effect(0x00, byte(sc.NativeID))
		case "banlanx_gen1b":
			frame = proto.Gen1bEffect(0xFF, byte(sc.NativeID))
		case "banlanx_gen3":
			frame = proto.Gen3Effect(byte(sc.NativeID))
		case "banlanx_gen4":
			frame = proto.Gen4ModeEffect(proto.Gen4ModeDynamicColor, byte(sc.NativeID))
		default:
			frame = proto.Gen2Effect(byte(sc.NativeID))
		}
		if err := d.writeFrame(ctx, frame, fmt.Sprintf("Эффект #%d", sc.NativeID)); err != nil {
			return err
		}
	}
	if req.SpeedPct != nil {
		sc.SpeedPct = clampInt(*req.SpeedPct, 1, 100)
		spd := byte(max(1, int(math.Round(float64(sc.SpeedPct)/10.0))))
		var frame []byte
		switch d.dev.SubProtocol {
		case "banlanx_gen1":
			frame = proto.Gen1Speed(0x00, spd)
		case "banlanx_gen1b":
			frame = proto.Gen1bSpeed(0xFF, spd)
		case "banlanx_gen3":
			frame = proto.Gen3Speed(spd)
		case "banlanx_gen4":
			frame = proto.Gen4Speed(spd)
		default:
			frame = proto.Gen2Speed(spd)
		}
		if err := d.writeFrame(ctx, frame, fmt.Sprintf("Скорость %d/10", spd)); err != nil {
			return err
		}
	}
	if req.LengthPct != nil {
		sc.LengthPct = clampInt(*req.LengthPct, 1, 100)
		length := byte(max(1, int(math.Round(float64(sc.LengthPct)*1.5))))
		var frame []byte
		switch d.dev.SubProtocol {
		case "banlanx_gen1":
			frame = proto.Gen1Length(0x00, length)
		case "banlanx_gen1b":
			frame = proto.Gen1bLength(0xFF, uint16(max(1, int(math.Round(float64(sc.LengthPct)*2.4)))))
		case "banlanx_gen4":
			frame = proto.Gen4Length(length)
		case "banlanx_gen2":
			frame = proto.Gen2Length(length)
		}
		if frame != nil {
			if err := d.writeFrame(ctx, frame, fmt.Sprintf("Длина %d", length)); err != nil {
				return err
			}
		}
	}
	if req.DirectionForward != nil {
		sc.DirectionForward = *req.DirectionForward
		var frame []byte
		switch d.dev.SubProtocol {
		case "banlanx_gen1":
			frame = proto.Gen1Direction(0x00, sc.DirectionForward)
		case "banlanx_gen1b":
			frame = proto.Gen1bDirection(0xFF, sc.DirectionForward)
		case "banlanx_gen4":
			frame = proto.Gen4Direction(sc.DirectionForward)
		}
		if frame != nil {
			if err := d.writeFrame(ctx, frame, "Направление"); err != nil {
				return err
			}
		}
	}
	if req.Loop != nil {
		sc.Loop = *req.Loop
		var frame []byte
		switch d.dev.SubProtocol {
		case "banlanx_gen1":
			frame = proto.Gen1Loop(sc.Loop)
		case "banlanx_gen1b":
			frame = proto.Gen1bLoop(sc.Loop)
		case "banlanx_gen4":
			frame = proto.Gen4Loop(sc.Loop)
		case "banlanx_gen2":
			var m byte
			if sc.Loop {
				m = 0x01
			}
			frame = proto.Gen2LightMode(m)
		}
		if frame != nil {
			if err := d.writeFrame(ctx, frame, "Автоцикл"); err != nil {
				return err
			}
		}
	}
	if req.Paused != nil && d.dev.SubProtocol == "banlanx_gen4" {
		sc.Paused = *req.Paused
		if err := d.writeFrame(ctx, proto.Gen4Play(!sc.Paused), "Пауза/воспроизведение (0x5D)"); err != nil {
			return err
		}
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
	return model.NewError(model.ErrUnsupportedCap, "palettes are not supported by BanlanX")
}

func (d *Driver) SetPreset(context.Context, int) error {
	return model.NewError(model.ErrUnsupportedCap, "device presets are not supported by BanlanX")
}

func (d *Driver) SetSegments(context.Context, bool, []int) error {
	return model.NewError(model.ErrUnsupportedCap, "segments are not supported by BanlanX")
}

func (d *Driver) SetHardwareMic(ctx context.Context, req driver.MicReq) error {
	if !d.dev.Caps.SupportsHardwareMic {
		return model.NewError(model.ErrUnsupportedCap, "this BanlanX model has no hardware microphone")
	}
	d.mu.Lock()
	mic := d.dev.State.HardwareMic
	sc := d.dev.State.Scene
	d.mu.Unlock()

	if req.Enabled != nil {
		mic.Enabled = *req.Enabled
	}
	if req.NativeEffectID != nil {
		mic.NativeEffectID = *req.NativeEffectID
		mic.EffectID = fmt.Sprintf("m%d", mic.NativeEffectID)
	}
	if mic.NativeEffectID == 0 {
		switch d.dev.SubProtocol {
		case "banlanx_gen4":
			mic.NativeEffectID = 0x01
		case "banlanx_gen2":
			mic.NativeEffectID = 0xC9
		default:
			mic.NativeEffectID = 0x65
		}
		mic.EffectID = fmt.Sprintf("m%d", mic.NativeEffectID)
	}
	if req.SensitivityPct != nil {
		mic.SensitivityPct = clampInt(*req.SensitivityPct, 1, 100)
	}
	if req.PrimaryColor != nil {
		c := *req.PrimaryColor
		mic.PrimaryColor = &c
	}

	gain := byte(clampInt(int(math.Round(float64(mic.SensitivityPct)*16.0/100.0)), 1, 16))
	onlySens := req.SensitivityPct != nil && req.Enabled == nil && req.NativeEffectID == nil && req.PrimaryColor == nil

	if !mic.Enabled && req.Enabled != nil {
		nid := sc.NativeID
		if nid == 0 {
			nid = 1
		}
		return d.SetScene(ctx, driver.SceneReq{NativeID: &nid})
	}

	switch d.dev.SubProtocol {
	case "banlanx_gen4":
		if !onlySens {
			if err := d.writeFrame(ctx, proto.Gen4ModeEffect(proto.Gen4ModeSoundColor, byte(mic.NativeEffectID)), "Звук, эффект (0x53 05)"); err != nil {
				return err
			}
			if err := d.writeFrame(ctx, proto.Gen4AudioInput(proto.AudioInputInternalMic), "Встроенный микрофон (0x59 00)"); err != nil {
				return err
			}
		}
		if err := d.writeFrame(ctx, proto.Gen4MicSensitivity(gain), fmt.Sprintf("Чувствительность %d/16 (0x5A)", gain)); err != nil {
			return err
		}
		if req.PrimaryColor != nil {
			if err := d.writeFrame(ctx, proto.Gen4EffectRGB(req.PrimaryColor.R, req.PrimaryColor.G, req.PrimaryColor.B), "Цвет эффекта (0x57)"); err != nil {
				return err
			}
		}
	case "banlanx_gen2":
		if !onlySens {
			if err := d.writeFrame(ctx, proto.Gen2AudioInput(proto.AudioInputInternalMic), "Встроенный микрофон (0x6C 00)"); err != nil {
				return err
			}
			if err := d.writeFrame(ctx, proto.Gen2Effect(byte(mic.NativeEffectID)), fmt.Sprintf("Музыкальный эффект 0x%02X (0x63)", mic.NativeEffectID)); err != nil {
				return err
			}
		}
		if err := d.writeFrame(ctx, proto.Gen2MicSensitivity(gain), fmt.Sprintf("Чувствительность %d/16 (0x6B)", gain)); err != nil {
			return err
		}
		if req.PrimaryColor != nil {
			if err := d.writeFrame(ctx, proto.Gen2RGB(req.PrimaryColor.R, req.PrimaryColor.G, req.PrimaryColor.B, 0xFF), "Цвет эффекта (0x69)"); err != nil {
				return err
			}
		}
	case "banlanx_gen3":
		if !onlySens {
			if err := d.writeFrame(ctx, proto.Gen3AudioInput(proto.AudioInputInternalMic), "Встроенный микрофон Gen 3 (0x19 00)"); err != nil {
				return err
			}
			if err := d.writeFrame(ctx, proto.Gen3Effect(byte(mic.NativeEffectID)), "Музыкальный эффект Gen 3 (0x15)"); err != nil {
				return err
			}
		}
		if err := d.writeFrame(ctx, proto.Gen3MicSensitivity(gain), "Чувствительность Gen 3 (0x17)"); err != nil {
			return err
		}
	case "banlanx_gen1b":
		if !onlySens {
			if err := d.writeFrame(ctx, proto.Gen1bAudioInput(0xFF, proto.AudioInputInternalMic), "Встроенный микрофон Gen 1b"); err != nil {
				return err
			}
			if err := d.writeFrame(ctx, proto.Gen1bEffect(0xFF, byte(mic.NativeEffectID)), "Музыкальный эффект Gen 1b"); err != nil {
				return err
			}
		}
		if err := d.writeFrame(ctx, proto.Gen1bMicSensitivity(0xFF, gain), "Чувствительность Gen 1b"); err != nil {
			return err
		}
	case "banlanx_gen1":
		if !onlySens {
			if err := d.writeFrame(ctx, proto.Gen1AudioInput(0x00, proto.AudioInputInternalMic), "Встроенный микрофон Gen 1"); err != nil {
				return err
			}
			if err := d.writeFrame(ctx, proto.Gen1Effect(0x00, byte(mic.NativeEffectID)), "Музыкальный эффект Gen 1"); err != nil {
				return err
			}
		}
		if err := d.writeFrame(ctx, proto.Gen1MicSensitivity(0x00, gain), "Чувствительность Gen 1"); err != nil {
			return err
		}
	}

	d.mu.Lock()
	d.dev.State.Power = true
	d.dev.State.ActiveMode = model.ModeHardwareMic
	d.dev.State.HardwareMic = mic
	d.mu.Unlock()
	return nil
}

func (d *Driver) ApplyConfig(ctx context.Context, patch model.ConfigPatch) error {
	d.mu.Lock()
	cfg := d.dev.Config
	connected := d.dev.State.Connection == model.ConnReady
	sub := d.dev.SubProtocol
	d.mu.Unlock()

	if patch.LightType != nil {
		cfg.LightType = *patch.LightType
		want4 := colororder.ChannelCount("", cfg.LightType) == 4
		if patch.ColorOrder == nil {
			cfg.ColorOrder = colororder.Normalize(cfg.ColorOrder, want4)
		}
	}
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

	if connected {
		if patch.ColorOrder != nil {
			code := colororder.BanlanXCode(cfg.ColorOrder)
			switch sub {
			case "banlanx_gen4":
				if err := d.writeFrame(ctx, proto.Gen4ColorOrder(code), fmt.Sprintf("Порядок каналов %s (0x6B)", cfg.ColorOrder)); err != nil {
					return err
				}
			case "banlanx_gen2":
				if err := d.writeFrame(ctx, proto.Gen2ColorOrder(code), fmt.Sprintf("Порядок каналов %s (0x64)", cfg.ColorOrder)); err != nil {
					return err
				}
			}
		}
		if patch.LEDCount != nil {
			clamped := byte(clampInt(cfg.LEDCount, 1, 150))
			switch sub {
			case "banlanx_gen4":
				if err := d.writeFrame(ctx, proto.Gen4Length(clamped), fmt.Sprintf("Длина %d (0x55)", clamped)); err != nil {
					return err
				}
			case "banlanx_gen2":
				if err := d.writeFrame(ctx, proto.Gen2Length(clamped), fmt.Sprintf("Длина %d (0x68)", clamped)); err != nil {
					return err
				}
			}
		}
		if patch.LightType != nil && sub == "banlanx_gen4" {
			ltCode := banlanxLightTypeCode(cfg.LightType)
			if err := d.writeFrame(ctx, proto.Gen4LightType(ltCode), fmt.Sprintf("Тип ленты %s (0x6A)", cfg.LightType)); err != nil {
				return err
			}
		}
		if patch.OnPowerState != nil && sub == "banlanx_gen4" {
			var code byte = 2
			switch cfg.OnPowerState {
			case "off":
				code = 0
			case "on":
				code = 1
			case "last":
				code = 2
			}
			if err := d.writeFrame(ctx, proto.Gen4OnPowerState(code), "Поведение при подаче питания (0x0B)"); err != nil {
				return err
			}
		}
	}

	d.mu.Lock()
	d.dev.Config = cfg
	d.mu.Unlock()
	return nil
}

// SendRawChannels inverts the controller's current hardware colorOrder so the
// exact physical output raw[0..3] lights up during the calibration wizard.
func (d *Driver) SendRawChannels(ctx context.Context, raw [4]byte) error {
	d.mu.Lock()
	order := d.dev.Config.ColorOrder
	sub := d.dev.SubProtocol
	d.mu.Unlock()

	r, g, b, w := colororder.InverseToLogical(order, raw)
	if w > 0 && r == 0 && g == 0 && b == 0 && (d.dev.Caps.SupportsWhite || d.dev.Caps.SupportsCCT) {
		switch sub {
		case "banlanx_gen4":
			if err := d.writeFrame(ctx, proto.Gen4ModeEffect(proto.Gen4ModeStaticWhite, 0x01), "Мастер профиля: сырой белый"); err != nil {
				return err
			}
			return d.writeFrame(ctx, proto.Gen4Brightness(true, w), "Мастер профиля: яркость W")
		case "banlanx_gen2":
			if err := d.writeFrame(ctx, proto.Gen2Effect(0xBF), "Мастер профиля: сырой белый Gen 2"); err != nil {
				return err
			}
			return d.writeFrame(ctx, proto.Gen2WhiteBrightness(w), "Мастер профиля: яркость W Gen 2")
		}
	}
	switch sub {
	case "banlanx_gen4":
		if err := d.writeFrame(ctx, proto.Gen4ModeEffect(proto.Gen4ModeStaticColor, 0x01), "Мастер профиля: static"); err != nil {
			return err
		}
		return d.writeFrame(ctx, proto.Gen4StaticRGB(r, g, b, 0xFF), "Мастер профиля: сырой RGB")
	case "banlanx_gen2":
		if err := d.writeFrame(ctx, proto.Gen2Effect(0xBE), "Мастер профиля: solid"); err != nil {
			return err
		}
		return d.writeFrame(ctx, proto.Gen2RGB(r, g, b, 0xFF), "Мастер профиля: сырой RGB")
	case "banlanx_gen3":
		return d.writeFrame(ctx, proto.Gen3RGB(r, g, b, 0xFF), "Мастер профиля: сырой RGB Gen 3")
	case "banlanx_gen1b":
		return d.writeFrame(ctx, proto.Gen1bRGB(0xFF, r, g, b), "Мастер профиля: сырой RGB Gen 1b")
	case "banlanx_gen1":
		return d.writeFrame(ctx, proto.Gen1RGB(0x00, r, g, b), "Мастер профиля: сырой RGB Gen 1")
	default:
		return errors.New("unsupported BanlanX sub-protocol")
	}
}

func (d *Driver) RestoreState(ctx context.Context, saved model.DeviceState) error {
	if !saved.Power {
		return d.SetPower(ctx, false)
	}
	switch saved.ActiveMode {
	case model.ModeScene:
		nid := saved.Scene.NativeID
		return d.SetScene(ctx, driver.SceneReq{NativeID: &nid})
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
	adv := model.AdvInfoDiag{MAC: id, Name: name, CompanyID: "0x5053", ServiceData: "—", ManufacturerData: "—"}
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

func banlanxLightTypeCode(lt string) byte {
	switch strings.ToUpper(strings.TrimSpace(lt)) {
	case "MONO":
		return 0x01
	case "CCT":
		return 0x02
	case "RGB":
		return 0x03
	case "RGBW":
		return 0x04
	case "RGBCCT":
		return 0x05
	case "SPI RGB":
		return 0x06
	case "SPI RGBW":
		return 0x07
	case "SPI RGBCCT":
		return 0x08
	default:
		return 0x06
	}
}

func pctTo255(pct int) byte {
	return byte(math.Round(float64(clampInt(pct, 0, 100)) * 2.55))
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
