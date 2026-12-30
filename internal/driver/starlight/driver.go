// Package starlight implements the BLE GATT driver for Star Lighting
// controllers (LenzeTech ST17Hxx, service 0xFFF0, frames 0xBC..0x55).
package starlight

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mtrskeen/garland/internal/colororder"
	"github.com/mtrskeen/garland/internal/driver"
	"github.com/mtrskeen/garland/internal/model"
	proto "github.com/mtrskeen/garland/internal/protocol/starlight"
	"github.com/mtrskeen/garland/internal/transport"
)

const (
	interFrameDelay  = 40 * time.Millisecond
	connectNotifyMax = 200 * time.Millisecond
)

type Driver struct {
	mu        *sync.Mutex
	dev       *model.Device
	advDiag   *model.AdvInfoDiag
	ble       transport.BLEAdapter
	frames    *transport.FrameLog
	hooks     driver.Hooks
	mtu       int
	hwBlanked bool
	lastHwBri int
	notifyCh  chan struct{}
}

func New(dev *model.Device, advDiag *model.AdvInfoDiag, ble transport.BLEAdapter, frames *transport.FrameLog, hooks driver.Hooks) *Driver {
	mu := hooks.Lock
	if mu == nil {
		mu = &sync.Mutex{}
	}
	return &Driver{
		mu:        mu,
		dev:       dev,
		advDiag:   advDiag,
		ble:       ble,
		frames:    frames,
		hooks:     hooks,
		mtu:       23,
		lastHwBri: -1,
		notifyCh:  make(chan struct{}, 1),
	}
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func hwColorOrder(order string) proto.ColorOrder {
	switch colororder.Normalize(order, false) {
	case "RBG":
		return proto.OrderRBG
	case "GRB":
		return proto.OrderGRB
	case "GBR":
		return proto.OrderGBR
	case "BRG":
		return proto.OrderBRG
	case "BGR":
		return proto.OrderBGR
	default:
		return proto.OrderRGB
	}
}

func (d *Driver) Connect(ctx context.Context) error {
	sess, err := d.ble.Connect(ctx, d.dev.ID, 23)
	if err != nil {
		return model.AsBridgeError(err, model.ErrGATTDiscoveryFailed)
	}
	if !transport.HasService(sess.Services, "fff0") && !transport.HasChar(sess.Services, "", "fff3") {
		_ = d.ble.Disconnect(d.dev.ID)
		return model.NewError(model.ErrGATTDiscoveryFailed, "Star Lighting GATT service 0xFFF0 not found")
	}

	d.mu.Lock()
	if sess.MTU > 0 {
		d.mtu = sess.MTU
	}
	d.hwBlanked = false
	d.lastHwBri = -1
	savedOrder := d.dev.Config.ColorOrder
	d.mu.Unlock()

	// Drain any stale notify signal before subscribing.
	select {
	case <-d.notifyCh:
	default:
	}

	if err := d.ble.Subscribe(ctx, d.dev.ID, proto.ServiceUUID, proto.NotifyCharUUID, d.onNotify); err != nil {
		return model.AsBridgeError(err, model.ErrGATTDiscoveryFailed)
	}

	// Required initialization sequence:
	// Handshake (0x50) -> SyncTime (0x0B) -> Hardware ColorOrder (0x02) -> QueryTimers (0x0C) -> Ready (0x0E).
	// Writing Config.ColorOrder into controller register 0x02 ensures both built-in running
	// gradient scenes (0x06) and static/streaming colors (0x04/0x09) display true wire colors.
	if err := d.writeRetry(ctx, proto.Handshake(), "Рукопожатие (0x50)", 2); err != nil {
		return err
	}
	_ = d.writeRetry(ctx, proto.SyncTime(time.Now()), "Синхронизация времени (0x0B)", 2)
	if ordFrame, err := proto.SetColorOrder(hwColorOrder(savedOrder)); err == nil {
		_ = d.writeFrame(ctx, ordFrame, fmt.Sprintf("Аппаратный порядок %s (0x02)", colororder.Normalize(savedOrder, false)))
	}
	_ = d.writeRetry(ctx, proto.QueryTimers(), "Запрос состояния/таймеров (0x0C)", 2)
	_ = d.writeFrame(ctx, proto.Ready(), "Сигнал готовности (0x0E)")

	// Briefly wait for initial 0xFFF4 Notify (brightness 0x05 / speed 0x08 / micSens 0x10)
	// before reporting ready so UI reflects actual controller brightness when available.
	_ = waitNotify(ctx, d.notifyCh, connectNotifyMax)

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
	return nil
}

func waitNotify(ctx context.Context, ch <-chan struct{}, maxWait time.Duration) error {
	t := time.NewTimer(maxWait)
	defer t.Stop()
	select {
	case <-ch:
		return nil
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (d *Driver) Disconnect(_ context.Context) error {
	err := d.ble.Disconnect(d.dev.ID)
	d.mu.Lock()
	d.hwBlanked = false
	d.lastHwBri = -1
	d.dev.State.Connection = model.ConnDisconnected
	d.mu.Unlock()
	if d.hooks.OnConnChanged != nil {
		d.hooks.OnConnChanged(d.dev.ID, model.ConnDisconnected)
	}
	return err
}

func (d *Driver) writeFrame(ctx context.Context, frame []byte, note string) error {
	if d.frames != nil {
		d.frames.Record(d.dev.ID, "TX", "FFF3", frame, false, note)
	}
	if err := d.ble.Write(ctx, d.dev.ID, proto.ServiceUUID, proto.WriteCharUUID, frame, false); err != nil {
		return model.AsBridgeError(err, model.ErrGATTWriteFailed)
	}
	return nil
}

func (d *Driver) writeRetry(ctx context.Context, frame []byte, note string, attempts int) error {
	var err error
	for i := 0; i < max(1, attempts); i++ {
		if err = d.writeFrame(ctx, frame, note); err == nil {
			return nil
		}
	}
	return err
}

func (d *Driver) restoreHardwareLight(ctx context.Context, restoreBri bool) error {
	d.mu.Lock()
	wasBlanked := d.hwBlanked
	userBri := clampInt(d.dev.State.Brightness, 1, 100)
	prevHwBri := d.lastHwBri
	d.mu.Unlock()

	needBri := restoreBri && (wasBlanked || (prevHwBri >= 0 && prevHwBri != userBri))
	if !wasBlanked && !needBri {
		return nil
	}
	if wasBlanked {
		if err := d.writeFrame(ctx, proto.Power(true), "Выход из паузы вспышки (0x01 01)"); err != nil {
			return err
		}
		d.mu.Lock()
		d.hwBlanked = false
		d.mu.Unlock()
		if err := sleepCtx(ctx, interFrameDelay); err != nil {
			return err
		}
	}
	if needBri {
		lvl := uint16(userBri * 10)
		if lvl < proto.MinBrightness {
			lvl = proto.MinBrightness
		}
		if err := d.writeFrame(ctx, proto.Brightness(lvl), fmt.Sprintf("Восстановление яркости %d/1000 (0x05)", lvl)); err != nil {
			return err
		}
		d.mu.Lock()
		d.lastHwBri = userBri
		d.mu.Unlock()
		if err := sleepCtx(ctx, interFrameDelay); err != nil {
			return err
		}
	}
	return nil
}

func (d *Driver) unblankIfNeeded(ctx context.Context) error {
	return d.restoreHardwareLight(ctx, true)
}

func (d *Driver) onNotify(_ string, data []byte) {
	if d.frames != nil {
		d.frames.Record(d.dev.ID, "RX", "FFF4", data, false, "Notify")
	}
	ev, err := proto.ParseNotify(data)
	if err != nil {
		return
	}
	d.mu.Lock()
	changed := false
	if ev.Brightness != nil {
		pct := clampInt(int(math.Round(float64(*ev.Brightness)/10.0)), 0, 100)
		d.dev.State.Brightness = pct
		d.lastHwBri = pct
		changed = true
	}
	if ev.Speed != nil {
		d.dev.State.Scene.SpeedPct = clampInt(int(*ev.Speed), 0, 100)
		changed = true
	}
	if ev.MicSensitivity != nil {
		d.dev.State.HardwareMic.SensitivityPct = clampInt(int(*ev.MicSensitivity), 0, 100)
		changed = true
	}
	d.dev.State.LastSeenMs = time.Now().UnixMilli()
	st := d.dev.State.Clone()
	d.mu.Unlock()

	select {
	case d.notifyCh <- struct{}{}:
	default:
	}

	if changed && d.hooks.OnStateChanged != nil {
		d.hooks.OnStateChanged(d.dev.ID, st)
	}
}

func (d *Driver) QueryState(ctx context.Context) error {
	return d.writeRetry(ctx, proto.QueryTimers(), "Запрос таймеров (0x0C)", 2)
}

func (d *Driver) SetPower(ctx context.Context, on bool) error {
	if err := d.writeFrame(ctx, proto.Power(on), "Питание (0x01)"); err != nil {
		return err
	}
	d.mu.Lock()
	d.hwBlanked = false
	d.dev.State.Power = on
	userBri := clampInt(d.dev.State.Brightness, 1, 100)
	needBri := on && d.lastHwBri >= 0 && d.lastHwBri != userBri
	d.mu.Unlock()
	if needBri {
		if err := sleepCtx(ctx, interFrameDelay); err != nil {
			return err
		}
		lvl := uint16(userBri * 10)
		if lvl < proto.MinBrightness {
			lvl = proto.MinBrightness
		}
		if err := d.writeFrame(ctx, proto.Brightness(lvl), fmt.Sprintf("Восстановление яркости %d/1000 (0x05)", lvl)); err != nil {
			return err
		}
		d.mu.Lock()
		d.lastHwBri = userBri
		d.mu.Unlock()
	}
	return nil
}

func (d *Driver) SetBrightness(ctx context.Context, pct int) error {
	pct = clampInt(pct, 0, 100)
	lvl := uint16(pct * 10)
	if lvl < proto.MinBrightness {
		lvl = proto.MinBrightness
	}
	if err := d.writeFrame(ctx, proto.Brightness(lvl), fmt.Sprintf("Яркость %d/1000 (0x05)", lvl)); err != nil {
		return err
	}
	d.mu.Lock()
	d.dev.State.Brightness = pct
	d.lastHwBri = pct
	d.mu.Unlock()
	return nil
}

// SetColor applies perceptual LED gamma correction and encodes 0x04.
// Physical channel ordering is handled in hardware via cmd 0x02 (set on Connect/ApplyConfig)
// so static colors and built-in running-gradient scenes share one consistent wire order.
func (d *Driver) SetColor(ctx context.Context, r, g, b byte, _ int) error {
	if err := d.unblankIfNeeded(ctx); err != nil {
		return err
	}
	gr, gg, gb := colororder.GammaCorrectRGB(r, g, b)
	h, s := proto.RGBToHSV(gr, gg, gb)
	frame := proto.ColorHSVRGB(h, s, gr, gg, gb)
	if err := d.writeFrame(ctx, frame, "Цвет HSV+RGB (0x04)"); err != nil {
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

// streamColorInternal drives real-time software scenes (0x04) and phone-mic streaming (0x09).
// ST17Hxx 0x04/0x09 frames have no V (brightness) field and treat S=0 as 100% pure white!
// Therefore:
//   - (0,0,0) blanks via Power(false) (0x01 00) without touching DeviceState.Power;
//   - dimmed colors preserve full chromaticity (H,S) in 0x04/0x09 and drive brightness envelope via 0x05.
func (d *Driver) streamColorInternal(ctx context.Context, r, g, b byte, phoneMic bool) error {
	if r == 0 && g == 0 && b == 0 {
		d.mu.Lock()
		alreadyBlanked := d.hwBlanked
		d.mu.Unlock()
		if alreadyBlanked {
			return nil
		}
		if err := d.writeFrame(ctx, proto.Power(false), "Пауза вспышки (0x01 00)"); err != nil {
			return err
		}
		d.mu.Lock()
		d.hwBlanked = true
		d.mu.Unlock()
		return nil
	}

	maxC := max(r, max(g, b))
	envPct := clampInt(int(math.Round(float64(maxC)*100.0/255.0)), 1, 100)
	scale := 255.0 / float64(maxC)
	nr := byte(clampInt(int(math.Round(float64(r)*scale)), 0, 255))
	ng := byte(clampInt(int(math.Round(float64(g)*scale)), 0, 255))
	nb := byte(clampInt(int(math.Round(float64(b)*scale)), 0, 255))

	gr, gg, gb := colororder.GammaCorrectRGB(nr, ng, nb)
	h, s := proto.RGBToHSV(gr, gg, gb)

	d.mu.Lock()
	wasBlanked := d.hwBlanked
	userBri := clampInt(d.dev.State.Brightness, 5, 100)
	prevHwBri := d.lastHwBri
	d.mu.Unlock()

	if wasBlanked {
		if err := d.writeFrame(ctx, proto.Power(true), "Вспышка (0x01 01)"); err != nil {
			return err
		}
		d.mu.Lock()
		d.hwBlanked = false
		d.mu.Unlock()
		if err := sleepCtx(ctx, 35*time.Millisecond); err != nil {
			return err
		}
	}

	var frame []byte
	var note string
	if phoneMic {
		frame = proto.PhoneMicColor(h, s, gr, gg, gb)
		note = "Светомузыка телефона (0x09)"
	} else {
		frame = proto.ColorHSVRGB(h, s, gr, gg, gb)
		note = "Плавная сцена (0x04)"
	}
	if err := d.writeFrame(ctx, frame, note); err != nil {
		return err
	}

	targetBri := clampInt(int(math.Round(float64(userBri)*float64(envPct)/100.0)), 1, 100)
	diff := targetBri - prevHwBri
	if diff < 0 {
		diff = -diff
	}
	if prevHwBri < 0 || diff >= 5 {
		if err := sleepCtx(ctx, 35*time.Millisecond); err != nil {
			return err
		}
		lvl := uint16(targetBri * 10)
		if lvl < proto.MinBrightness {
			lvl = proto.MinBrightness
		}
		if err := d.writeFrame(ctx, proto.Brightness(lvl), fmt.Sprintf("Огибающая яркости %d/1000 (0x05)", lvl)); err != nil {
			return err
		}
		d.mu.Lock()
		d.lastHwBri = targetBri
		d.mu.Unlock()
	}
	return nil
}

// StreamSoftColor sends a software-animated RGB color frame without changing ActiveMode.
func (d *Driver) StreamSoftColor(ctx context.Context, r, g, b byte) error {
	return d.streamColorInternal(ctx, r, g, b, false)
}

// PreparePhoneMic switches Star Lighting into phone-microphone streaming mode (0x0F=00).
func (d *Driver) PreparePhoneMic(ctx context.Context) error {
	if err := d.unblankIfNeeded(ctx); err != nil {
		return err
	}
	return d.writeFrame(ctx, proto.HardwareMicSource(false), "Микрофон телефона (0x0F 00)")
}

// StreamPhoneMicColor streams a real-time audio-reactive color frame using cmd 0x09.
func (d *Driver) StreamPhoneMicColor(ctx context.Context, r, g, b byte) error {
	return d.streamColorInternal(ctx, r, g, b, true)
}

// SetCCT synthesizes calibrated 6500K..2700K white for 3-wire RGB fairy lights via
// 0x04 + (when needed, after a 40 ms gap) 0x05 instead of raw 0x13 (whose 360° wraps to cold blue).
func (d *Driver) SetCCT(ctx context.Context, warmthPct, whiteLevelPct int) error {
	if err := d.restoreHardwareLight(ctx, false); err != nil {
		return err
	}
	warmthPct = clampInt(warmthPct, 0, 100)
	whiteLevelPct = clampInt(whiteLevelPct, 0, 100)

	d.mu.Lock()
	wasWhite := d.dev.State.ActiveMode == model.ModeWhiteCCT
	prevHwBri := d.lastHwBri
	d.mu.Unlock()

	lr, lg, lb := colororder.WarmthToLinearRGB(warmthPct)
	h, s := proto.RGBToHSV(lr, lg, lb)
	if err := d.writeFrame(ctx, proto.ColorHSVRGB(h, s, lr, lg, lb), fmt.Sprintf("Белый %d%% (0x04)", warmthPct)); err != nil {
		return err
	}

	needBri := whiteLevelPct > 0 && (!wasWhite || whiteLevelPct != prevHwBri)
	if needBri {
		if err := sleepCtx(ctx, interFrameDelay); err != nil {
			return err
		}
		lvl := uint16(max(proto.MinBrightness, whiteLevelPct*10))
		if err := d.writeFrame(ctx, proto.Brightness(lvl), fmt.Sprintf("Яркость белого %d/1000 (0x05)", lvl)); err != nil {
			return err
		}
		d.mu.Lock()
		d.lastHwBri = whiteLevelPct
		d.mu.Unlock()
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
	if err := d.unblankIfNeeded(ctx); err != nil {
		return err
	}
	d.mu.Lock()
	sc := d.dev.State.Scene
	d.mu.Unlock()

	if req.NativeID != nil {
		sc.NativeID = *req.NativeID
		sc.SceneID = fmt.Sprintf("n%d", sc.NativeID)
		frame, err := proto.Scene(sc.NativeID)
		if err != nil {
			return model.NewError(model.ErrInvalidParams, err.Error())
		}
		if err := d.writeFrame(ctx, frame, fmt.Sprintf("Сцена #%d (0x06)", sc.NativeID)); err != nil {
			return err
		}
	}
	if req.SpeedPct != nil {
		sc.SpeedPct = clampInt(*req.SpeedPct, 0, 100)
		if err := d.writeFrame(ctx, proto.Speed(uint8(sc.SpeedPct)), fmt.Sprintf("Скорость %d%% (0x08)", sc.SpeedPct)); err != nil {
			return err
		}
	}
	if req.DirectionForward != nil {
		sc.DirectionForward = *req.DirectionForward
		if err := d.writeFrame(ctx, proto.Direction(sc.DirectionForward), "Направление (0x07)"); err != nil {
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
	return model.NewError(model.ErrUnsupportedCap, "palettes are not supported by Star Lighting")
}

func (d *Driver) SetPreset(context.Context, int) error {
	return model.NewError(model.ErrUnsupportedCap, "device presets are not supported by Star Lighting")
}

func (d *Driver) SetSegments(context.Context, bool, []int) error {
	return model.NewError(model.ErrUnsupportedCap, "segments are not supported by Star Lighting")
}

func (d *Driver) SetHardwareMic(ctx context.Context, req driver.MicReq) error {
	if err := d.unblankIfNeeded(ctx); err != nil {
		return err
	}
	d.mu.Lock()
	mic := d.dev.State.HardwareMic
	sc := d.dev.State.Scene
	d.mu.Unlock()

	if req.Enabled != nil {
		mic.Enabled = *req.Enabled
	}
	if req.NativeEffectID != nil {
		mic.NativeEffectID = clampInt(*req.NativeEffectID, int(proto.MicModeEnergy), int(proto.MicModeScroll))
		mic.EffectID = fmt.Sprintf("m%d", mic.NativeEffectID)
	}
	if mic.NativeEffectID == 0 {
		mic.NativeEffectID = int(proto.MicModeEnergy)
		mic.EffectID = "m1"
	}
	if req.SensitivityPct != nil {
		mic.SensitivityPct = clampInt(*req.SensitivityPct, 0, 100)
	}

	if !mic.Enabled && req.Enabled != nil {
		if err := d.writeFrame(ctx, proto.HardwareMicSource(false), "Выкл аппаратного микрофона (0x0F 00)"); err != nil {
			return err
		}
		if sc.NativeID > 0 && sc.NativeID < 900 {
			nid := sc.NativeID
			return d.SetScene(ctx, driver.SceneReq{NativeID: &nid})
		}
		d.mu.Lock()
		d.dev.State.HardwareMic.Enabled = false
		d.dev.State.ActiveMode = model.ModeColor
		d.mu.Unlock()
		return nil
	}

	onlySens := req.SensitivityPct != nil && req.Enabled == nil && req.NativeEffectID == nil
	if !onlySens {
		if err := d.writeFrame(ctx, proto.HardwareMicSource(true), "Аппаратный микрофон (0x0F 01)"); err != nil {
			return err
		}
		modeCmd, err := proto.HardwareMicModeCmd(proto.HardwareMicMode(mic.NativeEffectID))
		if err != nil {
			return model.NewError(model.ErrInvalidParams, err.Error())
		}
		if err := d.writeFrame(ctx, modeCmd, fmt.Sprintf("Режим микрофона #%d (0x11)", mic.NativeEffectID)); err != nil {
			return err
		}
	}
	if err := d.writeFrame(ctx, proto.HardwareMicSensitivity(uint8(mic.SensitivityPct)), fmt.Sprintf("Чувствительность %d%% (0x12)", mic.SensitivityPct)); err != nil {
		return err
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
	d.mu.Unlock()

	if patch.ColorOrder != nil {
		norm, err := colororder.Validate(*patch.ColorOrder)
		if err != nil {
			return model.NewError(model.ErrInvalidParams, err.Error())
		}
		cfg.ColorOrder = norm
	}
	if patch.LEDCount != nil {
		cfg.LEDCount = clampInt(*patch.LEDCount, proto.MinPixelCount, proto.MaxPixelCount)
	}
	if patch.Timers != nil {
		cfg.Timers = append([]model.TimerConfig(nil), patch.Timers...)
	}

	if connected {
		if patch.ColorOrder != nil {
			if frame, err := proto.SetColorOrder(hwColorOrder(cfg.ColorOrder)); err == nil {
				if err := d.writeFrame(ctx, frame, fmt.Sprintf("Аппаратный порядок %s (0x02)", cfg.ColorOrder)); err != nil {
					return err
				}
			}
		}
		if patch.LEDCount != nil {
			frame, err := proto.SetPixelCount(uint16(cfg.LEDCount))
			if err != nil {
				return model.NewError(model.ErrInvalidParams, err.Error())
			}
			if err := d.writeFrame(ctx, frame, fmt.Sprintf("Число точек %d (0x03)", cfg.LEDCount)); err != nil {
				return err
			}
		}
		if patch.Timers != nil {
			for _, tm := range cfg.Timers {
				h, m := parseHHMM(tm.Time)
				mask := daysToMask(tm.Days)
				if err := d.writeFrame(ctx, proto.SetTimer(tm.On, tm.Enabled, mask, h, m), "Таймер (0x0D)"); err != nil {
					return err
				}
			}
		}
	}

	d.mu.Lock()
	d.dev.Config = cfg
	d.mu.Unlock()
	return nil
}

// SendRawChannels drives raw physical RGB channels directly by temporarily setting
// hardware order to 1:1 RGB (0x02 01) before lighting the raw wire channel.
func (d *Driver) SendRawChannels(ctx context.Context, raw [4]byte) error {
	if err := d.unblankIfNeeded(ctx); err != nil {
		return err
	}
	if ordFrame, err := proto.SetColorOrder(proto.OrderRGB); err == nil {
		_ = d.writeFrame(ctx, ordFrame, "Мастер профиля: 1:1 RGB (0x02 01)")
		_ = sleepCtx(ctx, interFrameDelay)
	}
	r, g, b := raw[0], raw[1], raw[2]
	if raw[3] > 0 && r == 0 && g == 0 && b == 0 {
		r, g, b = raw[3], raw[3], raw[3]
	}
	h, s := proto.RGBToHSV(r, g, b)
	return d.writeFrame(ctx, proto.ColorHSVRGB(h, s, r, g, b), "Мастер профиля: сырой канал (0x04)")
}

func (d *Driver) RestoreState(ctx context.Context, saved model.DeviceState) error {
	d.mu.Lock()
	savedOrder := d.dev.Config.ColorOrder
	d.mu.Unlock()
	if ordFrame, err := proto.SetColorOrder(hwColorOrder(savedOrder)); err == nil {
		_ = d.writeFrame(ctx, ordFrame, fmt.Sprintf("Восстановление порядка %s (0x02)", colororder.Normalize(savedOrder, false)))
		_ = sleepCtx(ctx, interFrameDelay)
	}
	if !saved.Power {
		return d.SetPower(ctx, false)
	}
	switch saved.ActiveMode {
	case model.ModeScene:
		if saved.Scene.NativeID > 0 && saved.Scene.NativeID < 900 {
			nid := saved.Scene.NativeID
			spd := saved.Scene.SpeedPct
			return d.SetScene(ctx, driver.SceneReq{NativeID: &nid, SpeedPct: &spd})
		}
		_ = d.SetBrightness(ctx, saved.Brightness)
		return d.SetColor(ctx, saved.Color.R, saved.Color.G, saved.Color.B, 0)
	case model.ModeWhiteCCT:
		return d.SetCCT(ctx, saved.CCT.WarmthPct, saved.CCT.WhiteLevelPct)
	case model.ModeHardwareMic:
		en := true
		nid := saved.HardwareMic.NativeEffectID
		sens := saved.HardwareMic.SensitivityPct
		return d.SetHardwareMic(ctx, driver.MicReq{Enabled: &en, NativeEffectID: &nid, SensitivityPct: &sens})
	default:
		_ = d.SetBrightness(ctx, saved.Brightness)
		_ = sleepCtx(ctx, interFrameDelay)
		return d.SetColor(ctx, saved.Color.R, saved.Color.G, saved.Color.B, 0)
	}
}

func (d *Driver) CaptureDump(ctx context.Context) (any, error) {
	gatt, err := d.ble.InspectGatt(ctx, d.dev.ID)
	if err != nil || gatt == nil {
		gatt = &model.GattTree{MTU: d.mtu, Services: []model.GattService{}}
	}
	adv := model.AdvInfoDiag{MAC: d.dev.ID, Name: d.dev.Name, CompanyID: "—", ServiceData: "—", ManufacturerData: "15 35"}
	if d.advDiag != nil {
		adv = *d.advDiag
	}
	var frames []model.DiagFrame
	if d.frames != nil {
		frames = d.frames.ForDevice(d.dev.ID, 50)
	}
	return model.BleDump{
		Schema:     "garland.gattDump/1",
		CapturedAt: time.Now().UTC().Format(time.RFC3339),
		Device: model.BleDumpDevice{
			ID:          d.dev.ID,
			Name:        d.dev.Name,
			Family:      d.dev.Family,
			SubProtocol: d.dev.SubProtocol,
			Model:       d.dev.Model,
		},
		Advertisement: adv,
		Gatt:          *gatt,
		Frames:        frames,
	}, nil
}

func parseHHMM(s string) (byte, byte) {
	parts := strings.Split(strings.TrimSpace(s), ":")
	if len(parts) != 2 {
		return 0, 0
	}
	h, _ := strconv.Atoi(parts[0])
	m, _ := strconv.Atoi(parts[1])
	return byte(clampInt(h, 0, 23)), byte(clampInt(m, 0, 59))
}

func daysToMask(days string) byte {
	switch days {
	case "weekdays":
		return 0x9F // repeat + Mon..Fri
	case "weekends":
		return 0xE0 // repeat + Sat..Sun
	default:
		return 0xFF // repeat + all 7 days
	}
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
