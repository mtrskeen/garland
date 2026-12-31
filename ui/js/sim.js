/* Offline simulator of the native core. Speaks exactly the Bridge API JSON protocol, so the UI
   cannot tell it from the Android bridge. Used only when no native bridge is present.
   Frames in the diagnostic log follow the reference codecs in internal/protocol/*. */
(function (G) {
  'use strict';
  var U = G.util;

  /* ---------- palettes and catalogs ---------- */
  var P = {
    rainbow: ['#ff5f57', '#ffb347', '#ffe066', '#7ee081', '#5ec8f2', '#8f7cf6', '#e57cd8'],
    warm: ['#ffb56b', '#ff9a4d', '#ffcf8f'],
    fire: ['#ff4b2b', '#ff8c2b', '#ffd36b'],
    ocean: ['#2d7ff9', '#3fd0d4', '#7be0c3'],
    stars: ['#1a1f3a', '#ffffff', '#9fb4ff'],
    xmas: ['#e2453c', '#ffffff', '#3dbb6b'],
    candy: ['#ff6fae', '#8f7cf6', '#5ec8f2'],
    breath: ['#3b2a63', '#8f7cf6', '#3b2a63'],
    rgb: ['#ff4d4d', '#4dff88', '#4d8bff'],
    gold: ['#ffcf6b', '#fff2cf', '#ffb347']
  };

  function sc(nativeId, name, category, palette) {
    return { id: 'n' + nativeId, nativeId: nativeId, name: name, category: category, palette: palette };
  }

  var CATALOG = {
    zengge_symphony: {
      scenes: [
        { id: 'n37', nativeId: 37, name: 'Симфония', category: 'rainbow', palette: P.rainbow, appendCustom: true, profiles: [
          { id: 'n37', nativeId: 37, name: 'Радужный поток', palette: P.rainbow },
          { id: 'n29', nativeId: 29, name: 'Акварель', palette: P.candy },
          { id: 'n41', nativeId: 41, name: 'Триколор', palette: P.rgb },
          { id: 'n33', nativeId: 33, name: 'Океан', palette: P.ocean },
          { id: 'n910', nativeId: 910, name: 'Закат (мягкая)', palette: ['#ff6b4a', '#ff8fb1', '#9b6bff', '#ffb86c'] },
          { id: 'n911', nativeId: 911, name: 'Неон (мягкая)', palette: ['#ff4fd8', '#3fd0ff', '#6e5bff', '#4dffb8'] },
          { id: 'n912', nativeId: 912, name: 'Север (мягкая)', palette: ['#6be6c1', '#52b6ff', '#8f7cf6', '#9ef0e1'] },
          { id: 'n913', nativeId: 913, name: 'Янтарь (мягкая)', palette: ['#ff9b3d', '#ffd27a', '#ff6f42', '#ffe5b4'] }
        ] },
        sc(1, 'Плавная смена', 'calm', P.rainbow), sc(2, 'Нарастание и угасание', 'calm', P.warm),
        sc(43, 'Тёплый старт', 'calm', P.gold),
        sc(3, 'Быстрая смена', 'dynamic', P.rgb), sc(5, 'Бегущая точка', 'dynamic', P.ocean),
        sc(9, 'Наложение', 'dynamic', P.candy), sc(4, 'Стробоскоп', 'dynamic', P.stars),
        sc(21, 'Чередование', 'holiday', P.xmas), sc(19, 'Огни на чёрном', 'holiday', P.gold)
      ],
      mic: [
        { id: 'm1', nativeId: 1, name: 'Спектр', supportsColor: true },
        { id: 'm2', nativeId: 2, name: 'Звёздный взрыв', supportsColor: true },
        { id: 'm3', nativeId: 3, name: 'Отскок', supportsColor: true },
        { id: 'm6', nativeId: 6, name: 'Стробоскоп', supportsColor: false },
        { id: 'm10', nativeId: 10, name: 'Барабаны', supportsColor: true },
        { id: 'm12', nativeId: 12, name: 'Водопад', supportsColor: false },
        { id: 'm15', nativeId: 15, name: 'Фейерверк', supportsColor: false },
        { id: 'm9', nativeId: 9, name: 'Пульс', supportsColor: true }
      ]
    },
    banlanx_gen4: {
      scenes: [
        sc(0x62, 'Дыхание', 'calm', P.breath), sc(0x92, 'Градиент', 'calm', P.warm),
        sc(0x4E, 'Звёзды', 'calm', P.stars), sc(0x01, 'Радуга', 'rainbow', P.rainbow),
        sc(0x02, 'Радужный метеор', 'rainbow', P.rainbow), sc(0x05, 'Радужная волна', 'rainbow', P.rainbow),
        sc(0x09, 'Огонь', 'dynamic', P.fire), sc(0x0F, 'Комета', 'dynamic', P.candy),
        sc(0x32, 'Волна', 'dynamic', P.ocean), sc(0x69, 'Наслоение', 'dynamic', P.rgb),
        sc(0x77, 'Флаг', 'holiday', P.xmas), sc(0x07, 'Радужные звёзды', 'holiday', P.gold)
      ],
      mic: [
        { id: 'm1', nativeId: 0x01, name: 'Спектр', supportsColor: false },
        { id: 'm2', nativeId: 0x02, name: 'Спектр, один цвет', supportsColor: true },
        { id: 'm3', nativeId: 0x03, name: 'Звёзды', supportsColor: false },
        { id: 'm5', nativeId: 0x05, name: 'Энергия', supportsColor: false },
        { id: 'm7', nativeId: 0x07, name: 'Пульс', supportsColor: false },
        { id: 'm8', nativeId: 0x08, name: 'Пульс, один цвет', supportsColor: true },
        { id: 'm13', nativeId: 0x0D, name: 'VU-метр', supportsColor: false },
        { id: 'm17', nativeId: 0x11, name: 'Сердцебиение', supportsColor: false },
        { id: 'm18', nativeId: 0x12, name: 'Вечеринка', supportsColor: false }
      ]
    },
    starlight_v1: {
      scenes: [
        { id: 'n57', nativeId: 57, name: 'Бегущий градиент', category: 'calm', palette: ['#ffb899', '#ff9ebb', '#d4a5ff'], profiles: [
          { id: 'n57', nativeId: 57, name: 'Пастель', palette: ['#ffb899', '#ff9ebb', '#d4a5ff'] },
          { id: 'n61', nativeId: 61, name: 'Тёпло-бирюзовый', palette: ['#ffb36b', '#3fd0d4'] },
          { id: 'n62', nativeId: 62, name: 'Лаванда-океан', palette: ['#b8a9ff', '#9cd3ff'] },
          { id: 'n55', nativeId: 55, name: 'Радуга', palette: P.rainbow },
          { id: 'n59', nativeId: 59, name: 'Океан', palette: P.ocean }
        ] },
        { id: 'n70', nativeId: 70, name: 'Поток с белым', category: 'holiday', palette: ['#ff4d4d', '#ffffff'], profiles: [
          { id: 'n70', nativeId: 70, name: 'Красный', palette: ['#ff4d4d', '#ffffff'] },
          { id: 'n73', nativeId: 73, name: 'Тёплое золото', palette: ['#ffcf6b', '#ffffff'] },
          { id: 'n71', nativeId: 71, name: 'Изумруд', palette: ['#3dbb6b', '#ffffff'] },
          { id: 'n72', nativeId: 72, name: 'Океан', palette: ['#2d7ff9', '#ffffff'] },
          { id: 'n75', nativeId: 75, name: 'Пурпур / Сакура', palette: ['#ffc4d6', '#ffe3ec'] }
        ] },
        { id: 'n93', nativeId: 93, name: 'Бегущая строка', category: 'rainbow', palette: ['#8ef2d1', '#8cc9ff', '#c7a8ff'], profiles: [
          { id: 'n93', nativeId: 93, name: 'Пастель', palette: ['#8ef2d1', '#8cc9ff', '#c7a8ff'] },
          { id: 'n91', nativeId: 91, name: 'Радуга', palette: P.rainbow },
          { id: 'n84', nativeId: 84, name: 'Красный', palette: ['#ff4d4d', '#ff8070'] },
          { id: 'n87', nativeId: 87, name: 'Тёплый', palette: P.warm }
        ] },
        { id: 'n76', nativeId: 76, name: 'Комета (шлейф)', category: 'dynamic', palette: P.rainbow, profiles: [
          { id: 'n76', nativeId: 76, name: 'Радуга', palette: P.rainbow },
          { id: 'n77', nativeId: 77, name: 'Красный', palette: ['#ff4d4d', '#ff8070'] },
          { id: 'n80', nativeId: 80, name: 'Тёплый', palette: P.warm },
          { id: 'n81', nativeId: 81, name: 'Бирюза', palette: P.ocean }
        ] },
        { id: 'n37', nativeId: 37, name: 'Раскрытие от центра', category: 'holiday', palette: ['#ffc4d6', '#ffe3ec'], profiles: [
          { id: 'n37', nativeId: 37, name: 'Пастель', palette: ['#ffc4d6', '#ffe3ec'] },
          { id: 'n35', nativeId: 35, name: 'Радуга', palette: P.rainbow },
          { id: 'n38', nativeId: 38, name: 'Красный', palette: ['#ff4d4d', '#ff8070'] }
        ] },
        { id: 'n47', nativeId: 47, name: 'Мягкое дыхание', category: 'calm', palette: ['#b8a9ff', '#d9c2ff'], profiles: [
          { id: 'n47', nativeId: 47, name: 'Пастель', palette: ['#b8a9ff', '#d9c2ff'] },
          { id: 'n905', nativeId: 905, name: 'Тёплая свеча', palette: ['#ffcf87', '#ffa85c'] },
          { id: 'n10', nativeId: 10, name: 'Радуга', palette: P.breath }
        ] },
        { id: 'n901', nativeId: 901, name: 'Плавный перелив всей ленты', category: 'calm', palette: ['#ffb899', '#ff9ebb', '#d4a5ff'], appendCustom: true, profiles: [
          { id: 'n901', nativeId: 901, name: 'Пастельный закат', palette: ['#ffb899', '#ff9ebb', '#d4a5ff'] },
          { id: 'n902', nativeId: 902, name: 'Лавандовый туман', palette: ['#b8a9ff', '#d9c2ff', '#9cd3ff'] },
          { id: 'n903', nativeId: 903, name: 'Северное сияние', palette: ['#8ef2d1', '#8cc9ff', '#c7a8ff'] },
          { id: 'n904', nativeId: 904, name: 'Цветущая сакура', palette: ['#ffc4d6', '#ffe3ec', '#ffb5a7'] }
        ] },
        { id: 'n26', nativeId: 26, name: 'Мерцание', category: 'holiday', palette: P.gold, profiles: [
          { id: 'n26', nativeId: 26, name: 'Золотое', palette: P.gold },
          { id: 'n27', nativeId: 27, name: 'Разноцветное', palette: P.rgb }
        ] },
        { id: 'n906', nativeId: 906, name: 'Стробоскоп', category: 'dynamic', palette: ['#ffffff', '#e2e6ef'], supportsColor: true, profiles: [
          { id: 'n906', nativeId: 906, name: 'Свой цвет', palette: ['#ffffff', '#e2e6ef'] },
          { id: 'n7', nativeId: 7, name: '7 цветов', palette: P.stars }
        ] },
        { id: 'n2', nativeId: 2, name: 'Симфония', category: 'rainbow', palette: P.rainbow, appendCustom: true, profiles: [
          { id: 'n2', nativeId: 2, name: 'Радуга', palette: P.rainbow },
          { id: 'n3', nativeId: 3, name: 'Энергия', palette: P.fire },
          { id: 'n29', nativeId: 29, name: 'Акварель', palette: P.candy },
          { id: 'n30', nativeId: 30, name: 'Красный · Зелёный · Синий', palette: P.rgb },
          { id: 'n31', nativeId: 31, name: 'Золото · Бирюза · Пурпур', palette: ['#ffcf6b', '#3fd0d4', '#b88cff'] },
          { id: 'n32', nativeId: 32, name: 'Встречная волна', palette: P.ocean },
          { id: 'n910', nativeId: 910, name: 'Закат (мягкая)', palette: ['#ff6b4a', '#ff8fb1', '#9b6bff', '#ffb86c'] },
          { id: 'n911', nativeId: 911, name: 'Неон (мягкая)', palette: ['#ff4fd8', '#3fd0ff', '#6e5bff', '#4dffb8'] },
          { id: 'n912', nativeId: 912, name: 'Север (мягкая)', palette: ['#6be6c1', '#52b6ff', '#8f7cf6', '#9ef0e1'] },
          { id: 'n913', nativeId: 913, name: 'Янтарь (мягкая)', palette: ['#ff9b3d', '#ffd27a', '#ff6f42', '#ffe5b4'] }
        ] },
        sc(4, 'Цветные прыжки', 'dynamic', P.rgb)
      ],
      mic: [
        { id: 'm1', nativeId: 1, name: 'Энергия (контроллер)', supportsColor: false },
        { id: 'm2', nativeId: 2, name: 'Ритм (контроллер)', supportsColor: false },
        { id: 'm3', nativeId: 3, name: 'Спектр (контроллер)', supportsColor: false },
        { id: 'm4', nativeId: 4, name: 'Бегущая волна (контроллер)', supportsColor: false },
        { id: 'm951', nativeId: 951, name: 'Стробоскоп под бит (телефон)', supportsColor: true },
        { id: 'm952', nativeId: 952, name: 'Пульс цвета (телефон)', supportsColor: true },
        { id: 'm953', nativeId: 953, name: 'Пастельный бит (телефон)', supportsColor: false }
      ]
    },
    banlanx_gen2: {
      scenes: [
        sc(0x5E, 'Дыхание', 'calm', P.breath), sc(0x8E, 'Градиент', 'calm', P.warm),
        sc(0x01, 'Радуга', 'rainbow', P.rainbow), sc(0x03, 'Радужные звёзды', 'rainbow', P.rainbow),
        sc(0x05, 'Огонь', 'dynamic', P.fire), sc(0x0B, 'Комета', 'dynamic', P.candy),
        sc(0x73, 'Флаг', 'holiday', P.xmas), sc(0x4A, 'Звёзды', 'holiday', P.stars)
      ],
      mic: []
    },
    /* WLED: effects (/json/eff), palettes (/json/pal) and presets (/presets.json) are loaded from the
       controller at run time; names are the controller's own. AudioReactive effects carry audio: true. */
    wled: {
      scenes: [
        sc(2, 'Breathe', 'calm', P.breath), sc(38, 'Aurora', 'calm', P.ocean), sc(101, 'Pacifica', 'calm', P.ocean),
        sc(74, 'TwinkleFox', 'calm', P.stars), sc(9, 'Rainbow', 'rainbow', P.rainbow), sc(8, 'Colorloop', 'rainbow', P.rainbow),
        sc(63, 'Pride 2015', 'rainbow', P.rainbow), sc(66, 'Fire 2012', 'dynamic', P.fire), sc(76, 'Meteor', 'dynamic', P.candy),
        sc(15, 'Running', 'dynamic', P.rgb), sc(87, 'Glitter', 'holiday', P.gold), sc(44, 'Tetrix', 'holiday', P.xmas)
      ],
      mic: [
        { id: 'm139', nativeId: 139, name: 'GEQ', supportsColor: true },
        { id: 'm131', nativeId: 131, name: 'Gravimeter', supportsColor: true },
        { id: 'm130', nativeId: 130, name: 'Juggles', supportsColor: true },
        { id: 'm155', nativeId: 155, name: 'Waterfall', supportsColor: true },
        { id: 'm148', nativeId: 148, name: 'Ripple Peak', supportsColor: true },
        { id: 'm141', nativeId: 141, name: 'Freqwave', supportsColor: true }
      ],
      palettes: [
        { id: 0, name: 'Default', colors: ['#ff8a3d', '#ffd36b'] },
        { id: 6, name: 'Party', colors: ['#5b2bd6', '#e83f8b', '#ff9a3d', '#f6d32d'] },
        { id: 7, name: 'Cloud', colors: ['#2d7ff9', '#9cc7ff', '#ffffff'] },
        { id: 8, name: 'Lava', colors: ['#200000', '#c4210f', '#ff9a3d', '#fff2cf'] },
        { id: 9, name: 'Ocean', colors: ['#06205e', '#1767c4', '#3fd0d4'] },
        { id: 10, name: 'Forest', colors: ['#0f3d1e', '#3dbb6b', '#b8e07e'] },
        { id: 11, name: 'Rainbow', colors: P.rainbow },
        { id: 13, name: 'Sunset', colors: ['#3b1d6b', '#e2453c', '#ffb347'] },
        { id: 48, name: 'C9', colors: ['#e2453c', '#ffb347', '#3dbb6b', '#2d7ff9'] }
      ],
      presets: [
        { id: 1, name: 'Вечер', palette: P.warm },
        { id: 2, name: 'Новый год', palette: P.xmas },
        { id: 3, name: 'Ночник', palette: ['#ff9a4d', '#5a2d12'] },
        { id: 4, name: 'Вечеринка', palette: P.candy },
        { id: 5, name: 'Тихие звёзды', palette: P.stars }
      ]
    }
  };
  /* A small field controller without a microphone and with its own presets. */
  CATALOG.wled_field = {
    scenes: CATALOG.wled.scenes, mic: [], palettes: CATALOG.wled.palettes,
    presets: [
      { id: 1, name: 'Тёплый свет', palette: P.warm },
      { id: 2, name: 'Костёр', palette: P.fire },
      { id: 3, name: 'Радуга', palette: P.rainbow }
    ]
  };

  /* Cross-brand presets for groups: each maps to the nearest native effect of every family. */
  var PRESETS = [
    { id: 'p_warm', name: 'Тёплый уют', category: 'calm', palette: P.warm, map: { zengge: 43, banlanx: 0x92, starlight: 57, wled: 2 } },
    { id: 'p_breath', name: 'Плавное дыхание', category: 'calm', palette: P.breath, map: { zengge: 2, banlanx: 0x62, starlight: 47, wled: 2 } },
    { id: 'p_stars', name: 'Мерцание звёзд', category: 'calm', palette: P.stars, map: { zengge: 19, banlanx: 0x4E, starlight: 26, wled: 74 } },
    { id: 'p_rainbow', name: 'Радуга', category: 'rainbow', palette: P.rainbow, map: { zengge: 37, banlanx: 0x01, starlight: 55, wled: 9 } },
    { id: 'p_wave', name: 'Бегущая волна', category: 'dynamic', palette: P.ocean, map: { zengge: 5, banlanx: 0x32, starlight: 59, wled: 101 } },
    { id: 'p_fire', name: 'Огонь', category: 'dynamic', palette: P.fire, map: { zengge: 3, banlanx: 0x09, starlight: 76, wled: 66 } },
    { id: 'p_party', name: 'Праздничная', category: 'holiday', palette: P.xmas, map: { zengge: 21, banlanx: 0x77, starlight: 70, wled: 44 } },
    { id: 'p_rhythm', name: 'Ритм под музыку', category: 'mic', palette: P.candy, mic: true, map: { zengge: 10, banlanx: 0x07, starlight: 2, wled: 130 } },
    { id: 'p_energy', name: 'Энергия под музыку', category: 'mic', palette: P.fire, mic: true, map: { zengge: 1, banlanx: 0x05, starlight: 1, wled: 139 } }
  ];

  /* ---------- devices ---------- */
  var ORDERS = ['RGB', 'RBG', 'GRB', 'GBR', 'BRG', 'BGR'];
  /* WLED colour order codes in /json/cfg hw.led.ins[].order. */
  var WLED_ORDER = { GRB: 0, RGB: 1, BRG: 2, RBG: 3, BGR: 4, GBR: 5 };
  function caps(o) {
    var base = {
      transport: 'ble',
      supportsRgb: true, supportsWhite: false, supportsCct: false, supportsColorSlots: 1,
      supportsPalettes: false, supportsDevicePresets: false, supportsSegments: false,
      supportsSpeed: true, supportsIntensity: false, supportsDirection: false, supportsEffectLength: false,
      supportsEffectPause: false, supportsEffectLoop: false,
      supportsHardwareMic: false, supportsMicColor: false, supportsMicBrightness: false,
      supportsStateReadback: true, singleConnectionExclusive: false,
      minWriteIntervalMs: 50, channelsCount: 1
    };
    for (var k in o) base[k] = o[k];
    return base;
  }

  function stateOf(o) {
    var s = {
      connection: 'ready', power: true, activeMode: 'color', brightness: 70,
      color: { r: 255, g: 170, b: 90 }, cct: { warmthPct: 70, whiteLevelPct: 80 },
      secondaryColors: [], paletteId: null, activePresetId: null, segments: null,
      scene: { sceneId: '', nativeId: 0, speedPct: 50, intensityPct: 50, directionForward: true, lengthPct: 40, paused: false, loop: true },
      hardwareMic: { enabled: false, effectId: '', nativeEffectId: 0, sensitivityPct: 70, primaryColor: { r: 255, g: 95, b: 87 }, secondaryColor: { r: 94, g: 200, b: 242 } },
      rssi: -60, lastSeenMs: Date.now()
    };
    for (var k in o) s[k] = o[k];
    return s;
  }

  function makeWorld(empty) {
    var devices = {
      '02:00:5A:00:00:01': {
        id: '02:00:5A:00:00:01', name: 'Ёлка', family: 'zengge', model: 'LEDnetWF · Symphony', subProtocol: 'zengge_symphony',
        caps: caps({ supportsDirection: true, supportsHardwareMic: true, supportsMicColor: true, supportsMicBrightness: true }),
        config: { colorOrder: 'RGB', ledCount: 150, onPowerState: 'last' }, wiring: 'GRB',
        configOptions: { colorOrders: ['RGB', 'RBG', 'GRB', 'GBR', 'BRG', 'BGR'], ledRange: [10, 1024], lightTypes: null, onPowerStates: ['on', 'off', 'last'], timers: false },
        adv: { companyId: '0x5A53', serviceData: '—', mfr: '5A 53 05 21 00 1D 3C 07 A1 23 61 01', classifier: 'Имя LEDnetWF + производитель 0x5A53 → Zengge; тип продукта 0xA1 → Symphony (0x38/0x41/0x73)' },
        gatt: { mtu: 186, services: [
          { uuid: '0000ffff-0000-1000-8000-00805f9b34fb', chars: [
            { uuid: 'ff01', props: ['W', 'WNR'] }, { uuid: 'ff02', props: ['N'], desc: ['2902'] }] },
          { uuid: '0000180a-0000-1000-8000-00805f9b34fb', chars: [{ uuid: '2a26', props: ['R'] }] }] },
        tx: 'FF01', rx: 'FF02', catalog: CATALOG.zengge_symphony,
        state: stateOf({ activeMode: 'scene', brightness: 64, color: { r: 255, g: 164, b: 82 }, scene: { sceneId: 'n37', nativeId: 37, speedPct: 45, directionForward: true, lengthPct: 40, paused: false, loop: true }, rssi: -54 })
      },
      '02:00:B1:00:00:02': {
        id: '02:00:B1:00:00:02', name: 'Тёплая штора', family: 'banlanx', model: 'SP630E', subProtocol: 'banlanx_gen4',
        caps: caps({ supportsWhite: true, supportsCct: true, supportsDirection: true, supportsEffectLength: true, supportsEffectPause: true, supportsEffectLoop: true, supportsHardwareMic: true, supportsMicColor: true, supportsMicBrightness: false, singleConnectionExclusive: true }),
        config: { colorOrder: 'RGB', ledCount: 120, lightType: 'RGBCCT', onPowerState: 'last' },
        configOptions: { colorOrders: ['RGB', 'RBG', 'GRB', 'GBR', 'BRG', 'BGR'], ledRange: [1, 960], lightTypes: ['RGB', 'RGBW', 'RGBCCT', 'CCT', 'SPI RGB'], onPowerStates: ['on', 'off', 'last'], timers: false },
        adv: { companyId: '0x5053', serviceData: '—', mfr: '50 53 0A 30 01 02 03 7E 12', classifier: 'Company ID 0x5053 → BanlanX; байт модели 0x0A30 → SP630E, поколение Gen 4 (0x53)' },
        gatt: { mtu: 23, services: [
          { uuid: '0000ffe0-0000-1000-8000-00805f9b34fb', chars: [
            { uuid: 'ffe1', props: ['W', 'WNR', 'N'], desc: ['2902'] }, { uuid: 'ffe2', props: ['N'], desc: ['2902'] }] }] },
        tx: 'FFE1', rx: 'FFE2', catalog: CATALOG.banlanx_gen4,
        state: stateOf({ activeMode: 'white_cct', brightness: 80, color: { r: 255, g: 186, b: 120 }, cct: { warmthPct: 78, whiteLevelPct: 85 }, rssi: -63 })
      },
      '02:00:57:00:00:03': {
        id: '02:00:57:00:00:03', name: 'Звёздная сетка', family: 'starlight', model: 'ST17H66', subProtocol: 'starlight_v1',
        caps: caps({ supportsWhite: true, supportsCct: true, supportsDirection: true, supportsHardwareMic: true, supportsMicColor: true, supportsMicBrightness: true, supportsStateReadback: false, minWriteIntervalMs: 40 }),
        config: { colorOrder: 'RGB', ledCount: 100, onPowerState: null, timers: [{ on: true, enabled: true, time: '18:30', days: 'daily' }, { on: false, enabled: false, time: '01:00', days: 'daily' }] },
        configOptions: { colorOrders: ['RGB', 'RBG', 'GRB', 'GBR', 'BRG', 'BGR'], ledRange: [8, 200], lightTypes: null, onPowerStates: null, timers: true },
        adv: { companyId: '—', serviceData: '—', mfr: '15 35 4C 2F 01', classifier: 'Непустое имя + сигнатура 0x15 0x35 в ScanRecord → Star Lighting (LenzeTech ST17Hxx)' },
        gatt: { mtu: 23, services: [
          { uuid: '0000fff0-0000-1000-8000-00805f9b34fb', chars: [
            { uuid: 'fff3', props: ['W', 'WNR'] }, { uuid: 'fff4', props: ['N'], desc: ['2902'] }] }] },
        tx: 'FFF3', rx: 'FFF4', catalog: CATALOG.starlight_v1,
        state: stateOf({ activeMode: 'color', brightness: 55, color: { r: 255, g: 120, b: 64 }, rssi: -71 })
      },
      '02:00:B1:00:00:04': {
        id: '02:00:B1:00:00:04', name: 'Фонарики', family: 'banlanx', model: 'SP621E', subProtocol: 'banlanx_gen2',
        caps: caps({ supportsHardwareMic: false, singleConnectionExclusive: true }),
        config: { colorOrder: 'GRB', ledCount: 60, onPowerState: null },
        configOptions: { colorOrders: ['RGB', 'RBG', 'GRB', 'GBR', 'BRG', 'BGR'], ledRange: [1, 150], lightTypes: null, onPowerStates: null, timers: false },
        adv: { companyId: '0x5053', serviceData: '—', mfr: '50 53 06 21 01 21 9A', classifier: 'Company ID 0x5053 → BanlanX; байт модели 0x0621 → SP621E, поколение Gen 2 (0xA0)' },
        gatt: { mtu: 23, services: [{ uuid: '0000ffe0-0000-1000-8000-00805f9b34fb', chars: [{ uuid: 'ffe1', props: ['W', 'WNR', 'N'], desc: ['2902'] }] }] },
        tx: 'FFE1', rx: 'FFE1', catalog: CATALOG.banlanx_gen2,
        state: stateOf({ connection: 'disconnected', power: false, brightness: 40, color: { r: 94, g: 200, b: 242 }, rssi: -88, lastSeenMs: Date.now() - 2 * 3600 * 1000 })
      },
      '02:00:3D:00:00:05': {
        id: '02:00:3D:00:00:05', name: 'Уличная ёлка', family: 'wled', model: 'WLED 0.15 · ESP32', subProtocol: 'wled_json',
        caps: caps({ transport: 'wifi_lan', supportsColorSlots: 3, supportsPalettes: true, supportsDevicePresets: true, supportsSegments: true, supportsIntensity: true, supportsHardwareMic: true, supportsMicColor: true, supportsMicBrightness: true }),
        config: { colorOrder: 'GRB', ledCount: 180, maxPowerMa: 2500, bootOn: true, bootBrightness: 50, bootPresetId: 1, nightlight: { on: false, durMin: 30 }, udpSync: { send: false, recv: true }, wledConn: { mode: 'lan', host: 'wled-yard.local' } },
        configOptions: { colorOrders: ORDERS, ledRange: [1, 1500] },
        info: { ver: '0.15.0', arch: 'esp32', leds: 180, fps: 42, wifiSignalPct: 78, rssi: -58, uptimeS: 186420, freeHeap: 142312, mac: '02003d000005', segments: 2 },
        tx: 'WS', rx: 'WS', catalog: CATALOG.wled,
        state: stateOf({
          activeMode: 'scene', brightness: 72, color: { r: 255, g: 138, b: 61 },
          secondaryColors: [{ r: 255, g: 211, b: 107 }, { r: 12, g: 8, b: 4 }], paletteId: 6,
          scene: { sceneId: 'n38', nativeId: 38, speedPct: 40, intensityPct: 60, directionForward: true, lengthPct: 40, paused: false, loop: true },
          segments: { all: true, items: [{ id: 0, name: 'Ствол', start: 0, stop: 150, selected: true }, { id: 1, name: 'Звезда', start: 150, stop: 180, selected: true }] },
          transportMeta: { kind: 'wifi', ip: '192.168.1.74', host: 'wled-yard.local', ws: true }, rssi: -58
        })
      },
      /* A standalone WLED in the field: no router, it raises its own access point at 4.3.2.1. */
      '02:00:3D:00:00:06': {
        id: '02:00:3D:00:00:06', name: 'Походная гирлянда', family: 'wled', model: 'WLED 0.15 · ESP32-C3', subProtocol: 'wled_json',
        caps: caps({ transport: 'wifi_lan', supportsColorSlots: 3, supportsPalettes: true, supportsDevicePresets: true, supportsSegments: true, supportsIntensity: true }),
        config: { colorOrder: 'GRB', ledCount: 100, maxPowerMa: 850, bootOn: true, bootBrightness: 40, bootPresetId: 0, nightlight: { on: false, durMin: 60 }, udpSync: { send: false, recv: false }, wledConn: { mode: 'ap', apSsid: 'WLED-AP' } },
        configOptions: { colorOrders: ORDERS, ledRange: [1, 1500] },
        info: { ver: '0.15.0', arch: 'esp32-c3', leds: 100, fps: 60, wifiSignalPct: null, rssi: null, uptimeS: 5400, freeHeap: 188004, mac: '02003d000006', segments: 1 },
        tx: 'WS', rx: 'WS', catalog: CATALOG.wled_field,
        state: stateOf({
          connection: 'disconnected', activeMode: 'preset', activePresetId: 1, brightness: 40, color: { r: 255, g: 170, b: 90 },
          secondaryColors: [{ r: 0, g: 0, b: 0 }, { r: 0, g: 0, b: 0 }], paletteId: 0,
          scene: { sceneId: 'n2', nativeId: 2, speedPct: 40, intensityPct: 50, directionForward: true, lengthPct: 40, paused: false, loop: true },
          segments: { all: true, items: [{ id: 0, name: 'Сегмент 1', start: 0, stop: 100, selected: true }] },
          transportMeta: { kind: 'wifi', wledMode: 'ap', apSsid: 'WLED-AP', apJoined: false, ip: '4.3.2.1', ws: false }, rssi: null
        })
      }
    };
    Object.keys(devices).forEach(function (k) {
      var d = devices[k];
      if (!d.state.transportMeta) d.state.transportMeta = { kind: 'ble', mac: d.id, rssi: d.state.rssi };
    });
    /* At most one optional group, to show the group screen; every other garland stays standalone. */
    var groups = { g_trees: { id: 'g_trees', name: 'Ёлки', members: ['02:00:5A:00:00:01', '02:00:3D:00:00:05'] } };
    var favorites = [
      { id: 'f_evening', name: 'Вечер', target: { kind: 'group', id: 'g_trees' }, preview: P.warm, snapshot: { preset: 'p_warm', brightness: 55 } },
      { id: 'f_party', name: 'Вечеринка', target: { kind: 'group', id: 'g_trees' }, preview: P.candy, snapshot: { preset: 'p_rhythm', brightness: 90 } },
      { id: 'f_rainbow', name: 'Радуга на ёлке', target: { kind: 'device', id: '02:00:5A:00:00:01' }, preview: P.rainbow, snapshot: { activeMode: 'scene', sceneNativeId: 37, brightness: 80 } },
      { id: 'f_night', name: 'Ночник', target: { kind: 'device', id: '02:00:57:00:00:03' }, preview: ['#ff9a4d', '#5a2d12'], snapshot: { activeMode: 'color', color: { r: 255, g: 140, b: 60 }, brightness: 12 } }
    ];
    if (empty) { devices = {}; groups = {}; favorites = []; }
    return { devices: devices, groups: groups, favorites: favorites };
  }

  var SCAN_POOL = [
    { address: '02:00:3D:00:01:01', name: 'wled-arka', family: 'wled', model: 'WLED 0.14 · ESP8266', subProtocol: 'wled_json', transport: 'wifi', ip: '192.168.1.81', rssi: -64, delay: 700 },
    { address: '02:00:5A:00:01:02', name: 'LEDnetWF02001D3C', family: 'zengge', model: 'LEDnetWF · Classic RGB', subProtocol: 'zengge_unified', rssi: -58, delay: 500 },
    { address: '02:00:B1:00:01:03', name: 'SP621E', family: 'banlanx', model: 'SP621E', subProtocol: 'banlanx_gen2', rssi: -66, delay: 900, busy: true },
    { address: '02:00:57:00:01:04', name: 'SL-ST17H 5108', family: 'starlight', model: 'ST17H66', subProtocol: 'starlight_v1', rssi: -74, delay: 1400 },
    { address: '02:00:00:00:01:08', name: 'ELK-BLEDOM0C', family: 'unknown', model: '', subProtocol: '', rssi: -61, delay: 800,
      companyId: '—', serviceUuids: ['fff0'], hint: 'ELK-BLEDOM / LotusLamp',
      devInfo: { deviceName: 'ELK-BLEDOM0C', manufacturer: 'ELK-Tech', modelNumber: 'BLEDOM-RGB', firmwareRev: '1.4.2', hardwareRev: 'Rev.B' },
      gatt: { mtu: 185, services: [
        { uuid: '00001800-0000-1000-8000-00805f9b34fb', chars: [{ uuid: '2a00', props: ['R'], valueHex: '45 4C 4B 2D 42 4C 45 44 4F 4D 30 43', valueAscii: 'ELK-BLEDOM0C' }] },
        { uuid: '0000180a-0000-1000-8000-00805f9b34fb', chars: [
          { uuid: '2a29', props: ['R'], valueHex: '45 4C 4B 2D 54 65 63 68', valueAscii: 'ELK-Tech' },
          { uuid: '2a24', props: ['R'], valueHex: '42 4C 45 44 4F 4D 2D 52 47 42', valueAscii: 'BLEDOM-RGB' },
          { uuid: '2a26', props: ['R'], valueHex: '31 2E 34 2E 32', valueAscii: '1.4.2' }
        ] },
        { uuid: '0000fff0-0000-1000-8000-00805f9b34fb', chars: [
          { uuid: 'fff3', props: ['W', 'WNR'] },
          { uuid: 'fff4', props: ['R', 'N'], desc: ['2902'], valueHex: '7E 00 04 80 00 01 00 00 EF' }
        ] }
      ] },
      adv: { companyId: '—', serviceUuids: ['fff0'], serviceData: '—', mfr: '—', classifier: 'ELK-BLEDOM / LotusLamp: Префикс имени «ELK-BLEDOM0C» + сервис 0xFFF0 (запись 0xFFF3)' } },
    { address: '02:00:00:00:01:05', name: 'LED-BLE 9E40', family: 'unknown', model: '', subProtocol: '', rssi: -69, delay: 1100,
      companyId: '0x0D09', serviceUuids: ['ffd0'], hint: 'Бюджетный BLE LED-контроллер (0xFFD0)',
      adv: { companyId: '0x0D09', serviceUuids: ['ffd0'], serviceData: 'FFD0: 01 02', mfr: '09 0D 11 9E 40 00 01', classifier: 'Сервис 0xFFD0: часто используется в бюджетных RGB-лентах' } },
    { address: '02:00:00:00:01:06', name: '', family: 'unknown', model: '', subProtocol: '', rssi: -83, delay: 1700,
      companyId: '0x004C', serviceUuids: [],
      adv: { companyId: '0x004C', serviceData: '—', mfr: '4C 00 10 05 0B 1C 8E 22 41', classifier: 'Совпадений не найдено: Company ID 0x004C (Apple), имя пустое' } },
    { address: '02:00:00:00:01:07', name: 'BT Speaker', family: 'unknown', model: '', subProtocol: '', rssi: -77, delay: 2100,
      companyId: '0x0057', serviceUuids: ['fddf'],
      adv: { companyId: '0x0057', serviceUuids: ['fddf'], serviceData: 'FDDF: 00', mfr: '57 00 2A 91 B4', classifier: 'Совпадений не найдено: аудиоустройство, GATT-сервисов освещения нет' } }
  ];

  var DIAG_PROBES = [
    { id: 'elk_bledom', name: 'ELK-BLEDOM / LotusLamp', hint: '0xFFF0 / 0xFFF3', serviceUuids: ['fff0'], writeUuids: ['fff3'],
      actions: [{ action: 'on', label: 'Вкл', hex: '7E 00 04 F0 00 01 FF 00 EF' }, { action: 'red', label: 'Красный', hex: '7E 00 05 03 FF 00 00 00 EF' }, { action: 'off', label: 'Выкл', hex: '7E 00 04 00 00 00 FF 00 EF' }] },
    { id: 'triones', name: 'Triones / HappyLighting', hint: '0xFFD5 / 0xFFD9', serviceUuids: ['ffd5', 'ffe5'], writeUuids: ['ffd9', 'ffe9'],
      actions: [{ action: 'on', label: 'Вкл', hex: 'CC 23 33' }, { action: 'red', label: 'Красный', hex: '56 FF 00 00 00 F0 AA' }, { action: 'off', label: 'Выкл', hex: 'CC 24 33' }] },
    { id: 'magichome', name: 'MagicHome BLE (0xFFE5)', hint: '0xFFE5 / 0xFFE9', serviceUuids: ['ffe5', 'ffff'], writeUuids: ['ffe9', 'ff01'],
      actions: [{ action: 'on', label: 'Вкл', hex: '71 23 0F A3' }, { action: 'red', label: 'Красный', hex: '31 FF 00 00 00 F0 0F 2F' }, { action: 'off', label: 'Выкл', hex: '71 24 0F A4' }] },
    { id: 'zengge', name: 'Zengge (LEDnetWF)', hint: '0xFFFF / 0xFF01', serviceUuids: ['ffff'], writeUuids: ['ff01'],
      actions: [{ action: 'on', label: 'Вкл', hex: '00 01 80 00 00 04 05 0B 71 23 0F A3' }, { action: 'red', label: 'Красный', hex: '00 02 80 00 00 09 0A 0B 31 FF 00 00 00 00 F0 0F 2F' }, { action: 'off', label: 'Выкл', hex: '00 03 80 00 00 04 05 0B 71 24 0F A4' }] },
    { id: 'banlanx', name: 'BanlanX (SP5xxE / SP6xxE)', hint: '0xFFE0 / 0xFFE1', serviceUuids: ['ffe0'], writeUuids: ['ffe1'],
      actions: [{ action: 'on', label: 'Вкл', hex: 'A0 62 01 01' }, { action: 'red', label: 'Красный', hex: 'A0 69 04 FF 00 00 FF' }, { action: 'off', label: 'Выкл', hex: 'A0 62 01 00' }] },
    { id: 'starlight', name: 'Star Lighting (ST17Hxx)', hint: '0xFFF0 / 0xFFF3', serviceUuids: ['fff0'], writeUuids: ['fff3'],
      actions: [{ action: 'on', label: 'Вкл', hex: 'BC 01 01 01 55' }, { action: 'red', label: 'Красный', hex: 'BC 04 06 00 00 03 E8 00 00 FF 00 00 55' }, { action: 'off', label: 'Выкл', hex: 'BC 01 01 00 55' }] }
  ];

  /* ---------- frame encoders (mirror internal/protocol codecs) ---------- */
  function chk(a) { var s = 0; a.forEach(function (b) { s += b; }); return a.concat([s & 255]); }
  function u16(v) { return [(v >> 8) & 255, v & 255]; }
  function gen4(cmd, payload) { return [0x53, cmd, 0x00, 0x01, 0x00, payload.length].concat(payload); }
  function star(cmd, payload) { return [0xBC, cmd, payload.length].concat(payload, [0x55]); }
  function pct255(p) { return Math.round(U.clamp(p, 0, 100) * 2.55); }

  /* WLED JSON API frames (sent over the WebSocket /ws, same body as POST /json/state). */
  function wledSeg(dev, body) {
    var sg = dev.state.segments;
    if (!sg || sg.all) return { seg: [body] };
    return { seg: sg.items.filter(function (x) { return x.selected; }).map(function (x) { var o = { id: x.id }; for (var k in body) o[k] = body[k]; return o; }) };
  }
  function encodeWled(dev, op, a) {
    var j = null, note = '';
    if (op === 'power') { j = { on: !!a.on }; note = 'Питание'; }
    if (op === 'brightness') { j = { bri: pct255(a.pct) }; note = 'Яркость ' + a.pct + '%'; }
    if (op === 'color') {
      var col = [[], [], []]; col[a.slot || 0] = [a.r, a.g, a.b];
      j = wledSeg(dev, { col: col.slice(0, (a.slot || 0) + 1) }); note = 'Цвет, слот ' + ((a.slot || 0) + 1);
    }
    if (op === 'scene') { j = wledSeg(dev, { fx: a.nativeId, sx: pct255(a.speedPct), ix: pct255(a.intensityPct), pal: a.paletteId }); note = 'Эффект #' + a.nativeId; }
    if (op === 'speed') { j = wledSeg(dev, { sx: pct255(a.speedPct) }); note = 'Скорость (sx)'; }
    if (op === 'intensity') { j = wledSeg(dev, { ix: pct255(a.intensityPct) }); note = 'Интенсивность (ix)'; }
    if (op === 'palette') { j = wledSeg(dev, { pal: a.paletteId }); note = 'Палитра #' + a.paletteId; }
    if (op === 'preset') { j = { ps: a.presetId }; note = 'Пресет контроллера #' + a.presetId; }
    if (op === 'segments') { j = { seg: a.items.map(function (x) { return { id: x.id, sel: x.selected }; }) }; note = 'Выбор сегментов'; }
    if (op === 'mic') {
      j = a.enabled ? wledSeg(dev, { fx: a.nativeId, ix: pct255(a.sens), pal: a.paletteId }) : wledSeg(dev, { fx: a.restoreFx });
      note = a.enabled ? 'AudioReactive ♪ эффект #' + a.nativeId : 'Светомузыка выкл';
    }
    if (op === 'micSens') { j = wledSeg(dev, { ix: pct255(a.sens) }); note = 'Чувствительность (ix)'; }
    if (op === 'config') {
      var c = a;
      j = { hw: { led: { total: c.ledCount, maxpwr: c.maxPowerMa || 0, ins: [{ start: 0, len: c.ledCount, order: WLED_ORDER[c.colorOrder] }] } }, def: { on: !!c.bootOn, bri: pct255(c.bootBrightness), ps: c.bootPresetId || 0 } };
      return [[JSON.stringify(j), 'POST /json/cfg'], [JSON.stringify({ nl: { on: c.nightlight.on, dur: c.nightlight.durMin }, udpn: { send: c.udpSync.send, recv: c.udpSync.recv } }), 'Ночник и синхронизация']];
    }
    if (op === 'raw') { j = { seg: [{ fx: 0, col: [a.logical] }] }; note = a.note; }
    if (op === 'query') { j = { v: true }; note = 'Запрос состояния'; }
    return j ? [[JSON.stringify(j), note]] : [];
  }

  function encode(dev, op, a) {
    if (dev.family === 'wled') return encodeWled(dev, op, a);
    if (op === 'raw') {
      var l = a.logical;
      return encode(dev, 'color', { r: l[0], g: l[1], b: l[2], brightness: 100 }).map(function (p) { return [p[0], a.note + ' · ' + p[1]]; });
    }
    var f = dev.family, out = [];
    if (f === 'zengge') {
      if (op === 'power') out.push([chk([0x3B, a.on ? 0x23 : 0x24, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0]), 'Питание ' + (a.on ? 'вкл' : 'выкл') + ' (0x3B)']);
      if (op === 'brightness') out.push([chk([0x3B, 0x01, 0, 0, a.pct, 0, a.pct, 0, 0, 0, 0, 0]), 'Яркость ' + a.pct + '% (0x3B 01)']);
      if (op === 'color') out.push([chk([0x31, a.r, a.g, a.b, 0, 0, 0xF0, 0x0F]), 'Цвет RGB (0x31)']);
      if (op === 'scene') out.push([chk([0x38, a.nativeId, a.speedPct, a.brightness]), 'Сцена #' + a.nativeId + ' (0x38)']);
      if (op === 'direction') out.push([chk([0x41, 0x01, a.forward ? 0x00 : 0x01]), 'Направление (0x41)']);
      if (op === 'mic') out.push([chk([0x73, a.enabled ? 1 : 0, 0x27, a.nativeId, a.p.r, a.p.g, a.p.b, a.s.r, a.s.g, a.s.b, a.sens, a.brightness]), 'Микрофон контроллера (0x73, src 0x27)']);
      if (op === 'config') out.push([chk([0x62, 0x00, a.ledCount & 255, 0x02, 0x0F]), 'Параметры ленты (0x62)']);
      if (op === 'query') out.push([chk([0x81, 0x8A, 0x8B]), 'Запрос состояния (0x81)']);
    } else if (f === 'banlanx' && dev.subProtocol === 'banlanx_gen4') {
      if (op === 'power') out.push([gen4(0x50, [a.on ? 1 : 0]), 'Питание (0x50)']);
      if (op === 'brightness') out.push([gen4(0x51, [a.white ? 1 : 0, pct255(a.pct)]), 'Яркость (0x51)']);
      if (op === 'color') out.push([gen4(0x52, [a.r, a.g, a.b, pct255(a.brightness)]), 'Цвет RGB (0x52)']);
      if (op === 'cct') out.push([gen4(0x61, [pct255(100 - a.warmthPct), pct255(a.warmthPct)]), 'Белый CCT (0x61)']);
      if (op === 'scene') out.push([gen4(0x53, [0x03, a.nativeId]), 'Эффект, режим 0x03 (0x53)']);
      if (op === 'speed') out.push([gen4(0x54, [Math.max(1, Math.round(a.speedPct / 10))]), 'Скорость (0x54)']);
      if (op === 'length') out.push([gen4(0x55, [Math.max(1, Math.round(a.lengthPct * 1.5))]), 'Длина (0x55)']);
      if (op === 'direction') out.push([gen4(0x56, [a.forward ? 1 : 0]), 'Направление (0x56)']);
      if (op === 'loop') out.push([gen4(0x58, [a.loop ? 1 : 0]), 'Автоцикл (0x58)']);
      if (op === 'pause') out.push([gen4(0x5D, [a.paused ? 0 : 1]), 'Пауза (0x5D)']);
      if (op === 'mic') {
        out.push([gen4(0x53, [0x05, a.nativeId]), 'Звук, эффект (0x53 05)']);
        out.push([gen4(0x59, [0x00]), 'Источник: микрофон контроллера (0x59 00)']);
        out.push([gen4(0x5A, [Math.max(1, Math.round(a.sens * 16 / 100))]), 'Чувствительность (0x5A)']);
        if (a.color) out.push([gen4(0x57, [a.p.r, a.p.g, a.p.b]), 'Цвет эффекта (0x57)']);
      }
      if (op === 'micSens') out.push([gen4(0x5A, [Math.max(1, Math.round(a.sens * 16 / 100))]), 'Чувствительность (0x5A)']);
      if (op === 'config') out.push([gen4(0x6B, [['RGB', 'RBG', 'GRB', 'GBR', 'BRG', 'BGR'].indexOf(a.colorOrder) & 255]), 'Порядок каналов (0x6B)']);
      if (op === 'query') out.push([gen4(0x02, [0x01]), 'Запрос состояния (0x02)']);
    } else if (f === 'banlanx') {
      var g2 = function (o, p) { return [0xA0, o, p.length].concat(p); };
      if (op === 'power') out.push([g2(0x62, [a.on ? 1 : 0]), 'Питание (0x62)']);
      if (op === 'brightness') out.push([g2(0x66, [pct255(a.pct)]), 'Яркость (0x66)']);
      if (op === 'color') out.push([g2(0x69, [a.r, a.g, a.b, pct255(a.brightness)]), 'Цвет RGB (0x69)']);
      if (op === 'scene') out.push([g2(0x63, [a.nativeId]), 'Эффект (0x63)']);
      if (op === 'speed') out.push([g2(0x67, [Math.max(1, Math.round(a.speedPct / 10))]), 'Скорость (0x67)']);
      if (op === 'query') out.push([g2(0x70, []), 'Запрос состояния (0x70)']);
      if (op === 'config') out.push([g2(0x64, [['RGB', 'RBG', 'GRB', 'GBR', 'BRG', 'BGR'].indexOf(a.colorOrder) & 255]), 'Порядок каналов (0x64)']);
    } else if (f === 'starlight') {
      if (op === 'power') out.push([star(0x01, [a.on ? 1 : 0]), 'Питание (0x01)']);
      if (op === 'brightness') out.push([star(0x05, u16(Math.max(3, a.pct * 10)).concat([0, 0, 0, 0])).slice(0, 10), 'Яркость ' + Math.max(3, a.pct * 10) + '/1000 (0x05)']);
      if (op === 'color') {
        var hsv = U.rgb2hsv(a);
        var fr = [0xBC, 0x04, 0x06].concat(u16(Math.round(hsv.h)), u16(Math.round(hsv.s * 1000)), [0, 0, a.r, a.g, a.b, 0x55]);
        out.push([fr, 'Цвет HSV+RGB (0x04)']);
      }
      if (op === 'cct') out.push([star(0x13, u16(Math.round(a.warmthPct * 3.6))), 'Белый, теплота (0x13)']);
      if (op === 'scene') { var w = a.nativeId === 112 ? 113 : a.nativeId >= 113 ? a.nativeId + 2 : a.nativeId; out.push([star(0x06, [Math.floor(w / 255), w % 255]), 'Сцена #' + a.nativeId + ' (0x06)']); }
      if (op === 'speed') out.push([star(0x08, [U.clamp(a.speedPct, 0, 100)]), 'Скорость (0x08)']);
      if (op === 'direction') out.push([star(0x07, [a.forward ? 0 : 1]), 'Направление (0x07)']);
      if (op === 'mic') {
        out.push([star(0x0F, [a.enabled ? 1 : 0]), 'Источник: микрофон контроллера (0x0F)']);
        if (a.enabled) out.push([star(0x11, [a.nativeId]), 'Режим светомузыки (0x11)']);
        if (a.enabled) out.push([star(0x12, [a.sens]), 'Чувствительность (0x12)']);
      }
      if (op === 'micSens') out.push([star(0x12, [a.sens]), 'Чувствительность (0x12)']);
      if (op === 'config') out.push([star(0x03, u16(a.ledCount)), 'Число точек (0x03)']);
      if (op === 'query') out.push([[0xBC, 0x50, 0x01, 0x01, 0x55], 'Рукопожатие (0x50)']);
    }
    return out;
  }

  function stateResponse(dev) {
    var s = dev.state;
    if (dev.family === 'wled') return [JSON.stringify({ state: { on: s.power, bri: pct255(s.brightness), ps: s.activePresetId || -1, seg: [{ id: 0, fx: s.scene.nativeId, sx: pct255(s.scene.speedPct), ix: pct255(s.scene.intensityPct), pal: s.paletteId }] } }), 'WebSocket: состояние'];
    if (dev.family === 'zengge') return [chk([0x81, 0xA1, s.power ? 0x23 : 0x24, 0x61, 0x25, 0x10, s.color.r, s.color.g, s.color.b, 0x00, 0x0A, 0x00, 0x00]), 'Состояние 0x81 (14 Б)'];
    if (dev.subProtocol === 'banlanx_gen4') {
      var b = [0x53, 0x02, 0x00, 0x01, 0x00, 0x2F, s.power ? 1 : 0, 0x02, 0x01, pct255(s.brightness), s.color.r, s.color.g, s.color.b];
      while (b.length < 53) b.push(b.length % 7 === 0 ? 0x10 : 0x00);
      return [b, 'Состояние 0x53 02 (53 Б)'];
    }
    if (dev.family === 'banlanx') return [[0x53, 0x43, s.power ? 1 : 0, 0x01, pct255(s.brightness), 0x05, 0x28, s.color.r, s.color.g, s.color.b], 'Состояние SC… (A0 70)'];
    return [[0xBC, 0x05, 0x06].concat(u16(Math.max(3, s.brightness * 10)), [0, 0, 0, 0, 0x55]), 'Notify: яркость (0x05)'];
  }

  /* ---------- simulator core ---------- */
  var world = makeWorld(false);
  var scenario = { adapter: 'on', lan: 'on', busyBanlanx: false, empty: false };
  var frames = [];
  var diagOn = false;
  var deliverFn = null;
  var scanTimers = [];
  var addAttempts = {};
  /* Saved devices that stay out of range until the user connects them explicitly. */
  var stayOffline = { '02:00:B1:00:00:04': true };
  var PROBE_OK = { '192.168.1.81': 'wled-arka', 'wled-arka.local': 'wled-arka', '192.168.1.90': 'wled-shater', 'wled-shater.local': 'wled-shater' };

  function now() { return Date.now(); }
  function clone(o) { return JSON.parse(JSON.stringify(o)); }
  function send(msg) { if (deliverFn) setTimeout(function () { deliverFn(JSON.stringify(msg)); }, 0); }
  function event(name, payload) { send({ event: name, payload: payload }); }
  function isWifi(d) { return d.caps.transport === 'wifi_lan'; }
  function isAp(d) { return d.state.transportMeta && d.state.transportMeta.wledMode === 'ap'; }
  /* SSID of the WLED access point the phone is joined to, or null. */
  function joinedSsid() {
    var k = Object.keys(world.devices).filter(function (id) { var d = world.devices[id]; return isAp(d) && d.state.transportMeta.apJoined; })[0];
    return k ? world.devices[k].state.transportMeta.apSsid : null;
  }
  function lanEvent() { event('lan.networkState', { network: scenario.lan === 'on' ? 'wifi' : 'unavailable', apSsid: joinedSsid() }); }
  function bleState() { return scenario.adapter === 'off' ? 'off' : scenario.adapter === 'perm' ? 'permissions_missing' : 'on'; }

  function pushFrame(dev, dir, bytes, note, charOverride) {
    var ch = charOverride || (dir === 'TX' ? dev.tx : dev.rx) || 'GATT';
    var fr = { ts: now(), deviceId: dev.id, dir: dir, char: ch, hex: typeof bytes === 'string' ? bytes : U.hexBytes(bytes), json: typeof bytes === 'string', note: note };
    frames.unshift(fr);
    if (frames.length > 200) frames.length = 200;
    event('diag.frame', fr);
    return fr;
  }

  function tx(dev, op, a) {
    encode(dev, op, a).forEach(function (pair) { pushFrame(dev, 'TX', pair[0], pair[1]); });
  }

  function publicDevice(d) {
    var o = clone(d);
    delete o.adv; delete o.gatt; delete o.tx; delete o.rx; delete o.wiring; delete o.probeSaved; delete o._lanMeta;
    return o;
  }

  function bootstrap() {
    var devs = Object.keys(world.devices).map(function (k) { return publicDevice(world.devices[k]); });
    return {
      app: { version: '1.2.1', simulator: true },
      ble: { adapter: bleState() },
      lan: { network: scenario.lan === 'on' ? 'wifi' : 'unavailable', ssid: scenario.lan === 'on' ? 'Home' : '', apSsid: joinedSsid() },
      devices: devs,
      groups: Object.keys(world.groups).map(function (k) { return clone(world.groups[k]); }),
      favorites: clone(world.favorites),
      presets: clone(PRESETS)
    };
  }

  function stateChanged(dev) { event('device.stateChanged', { deviceId: dev.id, state: clone(dev.state) }); }

  function err(code, message) { var e = new Error(message); e.code = code; return e; }

  function needReady(dev) {
    if (!dev) throw err('DEVICE_NOT_FOUND', 'Гирлянда не найдена');
    if (isWifi(dev) && isAp(dev)) {
      if (!dev.state.transportMeta.apJoined) throw err('DEVICE_DISCONNECTED', 'Телефон не подключён к точке доступа WLED');
    } else if (isWifi(dev)) {
      if (scenario.lan !== 'on') throw err('LAN_UNAVAILABLE', 'Нет Wi-Fi сети');
      if (dev.state.connection === 'unreachable_lan') throw err('WLED_HOST_UNREACHABLE', 'Контроллер WLED не отвечает');
    } else {
      if (scenario.adapter !== 'on') throw err('BLE_ADAPTER_OFF', 'Bluetooth выключен');
      if (dev.state.connection === 'busy_other_app') throw err('DEVICE_BUSY_SINGLE_CONN', 'Контроллер занят другим приложением');
    }
    if (dev.state.connection !== 'ready') throw err('DEVICE_DISCONNECTED', 'Гирлянда не подключена');
  }

  function findScene(dev, nativeId) {
    var list = dev.catalog.scenes || [];
    for (var i = 0; i < list.length; i++) {
      if (list[i].nativeId === nativeId) return { id: list[i].id, nativeId: nativeId };
      var ps = list[i].profiles || [];
      for (var j = 0; j < ps.length; j++) if (ps[j].nativeId === nativeId) return { id: ps[j].id, nativeId: nativeId };
    }
    return null;
  }

  function applyScene(dev, nativeId, extra) {
    var item = findScene(dev, nativeId);
    if (!item) throw err('UNSUPPORTED_CAPABILITY', 'Нет такой сцены');
    var s = dev.state;
    s.activeMode = 'scene'; s.power = true; s.activePresetId = null;
    s.scene.sceneId = item.id; s.scene.nativeId = nativeId;
    s.hardwareMic.enabled = false;
    if (extra) for (var k in extra) if (extra[k] !== undefined) s.scene[k] = extra[k];
    tx(dev, 'scene', { nativeId: nativeId, speedPct: s.scene.speedPct, intensityPct: s.scene.intensityPct, paletteId: s.paletteId, brightness: s.brightness });
  }

  function applyMic(dev, p) {
    var s = dev.state, m = s.hardwareMic;
    if (!dev.caps.supportsHardwareMic) throw err('UNSUPPORTED_CAPABILITY', 'У этой модели нет встроенного микрофона');
    var onlySens = p.sensitivityPct !== undefined && p.nativeEffectId === undefined && p.enabled === undefined && !p.primaryColor;
    if (p.enabled !== undefined) m.enabled = !!p.enabled;
    if (p.nativeEffectId !== undefined) {
      var e = dev.catalog.mic.filter(function (x) { return x.nativeId === p.nativeEffectId; })[0];
      if (!e) throw err('UNSUPPORTED_CAPABILITY', 'Нет такого эффекта');
      m.nativeEffectId = e.nativeId; m.effectId = e.id;
    }
    if (!m.effectId && dev.catalog.mic[0]) { m.effectId = dev.catalog.mic[0].id; m.nativeEffectId = dev.catalog.mic[0].nativeId; }
    if (p.sensitivityPct !== undefined) m.sensitivityPct = U.clamp(p.sensitivityPct, 0, 100);
    if (p.primaryColor) m.primaryColor = p.primaryColor;
    if (p.secondaryColor) m.secondaryColor = p.secondaryColor;
    if (p.paletteId !== undefined && dev.caps.supportsPalettes) s.paletteId = p.paletteId;
    if (p.brightnessPct !== undefined && dev.caps.supportsMicBrightness) s.brightness = p.brightnessPct;
    if (m.enabled) { s.activeMode = 'hardware_mic'; s.power = true; s.activePresetId = null; }
    else if (s.activeMode === 'hardware_mic') s.activeMode = 'scene';
    var eff = dev.catalog.mic.filter(function (x) { return x.id === m.effectId; })[0];
    if (onlySens) tx(dev, 'micSens', { sens: m.sensitivityPct });
    else tx(dev, 'mic', { enabled: m.enabled, nativeId: m.nativeEffectId, sens: m.sensitivityPct, brightness: s.brightness, p: m.primaryColor, s: m.secondaryColor, color: eff && eff.supportsColor, paletteId: s.paletteId, restoreFx: s.scene.nativeId });
  }

  function applyToDevice(dev, action, p) {
    var s = dev.state;
    switch (action) {
      case 'power': s.power = !!p.on; tx(dev, 'power', { on: s.power }); break;
      case 'brightness':
        if (s.activeMode === 'hardware_mic' && !dev.caps.supportsMicBrightness) throw err('UNSUPPORTED_CAPABILITY', 'В режиме музыки яркость задаёт контроллер');
        s.brightness = U.clamp(Math.round(p.pct), 0, 100);
        tx(dev, 'brightness', { pct: s.brightness, white: s.activeMode === 'white_cct' });
        if (p.commit && dev.family === 'starlight') pushFrame(dev, 'RX', stateResponse(dev)[0], 'Notify: яркость (0x05)');
        if (p.commit && dev.family === 'wled') pushFrame(dev, 'RX', JSON.stringify({ state: { on: s.power, bri: pct255(s.brightness) } }), 'WebSocket: состояние');
        break;
      case 'color':
        var slot = p.slot || 0;
        if (slot > 0) {
          if (slot >= dev.caps.supportsColorSlots) throw err('UNSUPPORTED_CAPABILITY', 'Нет такого цветового слота');
          s.secondaryColors[slot - 1] = { r: p.r, g: p.g, b: p.b };
        } else {
          s.color = { r: p.r, g: p.g, b: p.b };
          var keepScene = (s.activeMode === 'scene' && (dev.family === 'wled' || s.scene.nativeId === 906));
          if (!keepScene) { s.activeMode = 'color'; s.activePresetId = null; }
        }
        s.power = true; s.hardwareMic.enabled = s.activeMode === 'hardware_mic' && s.hardwareMic.enabled;
        tx(dev, 'color', { r: p.r, g: p.g, b: p.b, slot: slot, brightness: s.brightness });
        break;
      case 'cct':
        if (!dev.caps.supportsCct && !dev.caps.supportsWhite) throw err('UNSUPPORTED_CAPABILITY', 'Нет белого канала');
        s.cct = { warmthPct: p.warmthPct, whiteLevelPct: p.brightnessPct != null ? p.brightnessPct : s.cct.whiteLevelPct };
        s.activeMode = 'white_cct'; s.power = true; s.hardwareMic.enabled = false;
        tx(dev, 'cct', { warmthPct: s.cct.warmthPct });
        break;
      default: throw err('INVALID_PARAMS', action);
    }
  }

  function sceneParams(dev, p) {
    var s = dev.state.scene;
    if (p.speedPct !== undefined && p.speedPct !== s.speedPct) { s.speedPct = p.speedPct; tx(dev, 'speed', { speedPct: p.speedPct }); }
    if (p.intensityPct !== undefined && p.intensityPct !== s.intensityPct) { s.intensityPct = p.intensityPct; tx(dev, 'intensity', { intensityPct: p.intensityPct }); }
    if (p.lengthPct !== undefined && p.lengthPct !== s.lengthPct) { s.lengthPct = p.lengthPct; tx(dev, 'length', { lengthPct: p.lengthPct }); }
    if (p.directionForward !== undefined && p.directionForward !== s.directionForward) { s.directionForward = p.directionForward; tx(dev, 'direction', { forward: p.directionForward }); }
    if (p.loop !== undefined && p.loop !== s.loop) { s.loop = p.loop; tx(dev, 'loop', { loop: p.loop }); }
    if (p.paused !== undefined && p.paused !== s.paused) { s.paused = p.paused; tx(dev, 'pause', { paused: p.paused }); }
    if (p.paletteId !== undefined && dev.caps.supportsPalettes && p.paletteId !== dev.state.paletteId) { dev.state.paletteId = p.paletteId; tx(dev, 'palette', { paletteId: p.paletteId }); }
  }

  function connect(dev) {
    if (isAp(dev)) { joinAp(dev, dev.state.transportMeta.apSsid); return; }
    if (isWifi(dev) && scenario.lan !== 'on') throw err('LAN_UNAVAILABLE', 'Нет Wi-Fi сети');
    if (!isWifi(dev) && scenario.adapter !== 'on') throw err('BLE_ADAPTER_OFF', 'Bluetooth выключен');
    delete stayOffline[dev.id];
    dev.state.connection = 'connecting';
    event('device.connectionChanged', { deviceId: dev.id, connection: 'connecting' });
    setTimeout(function () {
      if (dev.caps.singleConnectionExclusive && scenario.busyBanlanx) {
        dev.state.connection = 'busy_other_app';
        event('device.connectionChanged', { deviceId: dev.id, connection: 'busy_other_app', error: { code: 'DEVICE_BUSY_SINGLE_CONN' } });
        return;
      }
      dev.state.connection = 'ready'; dev.state.lastSeenMs = now();
      event('device.connectionChanged', { deviceId: dev.id, connection: 'ready' });
      tx(dev, 'query', {});
      var r = stateResponse(dev); pushFrame(dev, 'RX', r[0], r[1]);
      stateChanged(dev);
    }, 1100);
  }

  function startScan(p) {
    stopScan();
    var ble = bleState(), lan = scenario.lan === 'on' ? 'wifi' : 'unavailable';
    if (ble !== 'on' && lan !== 'wifi') throw err(ble === 'off' ? 'BLE_ADAPTER_OFF' : 'BLE_PERMISSIONS_DENIED', 'Поиск недоступен');
    SCAN_POOL.forEach(function (c) {
      if (world.devices[c.address]) return;
      if (c.transport === 'wifi' ? lan !== 'wifi' : ble !== 'on') return;
      if (c.family === 'unknown' && !p.includeUnknown) return;
      scanTimers.push(setTimeout(function () {
        event('scan.discovered', {
          address: c.address, name: c.name, family: c.family, model: c.model, subProtocol: c.subProtocol,
          transport: c.transport === 'wifi' ? 'wifi_lan' : 'ble', ip: c.ip || null,
          companyId: c.companyId || (c.adv && c.adv.companyId) || '', serviceUuids: c.serviceUuids || [], hint: c.hint || '',
          rssi: c.rssi + Math.round(Math.random() * 6 - 3), compatible: c.family !== 'unknown', busy: !!c.busy
        });
      }, c.delay));
    });
    scanTimers.push(setTimeout(function () { event('ble.adapterState', { adapter: ble, scanning: false }); }, 8000));
    return { ble: ble, lan: lan };
  }

  function stopScan() { scanTimers.forEach(clearTimeout); scanTimers = []; }

  function wledTemplate(address, name, host, ip, model) {
    var base = clone(makeWorld(false).devices['02:00:3D:00:00:05']);
    base.id = address; base.name = name; base.model = model || base.model;
    base.state.transportMeta = { kind: 'wifi', ip: ip, host: host, ws: true };
    base.state.connection = 'ready';
    base.state.segments = { all: true, items: [{ id: 0, name: 'Сегмент 1', start: 0, stop: 120, selected: true }] };
    base.info.leds = 120; base.info.segments = 1;
    base.config.ledCount = 120; base.config.wledConn = { mode: 'lan', host: host };
    return base;
  }

  /* Field WLED SSIDs the simulator answers for: the default AP and one more controller. */
  var AP_OK = { 'WLED-AP': '02:00:3D:00:00:06', 'WLED-Field': '02:00:3D:00:01:09' };

  function joinAp(dev, ssid) {
    Object.keys(world.devices).forEach(function (k) {
      var o = world.devices[k];
      if (isAp(o) && o !== dev && o.state.transportMeta.apJoined) { o.state.transportMeta.apJoined = false; o.state.connection = 'disconnected'; stateChanged(o); }
    });
    var m = dev.state.transportMeta;
    m.apSsid = ssid; m.apJoined = true; m.ws = true; m.ip = '4.3.2.1';
    dev.state.connection = 'ready'; dev.state.lastSeenMs = now();
    pushFrame(dev, 'TX', JSON.stringify({ v: true }), 'Точка доступа ' + ssid + ' · 4.3.2.1');
    var r = stateResponse(dev); pushFrame(dev, 'RX', r[0], r[1]);
    lanEvent();
    stateChanged(dev);
  }

  /* Colour profile wizard. dev.wiring is the strip's real (hidden) channel order: raw output k
     glows wiring[k]. The core lights a raw channel by sending the logical colour that the current
     profile maps onto it; demoLit tells the demo what the strip would physically show. */
  var SEEN = { R: [255, 0, 0], G: [0, 255, 0], B: [0, 0, 255], W: [255, 244, 229] };
  function simChannelCount(d) {
    var cfg = d.config || {};
    if (cfg.lightType) return /RGBW/i.test(cfg.lightType) ? 4 : 3;
    return /W/i.test(cfg.colorOrder || '') ? 4 : 3;
  }
  function simNormalizeOrder(order, want4) {
    var clean = String(order || 'RGB').toUpperCase().replace(/[^RGBW]/g, '');
    if (want4) {
      if (clean.indexOf('W') < 0) clean = (clean.length === 3 ? clean : 'RGB') + 'W';
      return clean.length === 4 ? clean : 'RGBW';
    }
    clean = clean.replace(/W/g, '');
    return clean.length === 3 ? clean : 'RGB';
  }
  function probeRaw(d, p) {
    needReady(d);
    if (p.restore) {
      if (d.probeSaved) {
        d.state = d.probeSaved; delete d.probeSaved;
        pushFrame(d, 'TX', d.family === 'wled' ? JSON.stringify({ v: true }) : [0x00], 'Возврат прежнего режима');
        stateChanged(d);
      }
      return {};
    }
    if (!d.probeSaved) d.probeSaved = clone(d.state);
    var chCount = simChannelCount(d), want4 = chCount === 4;
    var order = simNormalizeOrder(d.config.colorOrder || 'RGB', want4), raw = [0, 0, 0, 0], note, k;
    if (p.channel != null) {
      if (!(p.channel >= 0 && p.channel < chCount)) throw err('INVALID_PARAMS', 'Нет такого канала');
      raw[p.channel] = 255; note = 'Сырой канал ' + (p.channel + 1);
    } else if (p.colorOrder && p.color) {
      var cand = simNormalizeOrder(p.colorOrder, want4);
      var c = { R: p.color.r || 0, G: p.color.g || 0, B: p.color.b || 0, W: p.color.w || 0 };
      for (k = 0; k < cand.length; k++) raw[k] = c[cand[k]];
      note = 'Проверка профиля ' + cand;
    } else throw err('INVALID_PARAMS', 'Нужен channel, colorOrder + color или restore');
    var L = {};
    for (k = 0; k < order.length; k++) L[order[k]] = raw[k];
    tx(d, 'raw', { logical: want4 ? [L.R || 0, L.G || 0, L.B || 0, L.W || 0] : [L.R || 0, L.G || 0, L.B || 0], note: note });
    var wiring = simNormalizeOrder(d.wiring || order, want4), seen = [0, 0, 0];
    for (k = 0; k < wiring.length; k++) if (raw[k]) for (var i = 0; i < 3; i++) seen[i] = Math.min(255, seen[i] + Math.round(SEEN[wiring[k]][i] * raw[k] / 255));
    return { demoLit: '#' + U.hexBytes(seen).replace(/ /g, '').toLowerCase() };
  }

  function connectAp(p) {
    var ssid = String(p.ssid || '').trim();
    var d = p.deviceId ? world.devices[p.deviceId] : null;
    if (d) {
      var targetSsid = ssid || d.state.transportMeta.apSsid;
      if (d.config && d.config.wledConn) d.config.wledConn.apSsid = targetSsid;
      joinAp(d, targetSsid);
      return { ip: '4.3.2.1', added: false, device: publicDevice(d) };
    }
    var id = AP_OK[ssid];
    if (!id) throw err('WLED_AP_CONNECT_FAILED', 'Точка доступа не найдена');
    var added = false;
    d = world.devices[id];
    if (!d) {
      d = clone(makeWorld(false).devices['02:00:3D:00:00:06']);
      d.id = id; d.name = ssid === 'WLED-AP' ? 'Походная гирлянда' : 'Гирлянда ' + ssid; d.info.mac = id.replace(/:/g, '').toLowerCase();
      d.config.wledConn = { mode: 'ap', apSsid: ssid };
      if (p.add !== false) { world.devices[id] = d; added = true; }
    }
    joinAp(d, ssid);
    return { ip: '4.3.2.1', added: added, device: publicDevice(d) };
  }

  function disconnectAp() {
    Object.keys(world.devices).forEach(function (k) {
      var d = world.devices[k];
      if (isAp(d) && d.state.transportMeta.apJoined) { d.state.transportMeta.apJoined = false; d.state.connection = 'disconnected'; stateChanged(d); }
    });
    lanEvent();
    return {};
  }

  /* Switching a WLED between the home network and its own access point (saved per garland). */
  function applyConn(d, c) {
    var m = d.state.transportMeta || {};
    if (c.mode === 'ap') {
      if (m.wledMode !== 'ap' && (m.ip || m.host)) d._lanMeta = { ip: m.ip || '', host: m.host || c.host || '' };
      d.state.transportMeta = { kind: 'wifi', wledMode: 'ap', apSsid: c.apSsid || 'WLED-AP', apJoined: false, ip: '4.3.2.1', ws: false };
      d.state.connection = 'disconnected';
    } else {
      var savedLan = d._lanMeta || {};
      var host = c.host || savedLan.host || '';
      var sameHost = !host || host === savedLan.host;
      var ip = /^[0-9.]+$/.test(host) ? host : (m.wledMode === 'ap' ? (sameHost ? (savedLan.ip || '') : '') : (m.ip || (sameHost ? savedLan.ip : '') || ''));
      if (host && d.config && d.config.wledConn) d.config.wledConn.host = host;
      d.state.transportMeta = { kind: 'wifi', ip: ip, host: host, ws: scenario.lan === 'on' && !!(ip || host) };
      d.state.connection = scenario.lan === 'on' && !!(ip || host) ? 'ready' : 'unreachable_lan';
    }
    stateChanged(d);
  }

  function addDevice(p) {
    var c = SCAN_POOL.filter(function (x) { return x.address === p.address; })[0];
    if (!c || c.family === 'unknown') throw err('DEVICE_NOT_FOUND', 'Устройство не распознано');
    if (c.busy) {
      addAttempts[c.address] = (addAttempts[c.address] || 0) + 1;
      if (addAttempts[c.address] < 2) throw err('DEVICE_BUSY_SINGLE_CONN', 'Контроллер занят другим приложением');
    }
    var base;
    if (c.family === 'wled') {
      base = wledTemplate(c.address, 'Арка', c.name + '.local', c.ip, c.model);
    } else {
      var tmpl = c.family === 'zengge' ? '02:00:5A:00:00:01' : c.family === 'banlanx' ? '02:00:B1:00:00:04' : '02:00:57:00:00:03';
      base = clone(makeWorld(false).devices[tmpl]);
      base.id = c.address; base.model = c.model; base.subProtocol = c.subProtocol;
      base.name = c.family === 'zengge' ? 'Гирлянда Zengge' : c.family === 'banlanx' ? 'Гирлянда BanlanX' : 'Гирлянда Star Lighting';
      if (c.subProtocol === 'zengge_unified') { base.caps.supportsHardwareMic = false; base.catalog = { scenes: CATALOG.zengge_symphony.scenes.slice(0, 8), mic: [] }; }
      base.state.transportMeta = { kind: 'ble', mac: c.address, rssi: c.rssi };
      base.state.connection = 'ready'; base.state.power = true; base.state.activeMode = 'color';
    }
    world.devices[base.id] = base;
    return publicDevice(base);
  }

  function probeHost(p) {
    if (scenario.lan !== 'on') throw err('LAN_UNAVAILABLE', 'Телефон не подключён к Wi-Fi');
    var host = String(p.host || '').trim().toLowerCase().replace(/^https?:\/\//, '').replace(/\/.*$/, '');
    if (!/^([0-9]{1,3}\.){3}[0-9]{1,3}$/.test(host) && !/^[a-z0-9][a-z0-9.-]*$/.test(host)) throw err('INVALID_PARAMS', 'Неверный адрес');
    var name = PROBE_OK[host];
    if (!name) throw err('WLED_HOST_UNREACHABLE', 'По этому адресу WLED не отвечает');
    var ip = /^[0-9.]+$/.test(host) ? host : (name === 'wled-arka' ? '192.168.1.81' : '192.168.1.90');
    var existing = Object.keys(world.devices).filter(function (k) { var t = world.devices[k].state.transportMeta; return t && t.ip === ip; })[0];
    if (existing) return { added: false, device: publicDevice(world.devices[existing]), info: world.devices[existing].info };
    var addr = name === 'wled-arka' ? '02:00:3D:00:01:01' : '02:00:3D:00:01:08';
    var dev = wledTemplate(addr, name === 'wled-arka' ? 'Арка' : 'Шатёр', name + '.local', ip, name === 'wled-arka' ? 'WLED 0.14 · ESP8266' : 'WLED 0.15 · ESP32');
    if (p.add !== false) world.devices[addr] = dev;
    return { added: p.add !== false, device: publicDevice(dev), info: dev.info };
  }

  var diagSess = null;
  var wifiProbes = {};

  function simIsLocalHost(raw) {
    var h = String(raw || '').trim().toLowerCase().replace(/^https?:\/\//, '').replace(/\/.*$/, '').replace(/:[0-9]+$/, '');
    if (!h || h === 'localhost' || /\.localhost$/.test(h)) return null;
    if (/\.local$/.test(h)) return h;
    var m = /^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})$/.exec(h);
    if (!m) return null;
    var a = +m[1], b = +m[2], c = +m[3], d = +m[4];
    if (a > 255 || b > 255 || c > 255 || d > 255) return null;
    if (a === 4 && b === 3 && c === 2 && d === 1) return h;
    if (a === 10 || (a === 172 && b >= 16 && b <= 31) || (a === 192 && b === 168) || (a === 169 && b === 254)) return h;
    return null;
  }

  function simClassifyBle(mac, name, gatt, adv) {
    var un = String(name || '').toUpperCase();
    if (un.indexOf('ELK-BLEDOM') === 0) return { guessedFamily: 'ELK-BLEDOM / LotusLamp', confidence: 'high', reasons: ['Префикс имени «' + name + '»', 'Сервис 0xFFF0, характеристика записи 0xFFF3'], suggestedProbes: ['elk_bledom', 'starlight'] };
    if (adv && adv.companyId === '0x0D09') return { guessedFamily: 'Бюджетный BLE LED-контроллер (0xFFD0)', confidence: 'medium', reasons: ['Найден сервис 0xFFD0 (характерно для RGB-лент)'], suggestedProbes: ['triones', 'elk_bledom', 'magichome'] };
    if (un.indexOf('LEDNET') === 0 || (adv && String(adv.companyId || '').indexOf('0x5A') === 0)) return { guessedFamily: 'Zengge (LEDnetWF / IOTBT)', confidence: 'high', reasons: ['Сигнатура Zengge 0x5Axx и сервис 0xFFFF'], suggestedProbes: ['zengge', 'magichome'] };
    if (adv && adv.companyId === '0x5053') return { guessedFamily: 'BanlanX (SP5xxE / SP6xxE)', confidence: 'high', reasons: ['Company ID 0x5053 и сервис 0xFFE0'], suggestedProbes: ['banlanx'] };
    if (adv && adv.classifier) return { guessedFamily: 'Неизвестный контроллер', confidence: 'low', reasons: [adv.classifier], suggestedProbes: ['elk_bledom', 'triones'] };
    return { guessedFamily: 'Неизвестный контроллер', confidence: 'low', reasons: ['Явных LED-сигнатур не найдено — попробуйте 1-тап пробники'], suggestedProbes: ['elk_bledom', 'triones', 'magichome'] };
  }

  function openDiagSession(p) {
    if (scenario.adapter !== 'on') throw err(scenario.adapter === 'perm' ? 'BLE_PERMISSIONS_DENIED' : 'BLE_ADAPTER_OFF', 'Bluetooth недоступен');
    var mac = String(p.deviceId || p.address || '').toUpperCase();
    var dev = world.devices[mac];
    var c = SCAN_POOL.filter(function (x) { return x.address === mac; })[0];
    if (!dev && !c) throw err('DEVICE_NOT_FOUND', 'Устройство не найдено');
    var name = dev ? dev.name : (c.name || '');
    var advSrc = dev ? dev.adv : (c.adv || { companyId: '—', serviceData: '—', mfr: '—', classifier: '' });
    var gatt = clone(dev ? dev.gatt : (c.gatt || { mtu: 23, services: [
      { uuid: '0000ffd0-0000-1000-8000-00805f9b34fb', chars: [{ uuid: 'ffd1', props: ['W'] }, { uuid: 'ffd4', props: ['N'], desc: ['2902'] }] },
      { uuid: '0000180f-0000-1000-8000-00805f9b34fb', chars: [{ uuid: '2a19', props: ['R', 'N'], desc: ['2902'], valueHex: '64', valueAscii: 'd' }] }] }));
    var devInfo = clone((c && c.devInfo) || (dev ? { deviceName: dev.name, modelNumber: dev.model } : { deviceName: name }));
    var subs = [];
    (gatt.services || []).forEach(function (sv) {
      (sv.chars || []).forEach(function (ch) {
        if ((ch.props || []).indexOf('N') >= 0 || (ch.props || []).indexOf('I') >= 0) subs.push(ch.uuid);
        if (ch.valueHex) pushFrame({ id: mac }, 'RX', ch.valueHex, 'READ ' + ch.uuid.toUpperCase() + (ch.valueAscii ? ' (' + ch.valueAscii + ')' : ''), ch.uuid.toUpperCase());
      });
    });
    var adv = { mac: mac, name: name, rssi: dev ? dev.state.rssi : c.rssi, companyId: advSrc.companyId || '—', serviceUuids: advSrc.serviceUuids || (c && c.serviceUuids) || [], serviceData: advSrc.serviceData || '—', manufacturerData: advSrc.mfr || '—', scanRecordHex: '02 01 06', classifier: advSrc.classifier || '' };
    diagOn = true;
    diagSess = {
      deviceId: mac, name: name, connected: true, mtu: gatt.mtu || 23,
      advertisement: adv, deviceInfo: devInfo, gatt: gatt, subscribed: subs,
      classification: simClassifyBle(mac, name, gatt, adv), probes: clone(DIAG_PROBES), reactions: [], lastTx: null
    };
    return clone(diagSess);
  }

  function diagReadChar(p) {
    if (!diagSess || diagSess.deviceId !== String(p.deviceId || '').toUpperCase()) throw err('DEVICE_DISCONNECTED', 'Сессия не открыта');
    var hex = '01 00', ascii = '';
    (diagSess.gatt.services || []).forEach(function (sv) {
      (sv.chars || []).forEach(function (ch) {
        if (ch.uuid === p.charUuid) { hex = ch.valueHex || hex; ascii = ch.valueAscii || ''; ch.valueHex = hex; ch.valueAscii = ascii; }
      });
    });
    pushFrame({ id: diagSess.deviceId }, 'RX', hex, 'READ ' + String(p.charUuid || '').toUpperCase() + (ascii ? ' (' + ascii + ')' : ''), String(p.charUuid || '').toUpperCase());
    return { deviceId: diagSess.deviceId, serviceUuid: p.serviceUuid || '', charUuid: p.charUuid, hex: hex, ascii: ascii };
  }

  function diagProbeWrite(p) {
    if (!diagSess || diagSess.deviceId !== String(p.deviceId || '').toUpperCase()) throw err('DEVICE_DISCONNECTED', 'Сессия не открыта');
    var hex = '', note = 'Проба HEX';
    if (p.probeId) {
      var pr = DIAG_PROBES.filter(function (x) { return x.id === p.probeId; })[0];
      var act = pr && pr.actions.filter(function (a) { return a.action === (p.action || 'on'); })[0];
      if (!act) throw err('INVALID_PARAMS', 'Неизвестный пробник');
      hex = act.hex; note = pr.name + ': ' + act.label;
    } else {
      var clean = String(p.hex || '').replace(/0x/gi, '').replace(/[\s:,-]+/g, '');
      if (!clean || clean.length % 2 !== 0 || /[^0-9a-f]/i.test(clean) || clean.length > 1024) throw err('INVALID_PARAMS', 'Некорректный HEX');
      hex = clean.toUpperCase().match(/.{2}/g).join(' ');
    }
    var chr = String(p.charUuid || 'FFF3').toUpperCase();
    var fr = pushFrame({ id: diagSess.deviceId }, 'TX', hex, note, chr);
    diagSess.lastTx = fr;
    if (diagSess.deviceId === '02:00:00:00:01:08' && /^7E\b/.test(hex)) {
      setTimeout(function () {
        if (diagSess && diagSess.deviceId === '02:00:00:00:01:08') {
          pushFrame({ id: diagSess.deviceId }, 'RX', '7E 00 04 80 00 01 00 00 EF', 'NOTIFY ACK (ELK-BLEDOM)', 'FFF4');
        }
      }, 90);
    }
    return { deviceId: diagSess.deviceId, serviceUuid: p.serviceUuid || '', charUuid: p.charUuid || '', hex: hex, note: note, frame: fr };
  }

  function diagMarkReaction(p) {
    var rec = { ts: now(), reaction: p.reaction || 'other', note: String(p.note || '').slice(0, 300), charUuid: p.charUuid || '', txHex: p.txHex || '', recentRx: [] };
    var id = String(p.deviceId || '');
    var wk = id.indexOf('wifi:') === 0 ? id.toLowerCase() : 'wifi:' + id.toLowerCase();
    if (wifiProbes[wk]) {
      wifiProbes[wk].reactions.push(rec);
      return { reaction: rec, reactions: clone(wifiProbes[wk].reactions) };
    }
    if (!diagSess || diagSess.deviceId !== id.toUpperCase()) throw err('DEVICE_NOT_FOUND', 'Сессия не найдена');
    if (diagSess.lastTx) { rec.charUuid = rec.charUuid || diagSess.lastTx.char; rec.txHex = rec.txHex || diagSess.lastTx.hex; rec.txFrameTs = diagSess.lastTx.ts; }
    rec.recentRx = frames.filter(function (f) { return f.deviceId === diagSess.deviceId && f.dir === 'RX'; }).slice(0, 5);
    diagSess.reactions.push(rec);
    return { reaction: rec, reactions: clone(diagSess.reactions) };
  }

  function diagProbeHttp(p) {
    if (scenario.lan !== 'on') throw err('LAN_UNAVAILABLE', 'Телефон не подключён к Wi-Fi');
    var clean = simIsLocalHost(p.host);
    if (!clean) throw err('INVALID_PARAMS', 'Разрешены только локальные адреса (RFC1918, .local или 4.3.2.1)');
    var devId = 'wifi:' + clean;
    var isDemoNode = clean === '192.168.1.95';
    var res = {
      deviceId: devId, host: clean, resolvedIp: /^[0-9.]+$/.test(clean) ? clean : '192.168.1.95',
      ports: [{ port: 80, open: isDemoNode }, { port: 5577, open: isDemoNode }, { port: 8080, open: false }],
      httpProbes: isDemoNode ? [
        { path: '/', status: 200, server: 'HF-LPB100', contentType: 'text/html', preview: '<html><title>LED Wi-Fi Controller</title><body>AK001-ZJ2147</body></html>' },
        { path: '/json/info', status: 404, server: 'HF-LPB100', contentType: 'text/plain', preview: 'Not Found' },
        { path: '/cm?cmnd=Status0', status: 404, server: 'HF-LPB100', contentType: 'text/plain', preview: 'Not Found' }
      ] : [
        { path: '/', error: 'connection refused' }, { path: '/json/info', error: 'connection refused' }, { path: '/cm?cmnd=Status0', error: 'connection refused' }
      ],
      classification: isDemoNode
        ? { guessedFamily: 'MagicHome Wi-Fi (TCP 5577)', confidence: 'high', reasons: ['Открыт TCP-порт 5577 — характерно для MagicHome / Flux Wi-Fi контроллеров', 'HTTP / ответил сигнатурой HF-LPB100 / AK001-ZJ2147'] }
        : { guessedFamily: 'Узел не отвечает', confidence: 'low', reasons: ['Порты 80, 5577 и 8080 не ответили'] },
      reactions: []
    };
    wifiProbes[devId] = res;
    if (isDemoNode) pushFrame({ id: devId }, 'RX', 'HTTP 200 / · HF-LPB100 (TCP 5577 open)', 'HTTP-слепок узла', 'HTTP');
    return clone(res);
  }

  function dump(p) {
    var wk = String(p.deviceId || '').toLowerCase();
    if (wifiProbes[wk]) {
      var wr = wifiProbes[wk];
      return {
        schema: 'garland.wifiProbeDump/1', capturedAt: new Date().toISOString(),
        host: wr.host, resolvedIp: wr.resolvedIp, ports: wr.ports, httpProbes: wr.httpProbes,
        classification: wr.classification, reactions: wr.reactions,
        frames: frames.filter(function (f) { return f.deviceId === wr.deviceId; }).slice(0, 200)
      };
    }
    var dev = world.devices[p.deviceId];
    if (dev && dev.state.connection === 'ready') { tx(dev, 'query', {}); var sr = stateResponse(dev); pushFrame(dev, 'RX', sr[0], sr[1]); }
    if (dev && isWifi(dev)) {
      var s = dev.state;
      return {
        schema: 'garland.wledDump/1',
        capturedAt: new Date().toISOString(),
        device: { id: dev.id, name: dev.name, family: 'wled', host: s.transportMeta.host, ip: s.transportMeta.ip, websocket: s.transportMeta.ws ? 'live' : 'closed' },
        info: { ver: dev.info.ver, arch: dev.info.arch, leds: { count: dev.info.leds, fps: dev.info.fps }, wifi: { signal: dev.info.wifiSignalPct, rssi: dev.info.rssi }, uptime: dev.info.uptimeS, freeheap: dev.info.freeHeap, mac: dev.info.mac },
        state: JSON.parse(stateResponse(dev)[0]).state,
        cfg: { hw: { led: { total: dev.config.ledCount, maxpwr: dev.config.maxPowerMa || 0, ins: [{ start: 0, len: dev.config.ledCount, order: WLED_ORDER[dev.config.colorOrder] }] } }, def: { on: !!dev.config.bootOn, bri: pct255(dev.config.bootBrightness || 0), ps: dev.config.bootPresetId || 0 } },
        frames: frames.filter(function (f) { return f.deviceId === dev.id; }).slice(0, 200)
      };
    }
    if (diagSess && diagSess.deviceId === String(p.deviceId || '').toUpperCase()) {
      return {
        schema: 'garland.gattDump/1', capturedAt: new Date().toISOString(),
        device: { id: diagSess.deviceId, name: diagSess.name, family: dev ? dev.family : 'unknown', subProtocol: dev ? dev.subProtocol : '', model: dev ? dev.model : '' },
        advertisement: diagSess.advertisement, deviceInfo: diagSess.deviceInfo, gatt: diagSess.gatt,
        classification: diagSess.classification, reactions: diagSess.reactions,
        frames: frames.filter(function (f) { return f.deviceId === diagSess.deviceId; }).slice(0, 200)
      };
    }
    var c = SCAN_POOL.filter(function (x) { return x.address === p.deviceId; })[0];
    if (!dev && !c) throw err('DEVICE_NOT_FOUND', 'Устройство не найдено');
    var adv = dev ? dev.adv : c.adv || { companyId: '—', serviceData: '—', mfr: '—', classifier: '' };
    var name = dev ? dev.name : c.name || '(без имени)';
    var mac = dev ? dev.id : c.address;
    var rssi = dev ? dev.state.rssi : c.rssi;
    var raw = [0x02, 0x01, 0x06];
    var nm = (dev ? (dev.family === 'zengge' ? 'LEDnetWF02001D3C' : dev.model) : c.name || '').split('').map(function (ch) { return ch.charCodeAt(0) & 255; });
    if (nm.length) raw = raw.concat([nm.length + 1, 0x09], nm);
    if (adv.mfr !== '—') raw = raw.concat([adv.mfr.split(' ').length + 1, 0xFF], adv.mfr.split(' ').map(function (h) { return parseInt(h, 16); }));
    var gatt = dev ? dev.gatt : (c.gatt || { mtu: 23, services: [
      { uuid: '0000ffd0-0000-1000-8000-00805f9b34fb', chars: [{ uuid: 'ffd1', props: ['W'] }, { uuid: 'ffd4', props: ['N'], desc: ['2902'] }] },
      { uuid: '0000180f-0000-1000-8000-00805f9b34fb', chars: [{ uuid: '2a19', props: ['R', 'N'], desc: ['2902'] }] }] });
    return {
      schema: 'garland.gattDump/1',
      capturedAt: new Date().toISOString(),
      device: { id: mac, name: name, family: dev ? dev.family : 'unknown', subProtocol: dev ? dev.subProtocol : '', model: dev ? dev.model : '' },
      advertisement: { mac: mac, name: name, rssi: rssi, companyId: adv.companyId, serviceData: adv.serviceData, manufacturerData: adv.mfr, scanRecordHex: U.hexBytes(raw), classifier: adv.classifier },
      gatt: gatt,
      frames: frames.filter(function (f) { return f.deviceId === mac; }).slice(0, 200)
    };
  }

  function applyPreset(dev, preset) {
    var nid = preset.map[dev.family];
    if (nid == null) return;
    if (preset.mic) {
      if (!dev.caps.supportsHardwareMic) return;
      applyMic(dev, { enabled: true, nativeEffectId: nid });
    } else {
      applyScene(dev, nid);
    }
    dev.state.groupPreset = preset.id;
  }

  function groupApply(p) {
    var g = world.groups[p.groupId];
    if (!g) throw err('DEVICE_NOT_FOUND', 'Группа не найдена');
    var failed = [];
    var preset = p.presetId ? PRESETS.filter(function (x) { return x.id === p.presetId; })[0] : null;
    g.members.forEach(function (id) {
      var dev = world.devices[id];
      try {
        needReady(dev);
        if (p.action === 'power') applyToDevice(dev, 'power', p);
        else if (p.action === 'brightness') {
          if (dev.state.activeMode === 'hardware_mic' && !dev.caps.supportsMicBrightness) return;
          applyToDevice(dev, 'brightness', p);
        } else if (p.action === 'color') applyToDevice(dev, 'color', { r: p.r, g: p.g, b: p.b });
        else if (p.action === 'cct') applyToDevice(dev, 'cct', p);
        else if (p.action === 'preset') {
          if (dev.state.groupPreset !== preset.id || dev.state.activeMode !== 'scene') applyPreset(dev, preset);
          if (p.speedPct !== undefined) sceneParams(dev, { speedPct: p.speedPct });
        }
        else if (p.action === 'hardwareMic') {
          if (!dev.caps.supportsHardwareMic) return;
          if (p.enabled === false) applyMic(dev, { enabled: false });
          else if (p.presetId) applyPreset(dev, preset);
          if (p.sensitivityPct !== undefined) applyMic(dev, { sensitivityPct: p.sensitivityPct });
        }
        if (p.action !== 'brightness' || p.commit) stateChanged(dev);
      } catch (e) {
        failed.push({ deviceId: id, code: e.code || 'GATT_WRITE_FAILED', message: e.message });
      }
    });
    if (failed.length) event('group.partialFailure', { groupId: g.id, action: p.action, failed: failed });
    return { failed: failed };
  }

  function favoriteApply(p) {
    var f = world.favorites.filter(function (x) { return x.id === p.favoriteId; })[0];
    if (!f) throw err('DEVICE_NOT_FOUND', 'Избранное не найдено');
    var snap = f.snapshot;
    if (f.target.kind === 'group') {
      groupApply({ groupId: f.target.id, action: 'power', on: true });
      if (snap.preset) groupApply({ groupId: f.target.id, action: snap.preset === 'p_rhythm' || snap.preset === 'p_energy' ? 'hardwareMic' : 'preset', presetId: snap.preset, enabled: true });
      if (snap.brightness != null) groupApply({ groupId: f.target.id, action: 'brightness', pct: snap.brightness, commit: true });
    } else {
      var dev = world.devices[f.target.id];
      needReady(dev);
      dev.state.power = true;
      if (snap.activeMode === 'scene') applyScene(dev, snap.sceneNativeId);
      else if (snap.activeMode === 'color') applyToDevice(dev, 'color', snap.color);
      if (snap.brightness != null) applyToDevice(dev, 'brightness', { pct: snap.brightness, commit: true });
      stateChanged(dev);
    }
    return {};
  }

  function favoriteSave(p) {
    var t = p.target, snap, preview;
    if (t.kind === 'device') {
      var d = world.devices[t.id], s = d.state;
      snap = { activeMode: s.activeMode, color: s.color, sceneNativeId: s.scene.nativeId, brightness: s.brightness };
      if (s.activeMode === 'scene') {
        var item = d.catalog.scenes.filter(function (x) { return x.id === s.scene.sceneId; })[0];
        preview = item ? item.palette : ['#888888'];
      } else {
        var c = s.activeMode === 'white_cct' ? U.warmthRgb(s.cct.warmthPct) : s.color;
        preview = [U.rgbCss(c)];
      }
    } else {
      var first = world.devices[world.groups[t.id].members[0]];
      snap = { preset: first.state.groupPreset || 'p_warm', brightness: first.state.brightness };
      preview = (PRESETS.filter(function (x) { return x.id === snap.preset; })[0] || PRESETS[0]).palette;
    }
    var f = { id: 'f_' + now().toString(36), name: p.name, target: t, preview: preview, snapshot: snap };
    world.favorites.push(f);
    return clone(f);
  }

  function dev(p) { var d = world.devices[p.deviceId]; if (!d) throw err('DEVICE_NOT_FOUND', 'Гирлянда не найдена'); return d; }

  var handlers = {
    'app.getBootstrap': function () { return bootstrap(); },
    'discovery.startScan': function (p) { return startScan(p); },
    'discovery.stopScan': function () { stopScan(); return {}; },
    'wled.probeHost': function (p) { return probeHost(p); },
    'device.add': function (p) { return addDevice(p); },
    'device.remove': function (p) {
      delete world.devices[p.deviceId];
      Object.keys(world.groups).forEach(function (k) { var g = world.groups[k]; g.members = g.members.filter(function (m) { return m !== p.deviceId; }); });
      world.favorites = world.favorites.filter(function (f) { return f.target.id !== p.deviceId; });
      return {};
    },
    'device.rename': function (p) { var d = dev(p); d.name = String(p.name || '').slice(0, 40) || d.name; return { name: d.name }; },
    'device.connect': function (p) { connect(dev(p)); return {}; },
    'device.disconnect': function (p) { var d = dev(p); d.state.connection = 'disconnected'; event('device.connectionChanged', { deviceId: d.id, connection: 'disconnected' }); return {}; },
    'device.setPower': function (p) { var d = dev(p); needReady(d); applyToDevice(d, 'power', p); stateChanged(d); return {}; },
    'device.setBrightness': function (p) { var d = dev(p); needReady(d); applyToDevice(d, 'brightness', p); if (p.commit) stateChanged(d); return {}; },
    'device.setColor': function (p) { var d = dev(p); needReady(d); applyToDevice(d, 'color', p); if (p.commit) stateChanged(d); return {}; },
    'device.setCct': function (p) { var d = dev(p); needReady(d); applyToDevice(d, 'cct', p); if (p.commit) stateChanged(d); return {}; },
    'device.setScene': function (p) {
      var d = dev(p); needReady(d);
      if (p.paletteId !== undefined && d.caps.supportsPalettes) d.state.paletteId = p.paletteId;
      if (p.nativeId !== undefined && (p.nativeId !== d.state.scene.nativeId || d.state.activeMode !== 'scene')) applyScene(d, p.nativeId);
      sceneParams(d, p);
      if (p.commit !== false) stateChanged(d);
      return {};
    },
    'device.setPalette': function (p) {
      var d = dev(p); needReady(d);
      if (!d.caps.supportsPalettes) throw err('UNSUPPORTED_CAPABILITY', 'Палитры не поддерживаются');
      d.state.paletteId = p.paletteId; tx(d, 'palette', { paletteId: p.paletteId }); stateChanged(d); return {};
    },
    'device.setPreset': function (p) {
      var d = dev(p); needReady(d);
      if (!d.caps.supportsDevicePresets) throw err('UNSUPPORTED_CAPABILITY', 'Пресеты контроллера не поддерживаются');
      var ps = (d.catalog.presets || []).filter(function (x) { return x.id === p.presetId; })[0];
      if (!ps) throw err('INVALID_PARAMS', 'Нет такого пресета');
      d.state.activePresetId = ps.id; d.state.activeMode = 'preset'; d.state.power = true; d.state.hardwareMic.enabled = false;
      tx(d, 'preset', { presetId: ps.id });
      pushFrame(d, 'RX', JSON.stringify({ state: { on: true, ps: ps.id } }), 'WebSocket: применён пресет');
      stateChanged(d); return {};
    },
    'device.setSegments': function (p) {
      var d = dev(p); needReady(d);
      if (!d.caps.supportsSegments) throw err('UNSUPPORTED_CAPABILITY', 'Сегменты не поддерживаются');
      var sg = d.state.segments;
      sg.all = !!p.all;
      sg.items.forEach(function (x) { x.selected = sg.all || (p.ids || []).indexOf(x.id) >= 0; });
      if (!sg.items.some(function (x) { return x.selected; })) { sg.all = true; sg.items.forEach(function (x) { x.selected = true; }); }
      tx(d, 'segments', { items: sg.items }); stateChanged(d); return {};
    },
    'device.setHardwareMic': function (p) { var d = dev(p); needReady(d); applyMic(d, p); if (p.commit !== false) stateChanged(d); return {}; },
    'device.setConfig': function (p) {
      var d = dev(p);
      ['colorOrder', 'ledCount', 'lightType', 'onPowerState', 'timers', 'nightlight', 'udpSync', 'maxPowerMa', 'bootOn', 'bootBrightness', 'bootPresetId'].forEach(function (k) { if (p[k] !== undefined) d.config[k] = p[k]; });
      if (p.lightType !== undefined && p.colorOrder === undefined) d.config.colorOrder = simNormalizeOrder(d.config.colorOrder || 'RGB', simChannelCount(d) === 4);
      if (d.family === 'wled' && p.ledCount !== undefined) d.info.leds = p.ledCount;
      if (d.state.connection === 'ready' && Object.keys(p).some(function (k) { return k !== 'deviceId' && k !== 'wledConn'; })) tx(d, 'config', d.config);
      if (p.wledConn) { d.config.wledConn = p.wledConn; applyConn(d, p.wledConn); }
      return { config: clone(d.config) };
    },
    'device.probeRawChannel': function (p) { return probeRaw(dev(p), p); },
    'wled.connectAp': function (p) { return connectAp(p); },
    'wled.disconnectAp': function () { return disconnectAp(); },
    'wled.openNativeSettings': function (p) {
      var d = dev(p); needReady(d);
      if (d.family !== 'wled') throw err('UNSUPPORTED_CAPABILITY', 'Только для WLED');
      return { opened: true };
    },
    'group.save': function (p) {
      var id = p.groupId || 'g_' + now().toString(36);
      world.groups[id] = { id: id, name: p.name, members: p.members.slice() };
      return clone(world.groups[id]);
    },
    'group.delete': function (p) { delete world.groups[p.groupId]; world.favorites = world.favorites.filter(function (f) { return f.target.id !== p.groupId; }); return {}; },
    'group.apply': function (p) { return groupApply(p); },
    'favorite.save': function (p) { return favoriteSave(p); },
    'favorite.delete': function (p) { world.favorites = world.favorites.filter(function (f) { return f.id !== p.favoriteId; }); return {}; },
    'favorite.apply': function (p) { return favoriteApply(p); },
    'diag.captureDump': function (p) { diagOn = true; return dump(p); },
    'diag.openSession': function (p) { return openDiagSession(p); },
    'diag.closeSession': function () { diagSess = null; diagOn = false; return {}; },
    'diag.readChar': function (p) { return diagReadChar(p); },
    'diag.probeWrite': function (p) { return diagProbeWrite(p); },
    'diag.markReaction': function (p) { return diagMarkReaction(p); },
    'diag.probeHttp': function (p) { return diagProbeHttp(p); },
    'scenepack.get': function () { return simScenePackInfo(true); },
    'scenepack.import': function (p) {
      var doc;
      try { doc = JSON.parse(String(p.json || '')); } catch (e) { throw err('INVALID_PARAMS', 'Некорректный JSON'); }
      if (!doc || doc.schema !== 'garland.scenePack/1' || !(doc.version >= 1)) throw err('INVALID_PARAMS', 'Неверная схема scene-pack.json');
      simPack.version = doc.version;
      simPack.name = doc.name || simPack.name;
      simPack.source = 'local';
      if (Array.isArray(doc.customPalettes)) simPack.customPalettes = doc.customPalettes.slice(0, 30);
      syncSimCustomPalettes();
      return simScenePackInfo(false);
    },
    'scenepack.updateUrl': function (p) {
      var u = String(p.url || simPack.url || simPack.defaultUrl).trim();
      if (u.indexOf('https:') !== 0) throw err('INVALID_PARAMS', 'Разрешены только HTTPS-адреса');
      simPack.url = u;
      simPack.source = 'local';
      simPack.version = Math.max(simPack.version, 2);
      return simScenePackInfo(false);
    },
    'scenepack.reset': function (p) {
      simPack.version = 1;
      simPack.source = 'builtin';
      if (p && p.keepCustom === false) simPack.customPalettes = [];
      syncSimCustomPalettes();
      return simScenePackInfo(false);
    },
    'scenepack.savePalette': function (p) {
      var name = String(p.name || '').trim();
      var cols = Array.isArray(p.colors) ? p.colors : [];
      if (!name || cols.length < 2 || cols.length > 6) throw err('INVALID_PARAMS', 'Укажите название и 2..6 цветов');
      var existing = null;
      if (p.id) existing = simPack.customPalettes.filter(function (c) { return c.id === p.id; })[0];
      if (existing) { existing.name = name; existing.colors = cols.slice(); }
      else {
        var nid = 920 + simPack.customPalettes.length;
        existing = { id: p.id || ('cp_' + now().toString(36)), name: name, nativeId: nid, colors: cols.slice() };
        simPack.customPalettes.push(existing);
      }
      syncSimCustomPalettes();
      var info = simScenePackInfo(false);
      info.palette = clone(existing);
      return info;
    },
    'scenepack.deletePalette': function (p) {
      simPack.customPalettes = simPack.customPalettes.filter(function (c) { return c.id !== p.id; });
      syncSimCustomPalettes();
      return simScenePackInfo(false);
    },
    'app.checkUpdate': function (p) {
      var repo = String((p && p.repo) || 'mtrskeen/garland').trim();
      return {
        available: false,
        currentVersion: '1.2.1',
        latestVersion: '1.2.1',
        releaseName: 'Garland v1.2.1',
        repo: repo,
        defaultRepo: 'mtrskeen/garland',
        checkedAtMs: now()
      };
    },
    'app.installUpdate': function () {
      return { status: 'installing', sha256: '0000000000000000000000000000000000000000000000000000000000000000', verified: true, size: 7800000 };
    }
  };

  var simPack = {
    version: 1,
    name: 'Garland Built-in Catalog',
    source: 'builtin',
    url: 'https:' + '//mtrskeen.github.io/garland/scene-pack.json',
    defaultUrl: 'https:' + '//mtrskeen.github.io/garland/scene-pack.json',
    customPalettes: []
  };

  function simScenePackInfo(includeJson) {
    var out = {
      schema: 'garland.scenePack/1',
      version: simPack.version,
      name: simPack.name,
      source: simPack.source,
      updatedAt: '2026-12-30T00:00:00Z',
      url: simPack.url,
      defaultUrl: simPack.defaultUrl,
      paletteCount: Object.keys(P).length,
      customPalettes: clone(simPack.customPalettes)
    };
    if (includeJson) {
      out.json = JSON.stringify({
        schema: 'garland.scenePack/1',
        version: simPack.version,
        name: simPack.name,
        customPalettes: simPack.customPalettes
      }, null, 2);
    }
    return out;
  }

  function syncSimCustomPalettes() {
    Object.keys(world.devices).forEach(function (id) {
      var d = world.devices[id];
      if (!d || d.family === 'wled' || !CATALOG[d.subProtocol]) return;
      var scenes = clone(CATALOG[d.subProtocol].scenes);
      scenes.forEach(function (scItem) {
        if (scItem.appendCustom && Array.isArray(scItem.profiles)) {
          simPack.customPalettes.forEach(function (cp) {
            scItem.profiles.push({ id: 'n' + cp.nativeId, nativeId: cp.nativeId, name: cp.name, palette: cp.colors.slice() });
          });
        }
      });
      d.catalog.scenes = scenes;
      event('device.catalogLoaded', { deviceId: d.id, kind: 'scenes', items: scenes });
    });
  }

  function syncScenario() {
    Object.keys(world.devices).forEach(function (k) {
      var d = world.devices[k];
      if (isWifi(d)) { d.state.connection = isAp(d) ? (d.state.transportMeta.apJoined ? 'ready' : 'disconnected') : scenario.lan === 'on' ? 'ready' : 'unreachable_lan'; return; }
      if (scenario.adapter !== 'on') { d.state.connection = 'disconnected'; return; }
      if (d.subProtocol === 'banlanx_gen4') { d.state.connection = scenario.busyBanlanx ? 'busy_other_app' : 'ready'; return; }
      if (stayOffline[k]) return;
      d.state.connection = 'ready';
    });
  }

  function receive(raw, deliver) {
    deliverFn = deliver;
    var req;
    try { req = JSON.parse(raw); } catch (e) { return; }
    var h = handlers[req.method];
    var latency = 12 + Math.round(Math.random() * 30);
    setTimeout(function () {
      if (!h) { send({ id: req.id, ok: false, error: { code: 'INVALID_PARAMS', message: 'unknown method' } }); return; }
      try {
        var data = h(req.params || {});
        send({ id: req.id, ok: true, data: data || {} });
      } catch (e) {
        send({ id: req.id, ok: false, error: { code: e.code || 'GATT_WRITE_FAILED', message: e.message } });
      }
    }, latency);
  }

  /* Ambient RX traffic for the live log while the diagnostic screen is open. */
  setInterval(function () {
    if (!diagOn) return;
    var d = world.devices['02:00:57:00:00:03'];
    if (d && d.state.connection === 'ready' && Math.random() < 0.5) pushFrame(d, 'RX', [0xBC, 0x10, 0x01, d.state.hardwareMic.sensitivityPct, 0x55], 'Notify: чувствительность (0x10)');
    var z = world.devices['02:00:5A:00:00:01'];
    if (z && z.state.connection === 'ready' && Math.random() < 0.35) { var r = stateResponse(z); pushFrame(z, 'RX', r[0], r[1]); }
    var w = world.devices['02:00:3D:00:00:05'];
    if (w && w.state.connection === 'ready' && Math.random() < 0.5) {
      w.info.fps = 38 + Math.round(Math.random() * 8);
      pushFrame(w, 'RX', JSON.stringify({ info: { leds: { fps: w.info.fps }, wifi: { signal: w.info.wifiSignalPct } } }), 'WebSocket: info');
    }
  }, 2600);

  G.sim = {
    receive: receive,
    scenario: function () { return clone(scenario); },
    setScenario: function (key, value) {
      scenario[key] = value;
      if (key === 'empty') { world = makeWorld(!!value); stayOffline = { '02:00:B1:00:00:04': true }; }
      syncScenario();
      if (key === 'lan') lanEvent();
      else event('ble.adapterState', { adapter: bleState() });
    },
    setDiag: function (on) { diagOn = !!on; },
    stop: function () { stopScan(); diagOn = false; diagSess = null; },
    reset: function () {
      stopScan(); diagOn = false; diagSess = null; wifiProbes = {}; frames = []; addAttempts = {};
      scenario = { adapter: 'on', lan: 'on', busyBanlanx: false, empty: false };
      world = makeWorld(false); stayOffline = { '02:00:B1:00:00:04': true };
    },
    frames: function () { return frames.slice(); }
  };
})(window.G = window.G || {});
