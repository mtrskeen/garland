package transport

import (
	"encoding/hex"
	"strings"
	"unicode"

	"github.com/mtrskeen/garland/internal/model"
)

// DiagProbes returns the built-in catalog of safe one-tap LED probe commands
// (on / red / off) for popular Bluetooth LE controller families.
func DiagProbes() []model.DiagProbePreset {
	return []model.DiagProbePreset{
		{
			ID:           "elk_bledom",
			Name:         "ELK-BLEDOM / LotusLamp",
			Hint:         "Сервис 0xFFF0, запись в 0xFFF3 (9-байтные кадры 7E … EF)",
			ServiceUUIDs: []string{"fff0"},
			WriteUUIDs:   []string{"fff3"},
			Actions: []model.DiagProbeAction{
				{Action: "on", Label: "Вкл", Hex: "7E 00 04 F0 00 01 FF 00 EF"},
				{Action: "red", Label: "Красный", Hex: "7E 00 05 03 FF 00 00 00 EF"},
				{Action: "off", Label: "Выкл", Hex: "7E 00 04 00 00 00 FF 00 EF"},
			},
		},
		{
			ID:           "triones",
			Name:         "Triones / HappyLighting",
			Hint:         "Сервис 0xFFD5 или 0xFFE5, запись в 0xFFD9 / 0xFFE9",
			ServiceUUIDs: []string{"ffd5", "ffe5"},
			WriteUUIDs:   []string{"ffd9", "ffe9"},
			Actions: []model.DiagProbeAction{
				{Action: "on", Label: "Вкл", Hex: "CC 23 33"},
				{Action: "red", Label: "Красный", Hex: "56 FF 00 00 00 F0 AA"},
				{Action: "off", Label: "Выкл", Hex: "CC 24 33"},
			},
		},
		{
			ID:           "magichome",
			Name:         "MagicHome BLE (0xFFE5)",
			Hint:         "Классические кадры 0x71 / 0x31 с контрольной суммой",
			ServiceUUIDs: []string{"ffe5", "ffff"},
			WriteUUIDs:   []string{"ffe9", "ff01"},
			Actions: []model.DiagProbeAction{
				{Action: "on", Label: "Вкл", Hex: "71 23 0F A3"},
				{Action: "red", Label: "Красный", Hex: "31 FF 00 00 00 F0 0F 2F"},
				{Action: "off", Label: "Выкл", Hex: "71 24 0F A4"},
			},
		},
		{
			ID:           "zengge",
			Name:         "Zengge (LEDnetWF)",
			Hint:         "Сервис 0xFFFF, запись в 0xFF01 (транспортный заголовок v0)",
			ServiceUUIDs: []string{"ffff"},
			WriteUUIDs:   []string{"ff01"},
			Actions: []model.DiagProbeAction{
				{Action: "on", Label: "Вкл", Hex: "00 01 80 00 00 04 05 0B 71 23 0F A3"},
				{Action: "red", Label: "Красный", Hex: "00 02 80 00 00 09 0A 0B 31 FF 00 00 00 00 F0 0F 2F"},
				{Action: "off", Label: "Выкл", Hex: "00 03 80 00 00 04 05 0B 71 24 0F A4"},
			},
		},
		{
			ID:           "banlanx",
			Name:         "BanlanX (SP5xxE / SP6xxE)",
			Hint:         "Сервис 0xFFE0, запись в 0xFFE1 (кадры 0xA0)",
			ServiceUUIDs: []string{"ffe0", "5833ff01"},
			WriteUUIDs:   []string{"ffe1", "5833ff02"},
			Actions: []model.DiagProbeAction{
				{Action: "on", Label: "Вкл", Hex: "A0 62 01 01"},
				{Action: "red", Label: "Красный", Hex: "A0 69 04 FF 00 00 FF"},
				{Action: "off", Label: "Выкл", Hex: "A0 62 01 00"},
			},
		},
		{
			ID:           "starlight",
			Name:         "Star Lighting (ST17Hxx)",
			Hint:         "Сервис 0xFFF0, запись в 0xFFF3 (кадры BC … 55)",
			ServiceUUIDs: []string{"fff0"},
			WriteUUIDs:   []string{"fff3"},
			Actions: []model.DiagProbeAction{
				{Action: "on", Label: "Вкл", Hex: "BC 01 01 01 55"},
				{Action: "red", Label: "Красный", Hex: "BC 04 06 00 00 03 E8 00 00 FF 00 00 55"},
				{Action: "off", Label: "Выкл", Hex: "BC 01 01 00 55"},
			},
		},
	}
}

// LookupDiagProbe returns the payload bytes and label for a built-in probe ID and action.
func LookupDiagProbe(probeID, action string) (payload []byte, label string, ok bool) {
	pid := strings.ToLower(strings.TrimSpace(probeID))
	act := strings.ToLower(strings.TrimSpace(action))
	for _, p := range DiagProbes() {
		if p.ID != pid {
			continue
		}
		for _, a := range p.Actions {
			if a.Action == act {
				b, err := ParseHexPayload(a.Hex)
				if err != nil {
					return nil, "", false
				}
				return b, p.Name + ": " + a.Label, true
			}
		}
	}
	return nil, "", false
}

// ParseHexPayload parses a user-supplied hex string (spaces, colons, dashes, commas or 0x prefixes allowed).
func ParseHexPayload(raw string) ([]byte, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, model.NewError(model.ErrInvalidParams, "hex payload is empty")
	}
	s = strings.ReplaceAll(s, "0x", "")
	s = strings.ReplaceAll(s, "0X", "")
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch r {
		case ' ', '\t', '\n', '\r', ':', '-', ',':
			continue
		default:
			b.WriteRune(r)
		}
	}
	clean := b.String()
	if len(clean) == 0 || len(clean)%2 != 0 {
		return nil, model.NewError(model.ErrInvalidParams, "hex payload must have an even number of hex digits")
	}
	if len(clean)/2 > 512 {
		return nil, model.NewError(model.ErrInvalidParams, "hex payload exceeds 512 bytes")
	}
	out, err := hex.DecodeString(clean)
	if err != nil {
		return nil, model.NewError(model.ErrInvalidParams, "invalid hex characters: "+err.Error())
	}
	return out, nil
}

// PrintableASCII returns a cleaned UTF-8/ASCII string if bytes are predominantly printable text.
func PrintableASCII(data []byte) string {
	if len(data) == 0 {
		return ""
	}
	trimmed := strings.TrimRight(string(data), "\x00")
	if trimmed == "" {
		return ""
	}
	printable := 0
	total := 0
	var b strings.Builder
	for _, r := range trimmed {
		total++
		if r >= 0x20 && r <= 0x7E {
			printable++
			b.WriteRune(r)
		} else if unicode.IsPrint(r) && r != unicode.ReplacementChar {
			printable++
			b.WriteRune(r)
		} else if r == '\t' || r == '\n' || r == '\r' {
			printable++
			b.WriteByte(' ')
		}
	}
	if total == 0 || printable*100/total < 75 {
		return ""
	}
	return strings.TrimSpace(b.String())
}

// ClassifyUnknownDevice applies heuristics across advertisement metadata,
// discovered GATT services/characteristics, and Device Information (0x1800/0x180A).
func ClassifyUnknownDevice(adv *model.AdvInfoDiag, gatt *model.GattTree, info *model.DiagDeviceInfo) model.DiagClassification {
	name := ""
	company := ""
	var advUUIDs []string
	if adv != nil {
		name = adv.Name
		company = strings.ToUpper(strings.TrimSpace(adv.CompanyID))
		advUUIDs = adv.ServiceUUIDs
	}
	if info != nil && info.DeviceName != "" && name == "" {
		name = info.DeviceName
	}
	upperName := strings.ToUpper(strings.TrimSpace(name))
	mfrStr := ""
	modelStr := ""
	if info != nil {
		mfrStr = strings.ToUpper(info.Manufacturer)
		modelStr = strings.ToUpper(info.ModelNumber)
	}

	hasAdvUUID := func(u string) bool {
		want := strings.ToLower(u)
		for _, x := range advUUIDs {
			lx := strings.ToLower(x)
			if lx == want || strings.Contains(lx, want) {
				return true
			}
		}
		return false
	}
	hasSvc := func(u string) bool {
		if hasAdvUUID(u) {
			return true
		}
		return gatt != nil && HasService(gatt.Services, u)
	}
	hasChr := func(svc, chr string) bool {
		return gatt != nil && HasChar(gatt.Services, svc, chr)
	}

	var reasons []string
	var probes []string
	addProbe := func(id string) {
		for _, existing := range probes {
			if existing == id {
				return
			}
		}
		probes = append(probes, id)
	}

	// 1. ELK-BLEDOM / LotusLamp
	if strings.HasPrefix(upperName, "ELK-BLEDOM") || strings.HasPrefix(upperName, "MELK-") || strings.HasPrefix(upperName, "BLEDOM") || strings.HasPrefix(upperName, "LED_BLE") || strings.HasPrefix(upperName, "LOTUS") {
		reasons = append(reasons, "Префикс имени «"+name+"» характерен для ELK-BLEDOM / LotusLamp")
		if hasSvc("fff0") {
			reasons = append(reasons, "Найден сервис 0xFFF0 (управление через 0xFFF3)")
		}
		addProbe("elk_bledom")
		addProbe("starlight")
		return model.DiagClassification{
			GuessedFamily:   "ELK-BLEDOM / LotusLamp",
			Confidence:      "high",
			Reasons:         reasons,
			SuggestedProbes: probes,
		}
	}

	// 2. Zengge
	if strings.HasPrefix(upperName, "LEDNET") || strings.HasPrefix(upperName, "IOTBT") || strings.HasPrefix(upperName, "IOTWF") || strings.HasPrefix(company, "0X5A") || hasSvc("ffff") && hasChr("ffff", "ff01") {
		if strings.HasPrefix(company, "0X5A") {
			reasons = append(reasons, "Company ID "+company+" характерен для Zengge")
		}
		if hasSvc("ffff") {
			reasons = append(reasons, "GATT-сервис 0xFFFF (0xFF01/0xFF02)")
		}
		if upperName != "" {
			reasons = append(reasons, "Имя «"+name+"» совпадает с линейкой Zengge")
		}
		addProbe("zengge")
		addProbe("magichome")
		return model.DiagClassification{
			GuessedFamily:   "Zengge (LEDnetWF / IOTBT)",
			Confidence:      "high",
			Reasons:         reasons,
			SuggestedProbes: probes,
		}
	}

	// 3. BanlanX
	if company == "0X5053" || strings.HasPrefix(upperName, "SP5") || strings.HasPrefix(upperName, "SP6") || hasSvc("5833ff01") {
		if company == "0X5053" {
			reasons = append(reasons, "Company ID 0x5053 (Shenzhen Sperll / BanlanX)")
		}
		if hasSvc("5833ff01") {
			reasons = append(reasons, "Фирменный сервис 5833ff01 (BanlanX Gen 4)")
		}
		if strings.HasPrefix(upperName, "SP5") || strings.HasPrefix(upperName, "SP6") {
			reasons = append(reasons, "Префикс имени «"+name+"» серии SP5xxE/SP6xxE")
		}
		addProbe("banlanx")
		return model.DiagClassification{
			GuessedFamily:   "BanlanX (SP5xxE / SP6xxE)",
			Confidence:      "high",
			Reasons:         reasons,
			SuggestedProbes: probes,
		}
	}

	// 4. Triones / HappyLighting / MagicBlue
	if strings.HasPrefix(upperName, "TRIONES") || strings.HasPrefix(upperName, "QHM-") || strings.HasPrefix(upperName, "LEDBLU") || strings.HasPrefix(upperName, "HAPPY") || (hasSvc("ffd5") && hasChr("ffd5", "ffd9")) {
		if upperName != "" {
			reasons = append(reasons, "Имя «"+name+"» соответствует Triones / HappyLighting")
		}
		if hasSvc("ffd5") {
			reasons = append(reasons, "GATT-сервис 0xFFD5 (запись 0xFFD9)")
		}
		addProbe("triones")
		addProbe("magichome")
		return model.DiagClassification{
			GuessedFamily:   "Triones / HappyLighting",
			Confidence:      "high",
			Reasons:         reasons,
			SuggestedProbes: probes,
		}
	}

	// 5. MagicHome BLE (0xFFE5 / 0xFFE9)
	if strings.HasPrefix(upperName, "MAGIC") || strings.HasPrefix(upperName, "FLUX") || (hasSvc("ffe5") && hasChr("ffe5", "ffe9")) {
		if hasSvc("ffe5") {
			reasons = append(reasons, "GATT-сервис 0xFFE5 (запись 0xFFE9)")
		}
		if upperName != "" {
			reasons = append(reasons, "Имя «"+name+"» указывает на MagicHome / Flux")
		}
		addProbe("magichome")
		addProbe("triones")
		return model.DiagClassification{
			GuessedFamily:   "MagicHome BLE",
			Confidence:      "high",
			Reasons:         reasons,
			SuggestedProbes: probes,
		}
	}

	// 6. Govee
	if strings.HasPrefix(upperName, "GOVEE") || strings.HasPrefix(upperName, "IHOMENT") || strings.HasPrefix(upperName, "GBK_") || hasSvc("00010203-0405-0607-0809-0a0b0c0d1910") {
		reasons = append(reasons, "Сигнатура Govee / ihoment (20-байтные кадры с XOR-контролем)")
		if hasSvc("00010203-0405-0607-0809-0a0b0c0d1910") {
			reasons = append(reasons, "Найден сервис управления Govee 00010203-…-1910")
		}
		return model.DiagClassification{
			GuessedFamily: "Govee BLE",
			Confidence:    "high",
			Reasons:       reasons,
		}
	}

	// 7. Tuya BLE
	if hasSvc("fd50") || hasSvc("a201") || company == "0X07D0" || strings.HasPrefix(upperName, "TY") || strings.Contains(mfrStr, "TUYA") {
		reasons = append(reasons, "Сигнатура Tuya BLE (сервис 0xFD50/0xA201 или Company ID 0x07D0)")
		return model.DiagClassification{
			GuessedFamily: "Tuya BLE",
			Confidence:    "high",
			Reasons:       reasons,
		}
	}

	// 8. Star Lighting / LenzeTech (ST17Hxx) or generic 0xFFF0
	if strings.Contains(upperName, "ST17H") || strings.Contains(mfrStr, "LENZE") || strings.Contains(modelStr, "ST17H") {
		reasons = append(reasons, "Чипсет LenzeTech ST17Hxx (Star Lighting)")
		addProbe("starlight")
		addProbe("elk_bledom")
		return model.DiagClassification{
			GuessedFamily:   "Star Lighting (LenzeTech ST17Hxx)",
			Confidence:      "high",
			Reasons:         reasons,
			SuggestedProbes: probes,
		}
	}
	if hasSvc("fff0") {
		reasons = append(reasons, "Найден популярный LED-сервис 0xFFF0")
		if hasChr("fff0", "fff3") {
			reasons = append(reasons, "Есть характеристика записи 0xFFF3 — вероятно ELK-BLEDOM или Star Lighting")
		}
		addProbe("elk_bledom")
		addProbe("starlight")
		return model.DiagClassification{
			GuessedFamily:   "ELK-BLEDOM / Star Lighting (0xFFF0)",
			Confidence:      "medium",
			Reasons:         reasons,
			SuggestedProbes: probes,
		}
	}

	// 9. Generic 0xFFE0 (BanlanX / HM-10 / transparent UART LED controllers)
	if hasSvc("ffe0") {
		reasons = append(reasons, "Найден сервис 0xFFE0 (характерно для BanlanX, Triones или BLE-UART контроллеров)")
		addProbe("banlanx")
		addProbe("triones")
		addProbe("magichome")
		return model.DiagClassification{
			GuessedFamily:   "Контроллер на сервисе 0xFFE0 (BanlanX / UART)",
			Confidence:      "medium",
			Reasons:         reasons,
			SuggestedProbes: probes,
		}
	}

	// 10. Generic 0xFFD0 (often Triones / Chinese BLE strips)
	if hasSvc("ffd0") {
		reasons = append(reasons, "Найден сервис 0xFFD0 (часто используется в бюджетных RGB-лентах)")
		addProbe("triones")
		addProbe("elk_bledom")
		addProbe("magichome")
		return model.DiagClassification{
			GuessedFamily:   "Бюджетный BLE LED-контроллер (0xFFD0)",
			Confidence:      "medium",
			Reasons:         reasons,
			SuggestedProbes: probes,
		}
	}

	// 11. Chipset hints (Telink / Beken / Jieli / Lenze)
	if company == "0X0211" || strings.Contains(mfrStr, "TELINK") || hasSvc("00010203-0405-0607-0809-0a0b0c0d1912") {
		reasons = append(reasons, "Обнаружена сигнатура чипсета Telink (0x0211)")
		addProbe("elk_bledom")
		addProbe("triones")
		return model.DiagClassification{
			GuessedFamily:   "Контроллер на чипсете Telink",
			Confidence:      "medium",
			Reasons:         reasons,
			SuggestedProbes: probes,
		}
	}
	if company == "0X05D6" || strings.Contains(mfrStr, "JIELI") || strings.HasPrefix(upperName, "JL_") || strings.Contains(modelStr, "AC63") {
		reasons = append(reasons, "Обнаружена сигнатура чипсета Jieli (0x05D6 / AC63)")
		addProbe("elk_bledom")
		addProbe("starlight")
		return model.DiagClassification{
			GuessedFamily:   "Контроллер на чипсете Jieli",
			Confidence:      "medium",
			Reasons:         reasons,
			SuggestedProbes: probes,
		}
	}
	if strings.Contains(mfrStr, "BEKEN") || strings.HasPrefix(upperName, "BK") || strings.Contains(modelStr, "BK34") {
		reasons = append(reasons, "Обнаружена сигнатура чипсета Beken (BK34xx)")
		addProbe("elk_bledom")
		addProbe("banlanx")
		return model.DiagClassification{
			GuessedFamily:   "Контроллер на чипсете Beken",
			Confidence:      "medium",
			Reasons:         reasons,
			SuggestedProbes: probes,
		}
	}

	// Fallback: inspect if any writable non-standard characteristic exists
	if gatt != nil {
		for _, sv := range gatt.Services {
			lu := strings.ToLower(sv.UUID)
			if strings.Contains(lu, "1800") || strings.Contains(lu, "1801") || strings.Contains(lu, "180a") {
				continue
			}
			for _, ch := range sv.Chars {
				for _, p := range ch.Props {
					if p == "W" || p == "WNR" {
						addProbe("elk_bledom")
						addProbe("triones")
						addProbe("magichome")
						reasons = append(reasons, "Найдены пользовательские характеристики записи — попробуйте 1-тап пробники и отметьте реакцию ленты")
						return model.DiagClassification{
							GuessedFamily:   "Неизвестный BLE-контроллер с записью",
							Confidence:      "low",
							Reasons:         reasons,
							SuggestedProbes: probes,
						}
					}
				}
			}
		}
	}

	if company != "" && company != "—" {
		reasons = append(reasons, "Company ID "+company+" не совпал с известными LED-семействами")
	}
	if len(reasons) == 0 {
		reasons = append(reasons, "Явных LED-сигнатур в рекламе и GATT пока не найдено")
	}
	return model.DiagClassification{
		GuessedFamily: "Неизвестный контроллер",
		Confidence:    "low",
		Reasons:       reasons,
	}
}
