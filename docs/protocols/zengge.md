---
title: "Протокол BLE GATT: Zengge (BLEv2 / LEDnetWF / IOTBT / MagicHome2)"
---

# Протокол BLE GATT: Zengge (`com.zengge.blev2` / `LEDnetWF` / `IOTBT`)

Спецификация извлечена статическим реверс-инжинирингом штатных APK `com.zengge.blev2` (версия `1.5.7`, Java BLE SDK `com.zengge.hagallbjarkan.*`, `com.example.blelibrary.*`, `com.zengge.wifi.*` + Flutter 3.3.3 `libapp.so` + `libzg_music_converter.so`) и `com.zengge.wifi` (Magic Home Pro v1.9.9), со сверкой по аппаратно подтверждённым трассам `LEDnetWF` / `IOTBT` / `MagicHome2`. Документ строго языково-нейтрален.

---

## 1. Обнаружение по BLE (Advertising, Company ID и идентификация семейства)

### 1.1. Современное семейство `ZGHB` (`LEDnetWF` / `IOTBT` / `ZENGGE BLEv2`)
Из `com.zengge.hagallbjarkan.device.ZGHBDevice` и `com.example.blelibrary.scan.LEDNetWFDevice` извлечена точная схема разбора BLE `ScanRecord`:

- **Локальное имя (AD Type `0x09`):** обычно начинается с `LEDnetWF`, `IOTBT`, `IOTWF`, `FluxNet`, `Armacost` (обязательно наличие AD `0x09`).
- **Company ID / Service Data ID (`manufacturer = (b[1] << 8) | b[2]` в big-endian):**
  - В `LEDNetWFDevice`: `0x5A50` (`23120`), `0x5A51` (`23121`), `0x5A52` (`23122`).
  - В `ZGHBDevice`: `0x5A53`..`0x5A5D` (`23123`–`23133`), а также диапазоны `0x5A20`–`0x5A2F` (`23072`–`23087`), `0x5A60`–`0x5A8F` (`23136`–`23183`). В little-endian Company ID (как отдаёт Android `ScanRecord.getManufacturerSpecificData()`) это соответствует идентификаторам с младшим байтом `0x5A` или `0x5Axx` (`0x5A02` в Service Data `0x16`).

#### Разметка байтов рекламы (`ZGHBDevice.newDevice`)
Если присутствует только AD `0xFF` (29 байт), или пара AD `0x16` (16/29 байт) + AD `0xFF` (29 байт):

| Смещение `b[i]` (в AD `0x16` или `0xFF`) | Поле | Описание |
|---|---|---|
| `0` | `sta` | Флаг статуса/состояния сети |
| `1..2` | `manufacturer` | Big-endian код семейства `0x5Axx` |
| `3` | `bleVersion` | Версия BLE-протокола (`< 5` старый, `5`, `6`, `7`, `>= 8` включает транспорт v1) |
| `4..9` | `macAddress` | 6 байт MAC-адреса устройства |
| `10..11` | `productId` | Big-endian 16-bit ID продукта (определяет субпротокол: Simple, Symphony `0xA1..0xA9`, IOTBT `0x00` и др.) |
| `12` | `firmwareVer` (младший байт) | При `bleVersion >= 6`: `((b[14] >> 2) << 8) | b[12]` |
| `13` | `ledVersion` | Версия контроллера LED |
| `14` | `checkKeyFlag` (`& 0x03`) | Флаги безопасности / старшие биты `firmwareVer` |
| `15` | `firmwareFlag` | Флаги возможностей прошивки |
| `AD 0xFF[3..26]` (`bleVersion >= 7`, с AD `0x16`) или `AD 0xFF[16..26]` (`bleVersion >= 5`, без AD `0x16`) | `state` | Живой снимок состояния контроллера (11 или 24 байта) прямо в рекламе — позволяет отображать статус ещё до GATT-подключения |

### 1.2. Легаси-семейство `MagicBlue` / `Triones` (`0xFFE5` / `0xFFE0`)
- Старые чисто-BLE лампы и ленты Zengge (до `LEDnetWF`) определяются по префиксам имени `LEDBLE-`, `Triones-`, `QHM-`, `LEDBlue-` и наличию GATT-сервисов `0xFFE5` (запись) + `0xFFE0` (уведомления), без обёртки `0xFFFF`.

---

## 2. GATT-сервисы, характеристики, MTU и тайминги

### 2.1. Современные контроллеры (`ZGHB` / `LEDnetWF` / `IOTBT` / `MagicHome2`)
Подтверждено в `com.zengge.hagallbjarkan.handler.zghb.Service` и `HBConnectionImpl`:

| Роль | 16-bit UUID | Полный 128-bit UUID | Операции |
|---|---|---|---|
| Основной сервис | `0xFFFF` | `0000ffff-0000-1000-8000-00805f9b34fb` | Primary Service |
| Запись команд | `0xFF01` | `0000ff01-0000-1000-8000-00805f9b34fb` | Write / Write Without Response |
| Уведомления | `0xFF02` | `0000ff02-0000-1000-8000-00805f9b34fb` | Notify (CCCD `0x2902`) |
| OTA (вне управления) | `0xFE00` | `0000fe00-0000-1000-8000-00805f9b34fb` | Write `0xFF11`, Notify `0xFF22` |

### 2.2. Легаси BLE (`MagicBlue` / `Triones` без `0xFFFF`)
| Роль | Сервис | Характеристика | Операции |
|---|---|---|---|
| Запись команд | `0xFFE5` | `0xFFE9` | Write / Write Without Response |
| Уведомления | `0xFFE0` | `0xFFE4` | Notify |

### 2.3. Жизненный цикл и тайминги (`HBConnectionImpl`)
1. Подключение с `TRANSPORT_LE`, обнаружение сервисов.
2. Запрос MTU = **186** (`0xBA`, в коде `CipherSuite` константа `185`/`186`); эффективный размер сегмента = `min(negotiated_mtu - 4, 255)` для транспорта v0 (`bleVersion < 8`) или `min(negotiated_mtu - 4, 512)` для v1 (`bleVersion >= 8`).
3. Подписка на Notify характеристики `0xFF02` (`CCCD 0x2902`), запрос `CONNECTION_PRIORITY_HIGH`.
4. Пауза стабилизации **250 мс** перед отправкой первых команд.
5. **Очередь записи:** строго последовательная (`ConcurrentLinkedDeque`) — следующий пакет/сегмент отправляется только после колбэка `onCharacteristicWrite`. Для ползунков цвета/яркости использовать коалесцинг **≥ 50 мс**; при переходе приложения в фон штатный SDK может отключать отдельные `productId` по таймеру (5–8 с).

---

## 3. Транспортное кадрирование `0xFFFF` (`LowerTransportLayerEncoder/Decoder`)

Каждая команда к `0xFF01` (и ответ из `0xFF02`) упакована в транспортный слой Zengge (`com.zengge.hagallbjarkan.protocol.zgble.LowerTransportLayerEncoder`).

### 3.1. Байт управления `ctrl` (byte 0)
| Биты | Назначение |
|---|---|
| `bit 7` | `retry` (`0` при первой отправке, `1` при повторе по ACK) |
| `bit 6` | `segmented` (`0` = одиночный пакет, `1` = фрагментированная передача) |
| `bit 5` | `protect` (`0` в обычных командах) |
| `bit 4` | `ack` (`0` обычно, `1` при требовании транспортного ACK) |
| `bits 1..0` | `version` (`0` = v0 для `bleVersion < 8`; `1` = v1 для `bleVersion >= 8`) |

### 3.2. Формат заголовка v0 (`bleVersion < 8`, макс. сегмент 255 байт)

#### Одиночный пакет (`len(payload) <= max_seg - 8`)
```text
[0x00] [seq:1] [0x80] [0x00] [total_len_hi:1] [total_len_lo:1] [seg_len_plus_1:1] [cmdId:1] [payload...]
```
- `seq`: счётчик пакетов `0x00..0xFF` (инкрементируется на каждую отправку).
- `frag_ctrl = 0x8000` (бит 15 = последний/единственный сегмент, индекс = 0).
- `total_len`: 16-bit big-endian длина `payload`.
- `seg_len_plus_1`: `(len(payload) + 1) & 0xFF` (длина payload + байт `cmdId`).
- `cmdId`: **`0x0A`** (`10`) — запрос с ожиданием ответа (`WITH_RESPONSE_CMD_ID`); **`0x0B`** (`11`) — команда без ожидания ответа (`NO_RESPONSE_CMD_ID`).

#### Фрагментированный пакет (`len(payload) > max_seg - 8`)
- **Сегмент 0 (8-байтовый заголовок):**
  `[0x40] [seq] [0x00] [0x00] [total_hi] [total_lo] [(chunk0_len + 1)] [cmdId] [chunk0]`
- **Сегменты `i = 1..K-1` (5-байтовый заголовок):**
  `[0x40] [seq] [frag_hi] [frag_lo] [chunk_len] [chunk_i]`, где `frag = i` для промежуточных сегментов и `frag = 0x8000 | i` для последнего.

### 3.3. Формат заголовка v1 (`bleVersion >= 8`, макс. сегмент 512 байт)
Отличается 2-байтовым big-endian полем длины сегмента и `version = 1` в `ctrl` (`0x01` одиночный, `0x41` фрагментированный):
- Первый/одиночный заголовок — **9 байт**: `[0x01|0x41] [seq] [frag_hi] [frag_lo] [total_hi] [total_lo] [(chunk0_len+1)_hi] [(chunk0_len+1)_lo] [cmdId]`.
- Продолжение — **6 байт**: `[0x41] [seq] [frag_hi] [frag_lo] [chunk_len_hi] [chunk_len_lo]`.

### 3.4. Контрольная сумма внутренних команд
Для всех классических/Unified/Symphony команд (`0x31`, `0x35`, `0x38`, `0x3B`, `0x41`, `0x42`, `0x61`, `0x71`, `0x72`, `0x73`, `0x81`) последний байт `payload` — это контрольная сумма по модулю 256 (`com.zengge.wifi.COMM.Protocol.b.b()`):
```text
checksum = (sum(payload[0 .. N-2]) & 0xFF)
```
Для семейства **IOTBT (`0xE0`, `0xE1`, `0xE2`, `0xEA`, `0xEC`)** контрольная сумма внутри payload **не добавляется**.

---

## 4. Команды управления (по субпротоколам Zengge)

В таблице ниже приведены **внутренние payload**; при передаче по BLE на `0xFF01` они оборачиваются в 8-байтовый транспортный заголовок раздела 3 (для легаси `0xFFE5`/`0xFFE9` — отправляются напрямую без транспортного заголовка, либо с легаси-байтами `0x56 R G B W mask 0xAA`).

### 4.1. Классический и Unified (`0x71`, `0x31`, `0x3B`, `0x81`) — большинство `LEDnetWF` контроллеров

| Команда | `cmdId` | Побайтовый payload (включая `chk`) | Эталонный hex-вектор (raw payload) |
|---|---|---|---|
| **Питание (Classic `0x71`)** | `0x0B` | `71 <23=ON|24=OFF> 0F <chk>` | ВКЛ: `71 23 0F A3`<br>ВЫКЛ: `71 24 0F A4` |
| **Питание с плавностью (`0x3B`, BLE v5+)** | `0x0B` | `3B <23=ON|24=OFF> 00 00 00 00 00 <delay_24be> 00 00 <chk>` (`delay` в единицах 10 мс, по умолч. `0x000032` = 0.5 с) | ВКЛ (0.5 с): `3B 23 00 00 00 00 00 00 00 32 00 00 90` |
| **RGB (`0x31`, 9 байт, RGBWW/стандарт)** | `0x0B` | `31 <R> <G> <B> 00 00 F0 0F <chk>` | Красный: `31 FF 00 00 00 00 F0 0F 2F` |
| **RGBW (`0x31`, 8 байт)** | `0x0B` | `31 <R> <G> <B> <W> 00 0F <chk>` | Белый+красный: `31 FF 00 00 80 00 0F BF` |
| **CCT / Белый (`0x31`, 9 байт)** | `0x0B` | `31 00 00 00 <WW> <CW> 0F 0F <chk>` | 50/50: `31 00 00 00 80 80 0F 0F 4F` |
| **Unified HSV (`0x3B`, BLE v5+, `d.java`)** | `0x0B` | `3B A1 <HS_hi> <HS_lo> <V> 00 00 <delay_24be> 00 00 <chk>`, где `HS = (H << 7) | S`, `H` ∈ `0..360`, `S,V` ∈ `0..100` | Красный 100% (`H=0,S=100,V=100`):<br>`3B A1 00 64 64 00 00 00 00 00 00 00 A4` |
| **Unified Яркость (`0x3B 0x01`)** | `0x0B` | `3B 01 00 00 <V> 00 <V> <delay_24be> 00 00 <chk>` (`V` ∈ `0..100`) | 50%: `3B 01 00 00 32 00 32 00 00 00 00 00 A0` |
| **Unified CCT (`0x3B 0xB1`)** | `0x0B` | `3B B1 00 00 00 <temp_pct> <bright_pct> <delay_24be> 00 00 <chk>` (`temp_pct` `0`=тёплый..`100`=холодный) | Нейтр. 80%: `3B B1 00 00 00 32 50 00 00 00 00 00 6E` |
| **Опрос состояния (Classic `0x81`)** | `0x0A` | `81 8A 8B 96` | `81 8A 8B 96` |
| **Опрос состояния (DeviceState2 `0xEA`)** | `0x0A` | `EA 81 8A 8B` (без `chk`, для прошивок `fw >= 11` / IOTBT) | `EA 81 8A 8B` |

*(Легаси BLE `0xFFE5`/`0xFFE9`: питание `CC 23 33` (ВКЛ) / `CC 24 33` (ВЫКЛ); RGB `56 <R> <G> <B> 00 F0 AA`; White `56 00 00 00 <W> 0F AA`; сцена `BB <mode> <speed> 44`; опрос `EF 01 77`.)*

### 4.2. Адресные / Symphony (`0xA1`–`0xA9`, `0x56`, `0x80`)
Подтверждено в `com.zengge.wifi.COMM.Protocol.b.java`, `d.java`, `q.java`:
- **Встроенный эффект Symphony (`0x42`, 5 байт):** `42 <effect_id:1..100> <speed:1..100> <brightness:1..100> <chk>` (на `0xA6` до 227 эффектов, на `0xA9` до 131; внимание: в `q.java` порядок аргументов `(id, speed, bright)` раскладывается в `[0x42, id, bright, speed, chk]` в старых прошивках и `[0x42, id, speed, bright, chk]` в новых — проверять по `productId`).
- **Сцены Symphony с палитрой (`0x38`, 5 байт):** `38 <mode:1..44> <speed:1..100> <brightness:1..100> <chk>`.
- **Статические/двухцветные эффекты с фоном (`0x41`, 13 байт):** `41 <mode:1..10> <FG_R> <FG_G> <FG_B> <BG_R> <BG_G> <BG_B> <speed> <dir> 00 F0 <chk>`.
- **Классический 16-bit режим Symphony (`0x61`, 6 байт, `b.N()`):** `61 <mode_hi> <mode_lo> <speed> 0F <chk>`.
- **Настройка IC/числа пикселей (`0x62`, `b.B()` / `b.C()`):** `62 <led_cnt_hi> <led_cnt_lo> ... F0 <chk>`.

### 4.3. Семейство IOTBT / MagicHome2 (`0xE0`, `0xE1`, `0xE2`, `0xEC`, без `chk`)
- **Питание:** `71 23 0F` (ВКЛ) / `71 24 0F` (ВЫКЛ) или `3B 23/24 ...` (зависит от `productId`); для `E0`-гирлянд также `E0 01 00 23/24 ...`.
- **Цвет (Curtain/Telink `0xE2 0x0B`):** HSV в компактной упаковке `E2 0B ...`; для `E0 01`: `E0 01 00 C1 <H:0..255> <S:0..100> <B:0..100> 00 00 00 00 14 00 00` (14 байт); для `Segment`: `E1 03 ...`.
- **Сцены (`0xE0 0x02`):** `E0 02 00 <effect_id> <speed:1..100> <brightness:1..100>` (`cmdId = 0x0A`).
- **Сцены с палитрой (`0xE1 0x21`, MagicHome2/SurpLife):**
  `E1 21 00 <brightness:1..100> <pattern_id:0x01..0x25> <sub_mode> <flags> <param8> <speed:1..100> 00 00 00 00 00 00 <num_colors> [<H:0..255> <S:0..100> <B:0..100> 00 00] × num_colors` (`cmdId = 0x0A`).

### 4.4. Декодирование Notify-ответа состояния (`0x81`, 14 байт)
Из `com.zengge.wifi.COMM.Protocol.b.a.c()`:

| Смещение | Поле | Описание |
|---|---|---|
| `0` | `header` | `0x81` (`-127`) |
| `1` | `product_id_lo` | Младший байт типа устройства (`0x08`, `0x25`, `0x33`, `0xA3` и др.) |
| `2` | `power` | `0x23` = ВКЛ, `0x24` = ВЫКЛ |
| `3` | `mode_type` | `0x61` = статический режим, `0x25` = режим эффекта (Symphony), `37..56` (`0x25..0x38`) = ID эффекта на Simple-контроллерах |
| `4` | `sub_mode` | В статике: `0xF0`/`0x01`/`0x0B` = RGB, `0x0F` = White; в эффектах Symphony: ID эффекта; на Simple: верхний ниббл = порядок цветов |
| `5` | `value1` | Яркость белого (`0..100`) или скорость эффекта (`1..31`, инвертирована: `1`=быстро, `31`=медленно) |
| `6..8` | `R, G, B` | Значения RGB (`0..255`; в режиме эффектов `byte[6]` часто содержит яркость `0..100`) |
| `9` | `WW` | Тёплый белый (`0..255`) |
| `10` | `led_version` | Версия прошивки LED (**не яркость!**) |
| `11` | `CW` | Холодный белый (`0..255`) |
| `12` | `flag` | В Unified v2 (`0x27`): `0xF0` = RGB, `0x0F` = White |
| `13` | `checksum` | `sum(data[0..12]) & 0xFF` |

*(Расширенный ответ `DeviceState2` начинается с `0xEA 0x81`: `byte[3..4]` — 16-bit `productId`, `byte[5]` — `ledVersion`, `byte[6]` — питание `0x23`/`0x24`.)*

---

## 5. Каталог встроенных сцен и анимаций

### 5.1. Классические 20 эффектов (`0x61 <id> <speed> 0F <chk>`, Simple RGB/RGBW)
Скорость инвертирована: `speed_byte = 31 - round(speed_pct * 30 / 100)` (`1` = макс. скорость, `31` = мин. скорость).

| ID (dec / hex) | Название | ID (dec / hex) | Название |
|---|---|---|---|
| `37` (`0x25`) | Seven color cross fade | `47` (`0x2F`) | Green/blue cross fade |
| `38` (`0x26`) | Red gradual change | `48` (`0x30`) | Seven color strobe flash |
| `39` (`0x27`) | Green gradual change | `49` (`0x31`) | Red strobe flash |
| `40` (`0x28`) | Blue gradual change | `50` (`0x32`) | Green strobe flash |
| `41` (`0x29`) | Yellow gradual change | `51` (`0x33`) | Blue strobe flash |
| `42` (`0x2A`) | Cyan gradual change | `52` (`0x34`) | Yellow strobe flash |
| `43` (`0x2B`) | Purple gradual change | `53` (`0x35`) | Cyan strobe flash |
| `44` (`0x2C`) | White gradual change | `54` (`0x36`) | Purple strobe flash |
| `45` (`0x2D`) | Red/green cross fade | `55` (`0x37`) | White strobe flash |
| `46` (`0x2E`) | Red/blue cross fade | `56` (`0x38`) | Seven color jumping change |

### 5.2. Symphony-сцены (`0x38`, 44 именованных эффекта) и Function-эффекты (`0x42`, 1..100+)
- **Сцены `0x38` (1..44):**
  - `1..4` (Start→End color): Gradual change, Bright up & Fade, Quick change, Strobe-flash.
  - `5..18` (FG+BG color): Running 1-point (4 направления), Overlay (4 направления), Fading & running (2), Olivary flowing (2), Running w/background (2).
  - `19..26` (2 colors): Multi-points w/black bg (2), Alternating fading (2), Alternating multi-points (2), Fading out flows (2).
  - `27..28` (BG color): 7-color alternating w/multi-point background (2).
  - `29..44` (7-color rainbow): Alternating 1-pt / multi-pt (4), Overlay (4), Gradual flow (2), Fading out run (2), Olivary (2), White-start fading run (2).
- **Function-эффекты `0x42`:** нумерованный каталог `1..100` (на `0xA6` до `227`, на `0xA9` до `131`), параметры: `speed (1..100)`, `brightness (1..100)`.
- **Settled (`0x41`):** `1` (Solid FG), `2..10` (статические/полустатические с FG+BG).

### 5.3. Паттерны IOTBT / MagicHome2 (`0xE1 0x21`)
37 базовых анимационных движков (`pattern_id = 0x01..0x25`: `0x01` Rainbow cycle fast, `0x02` Slow fade, `0x04` Strobe, `0x07` Water flow, `0x0A` Alternating blink, `0x0B` Pulse/breathe, `0x0D` Multi-pattern, `0x0E` Wave/chase, `0x0F` Sparkle/twinkle, `0x11` Strobe alt, `0x13` Two-color fade, `0x14` Color cycle, `0x16` Rainbow smooth, `0x19` Chase segments, `0x1A` Two-color pulse, `0x1C` Two-color swap, `0x1D` Gradient shift, `0x20` Smooth transition, `0x21` Multi-segment flow, `0x22` Async breathing, `0x25` Rainbow chase) комбинируются с палитрой из 1–8 цветов `[H, S, B, 0, 0]`, формируя пресеты Holiday/Nature/Atmosphere (Christmas 1–3, Halloween 1–3, Fireworks, Moonlight, Meteor Shower и др.).

---

## 6. Светомузыка: аппаратный микрофон контроллера vs телефон

### А. Встроенный аппаратный микрофон контроллера (целевой режим)
В зависимости от поколения контроллера Zengge использует **четыре чётко различаемых формата команд аппаратного микрофона**:

1. **Простой контроллер с микрофоном (`0x08`, `0x48` — `COMM/Protocol/o.java`, 5 байт, с `chk`):**
   ```text
   73 <enable:01|00> <sensitivity:1..100> 0F <chk>
   ```
   - Пример (включить, чувствительность 50% = `0x32`): `73 01 32 0F B5` (в транспортной обёртке `cmdId = 0x0B`).

2. **Symphony с аппаратным микрофоном (`0xA2`, `0xA3`–`0xA9` — `COMM/Protocol/d0.java`, 13 байт, с `chk`):**
   ```text
   73 <enable:01|00> <source:27=device_mic|26=app_mic> <effect_id:1..255> <FG_R> <FG_G> <FG_B> <BG_R> <BG_G> <BG_B> <sensitivity:0..100> <brightness:0..100> <chk>
   ```
   - **Критически важно:** байт `2` различает источник — **`0x27` (`39`) = аппаратный микрофон контроллера**, `0x26` (`38`) = микрофон телефона. Всегда отправлять **`0x27`** для автономной светомузыки!
   - Пример (вкл, device mic `0x27`, эффект #1, FG красный, BG синий, sens 80, bright 100): `73 01 27 01 FF 00 00 00 00 FF 50 64 4E`.

3. **IOTBT / Symphony BLEv2 (`0xE1 0x05`, 54 байта без `chk`, `cmdId = 0x0A`):**
   ```text
   E1 05 01 <brightness:0..100> <mode_id:1..26> 00 <dir:0..4> <sensitivity:0..100> [16×00] 00 A1 00 00 00 06 [6×(A1 H S V)]
   ```
   - 26 встроенных музыкальных режимов (`1`=Spectrum, `2`=Lamp Star Burst, `3`=Spectrum Rebound, `4`=Spectrum Launch, `5`=Star Burst, `6`=Stroboscopic, `7`=Start Flash, `8`=Specific Flash, `9`=Brightness Change, `10`=Drums, `11`=Flicker, `12`=Music Water, `13`=Segmented Flash, `14`=Change Color, `15..18`=Fireworks, `19..26`=Colorful/Flowing Flashes). Чувствительность по умолчанию в приложении — `80`.

4. **IOTBT E0 / MagicHome2 (`0xEC 0x04` + `0xEC 0x03`, `cmdId = 0x0A`, без `chk`) и `0xE0 0x10`:**
   - Активация: `EC 04` (с транспортным заголовком `cmdId = 0x0A`: `... 0A EC 04`).
   - Выбор режима: `EC 03 00 <bright:1..100> <mode:1..9> 00 <sens_or_bright:1..100> <num_colors> [<H> <S> <B> 00 00]...` (`1`=Sync Breath, `2`=Async Breath, `3`=Gradient, `4`=Jump, `5`=Strobe, `6`=Background Flicker, `7`=Columnar Rhythm, `8`=Water, `9`=Spectrum).
   - Упрощённый аппаратный микрофон (`0xE0 0x10`, 12 байт, без `chk`): `E0 10 <01|00> <mode> <sens:0..200> 00 00 00 00 00 00 00`.

### Б. Потоковый анализ с микрофона телефона (`libzg_music_converter.so` — вне основного контура)
Нативная библиотека `libzg_music_converter.so` (функции `a_fft`, `get_beats`, `get_drum_beats`, `getVolume`) и плагин `com.zengge.zengge_microphone` выполняют FFT/beat-detection на телефоне для стриминга цвета на контроллеры без микрофона (или при `source = 0x26`). В нашем приложении приоритет — **встроенный аппаратный микрофон контроллера** (`0x73` с `0x27`, `0xE1 0x05`, `0xEC 0x03`, `0xE0 0x10`).
