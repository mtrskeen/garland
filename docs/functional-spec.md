---
title: "Функциональный состав и доменная модель Garland"
---

# Функциональный состав приложения Garland

Документ фиксирует продуктовую модель, матрицу возможностей **четырёх** семейств контроллеров — трёх Bluetooth LE (`Zengge`, `BanlanX`, `Star Lighting`) и Wi-Fi (`WLED` в домашней сети или через собственную точку доступа контроллера), — состав экранов, пользовательские сценарии и языково-нейтральный контракт между локальным интерфейсом (`WebView`) и нативным Go-ядром. Это вход для интерфейса (`docs/design-system.md`, каталог `ui/`) и для реализации ядра и Android APK.

---

## 1. Продуктовые принципы и ограничения

- **Полевой пульт, а не «умный дом».** Приложение в первую очередь управляет самостоятельными, выездными гирляндами, которые ни к какой комнате не привязаны. На главном экране первыми идут **отдельные гирлянды**, каждая — полноценная карточка с питанием и яркостью. Объединение в синхронные **группы** необязательно: пока групп нет, их секция не занимает места, остаётся лишь действие «+ Группа» (при двух и более гирляндах). Для домашних WLED, уже встроенных в умный дом, приложение служит удобным инструментом смены настроек контроллера.
- **Платформа:** только Android (API 31+ с runtime-разрешениями `BLUETOOTH_SCAN` с флагом `neverForLocation` и `BLUETOOTH_CONNECT`, совместимость вниз при необходимости через `ACCESS_FINE_LOCATION` на API ≤ 30).
- **Без облака и телеметрии:** без аккаунтов, регистрации, внешних API, аналитики и рекламы. Сеть используется только локально: BLE и прямой доступ к контроллерам **WLED** — в домашней сети (`HTTP JSON` / `WebSocket` / `mDNS`) или через собственную точку доступа контроллера (`WLED-AP`, адрес `4.3.2.1`), к которой телефон подключается через системный `WifiNetworkSpecifier` без интернета (`removeCapability(NET_CAPABILITY_INTERNET)`), а сокеты WLED привязываются к этой сети (`Network.bindSocket` / `bindProcessToNetwork`). Все профили, группы и настройки хранятся на устройстве.
- **Память настроек каждой гирлянды:** для каждой гирлянды любого семейства сохраняются **цветовой профиль** (порядок каналов `RGB…BGR`, у 4-канальных лент — с `W`) и **длина в светодиодах**. Ядро записывает их в контроллер, если он это умеет, иначе переставляет каналы программно в драйвере. Профиль определяется мастером по цветам (раздел 5), а не перебором вариантов.
- **Скорость и лёгкость UI:** мгновенный холодный старт, локальный интерфейс в системном `WebView` (`WebViewAssetLoader` + прямой мост сообщений без сетевого сервера для UI), плавный отклик 60/120 fps, оптимистичное обновление с защитой контроллеров от переполнения (коалесцирующая очередь команд ≥ 50 мс).
- **Эстетика без перегруза:** никаких дублирующихся вкладок, баннеров, псевдо-плееров и «облачных сцен»; чистая типографика, акценты цветом самого света, мгновенный доступ к питанию, яркости, цвету, избранному и встроенной в контроллер светомузыке.
- **Локализация:** все тексты интерфейса берутся из словаря по ключу (`ui/js/locales/*.js`), русский — язык по умолчанию; новый язык добавляется одним файлом словаря без правки шаблонов.
- **Языковая нейтральность спецификации:** структуры данных, конечные автоматы и JSON-сообщения моста (`Bridge API`) не привязаны к языку реализации ядра.

---

## 2. Матрица возможностей семейств контроллеров

По итогам анализа протоколов (`docs/protocols/zengge.md`, `docs/protocols/banlanx.md`, `docs/protocols/star-lighting.md`) и открытого JSON API WLED:

| Возможность | Zengge (`LEDnetWF` / `BLEv2` / `IOTBT`) | BanlanX (`SP5xxE` / `SP6xxE`, Gen 1–4) | Star Lighting (`LenzeTech ST17Hxx`) | WLED (`ESP8266` / `ESP32`, Wi-Fi) |
|---|---|---|---|---|
| **Транспорт и поиск** | BLE: AD `0x09` (`LEDnetWF*`/`IOTBT*`) + `0x5Axx` (`0x5A50..0x5A8F`, `0x5A02`), живой статус в рекламе (`bleVer ≥ 5`) | BLE: Company ID `0x5053` + байт модели `MfrData[0..1]` (поколение Gen 1..4) | BLE: непустое имя + сигнатура `0x15 0x35` по смещению `scanRecord[b+3..b+4]` | 1) домашняя сеть: mDNS `_wled._tcp.local.` + ручной ввод IP / имени; 2) **точка доступа WLED:** подключение к SSID (`WLED-AP` или свой) → `4.3.2.1` |
| **Канал управления** | GATT `0xFFFF` (`0xFF01`/`0xFF02`); легаси `0xFFE5`/`0xFFE9` + `0xFFE0`/`0xFFE4` | GATT `0xFFE0` (`0xFFE1` + опц. `0xFFE2`); новые `5833ff01` (`ff02`/`ff03`) | GATT `0xFFF0` (`0xFFF3` write / `0xFFF4` notify) | `GET/POST /json/state`, `/json/info`, `/json/cfg`, `/json/eff`, `/json/pal`, `/presets.json` + WebSocket `/ws` |
| **Чтение состояния** | Да (`0x81` 14B / `0xEA 0x81` / из рекламы) | Да (`A0 70 00` → `SC...`, `53 02 ...` 53B+, `AA 2F 00`, `88 8F 00`, `1D 00`) | Частично (Notify: яркость `0x05`, скорость `0x08`, таймер `0x0D`, sens `0x10`; остальное — оптимистично) | Полное, в реальном времени (`GET /json` + push по `/ws`) |
| **Питание** | `0x71`, `0x3B` (с плавностью), `0xE0 0x01`, легаси `0xCC` | `A0 62`, `53 50`, `AA 22`, `88 82`, `0F 01` | `BC 01 01 <01\|00> 55` | `{"on": true\|false}` |
| **Цвет** | `0x31`, `0x3B A1` (HSV), `0xE0 0x01`, `0xE2 0x0B`, `0xE1 0x03` | `A0 69`, `53 52` (+ `53 57` для FX), `AA 29`, `88 89`, `13 04` | `BC 04 06 <H:u16> <S:u16> 00 00 <R> <G> <B> 55` | 1–3 цветовых слота сегмента `seg.col[0..2]` (RGB/RGBW) |
| **Белый / CCT** | `0x31` (WW/CW), `0x3B B1` (temp%, bright%) | `A0 76` (`SP617E`), `53 61`/`53 60` + `53 51` (`SP630E` CCT/RGBW/RGBCCT) | `BC 13 02 <theta:0..360> 55` | `seg.cct` (если лента с белым каналом) |
| **Яркость (шкала)** | `0..100%` (Unified/IOTBT) или масштабирование RGB `0..255` | `0..255` (в музыкальном режиме у части моделей фиксирована) | `3..1000` (`BC 05 06 <B:u16> 00 00 00 00 55`) | `bri 0..255` |
| **Встроенные сцены** | 20 Simple (`0x61`), 44 Symphony Scene (`0x38`), 100–227 Function (`0x42`), 37+ паттернов IOTBT | 142 эффекта Gen 2, 146 SPI / 12 PWM Gen 4, 24 Gen 1, 20 Gen 3 | 68+ сцен по 6 вкладкам (`cmode1..93`, до `117`, `BC 06 02 <i/255> <i%255> 55`) | ~180+ эффектов (`/json/eff`) + **~70+ отдельных палитр** (`/json/pal`) + **пресеты в памяти контроллера** (`ps`, `/presets.json`) + сегменты (`seg`) |
| **Параметры сцен** | Скорость (инверсная `1..31` или `1..100`), яркость, FG/BG палитра, направление (`0x41`) | Скорость (`1..10`), длина (`1..150`/`240`), направление (Gen 1/1b/4), пауза (Gen 4), автоцикл | Скорость (`0..100`), яркость (`3..1000`), направление (`0x07`) | Скорость `sx` и интенсивность `ix` (`0..255`), палитра `pal`, выбор сегментов |
| **Аппаратный микрофон контроллера** | Simple `0x73` (5B), Symphony `0x73` с `src=0x27` (13B), IOTBT `0xE1 0x05` (26 реж.), `0xEC 0x04`+`0xEC 0x03` (9 реж.), `0xE0 0x10` | Источник `0x00` (`A0 6C 01 00` / `53 59 ... 00`), 18 SPI эффектов, 3 PWM, sens `1..16`, цвет для одноцветных | `BC 0F 01 01 55`, 4 режима `BC 11 01 <01..04> 55`, sens `0..100` (`BC 12`) | Usermod `AudioReactive`: эффекты с флагом `♪` в метаданных `/json/eff`, параметры `sx`/`ix`, палитра |
| **Цветовой профиль и длина** | Профиль приложения; аппаратно — IC-тип, порядок цветов и число пикселей (`0x62`) у Symphony, иначе программная перестановка | Порядок каналов (`0x64`/`0x6B`), длина (`0x68`/`0x55`) | Порядок RGB (`0x02`, `1..6`), число точек (`0x03`, `8..200`) | `/json/cfg`: `hw.led.total`, `hw.led.ins[].len`, `hw.led.ins[].order` |
| **Прочие настройки** | — | Тип выхода SP630E (`0x6A`), поведение при подаче питания (`0x0B`), RGB+W (`0x0A`) | 2 таймера (`0x0D`) | `/json/cfg`: лимит тока `hw.led.maxpwr` (мА), при подаче питания `def.on` / `def.bri` / `def.ps`; `/json/state`: ночник `nl`, синхронизация `udpn`; встроенная страница `/settings` |
| **Лимиты канала** | Последовательная очередь `onCharacteristicWrite`, пауза 250 мс после MTU (186), коалесцинг ≥ 50 мс | **Ровно 1 активное BLE-соединение**, интервал **≥ 50 мс** (≤ 20 записей/с) | Задержка **≥ 30–50 мс** между записями, повтор `0x0B`/`0x0C`/`0x50` при сбое | Мультиклиентский HTTP/WS без блокировки других приложений; коалесцинг слайдеров ≥ 50 мс; в режиме точки доступа сокеты привязаны к её сети |

---

## 3. Единая доменная модель (нормализация поверх 4 семейств)

Интерфейс не знает про байты, поколения и HTTP: ядро отдаёт единую нормализованную модель.

### 3.1. Возможности устройства (`DeviceCapabilities`)
- `family`: `"zengge" | "banlanx" | "starlight" | "wled" | "unknown"`
- `transport`: `"ble" | "wifi_lan"` (точка доступа WLED — тоже `wifi_lan`, режим указан в `transportMeta`)
- `subProtocol`: `"zengge_classic" | "zengge_unified" | "zengge_symphony" | "zengge_iotbt" | "zengge_legacy" | "banlanx_gen1" | "banlanx_gen1b" | "banlanx_gen2" | "banlanx_gen3" | "banlanx_gen4" | "starlight_v1" | "wled_json"`
- `supportsRgb`, `supportsWhite`, `supportsCct`: цветовые режимы
- `supportsColorSlots`: число цветовых слотов `1..3` (`3` у WLED: основной, второй, фон)
- `supportsPalettes`: отдельный выбор палитры, независимый от эффекта (WLED)
- `supportsDevicePresets`: пресеты, хранящиеся в памяти контроллера (WLED `ps`)
- `supportsSegments`: сегменты ленты (WLED `seg`)
- `supportsSpeed`, `supportsIntensity`, `supportsDirection`, `supportsEffectLength`, `supportsEffectPause`, `supportsEffectLoop`: регуляторы сцен
- `supportsHardwareMic`: встроенный микрофон контроллера (у WLED — usermod `AudioReactive`)
- `supportsMicColor`: выбор цвета или палитры для музыкальных эффектов
- `supportsMicBrightness`: яркость в музыкальном режиме регулируется (у BanlanX Gen 2–4 обычно `false`)
- `supportsStateReadback`: полное состояние читается при подключении
- `singleConnectionExclusive`: `true` для BanlanX (при ошибке подключения подсказать закрыть штатное приложение)
- `minWriteIntervalMs`: минимальная пауза между записями (`50` для BanlanX, `30`–`50` для Star Lighting и Zengge, `50` для WLED)
- `channelsCount`: независимые каналы (обычно `1`; `2`/`4`/`8` для `SP601E`/`SP602E`/`SP608E`)

### 3.2. Нормализованное состояние (`DeviceState`)
- `connection`: `"disconnected" | "scanning" | "connecting" | "ready" | "busy_other_app" | "unreachable_lan" | "error"`
- `transportMeta`: `{ kind: "ble", mac, rssi }`; для WLED в домашней сети `{ kind: "wifi", ip, host, ws }` (`ws` — WebSocket открыт); для WLED с собственной точкой доступа `{ kind: "wifi", wledMode: "ap", apSsid, apJoined, ip: "4.3.2.1", ws }` (`apJoined` — телефон сейчас подключён к этой сети)
- `power`: `boolean`
- `activeMode`: `"color" | "white_cct" | "scene" | "preset" | "hardware_mic"`
- `brightness`: `0..100` (драйвер пересчитывает в `0..255` для BanlanX и WLED, `3..1000` для Star Lighting)
- `color`: `{ r, g, b }` — основной слот; `secondaryColors`: `[RGB, RGB]` — второй и фоновый слоты (WLED)
- `cct`: `{ warmthPct: 0..100, whiteLevelPct: 0..100 }` (если `supportsCct` или `supportsWhite`)
- `paletteId`: идентификатор палитры (WLED) или `null`
- `scene`: `{ sceneId: string, nativeId: int, speedPct, intensityPct, directionForward, lengthPct, paused, loop }`
- `activePresetId`: пресет контроллера (WLED) или `null`
- `segments`: `{ all: bool, items: [{ id, name, start, stop, selected }] }` (WLED) или `null`
- `hardwareMic`: `{ enabled, effectId, nativeEffectId, sensitivityPct, primaryColor?, secondaryColor? }`
- `rssi`: дБм, `lastSeenMs`: timestamp

### 3.3. Сохраняемые настройки гирлянды (`config`)
Хранятся в приложении за каждой гирляндой и, где контроллер это умеет, записываются в него:
- все семейства: `colorOrder` — цветовой профиль: буквы логических цветов в порядке сырых выходов контроллера (`GRB` — на первый выход идёт зелёный); 3 буквы (`RGB`, `RBG`, `GRB`, `GBR`, `BRG`, `BGR`) или 4 буквы с `W` у RGBW-лент (`GRBW`, `WRGB` и т. п.); `ledCount` — длина в светодиодах;
- BLE по модели: `lightType` (`SP630E`), `onPowerState` (`on | off | last`), `timers` (`[{ on, enabled, time: "HH:MM", days: "daily" | "weekdays" | "weekends" }]`);
- WLED: `maxPowerMa` (лимит тока блока питания или повербанка, `0` — без лимита), `bootOn`, `bootBrightness` (`0..100`), `bootPresetId` (`0` — нет), `nightlight { on, durMin }`, `udpSync { send, recv }`, `wledConn { mode: "lan" | "ap", host?, apSsid? }`.

Соответствие WLED: `ledCount` → `hw.led.total` и `hw.led.ins[0].len`; `colorOrder` → `hw.led.ins[0].order` (`GRB 0`, `RGB 1`, `BRG 2`, `RBG 3`, `BGR 4`, `GBR 5`; положение `W` — отдельным полем выхода); `maxPowerMa` → `hw.led.maxpwr`; `bootOn` / `bootBrightness` / `bootPresetId` → `def.on` / `def.bri` / `def.ps`; `nightlight` / `udpSync` → `nl` / `udpn` в `/json/state`. После изменения параметров ленты ядро перезапускает контроллер, интерфейс предупреждает об этом.

### 3.4. Сцены, пресеты и избранное
1. **Нативный каталог устройства:** полный список сцен и музыкальных эффектов, сгруппированный по категориям `calm` («Спокойные»), `rainbow` («Радуга»), `dynamic` («Динамика»), `holiday` («Праздник»). У WLED каталог эффектов, палитр и пресетов загружается с контроллера при подключении (`device.catalogLoaded`), эффект и палитра выбираются независимо. Названия сцен приходят от ядра на языке интерфейса (у WLED — собственные имена контроллера).
2. **Кросс-брендовые пресеты для групп:** «Тёплый уют», «Плавное дыхание», «Мерцание звёзд», «Радуга», «Бегущая волна», «Огонь», «Праздничная», «Ритм под музыку», «Энергия под музыку». Таблица маппинга драйвера переводит каждый в ближайший нативный эффект семейства (`zengge` / `banlanx` / `starlight` / `wled`).
3. **Избранное:** снимок состояния гирлянды или группы, применяется в 1 касание.

---

## 4. Конечный автомат подключения и коалесцирующая очередь

```text
[DISCONNECTED] --(connect)--> [CONNECTING] --(BLE: services + MTU + notify + handshake | WLED: GET /json + WS)--> [READY]
      ^                             |                                                                              |
      |                  (timeout / busy / host unreachable)                                                (link lost)
      |                             v                                                                              v
      +--------- [ERROR / BUSY_OTHER_APP / UNREACHABLE_LAN] <---(retries exhausted)--- [RECONNECTING]
```

Для WLED с собственной точкой доступа `connect` сначала подключает телефон к её сети (`wled.connectAp`), затем открывает HTTP/WS на `4.3.2.1`.

### Правила очереди команд (на устройство)
- **Coalescable (схлопываемые):** `setColor`, `setCct`, `setBrightness`, `setSpeed`, `setIntensity`, `setLength`, `setMicSensitivity`. При свайпе хранится только последнее значение; отправка не чаще `minWriteIntervalMs` (≥ 50 мс) и немедленно при `commit: true` (палец отпущен).
- **Ordered (последовательные):** `setPower`, `setScene`, `setPalette`, `setPreset`, `setSegments`, `setHardwareMic`, `queryState`, `setConfig`, `probeRawChannel`. Не теряются, строго по порядку.
- **Групповая отправка (fan-out):** команда группе ставится в очереди всех устройств параллельно (BLE GATT и WLED HTTP/WS); отказ одной гирлянды не блокирует остальные и возвращается в `group.partialFailure`.
- **Оптимистичный UI:** интерфейс сразу показывает новое значение; подтверждение (Notify, WebSocket) мягко синхронизирует состояние без скачков во время жеста.

---

## 5. Состав экранов (подробно — `docs/design-system.md`)

1. **«Свет» (главная):** общий выключатель; **список отдельных гирлянд** — карточка с индикатором цвета/сцены/микрофона, транспортом (Bluetooth / Wi-Fi), тумблером и встроенной яркостью, а у WLED с собственной точкой доступа — кнопка «Подключиться к `<SSID>`» в одно касание; лента «Избранного»; блок «Группы» — только если группы созданы, иначе лишь действие «+ Группа»; пустое состояние первого запуска. В боевом режиме на пустом экране и в подвале главной доступна кнопка входа в изолированный **Демо-режим** (без затрагивания реальных сохранённых гирлянд и без запросов BLE/Wi-Fi); в демо-режиме отображается плашка `ДЕМО-РЕЖИМ` с выходом обратно к реальным гирляндам в одно касание.
2. **Управление гирляндой или группой:** постоянный ползунок яркости + режимы **Цвет** (круг, быстрые цвета, до 3 слотов у WLED, «Белый» при поддержке), **Сцены** (категории; у WLED — эффекты, палитры, пресеты контроллера, сегменты, скорость и интенсивность; у BLE — только поддерживаемые параметры), **Музыка** (встроенный микрофон контроллера, работает автономно; у WLED — эффекты `AudioReactive ♪`; честное сообщение для моделей без микрофона).
3. **Поиск:** одновременно BLE-сканер и mDNS `_wled._tcp`; блок «Точка доступа WLED» (имя сети, пароль, подключение в одно касание); поле «WLED по адресу в сети» (при недоступности WLED сразу предлагает снять сетевой слепок локального узла); заметный блок **«Гирлянда не распознана? Перехват и определение»** с фильтром по имени/MAC/UUID, скрытием слабых (`< −80 дБм`) и безымянных устройств, отображением MAC, RSSI, Company ID / Service UUID и подсказки классификатора + переход в живой перехват; понятные состояния (Bluetooth выключен, нет разрешений, нет Wi-Fi, контроллер занят, WLED не отвечает, точка доступа не найдена).
4. **Настройки гирлянды (лист):** название, участие в группах (если они есть); блок **«Гирлянда»** для всех семейств — текущий цветовой профиль, главная кнопка **«Определить по цветам»**, сворачиваемый «Выбрать профиль вручную», длина в светодиодах; для BLE — тип ленты (`SP630E`), поведение при подаче питания, таймеры; для WLED — адрес и прошивка, подключение (домашняя сеть или точка доступа), лимит тока, поведение при подаче питания (включаться, стартовая яркость, пресет), ночник, синхронизация, кнопка **«Инженерные настройки WLED»** (встроенная страница `/settings` контроллера); переход в диагностику, удаление.
5. **Мастер цветового профиля (лист):** ядро зажигает сырой выход №1 контроллера, экран спрашивает «Каким цветом сейчас светится гирлянда?» с крупными кнопками «Красный / Зелёный / Синий» (и «Белый» у RGBW). На следующем шаге зажигается выход №2, а кнопки показывают **только ещё не названные цвета**. Последний выход вычисляется: для RGB хватает 2 нажатий, для RGBW — 3. Затем мастер показывает найденный профиль, светит через него цветом последнего (вычисленного) выхода и спрашивает «Профиль определён: GRB. Сейчас гирлянда должна светиться синим — всё верно?» → «Да, сохранить» (профиль сохраняется за гирляндой, гирлянда возвращается в прежний режим) или «Пройти заново». Закрытие мастера без сохранения возвращает гирлянду как было.
6. **Перехват и диагностика в 1 тап:**
   - **Незнакомая BLE-гирлянда (живая GATT-сессия):** подключение к любому обнаруженному MAC без добавления в список, авточтение `0x1800` / `0x180A` (имя, производитель, модель, прошивка, аппаратная/ПО ревизии, PnP ID) и читаемых характеристик (`HEX` + `ASCII`), автоподписка на все `NOTIFY`/`INDICATE`, эвристический классификатор сигнатур, 1-тап пробники популярных протоколов (`ELK-BLEDOM`, `Triones`, `MagicHome`, `Zengge`, `BanlanX`, `Star Lighting`) и произвольный `HEX` с паузой ≥ 50 мс, кнопка **«Гирлянда отреагировала!»** с фиксацией сработавшего `TX`-кадра и последних `RX`-ответов, живой лог до 200 кадров и экспорт полного паспорта JSON («Скопировать паспорт» / «Поделиться»); при выходе с экрана сырое GATT-соединение гарантированно освобождается.
   - **Незнакомый Wi-Fi узел (строго локальные адреса RFC1918 / link-local / `.local` / `4.3.2.1`, без loopback и публичного интернета):** проверка портов `80`, `5577`, `8080`, короткий HTTP-слепок `/`, `/json/info`, `/cm?cmnd=Status0`, эвристика (`WLED` / `Tasmota` / `ESPHome` / `MagicHome Wi-Fi`), фиксация реакции и экспорт паспорта `garland.wifiProbeDump/1`.
   - **WLED:** снимок `/json/info` + `/json/state` + `/json/cfg`, состояние WebSocket и живой лог JSON-кадров.

---

## 6. Языково-нейтральный контракт Bridge API (Go-ядро ↔ Offline WebView)

Обмен локальный, без HTTP/WebSocket-сервера для UI: `WebViewCompat.addWebMessageListener` (объект `window.GarlandBridge` с `postMessage`) или `WebMessagePort`, переданный странице сообщением `"garland:port"`. По умолчанию в APK всегда активен живой нативный мост; пользователь может в любой момент переключиться в изолированный **Демо-режим** (встроенный офлайн-симулятор в памяти интерфейса без затрагивания сохранённых гирлянд Go-ядра) и вернуться к живому мосту в одно касание. Если нативного моста нет (браузер, превью), симулятор включается автоматически.

### Формат сообщений

**Запрос от UI к ядру:**
```json
{ "id": "req_0042", "method": "device.setColor", "params": { "deviceId": "02:00:5A:00:00:01", "r": 255, "g": 120, "b": 20, "commit": false } }
```

**Ответ ядра:** `{"id": "req_0042", "ok": true, "data": {}}`; при ошибке `{"id": "req_0042", "ok": false, "error": {"code": "DEVICE_BUSY_SINGLE_CONN", "message": "..."}}`.

**Push-событие ядра:** `{"event": "device.stateChanged", "payload": {"deviceId": "...", "state": {...}}}`.

### Описание устройства для интерфейса

`app.getBootstrap` возвращает `{ app, ble: { adapter }, lan: { network, ssid, apSsid }, devices[], groups[], favorites[], presets[] }`. Каждый элемент `devices[]`:
- `id`, `name`, `family`, `model`, `subProtocol`;
- `caps` — `DeviceCapabilities`, `state` — `DeviceState`;
- `catalog` — `{ scenes: [{ id, nativeId, name, category, palette[], profiles?: [{ id, nativeId, name, palette[] }], supportsColor? }], mic: [{ id, nativeId, name, supportsColor }], palettes?: [{ id, name, colors[] }], presets?: [{ id, name, palette[] }] }` (`palette`/`colors` — HEX-цвета для превью; однотипные по движению сцены сгруппированы в одну карточку с выбором цветовой гаммы `profiles`);
- `config` — сохранённые настройки (раздел 3.3);
- `configOptions` — допустимые значения у модели: `colorOrders` (3-буквенные профили `RGB…BGR`; для 4-канальных `RGBW`-лент, определяемых приоритетно по `lightType` или 4-буквенному `colorOrder`, интерфейс и ядро поддерживают все 24 4-буквенные перестановки с `W`), `ledRange` (`[min, max]`), `lightTypes`, `onPowerStates`, `timers`; отсутствующее поле — настройки нет;
- `info` — только WLED: `{ ver, arch, leds, fps, wifiSignalPct, rssi, uptimeS, freeHeap, mac, segments }`.

`groups[]`: `{ id, name, members[] }`; `favorites[]`: `{ id, name, target: { kind: "device"|"group", id }, preview[], snapshot? }` (опциональный `snapshot` `{ activeMode?, color?, sceneNativeId?, preset?, brightness? }` используется интерфейсом для мгновенного оптимистичного обновления состояния группы/гирлянды и может отсутствовать); `presets[]` — кросс-брендовые пресеты `{ id, name, category, palette[], mic? }`.

### Базовый перечень методов Bridge API

| Метод | Параметры и назначение | Класс очереди |
|---|---|---|
| `app.getBootstrap` | Первичная загрузка (см. выше) | Sync |
| `discovery.startScan` | `{ includeUnknown }` — BLE-сканирование и mDNS `_wled._tcp` одновременно; при выключенном Bluetooth или без разрешений ядро показывает системный запрос Android; ответ `{ ble, lan }` | Ordered |
| `discovery.stopScan` | Остановка поиска | Ordered |
| `wled.probeHost` | `{ host, add }` — проверить WLED по IP или имени в домашней сети и добавить; ответ `{ added, device, info }` | Ordered |
| `wled.connectAp` | `{ deviceId?, ssid, passphrase?, add? }` — подключить телефон к точке доступа WLED (`WifiNetworkSpecifier`, без интернета) и открыть контроллер на `4.3.2.1`; без `deviceId` с `add: true` добавляет найденный контроллер; ответ `{ ip, added, device }`. Одновременно активна одна точка доступа | Ordered |
| `wled.disconnectAp` | `{ deviceId? }` — отпустить сеть точки доступа | Ordered |
| `wled.openNativeSettings` | `{ deviceId }` — открыть встроенную страницу `/settings` контроллера в отдельном окне приложения (Wi-Fi, пины, модули) | Ordered |
| `device.add` | `{ address }` — добавить найденное устройство; ответ — описание устройства | Ordered |
| `device.remove` | `{ deviceId }` | Ordered |
| `device.rename` | `{ deviceId, name }` | Ordered |
| `device.connect` | `{ deviceId }` — подключение GATT или WLED HTTP/WS (для точки доступа — с подключением к её сети) | Ordered |
| `device.disconnect` | `{ deviceId }` | Ordered |
| `device.setPower` | `{ deviceId, on }` | Ordered |
| `device.setBrightness` | `{ deviceId, pct: 0..100, commit }` | Coalescable |
| `device.setColor` | `{ deviceId, r, g, b, slot?: 0..2, commit }` — `slot` для WLED (`0` основной, `1` второй, `2` фон) | Coalescable |
| `device.setCct` | `{ deviceId, warmthPct, brightnessPct, commit }` | Coalescable |
| `device.setScene` | `{ deviceId, nativeId?, speedPct?, intensityPct?, directionForward?, lengthPct?, paused?, loop?, paletteId?, commit? }` | Ordered / Coalescable (ползунки) |
| `device.setPalette` | `{ deviceId, paletteId }` — палитра WLED | Ordered |
| `device.setPreset` | `{ deviceId, presetId }` — пресет из памяти контроллера WLED (`ps`) | Ordered |
| `device.setSegments` | `{ deviceId, all, ids[] }` — к каким сегментам WLED применять команды | Ordered |
| `device.setHardwareMic` | `{ deviceId, enabled?, nativeEffectId?, sensitivityPct?, primaryColor?, secondaryColor?, paletteId?, brightnessPct?, commit? }` | Ordered / Coalescable (чувствительность) |
| `device.setConfig` | `{ deviceId, colorOrder?, ledCount?, lightType?, onPowerState?, timers?, maxPowerMa?, bootOn?, bootBrightness?, bootPresetId?, nightlight?, udpSync?, wledConn? }` — сохранить настройки гирлянды и записать в контроллер то, что он умеет хранить (раздел 3.3); ответ `{ config }` | Ordered |
| `device.probeRawChannel` | Мастер цветового профиля. `{ deviceId, channel: 0..3 }` — подать `255` строго в сырой выход `channel` в обход текущего профиля (ядро пересчитывает через сохранённый порядок, аппаратный или программный); `{ deviceId, colorOrder, color: { r, g, b, w? } }` — показать логический цвет через профиль-кандидат; `{ deviceId, restore: true }` — завершить и вернуть состояние. Первый вызов запоминает исходное состояние гирлянды, повторные его не перезаписывают. Симулятор дополнительно отвечает `{ demoLit }` — цвет, которым светилась бы лента | Ordered |
| `group.save` | `{ groupId?, name, members[] }` — создать или изменить группу | Ordered |
| `group.delete` | `{ groupId }` | Ordered |
| `group.apply` | `{ groupId, action: "power"\|"brightness"\|"color"\|"cct"\|"preset"\|"hardwareMic", ... , commit? }`; ответ `{ failed[] }` | Fan-out |
| `favorite.save` | `{ name, target }` — снимок текущего состояния | Ordered |
| `favorite.delete` | `{ favoriteId }` | Ordered |
| `favorite.apply` | `{ favoriteId }` | Ordered |
| `diag.captureDump` | `{ deviceId, share? }` — BLE (`garland.gattDump/1`): реклама + Device Info + GATT-дерево со значениями + классификатор + реакции + лог (до 200 кадров); Wi-Fi (`garland.wifiProbeDump/1`, `deviceId = "wifi:<host>"`): порты + HTTP-слепок + классификатор + реакции + лог; WLED (`garland.wledDump/1`): `/json/info` + `/json/state` + `/json/cfg` + лог; `share: true` — ядро открывает системное меню «Поделиться» | Ordered |
| `diag.openSession` | `{ deviceId \| address }` — открыть живую отладочную GATT-сессию к любому MAC (без добавления в сохранённые), последовательно прочитать `0x1800`/`0x180A` и до 16 `READ`-характеристик, подписаться на `NOTIFY`/`INDICATE`, классифицировать устройство; ответ `{ deviceId, name, connected, mtu, advertisement, deviceInfo, gatt, subscribed, classification, probes, reactions }` | Ordered |
| `diag.closeSession` | `{ deviceId? }` — закрыть активную диагностическую сессию и освободить сырое GATT-соединение (не разрывая рабочую сессию уже подключённой сохранённой гирлянды) | Ordered |
| `diag.readChar` | `{ deviceId, serviceUuid?, charUuid }` — вручную прочитать `READ`-характеристику на активной сессии, записать в лог `RX` и вернуть `{ deviceId, serviceUuid, charUuid, hex, ascii }` | Ordered |
| `diag.probeWrite` | `{ deviceId, serviceUuid?, charUuid?, hex?, probeId?, action?, withResponse? }` — отправить произвольный HEX (до 512 Б) или 1-тап пробник популярного LED-протокола с защитной паузой ≥ 50 мс; ответ `{ deviceId, serviceUuid, charUuid, hex, note, frame }` | Ordered |
| `diag.markReaction` | `{ deviceId, reaction, note?, frameTs?, charUuid?, txHex? }` — зафиксировать реакцию ленты (`turned_on \| changed_color \| blinked \| turned_off \| other`) с привязкой к последнему `TX`-кадру и до 5 последних `RX`-кадров; ответ `{ reaction, reactions }` | Ordered |
| `diag.probeHttp` | `{ host }` — сетевой пробник незнакомого локального Wi-Fi узла (строго RFC1918, link-local, `.local` или `4.3.2.1`; loopback и публичные IP отклоняются): TCP-порты `80`/`5577`/`8080`, короткие HTTP GET `/`, `/json/info`, `/cm?cmnd=Status0` (до 2 КБ) и классификация; ответ `{ deviceId, host, resolvedIp, ports, httpProbes, classification, reactions }` | Ordered |
| `scenepack.get` | `{ share? }` — вернуть метаданные активного каталога сцен `scene-pack.json` (`schema`, `version`, `source`, `url`, `defaultUrl`, `paletteCount`, `customPalettes`, `sceneDefaults`, `json`); при `share: true` открывает системное меню «Поделиться» | Ordered |
| `scenepack.import` | `{ json }` — строго провалидировать `garland.scenePack/1`, атомарно сохранить в `DataDir/scene-pack.json` и пересобрать каталоги всех BLE-гирлянд с рассылкой `device.catalogLoaded` | Ordered |
| `scenepack.updateUrl` | `{ url? }` — скачать `scene-pack.json` строго по `https://` через валидированный интернет-маршрут (до 512 КБ, таймаут 10 с), провалидировать и применить горячим слоем | Ordered |
| `scenepack.reset` | `{ keepCustom? }` — удалить локальный слой `scene-pack.json` и вернуться к встроенному офлайн-каталогу (по умолчанию сохраняя пользовательские гаммы `customPalettes`) | Ordered |
| `scenepack.savePalette` | `{ id?, name, colors[] }` — создать или обновить пользовательскую цветовую гамму (2..6 HEX-цветов), сохранить в `state.json` и сразу добавить в профили «Симфонии» и плавных переливов | Ordered |
| `scenepack.deletePalette` | `{ id }` — удалить пользовательскую цветовую гамму и обновить каталоги устройств | Ordered |
| `app.checkUpdate` | `{ force?, repo? }` — проверить наличие новой версии APK в GitHub Releases (`/releases/latest`) через валидированный интернет-маршрут (в фоновом режиме не чаще 1 раза в 6 часов, бесшумно в офлайне) | Ordered |
| `app.installUpdate` | `{ apkUrl?, sha256Url? }` — скачать `garland-release.apk` строго по `https://` с `github.com`/`*.githubusercontent.com`, сверить SHA-256 и сертификат подписи, и запустить установку через Android `PackageInstaller` | Ordered |

### События ядра (`event`)
- `ble.adapterState` — `{ adapter: on | off | permissions_missing, scanning? }`
- `lan.networkState` — `{ network: wifi | unavailable, apSsid? }` (`apSsid` — точка доступа WLED, к которой подключён телефон, или `null`)
- `scan.discovered` — найденное устройство: `{ address, name, family, model, transport, ip?, companyId?, serviceUuids?, hint?, rssi, compatible, busy }`
- `device.connectionChanged` — `{ deviceId, connection }`
- `device.stateChanged` — `{ deviceId, state }` после Notify, WebSocket или команды
- `device.catalogLoaded` — `{ deviceId, kind: scenes | mic | palettes | presets, items[] }` (WLED)
- `group.partialFailure` — `{ groupId, action, failed: [{ deviceId, code }] }`
- `diag.frame` — `{ ts, deviceId, dir: TX | RX, char, hex, json?, note }`; поток активен, пока открыт экран диагностики

### Стандартные коды ошибок
`BLE_ADAPTER_OFF`, `BLE_PERMISSIONS_DENIED`, `MIC_PERMISSION_DENIED`, `LAN_UNAVAILABLE`, `WLED_HOST_UNREACHABLE`, `WLED_AP_CONNECT_FAILED`, `DEVICE_NOT_FOUND`, `DEVICE_DISCONNECTED`, `DEVICE_BUSY_SINGLE_CONN`, `GATT_DISCOVERY_FAILED`, `GATT_WRITE_FAILED`, `GATT_TIMEOUT`, `UNSUPPORTED_CAPABILITY`, `INVALID_PARAMS`.

### Вызовы интерфейса со стороны Android
Страница экспортирует `window.GarlandUI`: `back()` — системная кнопка «Назад» (возвращает `false`, когда приложение нужно закрыть), `setTheme("dark" | "light")`, `setLocale(tag)` — язык интерфейса (при отсутствии словаря остаётся русский), `setInsets(top, bottom)` — высоты системных панелей в CSS-пикселях для edge-to-edge WebView (Android 12–15: статус-бар и полоса жестов не перекрывают шапку, листы и нижние кнопки).
