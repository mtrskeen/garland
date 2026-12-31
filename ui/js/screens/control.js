/* Screen 2: control of one device or a mixed group. Shows only what the target can do. */
(function (G) {
  'use strict';
  var U = G.util, S = G.store, B = G.bridge, UI = G.ui, icon = U.icon, esc = U.esc;
  var t = G.i18n.t;

  var SWATCHES = ['#ffb56b', '#ff8a3d', '#ff4d4d', '#ff6fae', '#8f7cf6', '#4d8bff', '#3fd0d4', '#5fd068'];
  function categories() {
    return [{ id: 'all', label: t('common.all') }, { id: 'calm', label: t('ctl.catCalm') }, { id: 'rainbow', label: t('ctl.catRainbow') },
      { id: 'dynamic', label: t('ctl.catDynamic') }, { id: 'holiday', label: t('ctl.catHoliday') }];
  }
  var COOL = { r: 214, g: 228, b: 255 }, WARM = { r: 255, g: 172, b: 92 };

  function grad(cols) { var sc = U.safeColors(cols); return 'linear-gradient(90deg,' + sc.concat([sc[0]]).join(',') + ')'; }
  function ui() { return S.s.ui; }
  function cur() { return S.current(); }

  /* ---------- shared pieces ---------- */
  function bar(title, sub, right) {
    return '<header class="bar"><button class="ibtn" data-act="back" aria-label="' + t('common.back') + '">' + icon('back') + '</button>' +
      '<div class="bar-title"><h2>' + esc(title) + '</h2><div class="bar-sub">' + sub + '</div></div>' + right + '</header>';
  }

  function tabs(hasMic) {
    return '<div class="ctl-tabs">' + UI.seg([
      { id: 'color', label: t('ctl.tabColor') }, { id: 'scenes', label: t('ctl.tabScenes') }, { id: 'mic', label: t('ctl.tabMusic'), icon: hasMic ? null : null }
    ], ui().tab, 'tab') + '</div>';
  }

  function sceneCard(id, name, cols, on, act) {
    return '<button class="scene' + (on ? ' on' : '') + '" data-act="' + act + '" data-arg="' + esc(id) + '" aria-pressed="' + on + '">' +
      '<span class="scene-pv"><i style="background-image:' + grad(cols) + '"></i></span>' +
      '<span class="scene-name">' + esc(name) + '</span></button>';
  }

  function chipRow(items, active, act, extraCls) {
    return '<div class="chips' + (extraCls ? ' ' + extraCls : '') + '">' + items.map(function (c) {
      var on = Array.isArray(active) ? active.indexOf(c.id) >= 0 : c.id === active;
      return '<button class="chip' + (on ? ' on' : '') + '" data-act="' + act + '" data-arg="' + esc(c.id) + '" aria-pressed="' + on + '">' +
        (c.sw ? '<span class="sw" style="background:' + c.sw + '"></span>' : '') + esc(c.label) + '</button>';
    }).join('') + '</div>';
  }

  function wheel(arg, rgb) {
    var hsv = U.rgb2hsv(rgb);
    var r = 136, a = (hsv.h - 90) * Math.PI / 180;
    var x = Math.cos(a) * hsv.s * r, y = Math.sin(a) * hsv.s * r;
    return '<div class="wheel-wrap"><div class="wheel" data-wheel data-arg="' + esc(arg) + '" data-h="' + hsv.h.toFixed(1) + '" data-s="' + hsv.s.toFixed(3) + '" role="slider" aria-label="' + t('ctl.colorWheel') + '">' +
      '<div class="wheel-thumb" style="background:' + U.rgbCss(rgb) + ';transform:translate(' + x.toFixed(1) + 'px,' + y.toFixed(1) + 'px)"></div></div></div>';
  }

  function swatchRow(current) {
    var curHex = '#' + [current.r, current.g, current.b].map(function (v) { return (v < 16 ? '0' : '') + v.toString(16); }).join('');
    var list = SWATCHES.slice(0, 5).concat(S.s.customSwatches);
    return '<div class="swatches chips" style="justify-content:space-between">' + list.map(function (h) {
      var sh = U.safeColor(h);
      return '<button class="swatch' + (sh.toLowerCase() === curHex ? ' on' : '') + '" style="background:' + sh + '" data-act="swatch" data-arg="' + esc(sh) + '" aria-label="' + t('common.colorHex', { hex: esc(sh) }) + '"></button>';
    }).join('') + '<button class="swatch add" data-act="addSwatch" aria-label="' + t('ctl.saveSwatch') + '">' + icon('plus', 's') + '</button></div>';
  }

  function whitePanel(warmth, level, argPrefix) {
    return '<div class="white-panel">' +
      UI.slider({ kind: 'warmth', arg: argPrefix, value: warmth, label: t('ctl.warmth'), fmt: 'kelvin', track: 'linear-gradient(90deg,' + U.rgbCss(COOL) + ',#fff6ea,' + U.rgbCss(WARM) + ')' }) +
      UI.slider({ kind: 'white', arg: argPrefix, value: level, label: t('ctl.whiteLevel'), icon: 'sun', fill: U.warmthRgb(warmth) }) + '</div>';
  }

  /* ---------- device ---------- */
  function deviceNotice(d) {
    var c = d.state.connection;
    if (c === 'connecting' || c === 'ap_connecting') return '<div class="notice mt-4">' + icon('refresh') + '<div><b>' + t('ctl.connecting') + '</b><p>' + esc(S.transportText(d)) + '</p></div></div>';
    if (c === 'busy_other_app') {
      return '<div class="notice warn mt-4">' + icon('alert') + '<div><b>' + t('ctl.busyTitle') + '</b>' +
        '<p>' + t('ctl.busyText') + '</p>' +
        '<div class="actions"><button class="btn primary" data-act="connect">' + t('common.retry') + '</button></div></div></div>';
    }
    if (c === 'unreachable_lan') {
      var tm = d.state.transportMeta || {};
      return '<div class="notice err mt-4">' + icon('wifi') + '<div><b>' + t('ctl.lanTitle') + '</b>' +
        '<p>' + t('ctl.lanText', { address: esc(tm.ip || tm.host || '') }) + '</p>' +
        '<div class="actions"><button class="btn primary" data-act="connect">' + t('common.retry') + '</button></div></div></div>';
    }
    var ago = d.state.lastSeenMs ? Math.max(1, Math.round((Date.now() - d.state.lastSeenMs) / 3600000)) : 0;
    if (S.apNeedsJoin(d)) {
      return '<div class="notice mt-4">' + icon('wifi') + '<div><b>' + esc(t('ctl.apTitle', { ssid: d.state.transportMeta.apSsid })) + '</b>' +
        '<p>' + t('ctl.apText') + '</p>' +
        '<div class="actions"><button class="btn primary" data-act="joinAp">' + t('home.apJoin') + '</button></div></div></div>';
    }
    return '<div class="notice mt-4">' + icon(S.isWifi(d) ? 'wifi' : 'bt') + '<div><b>' + t('ctl.offlineTitle') + '</b>' +
      '<p>' + (ago ? t('ctl.offlineLastSeen', { hours: t('unit.hours', { n: ago }) }) + ' ' : '') + t('ctl.offlineHint') + '</p>' +
      '<div class="actions"><button class="btn primary" data-act="connect">' + t('ctl.connect') + '</button></div></div></div>';
  }

  function slotColor(d, slot) {
    if (!slot) return d.state.color;
    return (d.state.secondaryColors || [])[slot - 1] || { r: 0, g: 0, b: 0 };
  }

  function deviceColorPanel(d) {
    var caps = d.caps, st = d.state;
    var hasWhite = caps.supportsWhite || caps.supportsCct;
    var mode = hasWhite ? ui().colorMode : 'rgb';
    var out = '';
    if (hasWhite) out += '<div class="subseg">' + UI.seg([{ id: 'rgb', label: t('ctl.modeRgb') }, { id: 'white', label: t('ctl.modeWhite') }], mode, 'colorMode', 'small') + '</div>';
    if (mode === 'white') return out + whitePanel(st.cct.warmthPct, st.cct.whiteLevelPct, 'dev:' + d.id);
    var slot = 0;
    if (caps.supportsColorSlots > 1) {
      slot = Math.min(ui().slot || 0, caps.supportsColorSlots - 1);
      var names = [t('ctl.slotPrimary'), t('ctl.slotSecondary'), t('ctl.slotBackground')];
      out += '<div class="seg small" role="tablist" style="grid-template-columns:repeat(' + caps.supportsColorSlots + ',1fr);margin-bottom:8px">' +
        '<span class="seg-ind" style="width:calc((100% - 8px) / ' + caps.supportsColorSlots + ');transform:translateX(' + slot * 100 + '%)"></span>' +
        names.slice(0, caps.supportsColorSlots).map(function (n, i) {
          return '<button role="tab" aria-selected="' + (i === slot) + '" data-act="slot" data-arg="' + i + '"><span class="sw" style="width:12px;height:12px;border-radius:50%;display:inline-block;background:' + U.rgbCss(slotColor(d, i)) + ';box-shadow:0 0 0 1px var(--line-2)"></span>' + n + '</button>';
        }).join('') + '</div>';
    }
    var c = slotColor(d, slot);
    return out + wheel('dev:' + d.id + ':' + slot, c) + swatchRow(c);
  }

  function paramsCard(d, sc) {
    var caps = d.caps, st = d.state, s = st.scene, rows = '';
    if (sc && sc.profiles && sc.profiles.length > 1) {
      rows += '<div style="display:flex;align-items:center;justify-content:space-between;margin:2px 0 8px">' +
        '<span class="flabel" style="margin:0">' + t('ctl.colorProfile') + '</span>' +
        '<button class="text-btn" data-act="openPaletteEditor">' + t('pack.addPaletteShort') + '</button></div>' +
        chipRow(sc.profiles.map(function (p) {
          var cols = U.safeColors(p.palette);
          var sw = cols.length > 1 ? 'conic-gradient(' + cols.concat([cols[0]]).join(',') + ')' : cols[0];
          return { id: String(p.nativeId), label: p.name, sw: sw };
        }), String(s.nativeId), 'scene');
    }
    if (s.nativeId === 906) {
      rows += '<div class="flabel" style="margin:10px 0 4px">' + t('ctl.effectColor') + '</div>' + swatchRow(st.color);
    }
    if (caps.supportsSpeed) rows += UI.slider({ kind: 'speed', arg: d.id, value: s.speedPct, label: t('common.speed'), thin: true, fill: S.deviceLight(d) });
    if (caps.supportsIntensity) rows += UI.slider({ kind: 'intensity', arg: d.id, value: s.intensityPct, label: t('ctl.intensity'), thin: true, fill: S.deviceLight(d) });
    if (caps.supportsEffectLength) rows += UI.slider({ kind: 'length', arg: d.id, value: s.lengthPct, label: t('ctl.length'), thin: true, fill: S.deviceLight(d) });
    var btns = '';
    if (caps.supportsDirection) {
      btns += '<button class="pbtn' + (s.directionForward ? ' on' : '') + '" data-act="dir" data-arg="fwd" aria-label="' + t('ctl.dirForward') + '">' + icon('right', 's') + '</button>' +
        '<button class="pbtn' + (!s.directionForward ? ' on' : '') + '" data-act="dir" data-arg="rev" aria-label="' + t('ctl.dirReverse') + '">' + icon('left', 's') + '</button>';
    }
    if (caps.supportsEffectPause) btns += '<button class="pbtn' + (s.paused ? ' on' : '') + '" data-act="pause" aria-label="' + t('ctl.pause') + '">' + icon(s.paused ? 'play' : 'pause', 's') + '</button>';
    if (caps.supportsEffectLoop) btns += '<button class="pbtn' + (s.loop ? ' on' : '') + '" data-act="loop" aria-label="' + t('ctl.autoCycle') + '">' + icon('loop', 's') + '</button>';
    if (btns) rows += '<div class="params-row">' + btns + '</div>';
    if (!rows) return '';
    return '<div class="card params"><div class="params-h"><b>' + esc(sc ? sc.name : '') + '</b></div>' + rows + '</div>';
  }

  function deviceFavorites(kind, id) {
    return S.s.favorites.filter(function (f) { return f.target.kind === kind && f.target.id === id; });
  }

  function deviceScenesPanel(d) {
    var caps = d.caps, st = d.state, out = '';
    var view = caps.supportsDevicePresets ? (ui().wledView || 'effects') : 'effects';
    if (caps.supportsDevicePresets) out += '<div class="subseg">' + UI.seg([{ id: 'effects', label: t('ctl.effects') }, { id: 'presets', label: t('ctl.presets') }], view, 'wledView', 'small') + '</div>';
    if (view === 'presets') {
      var ps = d.catalog.presets || [];
      return out + '<p class="muted" style="font-size:13px;margin:0">' + t('ctl.presetsHint') + '</p>' +
        '<div class="scene-grid">' + ps.map(function (p) { return sceneCard(String(p.id), p.name, p.palette, st.activeMode === 'preset' && st.activePresetId === p.id, 'devPreset'); }).join('') + '</div>';
    }
    var favs = deviceFavorites('device', d.id);
    var cats = (favs.length ? [{ id: 'fav', label: '★ ' + t('ctl.catFavorites') }] : []).concat(categories());
    var cat = ui().sceneCat;
    if (cat === 'fav' && !favs.length) cat = 'all';
    out += chipRow(cats, cat, 'sceneCat');
    if (cat === 'fav') {
      out += '<div class="scene-grid">' + favs.map(function (f) { return sceneCard(f.id, f.name, f.preview.length > 1 ? f.preview : [f.preview[0], f.preview[0]], false, 'favApply'); }).join('') + '</div>';
    } else {
      var list = d.catalog.scenes.filter(function (x) { return cat === 'all' || x.category === cat; });
      var pal = S.paletteOf(d);
      var activeSc = st.activeMode === 'scene' ? S.sceneOf(d) : null;
      var activeProf = activeSc ? S.sceneProfileOf(d) : null;
      out += '<div class="scene-grid">' + list.map(function (x) {
        var on = activeSc === x;
        var cols = pal && pal.id !== 0 ? pal.colors : (on && activeProf && activeProf.palette ? activeProf.palette : x.palette);
        return sceneCard(String(x.nativeId), x.name, cols, on, 'scene');
      }).join('') + '</div>';
    }
    if (caps.supportsPalettes) {
      out += '<div class="section-h mt-5"><h3>' + t('ctl.palette') + '</h3></div>' + chipRow((d.catalog.palettes || []).map(function (p) {
        var sc = U.safeColors(p.colors);
        return { id: String(p.id), label: p.name, sw: 'conic-gradient(' + sc.concat([sc[0]]).join(',') + ')' };
      }), String(st.paletteId), 'palette');
    }
    if (caps.supportsSegments && st.segments) {
      var sel = st.segments.all ? ['all'] : st.segments.items.filter(function (x) { return x.selected; }).map(function (x) { return String(x.id); });
      out += '<div class="section-h mt-4"><h3>' + t('ctl.segments') + '</h3></div>' + chipRow([{ id: 'all', label: t('common.all') }].concat(st.segments.items.map(function (x) {
        return { id: String(x.id), label: x.name + ' · ' + (x.stop - x.start) };
      })), sel, 'segment');
    }
    var sc = S.sceneOf(d);
    if (st.activeMode === 'scene' && sc) out += paramsCard(d, sc);
    return out;
  }

  function micHead(d) {
    var m = d.state.hardwareMic || {};
    if (m.nativeEffectId >= 950) {
      return '<div class="card mic-head">' + icon('mic') + '<div><b>' + t('ctl.micPhoneTitle') + '</b>' +
        '<span>' + t('ctl.micPhoneText') + '</span></div></div>';
    }
    var wled = d.family === 'wled';
    return '<div class="card mic-head">' + icon('mic') + '<div><b>' + (wled ? t('ctl.micWled') : t('ctl.micBuiltIn')) + '</b>' +
      '<span>' + (wled ? t('ctl.micAutonomousWled') : t('ctl.micAutonomous')) + '</span></div></div>';
  }

  function deviceMicPanel(d) {
    var caps = d.caps, st = d.state, m = st.hardwareMic;
    if (!caps.supportsHardwareMic) {
      return '<div class="card mic-head">' + icon('mic') + '<div><b>' + t('ctl.noMicTitle', { model: esc(d.model) }) + '</b>' +
        '<span>' + t('ctl.noMicText') + '</span></div></div>';
    }
    var on = st.activeMode === 'hardware_mic' && m.enabled;
    var eff = S.micEffectOf(d);
    var out = micHead(d) +
      '<button class="mic-toggle' + (on ? ' on' : '') + '" data-act="micToggle" aria-pressed="' + on + '">' + icon('power') + (on ? t('ctl.micOn') : t('ctl.micTurnOn')) + '</button>' +
      '<div class="mic-grid">' + d.catalog.mic.map(function (e) {
        var sel = on && m.effectId === e.id;
        return '<button class="mfx' + (sel ? ' on' : '') + '" data-act="micFx" data-arg="' + e.nativeId + '" aria-pressed="' + sel + '"><span class="eq"><i></i><i></i><i></i><i></i></span>' +
          esc((d.family === 'wled' ? '♪ ' : '') + e.name) + '</button>';
      }).join('') + '</div>' +
      '<div class="mt-4">' + UI.slider({ kind: 'micSens', arg: d.id, value: m.sensitivityPct, label: t('ctl.sensitivity'), icon: 'mic', fill: S.deviceLight(d) || COOL }) + '</div>';
    if (caps.supportsMicColor && eff && eff.supportsColor) {
      if (caps.supportsPalettes) {
        out += '<div class="section-h mt-5"><h3>' + t('ctl.palette') + '</h3></div>' + chipRow((d.catalog.palettes || []).map(function (p) {
          var sc = U.safeColors(p.colors);
          return { id: String(p.id), label: p.name, sw: 'conic-gradient(' + sc.concat([sc[0]]).join(',') + ')' };
        }), String(st.paletteId), 'palette');
      } else {
        var curColor = m.primaryColor || { r: 255, g: 95, b: 87 };
        out += '<div class="section-h mt-5"><h3>' + t('ctl.effectColor') + '</h3></div>' +
          wheel('mic:' + d.id, curColor) +
          '<div class="swatches chips" style="justify-content:space-between">' +
          SWATCHES.slice(0, 7).map(function (h) {
            var c = S.hexToRgb(h), sel = curColor && c.r === curColor.r && c.g === curColor.g && c.b === curColor.b;
            return '<button class="swatch' + (sel ? ' on' : '') + '" style="background:' + h + '" data-act="micColor" data-arg="' + h + '" aria-label="' + t('common.colorHex', { hex: h }) + '"></button>';
          }).join('') + '</div>';
      }
    }
    return out;
  }

  function renderDevice(s, d) {
    var st = d.state, caps = d.caps, ready = st.connection === 'ready';
    var dot = S.connDot(st.connection);
    var sub = (dot ? '<span class="dot ' + dot + '"></span>' : '') + esc((ready ? '' : S.connText(st.connection) + ' · ') + S.transportText(d));
    var right = '<button class="ibtn" data-act="star" aria-label="' + t('common.addFavorite') + '"' + (ready ? '' : ' disabled') + '>' + icon('star') + '</button>' +
      '<button class="ibtn" data-act="settings" aria-label="' + t('ctl.deviceSettings') + '">' + icon('tune') + '</button>' +
      '<span class="ctl-power">' + UI.toggle(st.power && ready, 'power', null, t('common.power'), !ready) + '</span>';
    var html = bar(d.name, sub, right);
    if (!ready) return html + deviceNotice(d);
    var light = S.deviceLight(d) || COOL;
    var micLocked = st.activeMode === 'hardware_mic' && !caps.supportsMicBrightness;
    html += '<div class="ctl-hero">' + (micLocked
      ? '<div class="slider-note">' + icon('lock', 's') + t('ctl.micBrightnessLocked') + '</div>'
      : UI.slider({ kind: 'bright', arg: 'dev:' + d.id, value: st.brightness, label: t('common.brightness'), icon: 'sun', fill: light, disabled: !st.power })) + '</div>';
    html += tabs(caps.supportsHardwareMic);
    var tab = ui().tab;
    html += '<div class="panel" data-panel="' + tab + '">' + (tab === 'color' ? deviceColorPanel(d) : tab === 'scenes' ? deviceScenesPanel(d) : deviceMicPanel(d)) + '</div>';
    return html;
  }

  /* ---------- group ---------- */
  function renderGroup(s, gid) {
    var g = s.groups[gid], gs = s.groupState[gid], ms = S.members(gid), caps = S.groupCaps(gid);
    var online = ms.filter(function (d) { return d.state.connection === 'ready'; });
    var sub = '<span class="dot ' + (online.length === ms.length ? 'ok' : online.length ? 'warn' : '') + '"></span>' +
      t('ctl.groupOnline', { online: online.length, total: ms.length });
    var right = '<button class="ibtn" data-act="star" aria-label="' + t('common.addFavorite') + '">' + icon('star') + '</button>' +
      '<button class="ibtn" data-act="settings" aria-label="' + t('ctl.groupSettings') + '">' + icon('tune') + '</button>' +
      '<span class="ctl-power">' + UI.toggle(gs.power, 'power', null, t('ctl.groupPower'), !online.length) + '</span>';
    var html = bar(g.name, sub, right);
    html += '<div class="members">' + ms.map(function (d) {
      var failed = (s.partial[gid] || []).filter(function (f) { return f.deviceId === d.id; })[0];
      var dot = failed ? 'warn' : S.connDot(d.state.connection);
      return '<button class="member' + (failed ? ' warn' : '') + '" data-act="openMember" data-arg="' + esc(d.id) + '"><span class="dot ' + dot + '"></span>' + esc(d.name) +
        '<span class="muted">' + icon(S.isWifi(d) ? 'wifi' : 'bt', 's') + '</span></button>';
    }).join('') + '</div>';
    var failed = s.partial[gid];
    if (failed && failed.length) {
      html += '<div class="notice warn mt-3">' + icon('alert') + '<div><b>' + t('ctl.partialTitle') + '</b><p>' + failed.map(function (f) {
        var d = s.devices[f.deviceId];
        return esc((d ? d.name : f.deviceId) + ': ' + S.errText(f).toLowerCase());
      }).join('<br>') + '</p><div class="actions"><button class="btn primary" data-act="retryFailed">' + t('common.retry') + '</button><button class="btn ghost" data-act="dismissFailed">' + t('common.hide') + '</button></div></div></div>';
    }
    var light = S.groupLight(gid) || COOL;
    html += '<div class="ctl-hero mt-3">' + UI.slider({ kind: 'gbright', arg: gid, value: gs.brightness, label: t('common.brightness'), icon: 'sun', fill: light, disabled: !gs.power }) + '</div>';
    html += tabs(caps.supportsHardwareMic);
    var tab = ui().tab, body = '';
    if (tab === 'color') {
      var hasWhite = caps.supportsWhite || caps.supportsCct;
      var mode = hasWhite ? ui().colorMode : 'rgb';
      if (hasWhite) body += '<div class="subseg">' + UI.seg([{ id: 'rgb', label: t('ctl.modeRgb') }, { id: 'white', label: t('ctl.modeWhite') }], mode, 'colorMode', 'small') + '</div>';
      body += mode === 'white' ? whitePanel(gs.warmthPct, gs.brightness, 'grp:' + gid) : wheel('grp:' + gid, gs.color) + swatchRow(gs.color);
      if (!hasWhite) body += '<p class="muted center" style="font-size:13px;margin-top:16px">' + t('ctl.groupWhiteHidden') + '</p>';
    } else if (tab === 'scenes') {
      body += '<p class="muted" style="font-size:13px;margin:0">' + t('ctl.groupScenesHint') + '</p>';
      body += '<div class="scene-grid">' + s.presets.filter(function (p) { return !p.mic; }).map(function (p) {
        return sceneCard(p.id, p.name, p.palette, gs.mode === 'preset' && gs.presetId === p.id, 'groupPreset');
      }).join('') + '</div>';
      if (gs.mode === 'preset' && caps.supportsSpeed) {
        body += '<div class="card params"><div class="params-h"><b>' + esc((S.presetById(gs.presetId) || {}).name || '') + '</b></div>' +
          UI.slider({ kind: 'gspeed', arg: gid, value: gs.speedPct, label: t('common.speed'), thin: true, fill: light }) + '</div>';
      }
    } else {
      var on = gs.mode === 'mic' && gs.micOn;
      body += '<div class="card mic-head">' + icon('mic') + '<div><b>' + t('ctl.groupMicTitle') + '</b><span>' + t('ctl.groupMicText') + '</span></div></div>' +
        '<button class="mic-toggle' + (on ? ' on' : '') + '" data-act="gMicToggle" aria-pressed="' + on + '">' + icon('power') + (on ? t('ctl.micOn') : t('ctl.micTurnOn')) + '</button>' +
        '<div class="scene-grid">' + s.presets.filter(function (p) { return p.mic; }).map(function (p) {
          return sceneCard(p.id, p.name, p.palette, on && gs.micPresetId === p.id, 'gMicPreset');
        }).join('') + '</div>' +
        '<div class="mt-4">' + UI.slider({ kind: 'gsens', arg: gid, value: gs.sensitivityPct, label: t('ctl.sensitivity'), icon: 'mic', fill: light }) + '</div>';
      var notes = [];
      if (caps.withoutMic.length) notes.push(t('ctl.groupWithoutMic', { names: caps.withoutMic.map(function (d) { return d.name; }).join(', ') }));
      if (caps.micFixedBrightness.length) notes.push(t('ctl.groupMicFixedBrightness', { names: caps.micFixedBrightness.map(function (d) { return d.name; }).join(', ') }));
      if (notes.length) body += '<p class="muted" style="font-size:13px;margin-top:12px">' + esc(notes.join(' ')) + '</p>';
    }
    html += '<div class="panel" data-panel="' + tab + '">' + body + '</div>';
    return html;
  }

  function render(s) {
    var c = cur();
    var inner;
    if (c.kind === 'group') inner = s.groups[c.id] ? renderGroup(s, c.id) : '';
    else inner = s.devices[c.id] ? renderDevice(s, s.devices[c.id]) : '';
    return '<section class="screen' + (s.dir === 'back' ? ' back' : '') + '">' + inner + '</section>';
  }

  /* ---------- actions ---------- */
  function device() { var c = cur(); return c.kind === 'device' ? S.s.devices[c.id] : null; }
  function groupId() { var c = cur(); return c.kind === 'group' ? c.id : null; }
  function fail(e) { UI.toast(S.errText(e)); }

  function groupApply(params) {
    var gid = groupId();
    delete S.s.partial[gid];
    params.groupId = gid;
    return B.call('group.apply', params).then(function (r) { if (r && r.failed && r.failed.length) S.s.partial[gid] = r.failed; S.notify(); }).catch(fail);
  }

  var actions = {
    back: function () { S.back(); },
    tab: function (id) { ui().tab = id; S.notify(); },
    colorMode: function (m) {
      ui().colorMode = m;
      var d = device();
      if (d && d.state.connection === 'ready') {
        if (m === 'white') {
          var w = d.state.cct.warmthPct != null ? d.state.cct.warmthPct : 70;
          var lvl = d.state.cct.whiteLevelPct || d.state.brightness || 80;
          d.state.cct.warmthPct = w;
          d.state.cct.whiteLevelPct = lvl;
          d.state.activeMode = 'white_cct';
          d.state.power = true;
          B.set('device.setCct', { deviceId: d.id, warmthPct: w, brightnessPct: lvl, commit: true });
        } else if (d.state.activeMode === 'white_cct') {
          var c = d.state.color || { r: 255, g: 170, b: 90 };
          d.state.activeMode = 'color';
          B.set('device.setColor', { deviceId: d.id, r: c.r, g: c.g, b: c.b, commit: true }, 'color|' + d.id + '|0');
        }
      } else if (!d) {
        var gid = groupId(), gs = S.s.groupState[gid];
        if (gs && m === 'white') {
          gs.mode = 'white';
          B.set('group.apply', { groupId: gid, action: 'cct', warmthPct: gs.warmthPct, brightnessPct: gs.brightness, commit: true });
        } else if (gs && gs.mode === 'white') {
          gs.mode = 'color';
          B.set('group.apply', { groupId: gid, action: 'color', r: gs.color.r, g: gs.color.g, b: gs.color.b, commit: true });
        }
      }
      S.notify();
    },
    slot: function (i) { ui().slot = +i; S.notify(); },
    wledView: function (v) { ui().wledView = v; S.notify(); },
    sceneCat: function (c) { ui().sceneCat = c; S.notify(); },
    connect: function () {
      var d = device();
      B.call('device.connect', { deviceId: d.id }).catch(fail);
    },
    joinAp: function () { G.screens.home.joinAp(device()); },
    power: function () {
      var d = device();
      if (d) {
        d.state.power = !d.state.power; S.notify();
        B.call('device.setPower', { deviceId: d.id, on: d.state.power }).catch(fail);
      } else {
        var gid = groupId(), gs = S.s.groupState[gid];
        gs.power = !gs.power;
        S.members(gid).forEach(function (x) { if (x.state.connection === 'ready') x.state.power = gs.power; });
        S.notify();
        groupApply({ action: 'power', on: gs.power });
      }
    },
    star: function () {
      var c = cur(), d = device(), name;
      if (d) name = d.name + ' · ' + S.modeText(d);
      else name = S.s.groups[c.id].name + ' · ' + (((S.presetById(S.s.groupState[c.id].presetId) || {}).name) || t('ctl.favLightFallback'));
      B.call('favorite.save', { name: name, target: { kind: c.kind, id: c.id } }).then(function (f) {
        S.s.favorites.push(f); UI.toast(t('ctl.toastFavSaved')); S.notify();
      }).catch(fail);
    },
    settings: function () { var c = cur(); S.s.sheet = { kind: c.kind, id: c.id }; S.notify(); },
    swatch: function (hex) { applyColor(S.hexToRgb(hex), true); S.notify(); },
    addSwatch: function () {
      var d = device(), c = d ? slotColor(d, d.caps.supportsColorSlots > 1 ? ui().slot || 0 : 0) : S.s.groupState[groupId()].color;
      var hex = '#' + [c.r, c.g, c.b].map(function (v) { return (v < 16 ? '0' : '') + v.toString(16); }).join('');
      if (S.s.customSwatches.indexOf(hex) < 0 && SWATCHES.indexOf(hex) < 0) { S.s.customSwatches.push(hex); if (S.s.customSwatches.length > 4) S.s.customSwatches.shift(); }
      UI.toast(t('ctl.toastSwatchSaved')); S.notify();
    },
    scene: function (nid) {
      var d = device(); nid = +nid;
      d.state.activeMode = 'scene'; d.state.activePresetId = null;
      d.state.scene.nativeId = nid; d.state.scene.sceneId = 'n' + nid;
      S.notify();
      B.call('device.setScene', { deviceId: d.id, nativeId: nid }).catch(fail);
    },
    devPreset: function (pid) {
      var d = device(); pid = +pid;
      d.state.activeMode = 'preset'; d.state.activePresetId = pid; S.notify();
      B.call('device.setPreset', { deviceId: d.id, presetId: pid }).catch(fail);
    },
    favApply: function (fid) {
      B.call('favorite.apply', { favoriteId: fid }).then(function () { UI.toast(t('ctl.toastApplied')); }).catch(fail);
    },
    palette: function (pid) {
      var d = device(); pid = +pid;
      d.state.paletteId = pid; S.notify();
      B.call('device.setPalette', { deviceId: d.id, paletteId: pid }).catch(fail);
    },
    segment: function (sid) {
      var d = device(), sg = d.state.segments;
      if (sid === 'all') { sg.all = true; sg.items.forEach(function (x) { x.selected = true; }); }
      else {
        if (sg.all) { sg.all = false; sg.items.forEach(function (x) { x.selected = false; }); }
        var it = sg.items.filter(function (x) { return String(x.id) === sid; })[0];
        it.selected = !it.selected;
        if (sg.items.every(function (x) { return x.selected; }) || !sg.items.some(function (x) { return x.selected; })) { sg.all = true; sg.items.forEach(function (x) { x.selected = true; }); }
      }
      S.notify();
      B.call('device.setSegments', { deviceId: d.id, all: sg.all, ids: sg.items.filter(function (x) { return x.selected; }).map(function (x) { return x.id; }) }).catch(fail);
    },
    dir: function (v) {
      var d = device(); d.state.scene.directionForward = v === 'fwd'; S.notify();
      B.call('device.setScene', { deviceId: d.id, directionForward: v === 'fwd' }).catch(fail);
    },
    pause: function () {
      var d = device(); d.state.scene.paused = !d.state.scene.paused; S.notify();
      B.call('device.setScene', { deviceId: d.id, paused: d.state.scene.paused }).catch(fail);
    },
    loop: function () {
      var d = device(); d.state.scene.loop = !d.state.scene.loop; S.notify();
      B.call('device.setScene', { deviceId: d.id, loop: d.state.scene.loop }).catch(fail);
    },
    micToggle: function () {
      var d = device(), m = d.state.hardwareMic;
      var on = !(d.state.activeMode === 'hardware_mic' && m.enabled);
      m.enabled = on;
      if (on) { d.state.activeMode = 'hardware_mic'; if (!m.effectId && d.catalog.mic[0]) { m.effectId = d.catalog.mic[0].id; m.nativeEffectId = d.catalog.mic[0].nativeId; } }
      else d.state.activeMode = 'scene';
      S.notify();
      B.call('device.setHardwareMic', { deviceId: d.id, enabled: on, nativeEffectId: m.nativeEffectId || undefined, sensitivityPct: m.sensitivityPct }).catch(fail);
    },
    micFx: function (nid) {
      var d = device(), m = d.state.hardwareMic; nid = +nid;
      var e = d.catalog.mic.filter(function (x) { return x.nativeId === nid; })[0];
      m.enabled = true; m.effectId = e.id; m.nativeEffectId = nid; d.state.activeMode = 'hardware_mic';
      S.notify();
      B.call('device.setHardwareMic', { deviceId: d.id, enabled: true, nativeEffectId: nid }).catch(fail);
    },
    micColor: function (hex) {
      var d = device(), c = S.hexToRgb(hex);
      d.state.hardwareMic.primaryColor = c; S.notify();
      B.call('device.setHardwareMic', { deviceId: d.id, primaryColor: c }).catch(fail);
    },
    openMember: function (id) { G.screens.home.prepareUi(S.s.devices[id]); S.go('control', { kind: 'device', id: id }); },
    groupPreset: function (pid) {
      var gs = S.s.groupState[groupId()];
      gs.mode = 'preset'; gs.presetId = pid; gs.power = true; gs.micOn = false; S.notify();
      groupApply({ action: 'preset', presetId: pid });
    },
    gMicToggle: function () {
      var gs = S.s.groupState[groupId()];
      var on = !(gs.mode === 'mic' && gs.micOn);
      gs.micOn = on; gs.mode = on ? 'mic' : 'preset'; if (on) gs.power = true; S.notify();
      groupApply({ action: 'hardwareMic', enabled: on, presetId: on ? gs.micPresetId : undefined });
    },
    gMicPreset: function (pid) {
      var gs = S.s.groupState[groupId()];
      gs.micOn = true; gs.mode = 'mic'; gs.micPresetId = pid; gs.power = true; S.notify();
      groupApply({ action: 'hardwareMic', enabled: true, presetId: pid });
    },
    retryFailed: function () {
      var gid = groupId(), failed = S.s.partial[gid] || [];
      delete S.s.partial[gid]; S.notify();
      failed.forEach(function (f) { B.call('device.connect', { deviceId: f.deviceId }).catch(fail); });
    },
    dismissFailed: function () { delete S.s.partial[groupId()]; S.notify(); },
    openPaletteEditor: function () { G.screens.sheet.openAppSheet('palette'); }
  };

  /* ---------- live controls (no re-render while dragging) ---------- */
  function liveGlow(rgb) {
    G.app.setGlow(rgb);
    U.$$('.slider[data-slider="bright"], .slider[data-slider="gbright"]').forEach(function (el) { el.style.setProperty('--fill-rgb', U.rgbStr(rgb)); });
  }

  function applyColor(rgb, commit) {
    var d = device();
    if (d) {
      var slot = d.caps.supportsColorSlots > 1 ? Math.min(ui().slot || 0, d.caps.supportsColorSlots - 1) : 0;
      if (slot) { d.state.secondaryColors[slot - 1] = rgb; }
      else {
        d.state.color = rgb;
        var keepScene = (d.family === 'wled' && d.state.activeMode === 'scene') || (d.state.activeMode === 'scene' && d.state.scene.nativeId === 906);
        if (!keepScene) { d.state.activeMode = 'color'; d.state.activePresetId = null; }
      }
      d.state.power = true;
      B.set('device.setColor', { deviceId: d.id, r: rgb.r, g: rgb.g, b: rgb.b, slot: slot || undefined, commit: commit }, 'color|' + d.id + '|' + slot);
      if (!slot) liveGlow(rgb);
    } else {
      var gid = groupId(), gs = S.s.groupState[gid];
      gs.color = rgb; gs.mode = 'color'; gs.power = true;
      S.members(gid).forEach(function (x) { if (x.state.connection === 'ready') { x.state.color = rgb; x.state.activeMode = 'color'; } });
      B.set('group.apply', { groupId: gid, action: 'color', r: rgb.r, g: rgb.g, b: rgb.b, commit: commit });
      liveGlow(rgb);
    }
  }

  UI.onWheel(function (arg, rgb, commit) {
    if (String(arg || '').indexOf('mic:') === 0) {
      var d = device();
      if (d) {
        d.state.hardwareMic.primaryColor = rgb;
        B.set('device.setHardwareMic', { deviceId: d.id, primaryColor: rgb, commit: commit }, 'miccol|' + d.id);
        liveGlow(rgb);
        if (commit) S.notify();
      }
      return;
    }
    applyColor(rgb, commit);
    if (commit) S.notify();
  });

  UI.onSlider('bright', function (arg, v, commit) {
    var d = device();
    d.state.brightness = v;
    B.set('device.setBrightness', { deviceId: d.id, pct: v, commit: commit });
    if (commit) S.notify();
  });

  UI.onSlider('warmth', function (arg, v, commit) {
    var d = device();
    var rgb = U.warmthRgb(v);
    if (d) {
      d.state.cct.warmthPct = v; d.state.activeMode = 'white_cct';
      B.set('device.setCct', { deviceId: d.id, warmthPct: v, brightnessPct: d.state.cct.whiteLevelPct, commit: commit });
    } else {
      var gid = groupId(), gs = S.s.groupState[gid];
      gs.warmthPct = v; gs.mode = 'white';
      B.set('group.apply', { groupId: gid, action: 'cct', warmthPct: v, brightnessPct: gs.brightness, commit: commit });
    }
    liveGlow(rgb);
    var w = U.$('.slider[data-slider="white"]');
    if (w) w.style.setProperty('--fill-rgb', U.rgbStr(rgb));
    if (commit) S.notify();
  });

  UI.onSlider('white', function (arg, v, commit) {
    var d = device();
    if (d) {
      d.state.cct.whiteLevelPct = v; d.state.activeMode = 'white_cct';
      B.set('device.setCct', { deviceId: d.id, warmthPct: d.state.cct.warmthPct, brightnessPct: v, commit: commit });
    } else {
      var gid = groupId(), gs = S.s.groupState[gid];
      gs.brightness = v; gs.mode = 'white';
      B.set('group.apply', { groupId: gid, action: 'cct', warmthPct: gs.warmthPct, brightnessPct: v, commit: commit });
    }
    if (commit) S.notify();
  });

  function sceneSlider(field) {
    return function (id, v, commit) {
      var d = S.s.devices[id];
      d.state.scene[field] = v;
      var p = { deviceId: id, commit: commit }; p[field] = v;
      B.set('device.setScene', p, 'scene|' + id + '|' + field);
      if (commit) S.notify();
    };
  }
  UI.onSlider('speed', sceneSlider('speedPct'));
  UI.onSlider('intensity', sceneSlider('intensityPct'));
  UI.onSlider('length', sceneSlider('lengthPct'));

  UI.onSlider('micSens', function (id, v, commit) {
    var d = S.s.devices[id];
    d.state.hardwareMic.sensitivityPct = v;
    B.set('device.setHardwareMic', { deviceId: id, sensitivityPct: v, commit: commit }, 'mic|' + id);
    if (commit) S.notify();
  });

  UI.onSlider('gspeed', function (gid, v, commit) {
    var gs = S.s.groupState[gid];
    gs.speedPct = v;
    B.set('group.apply', { groupId: gid, action: 'preset', presetId: gs.presetId, speedPct: v, commit: commit });
    if (commit) S.notify();
  });

  UI.onSlider('gsens', function (gid, v, commit) {
    var gs = S.s.groupState[gid];
    gs.sensitivityPct = v;
    B.set('group.apply', { groupId: gid, action: 'hardwareMic', sensitivityPct: v, commit: commit });
    if (commit) S.notify();
  });

  G.screens.control = { render: render, actions: actions };
})(window.G = window.G || {});
