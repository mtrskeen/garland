package core

import (
	"fmt"
	"strings"
	"time"

	"github.com/mtrskeen/garland/internal/colororder"
	"github.com/mtrskeen/garland/internal/driver"
	"github.com/mtrskeen/garland/internal/driver/banlanx"
	"github.com/mtrskeen/garland/internal/driver/starlight"
	"github.com/mtrskeen/garland/internal/driver/wled"
	"github.com/mtrskeen/garland/internal/driver/zengge"
	"github.com/mtrskeen/garland/internal/model"
	"github.com/mtrskeen/garland/internal/store"
)

func buildDeviceFromDiscovered(d model.DiscoveredDevice, pack *model.ScenePack) *model.Device {
	if pack == nil {
		pack = model.DefaultScenePack()
	}
	now := time.Now().UnixMilli()
	rssi := d.RSSI
	name := strings.TrimSpace(d.Name)
	if name == "" {
		name = defaultFamilyLabel(d.Family)
	}

	dev := &model.Device{
		ID:          d.Address,
		Name:        name,
		Family:      d.Family,
		Model:       d.Model,
		SubProtocol: d.SubProtocol,
		Catalog:     pack.CatalogForSubProtocol(d.SubProtocol),
	}

	switch d.Family {
	case model.FamilyZengge:
		isSym := d.SubProtocol == "zengge_symphony"
		isIot := d.SubProtocol == "zengge_iotbt"
		dev.Caps = model.DeviceCapabilities{
			Transport:             model.TransportBLE,
			SupportsRGB:           true,
			SupportsWhite:         !isSym,
			SupportsCCT:           !isSym,
			SupportsColorSlots:    1,
			SupportsSpeed:         true,
			SupportsDirection:     isSym,
			SupportsHardwareMic:   isSym || isIot || d.SubProtocol == "zengge_classic",
			SupportsMicColor:      isSym || isIot,
			SupportsMicBrightness: isSym || isIot,
			SupportsStateReadback: true,
			MinWriteIntervalMs:    50,
			ChannelsCount:         1,
		}
		dev.Config = model.DeviceConfig{
			ColorOrder:   "RGB",
			LEDCount:     100,
			OnPowerState: "last",
		}
		dev.ConfigOptions = model.ConfigOptions{
			ColorOrders:   append([]string(nil), colororder.RGBOrders...),
			LEDRange:      []int{1, 2000},
			OnPowerStates: []string{"on", "off", "last"},
		}
		dev.State = model.DefaultState(&model.TransportMeta{Kind: "ble", MAC: d.Address, RSSI: &rssi})
		dev.State.RSSI = &rssi
		dev.State.LastSeenMs = now

	case model.FamilyBanlanX:
		isGen4 := d.SubProtocol == "banlanx_gen4"
		isGen2 := d.SubProtocol == "banlanx_gen2"
		hasMic := !strings.EqualFold(d.Model, "SP621E") && !strings.EqualFold(d.Model, "SP623E") && !strings.EqualFold(d.Model, "SP624E")
		hasWhite := isGen4 || strings.EqualFold(d.Model, "SP617E") || strings.EqualFold(d.Model, "SP614E")
		chCount := 1
		if strings.EqualFold(d.Model, "SP601E") {
			chCount = 2
		} else if strings.EqualFold(d.Model, "SP602E") {
			chCount = 4
		} else if strings.EqualFold(d.Model, "SP608E") {
			chCount = 8
		}
		dev.Caps = model.DeviceCapabilities{
			Transport:                 model.TransportBLE,
			SupportsRGB:               true,
			SupportsWhite:             hasWhite,
			SupportsCCT:               isGen4,
			SupportsColorSlots:        1,
			SupportsSpeed:             true,
			SupportsDirection:         isGen4 || d.SubProtocol == "banlanx_gen1" || d.SubProtocol == "banlanx_gen1b",
			SupportsEffectLength:      isGen4 || isGen2 || d.SubProtocol == "banlanx_gen1" || d.SubProtocol == "banlanx_gen1b",
			SupportsEffectPause:       isGen4,
			SupportsEffectLoop:        isGen4 || isGen2,
			SupportsHardwareMic:       hasMic,
			SupportsMicColor:          hasMic && (isGen4 || isGen2),
			SupportsMicBrightness:     false,
			SupportsStateReadback:     true,
			SingleConnectionExclusive: true,
			MinWriteIntervalMs:        50,
			ChannelsCount:             chCount,
		}
		dev.Config = model.DeviceConfig{
			ColorOrder:   "RGB",
			LEDCount:     100,
			OnPowerState: "last",
		}
		dev.ConfigOptions = model.ConfigOptions{
			ColorOrders: append([]string(nil), colororder.RGBOrders...),
			LEDRange:    []int{1, 150},
		}
		if isGen4 {
			dev.Config.LightType = "SPI RGB"
			dev.ConfigOptions.LightTypes = []string{"RGB", "RGBW", "RGBCCT", "CCT", "SPI RGB"}
			dev.ConfigOptions.OnPowerStates = []string{"on", "off", "last"}
			dev.ConfigOptions.LEDRange = []int{1, 960}
		}
		if !hasMic {
			dev.Catalog.Mic = []model.MicItem{}
		}
		dev.State = model.DefaultState(&model.TransportMeta{Kind: "ble", MAC: d.Address, RSSI: &rssi})
		dev.State.RSSI = &rssi
		dev.State.LastSeenMs = now

	case model.FamilyStarlight:
		dev.Caps = model.DeviceCapabilities{
			Transport:             model.TransportBLE,
			SupportsRGB:           true,
			SupportsWhite:         true,
			SupportsCCT:           true,
			SupportsColorSlots:    1,
			SupportsSpeed:         true,
			SupportsDirection:     true,
			SupportsHardwareMic:   true,
			SupportsMicColor:      true,
			SupportsMicBrightness: true,
			SupportsStateReadback: false,
			MinWriteIntervalMs:    50,
			ChannelsCount:         1,
		}
		dev.Config = model.DeviceConfig{
			ColorOrder: "RGB",
			LEDCount:   100,
			Timers: []model.TimerConfig{
				{On: true, Enabled: false, Time: "18:30", Days: "daily"},
				{On: false, Enabled: false, Time: "01:00", Days: "daily"},
			},
		}
		dev.ConfigOptions = model.ConfigOptions{
			ColorOrders: append([]string(nil), colororder.RGBOrders...),
			LEDRange:    []int{8, 200},
			Timers:      true,
		}
		dev.State = model.DefaultState(&model.TransportMeta{Kind: "ble", MAC: d.Address, RSSI: &rssi})
		dev.State.RSSI = &rssi
		dev.State.LastSeenMs = now

	case model.FamilyWLED:
		dev = buildWLEDDevice(d.Address, name, d.Host, d.IP, false, "", nil)
	}

	return dev
}

func buildWLEDDevice(id, name, host, ip string, isAP bool, apSsid string, info *model.WledInfo) *model.Device {
	if name == "" {
		name = "WLED"
	}
	modelName := "WLED"
	if info != nil && info.Ver != "" {
		arch := strings.ToUpper(info.Arch)
		if arch != "" {
			modelName = fmt.Sprintf("WLED %s · %s", info.Ver, arch)
		} else {
			modelName = "WLED " + info.Ver
		}
	}
	meta := &model.TransportMeta{
		Kind: "wifi",
		IP:   ip,
		Host: host,
	}
	connCfg := &model.WledConnConfig{
		Mode: "lan",
		Host: host,
	}
	if connCfg.Host == "" {
		connCfg.Host = ip
	}
	if isAP {
		if apSsid == "" {
			apSsid = wled.DefaultAPSSID
		}
		if ip == "" {
			ip = wled.PrimaryAPIP
		}
		defaultPass := ""
		if strings.EqualFold(apSsid, wled.DefaultAPSSID) {
			defaultPass = wled.DefaultAPPass
		}
		meta.WledMode = "ap"
		meta.ApSsid = apSsid
		meta.IP = ip
		connCfg = &model.WledConnConfig{
			Mode:         "ap",
			ApSsid:       apSsid,
			ApPassphrase: defaultPass,
			ApIP:         ip,
		}
	}

	ledCount := 100
	if info != nil && info.LEDs > 0 {
		ledCount = info.LEDs
	}

	st := model.DefaultState(meta)
	st.SecondaryColors = []model.RGB{{}, {}}
	p0 := 0
	st.PaletteID = &p0
	st.Segments = &model.SegmentsState{
		All:   true,
		Items: []model.SegmentItem{{ID: 0, Name: "Сегмент 1", Start: 0, Stop: ledCount, Selected: true}},
	}
	st.LastSeenMs = time.Now().UnixMilli()

	return &model.Device{
		ID:          id,
		Name:        name,
		Family:      model.FamilyWLED,
		Model:       modelName,
		SubProtocol: "wled_json",
		Caps: model.DeviceCapabilities{
			Transport:             model.TransportWiFiLAN,
			SupportsRGB:           true,
			SupportsColorSlots:    3,
			SupportsPalettes:      true,
			SupportsDevicePresets: true,
			SupportsSegments:      true,
			SupportsSpeed:         true,
			SupportsIntensity:     true,
			SupportsStateReadback: true,
			MinWriteIntervalMs:    50,
			ChannelsCount:         1,
		},
		State: st,
		Catalog: model.DeviceCatalog{
			Scenes:   []model.SceneItem{},
			Mic:      []model.MicItem{},
			Palettes: []model.PaletteItem{},
			Presets:  []model.DevicePresetItem{},
		},
		Config: model.DeviceConfig{
			ColorOrder:     "GRB",
			LEDCount:       ledCount,
			MaxPowerMa:     850,
			BootOn:         true,
			BootBrightness: 50,
			Nightlight:     &model.NightlightConfig{On: false, DurMin: 30},
			UDPSync:        &model.UDPSyncConfig{Send: false, Recv: false},
			WledConn:       connCfg,
		},
		ConfigOptions: model.ConfigOptions{
			ColorOrders: append([]string(nil), colororder.RGBOrders...),
			LEDRange:    []int{1, 2000},
		},
		Info: info,
	}
}

func deviceFromSaved(sd store.SavedDevice, pack *model.ScenePack) *model.Device {
	if pack == nil {
		pack = model.DefaultScenePack()
	}
	st := model.DefaultState(sd.TransportMeta)
	if sd.LastState != nil {
		ls := sd.LastState
		st.Power = ls.Power
		if ls.ActiveMode != "" {
			st.ActiveMode = ls.ActiveMode
		}
		if ls.Brightness >= 0 && ls.Brightness <= 100 {
			st.Brightness = ls.Brightness
		}
		st.Color = ls.Color
		st.CCT = ls.CCT
		st.Scene = ls.Scene
		st.HardwareMic = ls.HardwareMic
		st.HardwareMic.Enabled = false
	}
	if sd.Family == model.FamilyWLED {
		st.SecondaryColors = []model.RGB{{}, {}}
		p0 := 0
		st.PaletteID = &p0
		leds := sd.Config.LEDCount
		if leds <= 0 {
			leds = 100
		}
		st.Segments = &model.SegmentsState{
			All:   true,
			Items: []model.SegmentItem{{ID: 0, Name: "Сегмент 1", Start: 0, Stop: leds, Selected: true}},
		}
	}
	// Upgrade saved devices cleanly when new capabilities (e.g. phone-mic color modes) are added.
	caps := sd.Caps
	if sd.Family == model.FamilyStarlight {
		caps.SupportsMicColor = true
	}
	cat := pack.CatalogForSubProtocol(sd.SubProtocol)
	if !caps.SupportsHardwareMic {
		cat.Mic = []model.MicItem{}
	}
	return &model.Device{
		ID:            sd.ID,
		Name:          sd.Name,
		Family:        sd.Family,
		Model:         sd.Model,
		SubProtocol:   sd.SubProtocol,
		Caps:          caps,
		State:         st,
		Catalog:       cat,
		Config:        sd.Config,
		ConfigOptions: sd.ConfigOptions,
		Info:          sd.Info,
	}
}

func savedFromDevice(d *model.Device, bleVer byte, prodID uint16) store.SavedDevice {
	var tm *model.TransportMeta
	if d.State.TransportMeta != nil {
		cp := *d.State.TransportMeta
		cp.ApJoined = false
		cp.WS = false
		tm = &cp
	}
	var info *model.WledInfo
	if d.Info != nil {
		cp := *d.Info
		info = &cp
	}
	return store.SavedDevice{
		ID:            d.ID,
		Name:          d.Name,
		Family:        d.Family,
		Model:         d.Model,
		SubProtocol:   d.SubProtocol,
		Caps:          d.Caps,
		Config:        d.Config,
		ConfigOptions: d.ConfigOptions,
		TransportMeta: tm,
		Info:          info,
		LastState: &store.SavedState{
			Power:       d.State.Power,
			ActiveMode:  d.State.ActiveMode,
			Brightness:  d.State.Brightness,
			Color:       d.State.Color,
			CCT:         d.State.CCT,
			Scene:       d.State.Scene,
			HardwareMic: d.State.HardwareMic,
		},
		BLEVersion: bleVer,
		ProductID:  prodID,
	}
}

func (e *Engine) makeDriver(rt *deviceRuntime) driver.Driver {
	hooks := driver.Hooks{
		Lock: &rt.mu,
		OnStateChanged: func(id string, st model.DeviceState) {
			e.emit("device.stateChanged", map[string]any{"deviceId": id, "state": st})
		},
		OnConnChanged: func(id string, conn string) {
			e.emit("device.connectionChanged", map[string]any{"deviceId": id, "connection": conn})
		},
		OnCatalogLoaded: func(id, kind string, items any) {
			e.emit("device.catalogLoaded", map[string]any{"deviceId": id, "kind": kind, "items": items})
		},
		OnInfoUpdated: func(id string, info *model.WledInfo) {
			_ = e.persistDevices()
		},
		OnConfigSynced: func(id string, cfg model.DeviceConfig) {
			_ = e.persistDevices()
		},
	}

	switch rt.dev.Family {
	case model.FamilyZengge:
		return zengge.New(rt.dev, rt.bleVer, rt.prodID, rt.advDiag, e.ble, e.frames, hooks)
	case model.FamilyBanlanX:
		return banlanx.New(rt.dev, rt.advDiag, e.ble, e.frames, hooks)
	case model.FamilyStarlight:
		return starlight.New(rt.dev, rt.advDiag, e.ble, e.frames, hooks)
	case model.FamilyWLED:
		return wled.New(rt.dev, e.net, e.frames, hooks)
	default:
		return nil
	}
}

func defaultFamilyLabel(family string) string {
	switch family {
	case model.FamilyZengge:
		return "Гирлянда Zengge"
	case model.FamilyBanlanX:
		return "Гирлянда BanlanX"
	case model.FamilyStarlight:
		return "Гирлянда Star Lighting"
	case model.FamilyWLED:
		return "Гирлянда WLED"
	default:
		return "Гирлянда"
	}
}
