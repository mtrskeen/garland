package model

import "fmt"

var (
	palRainbow  = []string{"#ff5f57", "#ffb347", "#ffe066", "#7ee081", "#5ec8f2", "#8f7cf6", "#e57cd8"}
	palWarm     = []string{"#ffb56b", "#ff9a4d", "#ffcf8f"}
	palFire     = []string{"#ff4b2b", "#ff8c2b", "#ffd36b"}
	palOcean    = []string{"#2d7ff9", "#3fd0d4", "#7be0c3"}
	palStars    = []string{"#1a1f3a", "#ffffff", "#9fb4ff"}
	palXmas     = []string{"#e2453c", "#ffffff", "#3dbb6b"}
	palCandy    = []string{"#ff6fae", "#8f7cf6", "#5ec8f2"}
	palBreath   = []string{"#3b2a63", "#8f7cf6", "#3b2a63"}
	palRGB      = []string{"#ff4d4d", "#4dff88", "#4d8bff"}
	palGold     = []string{"#ffcf6b", "#fff2cf", "#ffb347"}
	palSunset   = []string{"#ffb899", "#ff9ebb", "#d4a5ff"}
	palLav      = []string{"#b8a9ff", "#d9c2ff", "#9cd3ff"}
	palAurora   = []string{"#8ef2d1", "#8cc9ff", "#c7a8ff"}
	palSakura   = []string{"#ffc4d6", "#ffe3ec", "#ffb5a7"}
	palCandle   = []string{"#ffcf87", "#ffa85c", "#ffdcb0"}
	palRed      = []string{"#ff4d4d", "#ff8070"}
	palGreen    = []string{"#3dbb6b", "#7ee081"}
	palBlue     = []string{"#2d7ff9", "#6ea8ff"}
	palCyan     = []string{"#3fd0d4", "#8ef2ee"}
	palPurple   = []string{"#9b7cf6", "#e57cd8"}
	palWhite    = []string{"#ffffff", "#e2e6ef"}
	palRedWhite = []string{"#ff4d4d", "#ffffff"}
	palGrnWhite = []string{"#3dbb6b", "#ffffff"}
	palBluWhite = []string{"#2d7ff9", "#ffffff"}
	palGldWhite = []string{"#ffcf6b", "#ffffff"}
	palCynWhite = []string{"#3fd0d4", "#ffffff"}
	palLavWhite = []string{"#b8a9ff", "#ffffff"}
	palWarmCyan = []string{"#ffb36b", "#3fd0d4"}
	palGoldInd  = []string{"#ffcf6b", "#5b6cf6"}
	palEmRuby   = []string{"#3dbb6b", "#e2453c"}
	palRedBlue  = []string{"#ff4d4d", "#4d8bff"}
	palGrnBlue  = []string{"#3dbb6b", "#4d8bff"}
)

// Software animation scene IDs (>= 900) and phone-microphone audio-reactive effect IDs (>= 950).
const (
	SoftSceneSunset   = 901
	SoftSceneLavender = 902
	SoftSceneAurora   = 903
	SoftSceneSakura   = 904
	SoftSceneCandle   = 905
	SoftSceneStrobe   = 906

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

func fullStripCrossfadeScene(extra ...SceneProfile) SceneItem {
	list := []SceneProfile{
		prof(SoftSceneSunset, "Пастельный закат", palSunset),
		prof(SoftSceneLavender, "Лавандовый туман", palLav),
		prof(SoftSceneAurora, "Северное сияние", palAurora),
		prof(SoftSceneSakura, "Цветущая сакура", palSakura),
	}
	list = append(list, extra...)
	return sceneProfiles("Плавный перелив всей ленты", "calm", list)
}

func phoneMicItems() []MicItem {
	return []MicItem{
		{ID: "m951", NativeID: PhoneMicStrobe, Name: "Стробоскоп под бит (телефон)", SupportsColor: true},
		{ID: "m952", NativeID: PhoneMicPulse, Name: "Пульс цвета (телефон)", SupportsColor: true},
		{ID: "m953", NativeID: PhoneMicPastel, Name: "Пастельный бит (телефон)", SupportsColor: false},
	}
}

// DefaultCrossPresets returns the semantic cross-brand group presets mapped
// across Zengge, BanlanX, Star Lighting and WLED.
func DefaultCrossPresets() []CrossPreset {
	return []CrossPreset{
		{ID: "p_warm", Name: "Тёплый уют", Category: "calm", Palette: palWarm, Map: map[string]int{FamilyZengge: 43, FamilyBanlanX: 0x92, FamilyStarlight: 57, FamilyWLED: 2}},
		{ID: "p_breath", Name: "Плавное дыхание", Category: "calm", Palette: palBreath, Map: map[string]int{FamilyZengge: 2, FamilyBanlanX: 0x62, FamilyStarlight: 47, FamilyWLED: 2}},
		{ID: "p_stars", Name: "Мерцание звёзд", Category: "calm", Palette: palStars, Map: map[string]int{FamilyZengge: 19, FamilyBanlanX: 0x4E, FamilyStarlight: 26, FamilyWLED: 74}},
		{ID: "p_rainbow", Name: "Радуга", Category: "rainbow", Palette: palRainbow, Map: map[string]int{FamilyZengge: 37, FamilyBanlanX: 0x01, FamilyStarlight: 55, FamilyWLED: 9}},
		{ID: "p_wave", Name: "Бегущая волна", Category: "dynamic", Palette: palOcean, Map: map[string]int{FamilyZengge: 5, FamilyBanlanX: 0x32, FamilyStarlight: 59, FamilyWLED: 101}},
		{ID: "p_fire", Name: "Огонь", Category: "dynamic", Palette: palFire, Map: map[string]int{FamilyZengge: 3, FamilyBanlanX: 0x09, FamilyStarlight: 76, FamilyWLED: 66}},
		{ID: "p_party", Name: "Праздничная", Category: "holiday", Palette: palXmas, Map: map[string]int{FamilyZengge: 21, FamilyBanlanX: 0x77, FamilyStarlight: 70, FamilyWLED: 44}},
		{ID: "p_rhythm", Name: "Ритм под музыку", Category: "mic", Palette: palCandy, Mic: true, Map: map[string]int{FamilyZengge: 10, FamilyBanlanX: 0x07, FamilyStarlight: 2, FamilyWLED: 130}},
		{ID: "p_energy", Name: "Энергия под музыку", Category: "mic", Palette: palFire, Mic: true, Map: map[string]int{FamilyZengge: 1, FamilyBanlanX: 0x05, FamilyStarlight: 1, FamilyWLED: 139}},
	}
}

// CatalogForSubProtocol returns the collapsed scene and microphone catalog for
// BLE controller sub-protocols. Identical motion types are grouped under one
// scene card with selectable color Profiles.
func CatalogForSubProtocol(subProtocol string) DeviceCatalog {
	switch subProtocol {
	case "zengge_symphony":
		return DeviceCatalog{
			Scenes: []SceneItem{
				sceneProfiles("Радужный поток", "rainbow", []SceneProfile{
					prof(37, "Поток", palRainbow),
					prof(29, "Чередование", palCandy),
					prof(41, "Бег", palRGB),
				}),
				sceneProfiles("Мягкое дыхание", "calm", []SceneProfile{
					prof(SoftSceneCandle, "Тёплая свеча", palCandle),
					prof(2, "Нарастание и угасание", palWarm),
					prof(43, "Тёплый старт", palGold),
				}),
				fullStripCrossfadeScene(prof(1, "Радуга плавно", palRainbow)),
				scene(5, "Бегущая точка", "dynamic", palOcean),
				scene(9, "Наложение", "dynamic", palCandy),
				scene(3, "Быстрая смена", "dynamic", palRGB),
				sceneProfiles("Стробоскоп", "dynamic", []SceneProfile{
					prof(SoftSceneStrobe, "Свой цвет", palWhite),
					prof(4, "7 цветов", palStars),
				}),
				scene(21, "Чередование", "holiday", palXmas),
				scene(19, "Огни на чёрном", "holiday", palGold),
			},
			Mic: append([]MicItem{
				{ID: "m1", NativeID: 1, Name: "Спектр", SupportsColor: true},
				{ID: "m2", NativeID: 2, Name: "Звёздный взрыв", SupportsColor: true},
				{ID: "m3", NativeID: 3, Name: "Отскок", SupportsColor: true},
				{ID: "m6", NativeID: 6, Name: "Стробоскоп", SupportsColor: false},
				{ID: "m9", NativeID: 9, Name: "Пульс", SupportsColor: true},
				{ID: "m10", NativeID: 10, Name: "Барабаны", SupportsColor: true},
				{ID: "m12", NativeID: 12, Name: "Водопад", SupportsColor: false},
				{ID: "m15", NativeID: 15, Name: "Фейерверк", SupportsColor: false},
			}, phoneMicItems()...),
		}

	case "zengge_iotbt":
		return DeviceCatalog{
			Scenes: []SceneItem{
				sceneProfiles("Радужный поток", "rainbow", []SceneProfile{
					prof(22, "Плавная радуга", palRainbow),
					prof(37, "Радужная волна", palOcean),
					prof(1, "Быстрая радуга", palRGB),
				}),
				sceneProfiles("Мягкое дыхание", "calm", []SceneProfile{
					prof(SoftSceneCandle, "Тёплая свеча", palCandle),
					prof(11, "Дыхание", palBreath),
					prof(2, "Плавное затухание", palWarm),
				}),
				fullStripCrossfadeScene(),
				scene(7, "Поток воды", "dynamic", palOcean),
				scene(14, "Бегущая волна", "dynamic", palCandy),
				sceneProfiles("Стробоскоп", "dynamic", []SceneProfile{
					prof(SoftSceneStrobe, "Свой цвет", palWhite),
					prof(4, "7 цветов", palRGB),
				}),
				scene(15, "Мерцание звёзд", "holiday", palStars),
				scene(10, "Праздничные огни", "holiday", palXmas),
			},
			Mic: append([]MicItem{
				{ID: "m1", NativeID: 1, Name: "Спектр", SupportsColor: true},
				{ID: "m2", NativeID: 2, Name: "Звёздный взрыв", SupportsColor: true},
				{ID: "m5", NativeID: 5, Name: "Вспышки", SupportsColor: true},
				{ID: "m10", NativeID: 10, Name: "Барабаны", SupportsColor: true},
				{ID: "m12", NativeID: 12, Name: "Водопад", SupportsColor: false},
				{ID: "m15", NativeID: 15, Name: "Фейерверк", SupportsColor: false},
			}, phoneMicItems()...),
		}

	case "zengge_classic", "zengge_unified", "zengge_legacy":
		return DeviceCatalog{
			Scenes: []SceneItem{
				fullStripCrossfadeScene(prof(37, "7 цветов плавно", palRainbow)),
				sceneProfiles("Мягкое дыхание", "calm", []SceneProfile{
					prof(SoftSceneCandle, "Тёплая свеча", palCandle),
					prof(38, "Красный", palRed),
					prof(39, "Зелёный", palGreen),
					prof(40, "Синий", palBlue),
					prof(41, "Жёлтый", palWarm),
					prof(44, "Белый", palWhite),
				}),
				sceneProfiles("Переход двух цветов", "holiday", []SceneProfile{
					prof(45, "Красно-зелёный", palXmas),
					prof(46, "Красно-синий", palRedBlue),
					prof(47, "Зелёно-синий", palGrnBlue),
				}),
				sceneProfiles("Стробоскоп", "dynamic", []SceneProfile{
					prof(SoftSceneStrobe, "Свой цвет", palWhite),
					prof(48, "7 цветов", palStars),
				}),
				scene(56, "Прыжки 7 цветов", "holiday", palRainbow),
			},
			Mic: append([]MicItem{
				{ID: "m1", NativeID: 1, Name: "Ритм (контроллер)", SupportsColor: false},
			}, phoneMicItems()...),
		}

	case "banlanx_gen4":
		return DeviceCatalog{
			Scenes: []SceneItem{
				sceneProfiles("Радужная волна", "rainbow", []SceneProfile{
					prof(0x05, "Волна", palRainbow),
					prof(0x01, "Радуга", palRGB),
					prof(0x02, "Метеор", palCandy),
				}),
				sceneProfiles("Мягкое дыхание", "calm", []SceneProfile{
					prof(0x62, "Дыхание", palBreath),
					prof(SoftSceneCandle, "Тёплая свеча", palCandle),
					prof(0x92, "Градиент", palWarm),
				}),
				fullStripCrossfadeScene(),
				scene(0x32, "Волна", "dynamic", palOcean),
				scene(0x09, "Огонь", "dynamic", palFire),
				scene(0x0F, "Комета", "dynamic", palCandy),
				scene(0x69, "Наслоение", "dynamic", palRGB),
				sceneProfiles("Звёзды", "holiday", []SceneProfile{
					prof(0x4E, "Тихие звёзды", palStars),
					prof(0x07, "Радужные звёзды", palGold),
				}),
				sceneProfiles("Стробоскоп", "dynamic", []SceneProfile{
					prof(SoftSceneStrobe, "Свой цвет", palWhite),
				}),
				scene(0x77, "Флаг", "holiday", palXmas),
			},
			Mic: append([]MicItem{
				{ID: "m1", NativeID: 0x01, Name: "Спектр", SupportsColor: false},
				{ID: "m2", NativeID: 0x02, Name: "Спектр, один цвет", SupportsColor: true},
				{ID: "m3", NativeID: 0x03, Name: "Звёзды", SupportsColor: false},
				{ID: "m5", NativeID: 0x05, Name: "Энергия", SupportsColor: false},
				{ID: "m7", NativeID: 0x07, Name: "Пульс", SupportsColor: false},
				{ID: "m8", NativeID: 0x08, Name: "Пульс, один цвет", SupportsColor: true},
				{ID: "m13", NativeID: 0x0D, Name: "VU-метр", SupportsColor: false},
				{ID: "m17", NativeID: 0x11, Name: "Сердцебиение", SupportsColor: false},
				{ID: "m18", NativeID: 0x12, Name: "Вечеринка", SupportsColor: false},
			}, phoneMicItems()...),
		}

	case "banlanx_gen2":
		return DeviceCatalog{
			Scenes: []SceneItem{
				sceneProfiles("Радужная волна", "rainbow", []SceneProfile{
					prof(0x01, "Радуга", palRainbow),
					prof(0x03, "Радужные звёзды", palGold),
				}),
				sceneProfiles("Мягкое дыхание", "calm", []SceneProfile{
					prof(0x5E, "Дыхание", palBreath),
					prof(SoftSceneCandle, "Тёплая свеча", palCandle),
					prof(0x8E, "Градиент", palWarm),
				}),
				fullStripCrossfadeScene(),
				scene(0x2E, "Волна", "dynamic", palOcean),
				scene(0x05, "Огонь", "dynamic", palFire),
				scene(0x0B, "Комета", "dynamic", palCandy),
				scene(0x4A, "Звёзды", "calm", palStars),
				sceneProfiles("Стробоскоп", "dynamic", []SceneProfile{
					prof(SoftSceneStrobe, "Свой цвет", palWhite),
				}),
				scene(0x73, "Флаг", "holiday", palXmas),
			},
			Mic: append([]MicItem{
				{ID: "m201", NativeID: 0xC9, Name: "Спектр", SupportsColor: false},
				{ID: "m202", NativeID: 0xCA, Name: "Спектр, один цвет", SupportsColor: true},
				{ID: "m203", NativeID: 0xCB, Name: "Звёзды", SupportsColor: false},
				{ID: "m205", NativeID: 0xCD, Name: "Энергия", SupportsColor: false},
				{ID: "m207", NativeID: 0xCF, Name: "Пульс", SupportsColor: false},
				{ID: "m213", NativeID: 0xD5, Name: "VU-метр", SupportsColor: false},
				{ID: "m217", NativeID: 0xD9, Name: "Сердцебиение", SupportsColor: false},
				{ID: "m218", NativeID: 0xDA, Name: "Вечеринка", SupportsColor: false},
			}, phoneMicItems()...),
		}

	case "banlanx_gen1", "banlanx_gen1b":
		return DeviceCatalog{
			Scenes: []SceneItem{
				scene(0x01, "Радуга", "rainbow", palRainbow),
				sceneProfiles("Мягкое дыхание", "calm", []SceneProfile{
					prof(0x14, "Дыхание", palBreath),
					prof(SoftSceneCandle, "Тёплая свеча", palCandle),
				}),
				fullStripCrossfadeScene(),
				scene(0x10, "Волна", "dynamic", palOcean),
				scene(0x04, "Метеор", "dynamic", palCandy),
				scene(0x0C, "Огонь", "dynamic", palFire),
				scene(0x08, "Звёзды", "calm", palStars),
				sceneProfiles("Стробоскоп", "dynamic", []SceneProfile{
					prof(SoftSceneStrobe, "Свой цвет", palWhite),
				}),
				scene(0x18, "Праздник", "holiday", palXmas),
			},
			Mic: append([]MicItem{
				{ID: "m101", NativeID: 0x65, Name: "Спектр", SupportsColor: false},
				{ID: "m105", NativeID: 0x69, Name: "Энергия", SupportsColor: false},
				{ID: "m109", NativeID: 0x6D, Name: "Пульс", SupportsColor: false},
			}, phoneMicItems()...),
		}

	case "banlanx_gen3":
		return DeviceCatalog{
			Scenes: []SceneItem{
				sceneProfiles("Мягкое дыхание", "calm", []SceneProfile{
					prof(0x02, "7 цветов", palBreath),
					prof(SoftSceneCandle, "Тёплая свеча", palCandle),
					prof(0x05, "Градиент", palWarm),
				}),
				fullStripCrossfadeScene(),
				scene(0x08, "Огонь", "dynamic", palFire),
				sceneProfiles("Стробоскоп", "dynamic", []SceneProfile{
					prof(SoftSceneStrobe, "Свой цвет", palWhite),
					prof(0x03, "7 цветов", palStars),
				}),
				scene(0x01, "Прыжки 7 цветов", "holiday", palRainbow),
			},
			Mic: append([]MicItem{
				{ID: "m101", NativeID: 0x65, Name: "Дыхание под музыку", SupportsColor: false},
				{ID: "m102", NativeID: 0x66, Name: "Прыжки под музыку", SupportsColor: false},
				{ID: "m103", NativeID: 0x67, Name: "Одноцветный ритм", SupportsColor: true},
			}, phoneMicItems()...),
		}

	case "starlight_v1":
		return DeviceCatalog{
			Scenes: []SceneItem{
				sceneProfiles("Бегущий градиент", "calm", []SceneProfile{
					prof(57, "Пастель", palSunset),
					prof(61, "Тёпло-бирюзовый", palWarmCyan),
					prof(62, "Лаванда-океан", palLav),
					prof(55, "Радуга", palRainbow),
					prof(59, "Океан", palOcean),
					prof(60, "Золото-индиго", palGoldInd),
					prof(58, "Изумруд-рубин", palEmRuby),
					prof(56, "Триколор", palRGB),
				}),
				sceneProfiles("Поток с белым", "holiday", []SceneProfile{
					prof(70, "Красный", palRedWhite),
					prof(73, "Тёплое золото", palGldWhite),
					prof(71, "Изумруд", palGrnWhite),
					prof(72, "Океан", palBluWhite),
					prof(74, "Бирюза", palCynWhite),
					prof(75, "Пурпур / Сакура", palSakura),
					prof(64, "Бело-красный", palRedWhite),
					prof(67, "Бело-золотой", palGldWhite),
					prof(68, "Бело-бирюзовый", palCynWhite),
					prof(69, "Бело-лавандовый", palLavWhite),
				}),
				sceneProfiles("Бегущая строка", "rainbow", []SceneProfile{
					prof(93, "Пастель", palAurora),
					prof(91, "Радуга", palRainbow),
					prof(84, "Красный", palRed),
					prof(85, "Зелёный", palGreen),
					prof(86, "Синий", palBlue),
					prof(87, "Тёплый", palWarm),
					prof(88, "Бирюза", palCyan),
					prof(89, "Пурпур", palPurple),
					prof(90, "Белый", palWhite),
				}),
				sceneProfiles("Комета (шлейф)", "dynamic", []SceneProfile{
					prof(76, "Радуга", palRainbow),
					prof(77, "Красный", palRed),
					prof(78, "Зелёный", palGreen),
					prof(79, "Синий", palBlue),
					prof(80, "Тёплый", palWarm),
					prof(81, "Бирюза", palCyan),
					prof(82, "Пурпур", palPurple),
					prof(83, "Белый", palWhite),
				}),
				sceneProfiles("Раскрытие от центра", "holiday", []SceneProfile{
					prof(37, "Пастель", palSakura),
					prof(35, "Радуга", palRainbow),
					prof(38, "Красный", palRed),
					prof(39, "Зелёный", palGreen),
					prof(40, "Синий", palBlue),
					prof(41, "Тёплый", palWarm),
					prof(42, "Бирюза", palCyan),
					prof(43, "Пурпур", palPurple),
					prof(44, "Белый", palWhite),
				}),
				sceneProfiles("Мягкое дыхание", "calm", []SceneProfile{
					prof(47, "Пастель", palLav),
					prof(SoftSceneCandle, "Тёплая свеча", palCandle),
					prof(10, "Радуга", palBreath),
					prof(48, "Красный", palRed),
					prof(49, "Зелёный", palGreen),
					prof(50, "Синий", palBlue),
					prof(51, "Бирюза", palCyan),
					prof(52, "Тёплый", palWarm),
					prof(53, "Лаванда", palPurple),
					prof(54, "Белый", palWhite),
				}),
				fullStripCrossfadeScene(prof(1, "Радуга плавно", palRainbow)),
				sceneProfiles("Мерцание", "holiday", []SceneProfile{
					prof(26, "Золотое", palGold),
					prof(27, "Разноцветное", palRGB),
				}),
				sceneProfiles("Стробоскоп", "dynamic", []SceneProfile{
					prof(SoftSceneStrobe, "Свой цвет", palWhite),
					prof(7, "7 цветов", palStars),
				}),
				scene(2, "Симфония", "rainbow", palRainbow),
				scene(4, "Цветные прыжки", "dynamic", palRGB),
			},
			Mic: append([]MicItem{
				{ID: "m1", NativeID: 1, Name: "Энергия (контроллер)", SupportsColor: false},
				{ID: "m2", NativeID: 2, Name: "Ритм (контроллер)", SupportsColor: false},
				{ID: "m3", NativeID: 3, Name: "Спектр (контроллер)", SupportsColor: false},
				{ID: "m4", NativeID: 4, Name: "Бегущая волна (контроллер)", SupportsColor: false},
			}, phoneMicItems()...),
		}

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
