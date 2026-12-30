package model

import "fmt"

var (
	palRainbow = []string{"#ff5f57", "#ffb347", "#ffe066", "#7ee081", "#5ec8f2", "#8f7cf6", "#e57cd8"}
	palWarm    = []string{"#ffb56b", "#ff9a4d", "#ffcf8f"}
	palFire    = []string{"#ff4b2b", "#ff8c2b", "#ffd36b"}
	palOcean   = []string{"#2d7ff9", "#3fd0d4", "#7be0c3"}
	palStars   = []string{"#1a1f3a", "#ffffff", "#9fb4ff"}
	palXmas    = []string{"#e2453c", "#ffffff", "#3dbb6b"}
	palCandy   = []string{"#ff6fae", "#8f7cf6", "#5ec8f2"}
	palBreath  = []string{"#3b2a63", "#8f7cf6", "#3b2a63"}
	palRGB     = []string{"#ff4d4d", "#4dff88", "#4d8bff"}
	palGold    = []string{"#ffcf6b", "#fff2cf", "#ffb347"}
	palSunset  = []string{"#ffb899", "#ff9ebb", "#d4a5ff"}
	palLav     = []string{"#b8a9ff", "#d9c2ff", "#9cd3ff"}
	palAurora  = []string{"#8ef2d1", "#8cc9ff", "#c7a8ff"}
	palSakura  = []string{"#ffc4d6", "#ffe3ec", "#ffb5a7"}
	palCandle  = []string{"#ffcf87", "#ffa85c", "#ffdcb0"}
)

// Software pastel scene IDs (>= 900) and phone-microphone audio-reactive effect IDs (>= 950).
const (
	SoftSceneSunset   = 901
	SoftSceneLavender = 902
	SoftSceneAurora   = 903
	SoftSceneSakura   = 904
	SoftSceneCandle   = 905

	PhoneMicStrobe = 951
	PhoneMicPulse  = 952
	PhoneMicPastel = 953
)

func softPastelScenes() []SceneItem {
	return []SceneItem{
		scene(SoftSceneSunset, "Пастельный закат", "calm", palSunset),
		scene(SoftSceneLavender, "Лавандовый туман", "calm", palLav),
		scene(SoftSceneAurora, "Северное сияние (пастель)", "calm", palAurora),
		scene(SoftSceneSakura, "Цветущая сакура", "calm", palSakura),
		scene(SoftSceneCandle, "Дыхание тёплой свечи", "calm", palCandle),
	}
}

func phoneMicItems() []MicItem {
	return []MicItem{
		{ID: "m951", NativeID: PhoneMicStrobe, Name: "Стробоскоп под бит (телефон)", SupportsColor: true},
		{ID: "m952", NativeID: PhoneMicPulse, Name: "Пульс цвета (телефон)", SupportsColor: true},
		{ID: "m953", NativeID: PhoneMicPastel, Name: "Пастельный бит (телефон)", SupportsColor: false},
	}
}

func withSoftCatalog(cat DeviceCatalog, addPhoneMic bool) DeviceCatalog {
	scenes := append(softPastelScenes(), cat.Scenes...)
	cat.Scenes = scenes
	if addPhoneMic {
		cat.Mic = append(append([]MicItem(nil), cat.Mic...), phoneMicItems()...)
	}
	return cat
}

func scene(nativeID int, name, category string, palette []string) SceneItem {
	return SceneItem{
		ID:       fmt.Sprintf("n%d", nativeID),
		NativeID: nativeID,
		Name:     name,
		Category: category,
		Palette:  append([]string(nil), palette...),
	}
}

// DefaultCrossPresets returns the semantic cross-brand group presets mapped
// across Zengge, BanlanX, Star Lighting and WLED.
func DefaultCrossPresets() []CrossPreset {
	return []CrossPreset{
		{ID: "p_warm", Name: "Тёплый уют", Category: "calm", Palette: palWarm, Map: map[string]int{FamilyZengge: 43, FamilyBanlanX: 0x92, FamilyStarlight: 45, FamilyWLED: 2}},
		{ID: "p_breath", Name: "Плавное дыхание", Category: "calm", Palette: palBreath, Map: map[string]int{FamilyZengge: 2, FamilyBanlanX: 0x62, FamilyStarlight: 10, FamilyWLED: 2}},
		{ID: "p_stars", Name: "Мерцание звёзд", Category: "calm", Palette: palStars, Map: map[string]int{FamilyZengge: 19, FamilyBanlanX: 0x4E, FamilyStarlight: 26, FamilyWLED: 74}},
		{ID: "p_rainbow", Name: "Радуга", Category: "rainbow", Palette: palRainbow, Map: map[string]int{FamilyZengge: 37, FamilyBanlanX: 0x01, FamilyStarlight: 91, FamilyWLED: 9}},
		{ID: "p_wave", Name: "Бегущая волна", Category: "dynamic", Palette: palOcean, Map: map[string]int{FamilyZengge: 5, FamilyBanlanX: 0x32, FamilyStarlight: 55, FamilyWLED: 101}},
		{ID: "p_fire", Name: "Огонь", Category: "dynamic", Palette: palFire, Map: map[string]int{FamilyZengge: 3, FamilyBanlanX: 0x09, FamilyStarlight: 76, FamilyWLED: 66}},
		{ID: "p_party", Name: "Праздничная", Category: "holiday", Palette: palXmas, Map: map[string]int{FamilyZengge: 21, FamilyBanlanX: 0x77, FamilyStarlight: 70, FamilyWLED: 44}},
		{ID: "p_rhythm", Name: "Ритм под музыку", Category: "mic", Palette: palCandy, Mic: true, Map: map[string]int{FamilyZengge: 10, FamilyBanlanX: 0x07, FamilyStarlight: 2, FamilyWLED: 130}},
		{ID: "p_energy", Name: "Энергия под музыку", Category: "mic", Palette: palFire, Mic: true, Map: map[string]int{FamilyZengge: 1, FamilyBanlanX: 0x05, FamilyStarlight: 1, FamilyWLED: 139}},
	}
}

// CatalogForSubProtocol returns the built-in scene and hardware-mic catalog for
// BLE controller sub-protocols. WLED catalogs are loaded dynamically from the device.
func CatalogForSubProtocol(subProtocol string) DeviceCatalog {
	switch subProtocol {
	case "zengge_symphony":
		return withSoftCatalog(DeviceCatalog{
			Scenes: []SceneItem{
				scene(1, "Плавная смена", "calm", palRainbow),
				scene(2, "Нарастание и угасание", "calm", palWarm),
				scene(43, "Тёплый старт", "calm", palGold),
				scene(29, "Радужное чередование", "rainbow", palRainbow),
				scene(37, "Радужный поток", "rainbow", palRainbow),
				scene(41, "Радужный бег", "rainbow", palRainbow),
				scene(3, "Быстрая смена", "dynamic", palRGB),
				scene(5, "Бегущая точка", "dynamic", palOcean),
				scene(9, "Наложение", "dynamic", palCandy),
				scene(4, "Стробоскоп", "dynamic", palStars),
				scene(21, "Чередование", "holiday", palXmas),
				scene(19, "Огни на чёрном", "holiday", palGold),
			},
			Mic: []MicItem{
				{ID: "m1", NativeID: 1, Name: "Спектр", SupportsColor: true},
				{ID: "m2", NativeID: 2, Name: "Звёздный взрыв", SupportsColor: true},
				{ID: "m3", NativeID: 3, Name: "Отскок", SupportsColor: true},
				{ID: "m6", NativeID: 6, Name: "Стробоскоп", SupportsColor: false},
				{ID: "m9", NativeID: 9, Name: "Пульс", SupportsColor: true},
				{ID: "m10", NativeID: 10, Name: "Барабаны", SupportsColor: true},
				{ID: "m12", NativeID: 12, Name: "Водопад", SupportsColor: false},
				{ID: "m15", NativeID: 15, Name: "Фейерверк", SupportsColor: false},
			},
		}, true)
	case "zengge_iotbt":
		return withSoftCatalog(DeviceCatalog{
			Scenes: []SceneItem{
				scene(2, "Плавное затухание", "calm", palWarm),
				scene(11, "Дыхание", "calm", palBreath),
				scene(1, "Быстрая радуга", "rainbow", palRainbow),
				scene(22, "Плавная радуга", "rainbow", palRainbow),
				scene(37, "Радужная волна", "rainbow", palRainbow),
				scene(7, "Поток воды", "dynamic", palOcean),
				scene(14, "Бегущая волна", "dynamic", palCandy),
				scene(15, "Мерцание звёзд", "holiday", palStars),
				scene(4, "Стробоскоп", "dynamic", palRGB),
				scene(10, "Праздничные огни", "holiday", palXmas),
			},
			Mic: []MicItem{
				{ID: "m1", NativeID: 1, Name: "Спектр", SupportsColor: true},
				{ID: "m2", NativeID: 2, Name: "Звёздный взрыв", SupportsColor: true},
				{ID: "m5", NativeID: 5, Name: "Вспышки", SupportsColor: true},
				{ID: "m10", NativeID: 10, Name: "Барабаны", SupportsColor: true},
				{ID: "m12", NativeID: 12, Name: "Водопад", SupportsColor: false},
				{ID: "m15", NativeID: 15, Name: "Фейерверк", SupportsColor: false},
			},
		}, true)
	case "zengge_classic", "zengge_unified", "zengge_legacy":
		return withSoftCatalog(DeviceCatalog{
			Scenes: []SceneItem{
				scene(37, "Плавная смена 7 цветов", "rainbow", palRainbow),
				scene(38, "Красный плавно", "calm", palFire),
				scene(39, "Зелёный плавно", "calm", palOcean),
				scene(40, "Синий плавно", "calm", palOcean),
				scene(41, "Жёлтый плавно", "calm", palWarm),
				scene(44, "Белый плавно", "calm", palGold),
				scene(45, "Красно-зелёный переход", "holiday", palXmas),
				scene(46, "Красно-синий переход", "dynamic", palCandy),
				scene(47, "Зелёно-синий переход", "dynamic", palOcean),
				scene(48, "Стробоскоп 7 цветов", "dynamic", palStars),
				scene(56, "Прыжки 7 цветов", "holiday", palRainbow),
			},
			Mic: []MicItem{
				{ID: "m1", NativeID: 1, Name: "Ритм микрофона", SupportsColor: false},
			},
		}, true)
	case "banlanx_gen4":
		return withSoftCatalog(DeviceCatalog{
			Scenes: []SceneItem{
				scene(0x62, "Дыхание", "calm", palBreath),
				scene(0x92, "Градиент", "calm", palWarm),
				scene(0x4E, "Звёзды", "calm", palStars),
				scene(0x01, "Радуга", "rainbow", palRainbow),
				scene(0x02, "Радужный метеор", "rainbow", palRainbow),
				scene(0x05, "Радужная волна", "rainbow", palRainbow),
				scene(0x09, "Огонь", "dynamic", palFire),
				scene(0x0F, "Комета", "dynamic", palCandy),
				scene(0x32, "Волна", "dynamic", palOcean),
				scene(0x69, "Наслоение", "dynamic", palRGB),
				scene(0x77, "Флаг", "holiday", palXmas),
				scene(0x07, "Радужные звёзды", "holiday", palGold),
			},
			Mic: []MicItem{
				{ID: "m1", NativeID: 0x01, Name: "Спектр", SupportsColor: false},
				{ID: "m2", NativeID: 0x02, Name: "Спектр, один цвет", SupportsColor: true},
				{ID: "m3", NativeID: 0x03, Name: "Звёзды", SupportsColor: false},
				{ID: "m5", NativeID: 0x05, Name: "Энергия", SupportsColor: false},
				{ID: "m7", NativeID: 0x07, Name: "Пульс", SupportsColor: false},
				{ID: "m8", NativeID: 0x08, Name: "Пульс, один цвет", SupportsColor: true},
				{ID: "m13", NativeID: 0x0D, Name: "VU-метр", SupportsColor: false},
				{ID: "m17", NativeID: 0x11, Name: "Сердцебиение", SupportsColor: false},
				{ID: "m18", NativeID: 0x12, Name: "Вечеринка", SupportsColor: false},
			},
		}, true)
	case "banlanx_gen2":
		return withSoftCatalog(DeviceCatalog{
			Scenes: []SceneItem{
				scene(0x5E, "Дыхание", "calm", palBreath),
				scene(0x8E, "Градиент", "calm", palWarm),
				scene(0x4A, "Звёзды", "calm", palStars),
				scene(0x01, "Радуга", "rainbow", palRainbow),
				scene(0x03, "Радужные звёзды", "rainbow", palRainbow),
				scene(0x05, "Огонь", "dynamic", palFire),
				scene(0x0B, "Комета", "dynamic", palCandy),
				scene(0x2E, "Волна", "dynamic", palOcean),
				scene(0x73, "Флаг", "holiday", palXmas),
			},
			Mic: []MicItem{
				{ID: "m201", NativeID: 0xC9, Name: "Спектр", SupportsColor: false},
				{ID: "m202", NativeID: 0xCA, Name: "Спектр, один цвет", SupportsColor: true},
				{ID: "m203", NativeID: 0xCB, Name: "Звёзды", SupportsColor: false},
				{ID: "m205", NativeID: 0xCD, Name: "Энергия", SupportsColor: false},
				{ID: "m207", NativeID: 0xCF, Name: "Пульс", SupportsColor: false},
				{ID: "m213", NativeID: 0xD5, Name: "VU-метр", SupportsColor: false},
				{ID: "m217", NativeID: 0xD9, Name: "Сердцебиение", SupportsColor: false},
				{ID: "m218", NativeID: 0xDA, Name: "Вечеринка", SupportsColor: false},
			},
		}, true)
	case "banlanx_gen1", "banlanx_gen1b":
		return withSoftCatalog(DeviceCatalog{
			Scenes: []SceneItem{
				scene(0x01, "Радуга", "rainbow", palRainbow),
				scene(0x04, "Метеор", "dynamic", palCandy),
				scene(0x08, "Звёзды", "calm", palStars),
				scene(0x0C, "Огонь", "dynamic", palFire),
				scene(0x10, "Волна", "dynamic", palOcean),
				scene(0x14, "Дыхание", "calm", palBreath),
				scene(0x18, "Праздник", "holiday", palXmas),
			},
			Mic: []MicItem{
				{ID: "m101", NativeID: 0x65, Name: "Спектр", SupportsColor: false},
				{ID: "m105", NativeID: 0x69, Name: "Энергия", SupportsColor: false},
				{ID: "m109", NativeID: 0x6D, Name: "Пульс", SupportsColor: false},
			},
		}, true)
	case "banlanx_gen3":
		return withSoftCatalog(DeviceCatalog{
			Scenes: []SceneItem{
				scene(0x01, "Прыжки 7 цветов", "holiday", palRainbow),
				scene(0x02, "Дыхание 7 цветов", "calm", palBreath),
				scene(0x03, "Стробоскоп", "dynamic", palStars),
				scene(0x05, "Градиент", "calm", palWarm),
				scene(0x08, "Огонь", "dynamic", palFire),
			},
			Mic: []MicItem{
				{ID: "m101", NativeID: 0x65, Name: "Дыхание под музыку", SupportsColor: false},
				{ID: "m102", NativeID: 0x66, Name: "Прыжки под музыку", SupportsColor: false},
				{ID: "m103", NativeID: 0x67, Name: "Одноцветный ритм", SupportsColor: true},
			},
		}, true)
	case "starlight_v1":
		return withSoftCatalog(DeviceCatalog{
			Scenes: []SceneItem{
				scene(1, "Семь цветов, плавно", "calm", palRainbow),
				scene(10, "Дыхание семи цветов", "calm", palBreath),
				scene(11, "Мягкий перелив", "calm", palWarm),
				scene(14, "Тихое сияние", "calm", palOcean),
				scene(45, "Свет и тень", "calm", palGold),
				scene(2, "Симфония", "rainbow", palRainbow),
				scene(55, "Радужная вода", "rainbow", palOcean),
				scene(91, "Радужный бег", "rainbow", palRainbow),
				scene(4, "Цветные прыжки", "dynamic", palRGB),
				scene(76, "Шлейф", "dynamic", palCandy),
				scene(7, "Стробоскоп", "dynamic", palStars),
				scene(35, "Раскрытие", "holiday", palRainbow),
				scene(70, "Красно-белый поток", "holiday", palXmas),
				scene(26, "Цветное мерцание", "holiday", palGold),
			},
			Mic: []MicItem{
				{ID: "m1", NativeID: 1, Name: "Энергия (контроллер)", SupportsColor: false},
				{ID: "m2", NativeID: 2, Name: "Ритм (контроллер)", SupportsColor: false},
				{ID: "m3", NativeID: 3, Name: "Спектр (контроллер)", SupportsColor: false},
				{ID: "m4", NativeID: 4, Name: "Бегущая волна (контроллер)", SupportsColor: false},
			},
		}, true)
	default:
		return DeviceCatalog{
			Scenes: []SceneItem{},
			Mic:    []MicItem{},
		}
	}
}

// DefaultState returns a clean initial DeviceState for a newly added device.
func DefaultState(meta *TransportMeta) DeviceState {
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
			SpeedPct:         50,
			IntensityPct:     50,
			DirectionForward: true,
			LengthPct:        40,
			Loop:             true,
		},
		HardwareMic: HardwareMicState{
			SensitivityPct: 70,
			PrimaryColor:   &RGB{R: 255, G: 95, B: 87},
			SecondaryColor: &RGB{R: 94, G: 200, B: 242},
		},
	}
}
