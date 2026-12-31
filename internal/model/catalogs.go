package model

import "fmt"

// Software animation scene IDs (900..949) and phone-microphone audio-reactive effect IDs (>= 950).
const (
	SoftSceneSunset   = 901
	SoftSceneLavender = 902
	SoftSceneAurora   = 903
	SoftSceneSakura   = 904
	SoftSceneCandle   = 905
	SoftSceneStrobe   = 906

	SoftSceneSymSunset = 910
	SoftSceneSymNeon   = 911
	SoftSceneSymNordic = 912
	SoftSceneSymAmber  = 913

	PhoneMicStrobe = 951
	PhoneMicPulse  = 952
	PhoneMicPastel = 953
)

func scene(nativeID int, name, category string, palette []string) SceneItem {
	return SceneItem{
		ID:       fmt.Sprintf("n%d", nativeID),
		NativeID: nativeID,
		Name:     name,
		Category: category,
		Palette:  append([]string(nil), palette...),
	}
}

func prof(nativeID int, name string, palette []string) SceneProfile {
	return SceneProfile{
		ID:       fmt.Sprintf("n%d", nativeID),
		NativeID: nativeID,
		Name:     name,
		Palette:  append([]string(nil), palette...),
	}
}

func sceneProfiles(name, category string, profiles []SceneProfile) SceneItem {
	first := profiles[0]
	var supportsColor bool
	for _, p := range profiles {
		if p.NativeID == SoftSceneStrobe {
			supportsColor = true
			break
		}
	}
	return SceneItem{
		ID:            first.ID,
		NativeID:      first.NativeID,
		Name:          name,
		Category:      category,
		Palette:       append([]string(nil), first.Palette...),
		Profiles:      profiles,
		SupportsColor: supportsColor,
	}
}

func phoneMicItems() []MicItem {
	return []MicItem{
		{ID: "m951", NativeID: PhoneMicStrobe, Name: "Стробоскоп под бит (телефон)", SupportsColor: true},
		{ID: "m952", NativeID: PhoneMicPulse, Name: "Пульс цвета (телефон)", SupportsColor: true},
		{ID: "m953", NativeID: PhoneMicPastel, Name: "Пастельный бит (телефон)", SupportsColor: false},
	}
}

// DefaultCrossPresets returns the semantic cross-brand group presets mapped
// across Zengge, BanlanX, Star Lighting and WLED from the built-in scene pack.
func DefaultCrossPresets() []CrossPreset {
	return DefaultScenePack().CrossPresets()
}

// CatalogForSubProtocol returns the collapsed scene and microphone catalog for
// BLE controller sub-protocols from the built-in scene pack.
func CatalogForSubProtocol(subProtocol string) DeviceCatalog {
	return DefaultScenePack().CatalogForSubProtocol(subProtocol)
}

// DefaultState returns a clean initial DeviceState for a newly added device.
func DefaultState(meta *TransportMeta) DeviceState {
	sd := DefaultScenePack().SceneDefaults()
	return DeviceState{
		Connection:      ConnDisconnected,
		TransportMeta:   meta,
		Power:           false,
		ActiveMode:      ModeColor,
		Brightness:      70,
		Color:           RGB{R: 255, G: 170, B: 90},
		SecondaryColors: []RGB{},
		CCT:             CCT{WarmthPct: 70, WhiteLevelPct: 80},
		Scene: SceneState{
			SpeedPct:         sd.SpeedPct,
			IntensityPct:     sd.IntensityPct,
			DirectionForward: sd.DirectionForward,
			LengthPct:        sd.LengthPct,
			Loop:             sd.Loop,
		},
		HardwareMic: HardwareMicState{
			SensitivityPct: 70,
			PrimaryColor:   &RGB{R: 255, G: 95, B: 87},
			SecondaryColor: &RGB{R: 94, G: 200, B: 242},
		},
	}
}
