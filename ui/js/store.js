/* Application state, Bridge event wiring and derived values (capabilities, light colour). */
(function (G) {
  'use strict';
  var U = G.util, B = G.bridge, t = G.i18n.t;

  var s = {
    ready: false,
    adapter: 'on',
    lan: 'wifi',
    devices: {}, order: [],
    groups: {}, groupOrder: [],
    favorites: [], presets: [],
    groupState: {},
    partial: {},
    stack: [{ screen: 'home' }],
    dir: 'fwd',
    ui: { tab: 'color', colorMode: 'rgb', sceneCat: 'all', othersOpen: false },
    scan: { found: [], seen: {}, scanning: false, error: null, adding: {}, query: '', hideWeak: false, hideUnnamed: false },
    diag: { deviceId: null, mode: 'ble', session: null, http: null, frames: [], paused: false, dump: null, busy: false, error: null, selSvc: '', selChr: '', hex: '', probeBusy: false, reactOpen: false, reactKind: 'turned_on', reactNote: '' },
    sheet: null,
    customSwatches: [],
    appVersion: '1.2.1',
    scenePack: null,
    appUpdate: null,
    updateBannerDismissed: false,
    simulator: false
  };

  var subs = [];
  var dirty = false;
  var holdDepth = 0;

  function subscribe(fn) { subs.push(fn); }
  function notify() {
    if (holdDepth > 0) { dirty = true; return; }
    if (dirty === 'queued') return;
    dirty = 'queued';
    requestAnimationFrame(function () { dirty = false; subs.forEach(function (fn) { fn(s); }); });
  }
  /* While a finger drags a control, re-rendering is deferred to keep the gesture smooth. */
  function hold() { holdDepth++; }
  function release() { holdDepth = Math.max(0, holdDepth - 1); if (!holdDepth && dirty) { dirty = false; notify(); } }

  function setDevices(list) {
    s.devices = {}; s.order = [];
    list.forEach(function (d) { s.devices[d.id] = d; s.order.push(d.id); });
  }

  function load(data) {
    s.adapter = data.ble ? data.ble.adapter : 'on';
    s.lan = data.lan ? data.lan.network : 'wifi';
    setDevices(data.devices || []);
    s.groups = {}; s.groupOrder = [];
    (data.groups || []).forEach(function (g) { s.groups[g.id] = g; s.groupOrder.push(g.id); initGroupState(g.id); });
    s.favorites = data.favorites || [];
    s.presets = data.presets || [];
    s.appVersion = (data.app && data.app.version) || s.appVersion || '1.2.1';
    /* Demo controls exist only when the built-in simulator answers, never with the native bridge. */
    s.simulator = B.kind() === 'sim';
    s.ready = true;
  }

  function initGroupState(gid) {
    var g = s.groups[gid];
    var first = g.members.map(function (id) { return s.devices[id]; }).filter(Boolean)[0];
    var st = first ? first.state : null;
    s.groupState[gid] = s.groupState[gid] || {
      power: members(gid).some(function (d) { return d.state.power; }),
      brightness: st ? st.brightness : 70,
      color: st ? st.color : { r: 255, g: 170, b: 90 },
      warmthPct: 70,
      mode: 'color', presetId: null, micOn: false, micPresetId: 'p_rhythm', sensitivityPct: 70, speedPct: 50
    };
  }

  function members(gid) {
    var g = s.groups[gid];
    return g ? g.members.map(function (id) { return s.devices[id]; }).filter(Boolean) : [];
  }

  function checkUpdateSilently() {
    if (s.simulator) return;
    B.call('app.checkUpdate', { force: false }).then(function (info) {
      if (info && info.latestVersion) {
        s.appUpdate = info;
        if (info.available) notify();
      }
    }).catch(function () {});
  }

  function bootstrap() {
    return B.call('app.getBootstrap', {}).then(function (data) {
      load(data);
      notify();
      setTimeout(checkUpdateSilently, 1500);
    });
  }

  B.on('ble.adapterState', function (p) {
    var prev = s.adapter;
    s.adapter = p.adapter;
    if (p.scanning === false) s.scan.scanning = false;
    if (p.adapter !== 'on') s.order.forEach(function (id) { var d = s.devices[id]; if (d.caps.transport !== 'wifi_lan') d.state.connection = 'disconnected'; });
    if (prev !== 'on' && p.adapter === 'on' && current().screen === 'scan' && G.screens && G.screens.scan) {
      G.screens.scan.start();
      return;
    }
    notify();
  });
  B.on('lan.networkState', function (p) {
    s.lan = p.network;
    s.apSsid = p.apSsid || null;
    s.order.forEach(function (id) {
      var d = s.devices[id];
      if (!isWifi(d)) return;
      if (isAp(d)) {
        /* The phone is on the controller's own access point only while apSsid matches. */
        var joined = !!p.apSsid && p.apSsid === d.state.transportMeta.apSsid;
        d.state.transportMeta.apJoined = joined;
        d.state.connection = joined ? 'ready' : 'disconnected';
      } else {
        d.state.connection = p.network === 'wifi' ? 'ready' : 'unreachable_lan';
      }
    });
    notify();
  });
  B.on('device.catalogLoaded', function (p) {
    var d = s.devices[p.deviceId];
    if (!d || !p.kind) return;
    d.catalog[p.kind] = p.items || [];
    notify();
  });
  B.on('device.stateChanged', function (p) {
    var d = s.devices[p.deviceId];
    if (!d) return;
    d.state = p.state;
    notify();
  });
  B.on('device.connectionChanged', function (p) {
    var d = s.devices[p.deviceId];
    if (!d) return;
    d.state.connection = p.connection;
    notify();
  });
  B.on('scan.discovered', function (p) {
    var list = s.scan.found, i, prev = null;
    for (i = 0; i < list.length; i++) if (list[i].address === p.address) { prev = list[i]; break; }
    if (prev) {
      var sameMeta = prev.name === p.name && prev.family === p.family && prev.compatible === p.compatible &&
        prev.model === p.model && prev.hint === p.hint && prev.companyId === p.companyId;
      list[i] = p;
      if (sameMeta && current().screen === 'scan' && G.screens && G.screens.scan && G.screens.scan.patchRssi) {
        G.screens.scan.patchRssi(p);
        return;
      }
    } else {
      if (!s.scan.seen) s.scan.seen = {};
      s.scan.seen[p.address] = Date.now();
      list.push(p);
      list.sort(function (a, b) { return b.rssi - a.rssi; });
    }
    if (current().screen === 'scan' && G.screens && G.screens.scan && G.screens.scan.patchLists && G.screens.scan.patchLists()) return;
    notify();
  });
  B.on('group.partialFailure', function (p) { s.partial[p.groupId] = p.failed; notify(); });
  B.on('diag.frame', function (f) {
    if (s.diag.paused) return;
    s.diag.frames.unshift(f);
    if (s.diag.frames.length > 200) s.diag.frames.length = 200;
    if (current().screen === 'diag') G.screens.diag.appendFrame(f);
  });

  /* ---------- navigation ---------- */
  var sheetCloseHooks = [];
  var screenLeaveHooks = [];
  function onSheetClose(fn) { sheetCloseHooks.push(fn); }
  function onScreenLeave(fn) { screenLeaveHooks.push(fn); }
  function fireSheetClose(sh) { if (sh) sheetCloseHooks.forEach(function (fn) { fn(sh); }); }
  function fireScreenLeave(prev) { if (prev) screenLeaveHooks.forEach(function (fn) { fn(prev); }); }
  function current() { return s.stack[s.stack.length - 1]; }
  function go(screen, params) {
    var prev = current(), prevSheet = s.sheet;
    var e = { screen: screen };
    for (var k in params) e[k] = params[k];
    s.stack.push(e); s.dir = 'fwd'; s.sheet = null;
    fireSheetClose(prevSheet);
    fireScreenLeave(prev);
    window.scrollTo(0, 0);
    notify();
  }
  function back() {
    if (s.sheet) {
      var sh = s.sheet;
      s.sheet = sh.parent || null;
      fireSheetClose(sh);
      notify();
      return true;
    }
    if (s.stack.length <= 1) return false;
    var prev = s.stack.pop(); s.dir = 'back';
    fireScreenLeave(prev);
    window.scrollTo(0, 0);
    notify();
    return true;
  }
  function home() {
    var prev = current(), prevSheet = s.sheet;
    s.stack = [{ screen: 'home' }]; s.dir = 'back'; s.sheet = null;
    fireSheetClose(prevSheet);
    if (prev && prev.screen !== 'home') fireScreenLeave(prev);
    window.scrollTo(0, 0);
    notify();
  }

  /* ---------- derived values ---------- */
  function sceneOf(d) {
    if (!d.catalog || !d.catalog.scenes) return null;
    var id = d.state.scene.sceneId, nid = d.state.scene.nativeId;
    return d.catalog.scenes.filter(function (x) {
      if (x.id === id || (nid && x.nativeId === nid)) return true;
      return (x.profiles || []).some(function (p) { return p.id === id || (nid && p.nativeId === nid); });
    })[0] || null;
  }
  function sceneProfileOf(d) {
    var sc = sceneOf(d);
    if (!sc || !sc.profiles || !sc.profiles.length) return null;
    var id = d.state.scene.sceneId, nid = d.state.scene.nativeId;
    return sc.profiles.filter(function (p) { return p.id === id || (nid && p.nativeId === nid); })[0] || sc.profiles[0];
  }
  function micEffectOf(d) {
    var id = d.state.hardwareMic.effectId;
    return (d.catalog.mic || []).filter(function (x) { return x.id === id; })[0] || null;
  }
  function hexToRgb(h) {
    var n = parseInt(h.slice(1), 16);
    return { r: (n >> 16) & 255, g: (n >> 8) & 255, b: n & 255 };
  }
  function presetById(id) { return s.presets.filter(function (p) { return p.id === id; })[0] || null; }
  function devicePresetOf(d) {
    var id = d.state.activePresetId;
    return ((d.catalog && d.catalog.presets) || []).filter(function (x) { return x.id === id; })[0] || null;
  }
  function paletteOf(d) {
    if (!d.caps.supportsPalettes || d.state.paletteId == null) return null;
    return (d.catalog.palettes || []).filter(function (x) { return x.id === d.state.paletteId; })[0] || null;
  }
  /* Colours that best show what a device is doing now (for orbs and previews). */
  function deviceColors(d) {
    var st = d.state;
    if (st.activeMode === 'preset') { var ps = devicePresetOf(d); if (ps) return ps.palette; }
    if (st.activeMode === 'scene' || st.activeMode === 'hardware_mic') {
      var pal = paletteOf(d);
      if (pal && pal.id !== 0) return pal.colors;
    }
    if (st.activeMode === 'scene') {
      var pr = sceneProfileOf(d);
      if (pr && pr.palette) return pr.palette;
      var sc = sceneOf(d);
      if (sc) return sc.palette;
    }
    return null;
  }

  function deviceLight(d) {
    var st = d.state;
    if (!st.power || st.connection !== 'ready') return null;
    if (st.activeMode === 'white_cct') return U.warmthRgb(st.cct.warmthPct);
    var cols = deviceColors(d);
    if (cols) return hexToRgb(cols[0]);
    if (st.activeMode === 'hardware_mic') return st.hardwareMic.primaryColor || st.color;
    return st.color;
  }

  function devicePaint(d) {
    var st = d.state;
    if (!st.power || st.connection !== 'ready') return null;
    var cols = deviceColors(d);
    if (cols && cols.length > 1) {
      var sc = U.safeColors(cols);
      return 'conic-gradient(' + sc.concat([sc[0]]).join(',') + ')';
    }
    if (st.activeMode === 'hardware_mic') {
      var a = st.hardwareMic.primaryColor, b = st.hardwareMic.secondaryColor || a;
      return 'linear-gradient(135deg,' + U.rgbCss(a) + ',' + U.rgbCss(b) + ')';
    }
    return U.rgbCss(deviceLight(d));
  }

  function groupLight(gid) {
    var gs = s.groupState[gid], ds = members(gid).filter(function (d) { return d.state.power && d.state.connection === 'ready'; });
    if (!gs || !gs.power || !ds.length) return null;
    if (gs.mode === 'preset' || gs.mode === 'mic') {
      var p = presetById(gs.mode === 'mic' ? gs.micPresetId : gs.presetId);
      if (p) return hexToRgb(p.palette[0]);
    }
    if (gs.mode === 'white') return U.warmthRgb(gs.warmthPct);
    return gs.color;
  }

  function groupPaint(gid) {
    var gs = s.groupState[gid];
    var c = groupLight(gid);
    if (!c) return null;
    if (gs.mode === 'preset' || gs.mode === 'mic') {
      var p = presetById(gs.mode === 'mic' ? gs.micPresetId : gs.presetId);
      if (p) {
        var sc = U.safeColors(p.palette);
        return 'conic-gradient(' + sc.concat([sc[0]]).join(',') + ')';
      }
    }
    return U.rgbCss(c);
  }

  function averageLight() {
    var acc = { r: 0, g: 0, b: 0 }, n = 0;
    s.order.forEach(function (id) {
      var c = deviceLight(s.devices[id]);
      if (c) { acc.r += c.r; acc.g += c.g; acc.b += c.b; n++; }
    });
    return n ? { r: Math.round(acc.r / n), g: Math.round(acc.g / n), b: Math.round(acc.b / n) } : null;
  }

  /* Capabilities of a group: a control is offered only when every member supports it,
     except the hardware microphone, offered when at least one member has it. */
  function groupCaps(gid) {
    var ds = members(gid);
    function all(k) { return ds.length > 0 && ds.every(function (d) { return d.caps[k]; }); }
    function any(k) { return ds.some(function (d) { return d.caps[k]; }); }
    return {
      supportsRgb: all('supportsRgb'), supportsWhite: all('supportsWhite'), supportsCct: all('supportsCct'),
      supportsSpeed: all('supportsSpeed'), supportsHardwareMic: any('supportsHardwareMic'),
      supportsMicBrightness: all('supportsMicBrightness'),
      withoutMic: ds.filter(function (d) { return !d.caps.supportsHardwareMic; }),
      micFixedBrightness: ds.filter(function (d) { return d.caps.supportsHardwareMic && !d.caps.supportsMicBrightness; })
    };
  }

  var BRANDS = { zengge: 'Zengge', banlanx: 'BanlanX', starlight: 'Star Lighting', wled: 'WLED' };
  function familyName(f) { return BRANDS[f] || t('family.unknown'); }

  function isWifi(d) { return d.caps.transport === 'wifi_lan'; }
  /* WLED that runs its own access point (AP mode) instead of joining the home network. */
  function isAp(d) { var m = d.state.transportMeta; return !!(m && m.wledMode === 'ap'); }
  function apNeedsJoin(d) { return isAp(d) && !d.state.transportMeta.apJoined; }
  function transportText(d) {
    var m = d.state.transportMeta || {};
    if (isAp(d)) return t('transport.ap', { ssid: m.apSsid || 'WLED-AP', ip: m.ip || m.host || '' });
    if (isWifi(d)) return t('transport.wifi', { ip: m.ip || m.host || '' });
    return d.state.connection === 'ready' && d.state.rssi ? t('transport.bleRssi', { n: d.state.rssi }) : t('transport.ble');
  }

  var CONN = { ready: 1, connecting: 1, scanning: 1, disconnected: 1, busy_other_app: 1, unreachable_lan: 1, error: 1 };
  function connText(c) { return CONN[c] ? t('conn.' + c) : c; }
  function connDot(c) {
    return { ready: 'ok', connecting: 'busy', scanning: 'busy', busy_other_app: 'warn', unreachable_lan: 'err', error: 'err' }[c] || '';
  }

  function modeText(d) {
    var st = d.state;
    if (apNeedsJoin(d)) return t('mode.apNotJoined');
    if (st.connection !== 'ready') return connText(st.connection);
    if (!st.power) return t('mode.off');
    if (st.activeMode === 'preset') { var ps = devicePresetOf(d); return t('mode.preset', { name: ps ? ps.name : '' }); }
    if (st.activeMode === 'scene') { var sc = sceneOf(d); return sc ? sc.name : t('mode.scene'); }
    if (st.activeMode === 'hardware_mic') { var m = micEffectOf(d); return m ? t('mode.micNamed', { name: m.name }) : t('mode.mic'); }
    if (st.activeMode === 'white_cct') return t('mode.white', { k: U.kelvin(st.cct.warmthPct) });
    return t('mode.color', { n: st.brightness });
  }

  var ERR_CODES = {};
  B.ERROR_CODES.forEach(function (c) { ERR_CODES[c] = true; });
  function errText(e) { return (e && ERR_CODES[e.code] && t('err.' + e.code)) || (e && e.message) || t('err.generic'); }

  G.store = {
    s: s, subscribe: subscribe, notify: notify, hold: hold, release: release,
    bootstrap: bootstrap, load: load, members: members, initGroupState: initGroupState,
    current: current, go: go, back: back, home: home, onSheetClose: onSheetClose, onScreenLeave: onScreenLeave,
    sceneOf: sceneOf, sceneProfileOf: sceneProfileOf, micEffectOf: micEffectOf, presetById: presetById, hexToRgb: hexToRgb,
    devicePresetOf: devicePresetOf, paletteOf: paletteOf, isWifi: isWifi, isAp: isAp, apNeedsJoin: apNeedsJoin, transportText: transportText,
    deviceLight: deviceLight, devicePaint: devicePaint, groupLight: groupLight, groupPaint: groupPaint,
    averageLight: averageLight, groupCaps: groupCaps,
    familyName: familyName, connText: connText, connDot: connDot, modeText: modeText, errText: errText
  };
})(window.G = window.G || {});
