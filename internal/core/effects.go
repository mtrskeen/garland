package core

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/mtrskeen/garland/internal/driver"
	"github.com/mtrskeen/garland/internal/model"
)

const softAnimTick = 90 * time.Millisecond

var softSceneStops = map[int][]model.RGB{
	model.SoftSceneSunset: {
		{R: 255, G: 175, B: 120}, // warm peach
		{R: 255, G: 138, B: 170}, // soft rose
		{R: 196, G: 152, B: 255}, // pastel lavender
		{R: 255, G: 196, B: 148}, // apricot glow
	},
	model.SoftSceneLavender: {
		{R: 176, G: 156, B: 255}, // soft lavender
		{R: 214, G: 184, B: 255}, // misty lilac
		{R: 148, G: 205, B: 255}, // ice sky
		{R: 190, G: 168, B: 255}, // twilight mist
	},
	model.SoftSceneAurora: {
		{R: 130, G: 242, B: 206}, // pastel mint
		{R: 134, G: 202, B: 255}, // soft aqua
		{R: 196, G: 164, B: 255}, // pastel violet
		{R: 144, G: 232, B: 218}, // pale teal
	},
	model.SoftSceneSakura: {
		{R: 255, G: 184, B: 206}, // sakura pink
		{R: 255, G: 224, B: 216}, // warm petal ivory
		{R: 255, G: 164, B: 150}, // blush coral
		{R: 255, G: 202, B: 218}, // soft blossom
	},
}

var phoneMicPastelStops = []model.RGB{
	{R: 255, G: 176, B: 132},
	{R: 255, G: 142, B: 186},
	{R: 180, G: 158, B: 255},
	{R: 132, G: 238, B: 206},
	{R: 138, G: 204, B: 255},
	{R: 255, G: 210, B: 136},
}

// IsSoftScene reports whether nativeID belongs to the software animation engine (901..906).
func IsSoftScene(nativeID int) bool {
	return nativeID >= model.SoftSceneSunset && nativeID <= model.SoftSceneStrobe
}

// IsPhoneMicEffect reports whether nativeEffectID uses phone-microphone audio streaming.
func IsPhoneMicEffect(nativeEffectID int) bool {
	return nativeEffectID >= model.PhoneMicStrobe && nativeEffectID <= model.PhoneMicPastel
}

// stopSoftEffects cancels any active software animation or phone-mic stream on rt,
// and stops Android AudioRecord if no other device needs the phone microphone.
func (e *Engine) stopSoftEffects(rt *deviceRuntime) {
	if rt == nil {
		return
	}
	rt.mu.Lock()
	cancel := rt.animCancel
	rt.animCancel = nil
	wasPhone := rt.phoneMicActive || rt.phoneMicPending
	rt.phoneMicActive = false
	rt.phoneMicPending = false
	rt.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if wasPhone {
		e.maybeStopAudioCapture()
	}
}

func (e *Engine) maybeStopAudioCapture() {
	e.mu.RLock()
	anyActive := false
	for _, rt := range e.devices {
		rt.mu.Lock()
		if rt.phoneMicActive || rt.phoneMicPending {
			anyActive = true
		}
		rt.mu.Unlock()
		if anyActive {
			break
		}
	}
	audio := e.audio
	e.mu.RUnlock()

	if !anyActive && audio != nil {
		_ = audio.Stop()
	}
}

// evalSoftSceneColor computes the smooth RGB frame for a software pastel scene at phase (0..∞).
func evalSoftSceneColor(nativeID int, phase float64) model.RGB {
	if nativeID == model.SoftSceneCandle {
		// Organic warm candle glow: overlapping low-frequency sines with warm amber tint.
		w := 0.72 + 0.16*math.Sin(phase*2.1) + 0.08*math.Sin(phase*5.3+1.1) + 0.04*math.Sin(phase*9.7+2.4)
		if w < 0.42 {
			w = 0.42
		}
		if w > 1.0 {
			w = 1.0
		}
		r := byte(math.Round(255.0 * w))
		g := byte(math.Round(168.0 * w * (0.90 + 0.10*w)))
		b := byte(math.Round(86.0 * w * w))
		return model.RGB{R: r, G: g, B: b}
	}
	stops := softSceneStops[nativeID]
	if len(stops) == 0 {
		stops = softSceneStops[model.SoftSceneSunset]
	}
	n := float64(len(stops))
	pos := math.Mod(phase, n)
	if pos < 0 {
		pos += n
	}
	i0 := int(pos) % len(stops)
	i1 := (i0 + 1) % len(stops)
	frac := pos - math.Floor(pos)
	// Cosine ease-in-out for silky smooth transitions.
	smooth := 0.5 - 0.5*math.Cos(frac*math.Pi)
	c0, c1 := stops[i0], stops[i1]
	lerp := func(a, b byte) byte {
		return byte(math.Round(float64(a) + (float64(b)-float64(a))*smooth))
	}
	return model.RGB{
		R: lerp(c0.R, c1.R),
		G: lerp(c0.G, c1.G),
		B: lerp(c0.B, c1.B),
	}
}

func (e *Engine) startSoftScene(ctx context.Context, rt *deviceRuntime, req driver.SceneReq) error {
	e.stopSoftEffects(rt)

	rt.mu.Lock()
	sc := rt.dev.State.Scene
	if req.NativeID != nil {
		sc.NativeID = *req.NativeID
		sc.SceneID = fmt.Sprintf("n%d", sc.NativeID)
	}
	if req.SpeedPct != nil {
		sc.SpeedPct = clampIntCore(*req.SpeedPct, 1, 100)
	}
	if req.Paused != nil {
		sc.Paused = *req.Paused
	}
	if req.DirectionForward != nil {
		sc.DirectionForward = *req.DirectionForward
	}
	rt.dev.State.Power = true
	rt.dev.State.ActiveMode = model.ModeScene
	rt.dev.State.Scene = sc
	rt.dev.State.HardwareMic.Enabled = false
	animCtx, cancel := context.WithCancel(context.Background())
	rt.animCancel = cancel
	nativeID := sc.NativeID
	rt.mu.Unlock()

	// Send first frame immediately so UI feels instant.
	if nativeID == model.SoftSceneStrobe {
		rt.mu.Lock()
		c := rt.dev.State.Color
		rt.mu.Unlock()
		if c.R == 0 && c.G == 0 && c.B == 0 {
			c = model.RGB{R: 255, G: 255, B: 255}
		}
		_ = e.sendSoftColor(ctx, rt, c.R, c.G, c.B, false)
	} else {
		first := evalSoftSceneColor(nativeID, 0)
		_ = e.sendSoftColor(ctx, rt, first.R, first.G, first.B, false)
	}

	go func() {
		ticker := time.NewTicker(softAnimTick)
		defer ticker.Stop()
		phase := 0.0
		strobeLit := true
		var nextToggle time.Time
		for {
			select {
			case <-animCtx.Done():
				return
			case <-ticker.C:
				rt.mu.Lock()
				ready := rt.dev.State.Connection == model.ConnReady && rt.dev.State.Power && rt.dev.State.ActiveMode == model.ModeScene
				paused := rt.dev.State.Scene.Paused
				speed := rt.dev.State.Scene.SpeedPct
				curID := rt.dev.State.Scene.NativeID
				fwd := rt.dev.State.Scene.DirectionForward
				col := rt.dev.State.Color
				rt.mu.Unlock()

				if !ready || curID != nativeID {
					return
				}
				if paused {
					continue
				}
				var rgb model.RGB
				if nativeID == model.SoftSceneStrobe {
					now := time.Now()
					// Speed 1..100 maps to half-period 450 ms (slow) .. 90 ms (fast).
					halfPeriod := time.Duration(450-int(math.Round(3.6*float64(clampIntCore(speed, 1, 100))))) * time.Millisecond
					if halfPeriod < 90*time.Millisecond {
						halfPeriod = 90 * time.Millisecond
					}
					if nextToggle.IsZero() {
						nextToggle = now.Add(halfPeriod)
					}
					if !now.Before(nextToggle) {
						strobeLit = !strobeLit
						nextToggle = now.Add(halfPeriod)
					}
					if strobeLit {
						if col.R == 0 && col.G == 0 && col.B == 0 {
							col = model.RGB{R: 255, G: 255, B: 255}
						}
						rgb = col
					} else {
						rgb = model.RGB{R: 0, G: 0, B: 0}
					}
				} else {
					// Speed 1..100 maps to gentle 0.025 .. 0.20 phase step per 90ms tick (~1.8s..14s per color stop).
					step := 0.025 + 0.175*(float64(clampIntCore(speed, 1, 100))/100.0)
					if !fwd {
						step = -step
					}
					phase += step
					rgb = evalSoftSceneColor(nativeID, phase)
				}
				tctx, tcancel := context.WithTimeout(animCtx, 300*time.Millisecond)
				_ = e.sendSoftColor(tctx, rt, rgb.R, rgb.G, rgb.B, false)
				tcancel()
			}
		}
	}()

	e.emitState(rt)
	_ = e.persistDevices()
	return nil
}

func (e *Engine) sendSoftColor(ctx context.Context, rt *deviceRuntime, r, g, b byte, phoneMic bool) error {
	key := "soft:anim"
	if phoneMic {
		key = "phone:mic"
	}
	return rt.queue.EnqueueCoalesced(ctx, key, false, func(c context.Context) error {
		if streamer, ok := rt.drv.(driver.SoftColorStreamer); ok {
			if phoneMic {
				return streamer.StreamPhoneMicColor(c, r, g, b)
			}
			return streamer.StreamSoftColor(c, r, g, b)
		}
		return rt.drv.SetColor(c, r, g, b, 0)
	})
}

func (e *Engine) setPhoneMic(ctx context.Context, rt *deviceRuntime, req driver.MicReq) error {
	rt.mu.Lock()
	mic := rt.dev.State.HardwareMic
	if req.Enabled != nil {
		mic.Enabled = *req.Enabled
	}
	if req.NativeEffectID != nil {
		mic.NativeEffectID = *req.NativeEffectID
		mic.EffectID = fmt.Sprintf("m%d", mic.NativeEffectID)
	}
	if req.SensitivityPct != nil {
		mic.SensitivityPct = clampIntCore(*req.SensitivityPct, 1, 100)
	}
	if req.PrimaryColor != nil {
		c := *req.PrimaryColor
		mic.PrimaryColor = &c
	}
	if req.SecondaryColor != nil {
		c := *req.SecondaryColor
		mic.SecondaryColor = &c
	}
	if mic.PrimaryColor == nil {
		mic.PrimaryColor = &model.RGB{R: 255, G: 95, B: 87}
	}
	rt.dev.State.HardwareMic = mic
	rt.mu.Unlock()

	if !mic.Enabled {
		if req.Enabled != nil {
			e.stopSoftEffects(rt)
			rt.mu.Lock()
			rt.dev.State.HardwareMic.Enabled = false
			if rt.dev.State.ActiveMode == model.ModeHardwareMic {
				rt.dev.State.ActiveMode = model.ModeColor
			}
			restoreLight := rt.dev.State.Power && rt.dev.State.Connection == model.ConnReady
			col := rt.dev.State.Color
			rt.mu.Unlock()
			if restoreLight {
				// Restore static color so a Star Lighting strip blanked between strobe beats
				// unblanks cleanly via Power(true) + Brightness + Color instead of staying dark.
				_ = rt.queue.EnqueueOrdered(ctx, func(c context.Context) error {
					return rt.drv.SetColor(c, col.R, col.G, col.B, 0)
				})
			}
		}
		e.emitState(rt)
		_ = e.persistDevices()
		return nil
	}

	// Stop any running pastel animation before switching into phone-mic streaming.
	rt.mu.Lock()
	if rt.animCancel != nil {
		rt.animCancel()
		rt.animCancel = nil
	}
	alreadyActive := rt.phoneMicActive
	rt.mu.Unlock()

	if !alreadyActive {
		if e.audio != nil {
			if err := e.audio.Start(); err != nil {
				rt.mu.Lock()
				rt.phoneMicPending = true
				rt.phoneMicActive = false
				rt.mu.Unlock()
				return err
			}
		}
		if streamer, ok := rt.drv.(driver.SoftColorStreamer); ok {
			_ = rt.queue.EnqueueOrdered(ctx, func(c context.Context) error {
				return streamer.PreparePhoneMic(c)
			})
		}
	}

	rt.mu.Lock()
	rt.phoneMicActive = true
	rt.phoneMicPending = false
	rt.dev.State.Power = true
	rt.dev.State.ActiveMode = model.ModeHardwareMic
	rt.dev.State.HardwareMic = mic
	rt.mu.Unlock()

	e.emitState(rt)
	_ = e.persistDevices()
	return nil
}

// OnMicPermissionResult is called by Android after the RECORD_AUDIO runtime permission dialog closes.
func (e *Engine) OnMicPermissionResult(granted bool) {
	e.mu.RLock()
	var pending []*deviceRuntime
	for _, rt := range e.devices {
		rt.mu.Lock()
		if rt.phoneMicPending {
			pending = append(pending, rt)
		}
		rt.mu.Unlock()
	}
	audio := e.audio
	e.mu.RUnlock()

	if len(pending) == 0 {
		return
	}
	if !granted {
		for _, rt := range pending {
			rt.mu.Lock()
			rt.phoneMicPending = false
			rt.dev.State.HardwareMic.Enabled = false
			if rt.dev.State.ActiveMode == model.ModeHardwareMic {
				rt.dev.State.ActiveMode = model.ModeColor
			}
			rt.mu.Unlock()
			e.emitState(rt)
		}
		return
	}
	if audio != nil {
		if err := audio.Start(); err != nil {
			for _, rt := range pending {
				rt.mu.Lock()
				rt.phoneMicPending = false
				rt.phoneMicActive = false
				rt.dev.State.HardwareMic.Enabled = false
				if rt.dev.State.ActiveMode == model.ModeHardwareMic {
					rt.dev.State.ActiveMode = model.ModeColor
				}
				rt.mu.Unlock()
				e.emitState(rt)
			}
			e.maybeStopAudioCapture()
			return
		}
	}
	for _, rt := range pending {
		if streamer, ok := rt.drv.(driver.SoftColorStreamer); ok {
			_ = rt.queue.EnqueueOrdered(context.Background(), func(c context.Context) error {
				return streamer.PreparePhoneMic(c)
			})
		}
		rt.mu.Lock()
		rt.phoneMicPending = false
		rt.phoneMicActive = true
		rt.dev.State.Power = true
		rt.dev.State.ActiveMode = model.ModeHardwareMic
		rt.dev.State.HardwareMic.Enabled = true
		rt.mu.Unlock()
		e.emitState(rt)
	}
}

// OnPhoneAudioFrame receives a 15-20 Hz in-memory audio envelope (level 0..1000) and beat flag
// from Android MicBridge and updates all devices currently in phone-microphone mode.
func (e *Engine) OnPhoneAudioFrame(level int, beat bool) {
	if level < 0 {
		level = 0
	}
	if level > 1000 {
		level = 1000
	}
	now := time.Now()

	e.mu.RLock()
	var active []*deviceRuntime
	for _, rt := range e.devices {
		rt.mu.Lock()
		if rt.phoneMicActive && rt.dev.State.Connection == model.ConnReady && rt.dev.State.Power {
			active = append(active, rt)
		}
		rt.mu.Unlock()
	}
	e.mu.RUnlock()

	for _, rt := range active {
		rt.mu.Lock()
		mic := rt.dev.State.HardwareMic
		col := model.RGB{R: 255, G: 95, B: 87}
		if mic.PrimaryColor != nil {
			col = *mic.PrimaryColor
		}
		sens := 0.45 + 1.55*(float64(clampIntCore(mic.SensitivityPct, 1, 100))/100.0)
		scaled := math.Min(1.0, (float64(level)/1000.0)*sens)

		var out model.RGB
		switch mic.NativeEffectID {
		case model.PhoneMicStrobe:
			// Crisp flash in selected color on beat/peak, cleanly blanked in silence.
			if beat || (level > 120 && scaled > 0.78) {
				rt.strobeUntil = now.Add(110 * time.Millisecond)
			}
			if now.Before(rt.strobeUntil) {
				out = col
			} else {
				out = model.RGB{R: 0, G: 0, B: 0}
			}
		case model.PhoneMicPulse:
			// Smooth loudness-driven brightness pulse of selected color.
			gain := math.Max(0.06, scaled)
			if beat {
				gain = 1.0
			}
			out = model.RGB{
				R: byte(math.Round(float64(col.R) * gain)),
				G: byte(math.Round(float64(col.G) * gain)),
				B: byte(math.Round(float64(col.B) * gain)),
			}
		case model.PhoneMicPastel:
			// Advance to next pastel shade on beat and modulate smoothly with loudness.
			if beat {
				rt.pastelIdx = (rt.pastelIdx + 1) % len(phoneMicPastelStops)
			}
			base := phoneMicPastelStops[rt.pastelIdx%len(phoneMicPastelStops)]
			gain := 0.35 + 0.65*scaled
			if beat {
				gain = 1.0
			}
			out = model.RGB{
				R: byte(math.Round(float64(base.R) * gain)),
				G: byte(math.Round(float64(base.G) * gain)),
				B: byte(math.Round(float64(base.B) * gain)),
			}
		default:
			rt.mu.Unlock()
			continue
		}
		rt.mu.Unlock()

		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		_ = e.sendSoftColor(ctx, rt, out.R, out.G, out.B, true)
		cancel()
	}
}

func clampIntCore(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
