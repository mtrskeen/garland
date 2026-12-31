/* Screen 4: bottom sheets — garland settings, group settings, new group, demo scenarios. */
(function (G) {
  'use strict';
  var U = G.util, S = G.store, B = G.bridge, UI = G.ui, icon = U.icon, esc = U.esc, t = G.i18n.t;

  var COLOR_ORDERS = ['RGB', 'RBG', 'GRB', 'GBR', 'BRG', 'BGR'];
  var LED_RANGE = [1, 2000];
  var POWER_STEPS = [850, 1500, 2500];
  var POWER_RANGE = [250, 10000];

  function head(title, sub) {
    return '<div class="grabber"></div><div class="sheet-h"><h2>' + esc(title) + '</h2>' +
      '<button class="ibtn filled" data-act="closeSheet" aria-label="' + t('common.close') + '">' + icon('close', 's') + '</button></div>' +
      (sub ? '<div class="sheet-sub">' + esc(sub) + '</div>' : '');
  }

  function optionChips(list, current, act, label) {
    return '<div class="chips wrap">' + list.map(function (v) {
      return '<button class="chip' + (String(v) === String(current) ? ' on' : '') + '" data-act="' + act + '" data-arg="' + esc(v) + '" aria-pressed="' + (String(v) === String(current)) + '">' + esc(label ? label(v) : v) + '</button>';
    }).join('') + '</div>';
  }

  function row(k, v) { return '<div class="row"><div class="row-l"><span>' + esc(k) + '</span></div><b class="row-v">' + v + '</b></div>'; }

  function toggleRow(title, hint, on, act) {
    return '<div class="row"><div class="row-l"><b>' + esc(title) + '</b>' + (hint ? '<span>' + esc(hint) + '</span>' : '') + '</div>' + UI.toggle(on, act, null, title) + '</div>';
  }

  function draftVal(id, fallback) {
    var dv = S.s.sheet && S.s.sheet.draftVals;
    return dv && dv[id] !== undefined ? dv[id] : fallback;
  }
  function clearDraft(id) {
    if (S.s.sheet && S.s.sheet.draftVals) delete S.s.sheet.draftVals[id];
  }

  /* Number with − / + buttons; the value itself is editable for large jumps (e.g. 300 → 1200 LEDs). */
  function numberRow(title, hint, id, value, step, act, unit, disabled) {
    return '<div class="row"><div class="row-l"><b>' + esc(title) + '</b>' + (hint ? '<span>' + esc(hint) + '</span>' : '') + '</div>' +
      '<div class="stepper' + (disabled ? ' disabled' : '') + '"><button class="ibtn" data-act="' + act + '" data-arg="' + (-step) + '" aria-label="' + t('common.less') + '"' + (disabled ? ' disabled' : '') + '>' + icon('minus', 's') + '</button>' +
      '<input id="' + id + '" class="num" type="number" inputmode="numeric" data-input="sheetDraft" data-change="' + act + '" value="' + esc(draftVal(id, value)) + '" aria-label="' + esc(title) + '"' + (disabled ? ' disabled' : '') + '>' +
      (unit ? '<span class="unit">' + esc(unit) + '</span>' : '') +
      '<button class="ibtn" data-act="' + act + '" data-arg="' + step + '" aria-label="' + t('common.more') + '"' + (disabled ? ' disabled' : '') + '>' + icon('plus', 's') + '</button></div></div>';
  }

  function ledRange(d) { return (d.configOptions && d.configOptions.ledRange) || LED_RANGE; }

  /* Strip block for every family: colour profile (found by the colour wizard, or picked by hand)
     and the length in LEDs. The app remembers both per garland; the core writes them to the
     controller or reorders channels in software when the controller cannot store them. */
  function stripBlock(d) {
    var cfg = d.config || {}, opt = d.configOptions || {}, r = ledRange(d), ready = d.state.connection === 'ready';
    var order = normalizeColorOrder(cfg.colorOrder || 'RGB', channelCount(d) === 4), manual = S.s.ui.manualProfile;
    var html = '<div class="sheet-section"><h3>' + t('set.strip') + '</h3>';
    html += '<div class="profile-card"><div class="profile-now"><span class="muted">' + t('set.profile') + '</span><b class="mono">' + esc(order) + '</b>' +
      '<span class="profile-dots">' + order.split('').map(function (c) {
        var lc = String(c).toLowerCase();
        return /^[rgbw]$/.test(lc) ? '<i class="pd pd-' + lc + '"></i>' : '';
      }).join('') + '</span></div>' +
      '<button class="btn primary block" data-act="profileWizard"' + (ready ? '' : ' disabled') + '>' + icon('bulb', 's') + t('set.profileWizard') + '</button>' +
      '<p class="hint">' + (ready ? t('set.profileHint') : t('set.profileOffline')) + '</p>' +
      '<button class="text-btn" data-act="manualProfile" aria-expanded="' + !!manual + '">' + t('set.profileManual') + icon('down', 's') + '</button>' +
      (manual ? optionChips(profileOrders(d), order, 'colorOrder') : '') + '</div>';
    html += '<div class="list">' + numberRow(t('set.ledCount'), t('set.ledRange', { min: r[0], max: r[1] }), 'ledCount', cfg.ledCount || r[0], 10, 'ledCount') + '</div>';
    if (opt.lightTypes) html += '<div class="field"><span class="flabel">' + t('set.lightType') + '</span>' + optionChips(opt.lightTypes, cfg.lightType, 'lightType') + '</div>';
    return html + '</div>';
  }

  /* ---------- colour profile wizard ----------
     The core lights one raw output channel at a time; the user names the colour he sees. Every
     answer removes that colour from the choices, so N channels need N-1 taps; the last channel
     is deduced and then checked with one more look. */
  var COLORS = { R: '#ff3b30', G: '#34c759', B: '#2f7bff', W: '#f4f1ea' };
  var LOGICAL = { R: { r: 255, g: 0, b: 0 }, G: { r: 0, g: 255, b: 0 }, B: { r: 0, g: 0, b: 255 }, W: { r: 0, g: 0, b: 0, w: 255 } };

  function isRgbwLightType(lt) {
    return typeof lt === 'string' && /RGBW/i.test(lt);
  }
  function channelCount(d) {
    var cfg = d.config || {};
    if (cfg.lightType) return isRgbwLightType(cfg.lightType) ? 4 : 3;
    return /W/i.test(cfg.colorOrder || '') ? 4 : 3;
  }
  function normalizeColorOrder(order, want4) {
    var clean = String(order || 'RGB').toUpperCase().replace(/[^RGBW]/g, '');
    if (want4) {
      if (clean.indexOf('W') < 0) clean = (clean.length === 3 ? clean : 'RGB') + 'W';
      return clean.length === 4 ? clean : 'RGBW';
    }
    clean = clean.replace(/W/g, '');
    return clean.length === 3 ? clean : 'RGB';
  }
  function permutations(list) {
    if (list.length < 2) return [list.join('')];
    var out = [];
    list.forEach(function (c, i) {
      permutations(list.slice(0, i).concat(list.slice(i + 1))).forEach(function (rest) { out.push(c + rest); });
    });
    return out;
  }
  function profileOrders(d) {
    if (channelCount(d) === 4) return permutations(['R', 'G', 'B', 'W']);
    return (d.configOptions && d.configOptions.colorOrders) || COLOR_ORDERS;
  }

  function probe(params) {
    var w = S.s.sheet;
    return B.call('device.probeRawChannel', Object.assign({ deviceId: w.id }, params)).then(function (r) {
      if (S.s.sheet === w) { w.demoLit = r && r.demoLit || null; S.notify(); }
    }).catch(fail);
  }
  function wizardStart(id) {
    var d = S.s.devices[id];
    S.s.sheet = { kind: 'profile', id: id, parent: { kind: 'device', id: id }, channels: channelCount(d), answers: [], result: null, demoLit: null };
    S.notify();
    probe({ channel: 0 });
  }
  function wizardAnswer(c) {
    var w = S.s.sheet, all = w.channels === 4 ? ['R', 'G', 'B', 'W'] : ['R', 'G', 'B'];
    w.answers.push(c);
    var left = all.filter(function (x) { return w.answers.indexOf(x) < 0; });
    if (left.length > 1) { S.notify(); probe({ channel: w.answers.length }); return; }
    w.result = w.answers.concat(left).join('');
    w.check = left[0];
    S.notify();
    probe({ colorOrder: w.result, color: LOGICAL[w.check] });
  }

  function profileSheet(w) {
    var d = S.s.devices[w.id];
    if (!d) return '';
    var html = head(t('wiz.title'), d.name);
    var lit = w.demoLit ? U.safeColor(w.demoLit, '') : '';
    var demo = S.s.simulator && lit ? '<div class="wiz-demo"><span class="orb" style="background:' + lit + ';box-shadow:0 0 24px ' + lit + '"></span>' + t('wiz.demoLit') + '</div>' : '';
    if (w.result) {
      return html + '<div class="wiz"><div class="wiz-step">' + t('wiz.found') + '</div>' +
        '<div class="wiz-result mono">' + esc(w.result) + '</div>' +
        '<p class="wiz-q">' + esc(t('wiz.check', { order: w.result, color: t('wiz.colorIns' + w.check) })) + '</p>' + demo +
        '<div class="stack mt-4"><button class="btn primary big block" data-act="wizSave">' + t('wiz.save') + '</button>' +
        '<button class="btn ghost block" data-act="wizRestart">' + t('wiz.restart') + '</button></div></div>';
    }
    var all = w.channels === 4 ? ['R', 'G', 'B', 'W'] : ['R', 'G', 'B'];
    var left = all.filter(function (x) { return w.answers.indexOf(x) < 0; });
    var step = w.answers.length + 1, steps = w.channels - 1;
    return html + '<div class="wiz"><div class="wiz-step">' + esc(t('wiz.step', { n: step, total: steps })) + '</div>' +
      '<div class="wiz-progress">' + all.slice(0, steps).map(function (x, i) { return '<i class="' + (i < step ? 'on' : '') + '"></i>'; }).join('') + '</div>' +
      '<p class="wiz-q">' + t('wiz.question') + '</p>' + demo +
      '<div class="wiz-colors">' + left.map(function (c) {
        return '<button class="wiz-color" data-act="wizAnswer" data-arg="' + c + '"><span class="wiz-dot" style="background:' + COLORS[c] + '"></span>' + t('wiz.color' + c) + '</button>';
      }).join('') + '</div>' +
      '<p class="hint center">' + t('wiz.hint') + '</p></div>';
  }

  function wledSheet(d) {
    var cfg = d.config || {}, m = d.state.transportMeta || {}, inf = d.info || {};
    var conn = cfg.wledConn || { mode: S.isAp(d) ? 'ap' : 'lan', host: m.host || m.ip, apSsid: m.apSsid };
    var html = '<div class="sheet-section"><h3>' + t('set.wledController') + '</h3><div class="list">' +
      row(t('set.address'), esc(m.ip || '') + (m.host ? ' · ' + esc(m.host) : '')) +
      row(t('set.firmware'), 'WLED ' + esc(inf.ver || '—') + ' · ' + esc((inf.arch || '').toUpperCase())) +
      (inf.segments ? row(t('set.segments'), esc(t('unit.segments', { n: inf.segments }))) : '') +
      (S.isAp(d) ? '' : row('Wi-Fi', (inf.wifiSignalPct != null ? inf.wifiSignalPct + '% · ' : '') + esc(t('unit.dbm', { n: inf.rssi || '' })))) +
      '</div></div>';

    html += '<div class="sheet-section"><h3>' + t('set.connection') + '</h3>' +
      '<div class="subseg">' + UI.seg([{ id: 'lan', label: t('set.connLan') }, { id: 'ap', label: t('set.connAp') }], conn.mode, 'connMode', 'small') + '</div>';
    if (conn.mode === 'ap') {
      var apBusy = d.state.connection === 'connecting' || d.state.connection === 'ap_connecting';
      html += '<div class="field"><label for="apSsid">' + t('set.apSsid') + '</label><input id="apSsid" class="input" data-input="sheetDraft" data-change="apSsid" value="' + esc(draftVal('apSsid', conn.apSsid || 'WLED-AP')) + '" maxlength="32" autocomplete="off" autocapitalize="off" spellcheck="false"></div>' +
        '<p class="hint">' + t('set.apHint') + '</p>' +
        '<div class="actions mt-2">' + (m.apJoined
          ? '<button class="btn ghost" data-act="leaveAp">' + t('set.apLeave') + '</button>'
          : '<button class="btn primary" data-act="joinAp"' + (apBusy ? ' disabled' : '') + '>' + (apBusy ? t('scan.connecting') : t('set.apJoin')) + '</button>') + '</div>';
    } else {
      html += '<div class="field"><label for="wledAddr">' + t('set.lanHost') + '</label><input id="wledAddr" class="input" data-input="sheetDraft" data-change="lanHost" value="' + esc(draftVal('wledAddr', conn.host || '')) + '" inputmode="url" autocomplete="off" autocapitalize="off" spellcheck="false"></div>' +
        '<p class="hint">' + t('set.lanHint') + '</p>';
    }
    html += '</div>';

    html += stripBlock(d);
    var limitOn = cfg.maxPowerMa > 0;
    html += '<div class="sheet-section"><h3>' + t('set.power') + '</h3><div class="list">' +
      toggleRow(t('set.powerLimit'), t('set.powerLimitHint'), limitOn, 'powerLimit') +
      (limitOn ? numberRow(t('set.powerMax'), '', 'maxPowerMa', cfg.maxPowerMa, 50, 'maxPowerMa', t('unit.ma')) : '') + '</div>' +
      (limitOn ? optionChips(POWER_STEPS, cfg.maxPowerMa, 'powerPreset', function (v) { return t('set.maPreset', { n: v }); }) : '') + '</div>';

    var presets = (d.catalog && d.catalog.presets) || [];
    html += '<div class="sheet-section"><h3>' + t('set.boot') + '</h3><div class="list">' +
      toggleRow(t('set.bootOn'), t('set.bootOnHint'), !!cfg.bootOn, 'bootOn') + '</div>' +
      UI.slider({ kind: 'bootBri', arg: d.id, value: cfg.bootBrightness == null ? 50 : cfg.bootBrightness, label: t('set.bootBrightness'), icon: 'sun', thin: true }) +
      '<div class="field"><span class="flabel">' + t('set.bootPreset') + '</span>' +
      optionChips([0].concat(presets.map(function (p) { return p.id; })), cfg.bootPresetId || 0, 'bootPreset', function (v) {
        if (!+v) return t('set.bootPresetNone');
        return (presets.filter(function (p) { return p.id === +v; })[0] || {}).name || v;
      }) + '</div></div>';

    var nl = cfg.nightlight || { on: false, durMin: 30 }, udp = cfg.udpSync || { send: false, recv: false };
    html += '<div class="sheet-section"><h3>' + t('set.modes') + '</h3><div class="list">' +
      toggleRow(t('set.nightlight'), t('set.nightlightHint', { n: nl.durMin }), nl.on, 'nightlight') +
      numberRow(t('set.nightlightDur'), '', 'nlDur', nl.durMin, 5, 'nlDur', t('unit.min')) +
      toggleRow(t('set.udpRecv'), t('set.udpRecvHint'), udp.recv, 'udpRecv') +
      toggleRow(t('set.udpSend'), t('set.udpSendHint'), udp.send, 'udpSend') +
      '</div></div>';

    html += '<div class="sheet-section"><div class="list">' +
      '<button class="link-row" data-act="nativeSettings">' + icon('tune') + '<span>' + t('set.nativeSettings') + '<small>' + t('set.nativeSettingsHint') + '</small></span>' + icon('chevron', 's') + '</button>' +
      '<button class="link-row" data-act="openDiag">' + icon('pulse') + '<span>' + t('set.diagWled') + '</span>' + icon('chevron', 's') + '</button></div></div>';
    return html;
  }

  function bleSheet(d) {
    var cfg = d.config || {}, opt = d.configOptions || {};
    var html = stripBlock(d), rows = '';
    if (opt.onPowerStates) rows += '<div class="field"><span class="flabel">' + t('set.onPower') + '</span>' + optionChips(opt.onPowerStates, cfg.onPowerState, 'onPower', function (v) { return t('set.onPower_' + v); }) + '</div>';
    if (opt.timers && cfg.timers) {
      rows += '<div class="field"><span class="flabel">' + t('set.timers') + '</span><div class="list">' + cfg.timers.map(function (tm, i) {
        return '<div class="row"><div class="row-l"><b>' + esc(t(tm.on ? 'set.timerOn' : 'set.timerOff', { time: tm.time })) + '</b><span>' + esc(t('set.days_' + tm.days)) + '</span></div>' + UI.toggle(tm.enabled, 'timer', i, t('set.timer')) + '</div>';
      }).join('') + '</div></div>';
    }
    if (rows) html += '<div class="sheet-section"><h3>' + t('set.controller') + '</h3>' + rows + '</div>';
    html += '<div class="sheet-section"><div class="list"><button class="link-row" data-act="openDiag">' + icon('pulse') + '<span>' + t('set.diagBle') + '</span>' + icon('chevron', 's') + '</button></div></div>';
    return html;
  }

  function deviceSheet(d) {
    var s = S.s;
    var fam = S.familyName(d.family);
    var html = head(d.name, d.model.indexOf(fam) === 0 ? d.model : fam + ' · ' + d.model);
    html += '<div class="field"><label for="devName">' + t('set.name') + '</label><input id="devName" class="input" data-input="sheetDraft" data-change="rename" value="' + esc(draftVal('devName', d.name)) + '" maxlength="40" autocomplete="off"></div>';
    if (s.groupOrder.length) {
      html += '<div class="field"><span class="flabel">' + t('set.groups') + '</span><div class="chips wrap">' + s.groupOrder.map(function (gid) {
        var g = s.groups[gid], inG = g.members.indexOf(d.id) >= 0;
        return '<button class="chip' + (inG ? ' on' : '') + '" data-act="toggleGroup" data-arg="' + esc(gid) + '" aria-pressed="' + inG + '">' + (inG ? icon('check', 's') : '') + esc(g.name) + '</button>';
      }).join('') + '</div></div>';
    }
    html += S.isWifi(d) ? wledSheet(d) : bleSheet(d);
    html += '<div class="mt-4 center"><button class="btn danger" data-act="removeDevice">' + icon('trash', 's') + t('set.remove') + '</button></div>';
    return html;
  }

  function groupSheet(gid) {
    var s = S.s, g = gid ? s.groups[gid] : null;
    var draft = s.sheet.draft || (s.sheet.draft = { name: g ? g.name : '', members: g ? g.members.slice() : [] });
    var html = head(g ? g.name : t('grp.new'), g ? t('grp.sub', { count: t('unit.garlands', { n: g.members.length }) }) : t('grp.newSub'));
    html += '<div class="field"><label for="grpName">' + t('set.name') + '</label><input id="grpName" class="input" data-change="groupName" value="' + esc(draft.name) + '" placeholder="' + t('grp.placeholder') + '" maxlength="40" autocomplete="off"></div>';
    html += '<div class="sheet-section"><h3>' + t('grp.members') + '</h3><div class="list">' + s.order.map(function (id) {
      var d = s.devices[id], inG = draft.members.indexOf(id) >= 0;
      return '<div class="row"><div class="row-l"><b>' + esc(d.name) + '</b><span>' + esc(S.familyName(d.family) + ' · ' + (S.isWifi(d) ? 'Wi-Fi' : 'Bluetooth')) + '</span></div>' + UI.toggle(inG, 'member', id, d.name) + '</div>';
    }).join('') + '</div></div>';
    html += '<div class="mt-5"><button class="btn primary big block" data-act="saveGroup"' + (draft.name.trim() && draft.members.length ? '' : ' disabled') + '>' + (g ? t('common.save') : t('grp.create')) + '</button></div>';
    if (g) html += '<div class="mt-3 center"><button class="btn danger" data-act="deleteGroup">' + icon('trash', 's') + t('grp.delete') + '</button></div>';
    return html;
  }

  function demoSheet() {
    var sc = G.sim.scenario();
    return head(t('demo.title'), B.hasNative() ? t('demo.subApk') : t('demo.sub')) +
      '<div class="list">' +
      toggleRow(t('demo.bleOff'), t('demo.bleOffHint'), sc.adapter === 'off', 'demoBle') +
      toggleRow(t('demo.perm'), t('demo.permHint'), sc.adapter === 'perm', 'demoPerm') +
      toggleRow(t('demo.lan'), t('demo.lanHint'), sc.lan !== 'on', 'demoLan') +
      toggleRow(t('demo.busy'), t('demo.busyHint'), sc.busyBanlanx, 'demoBusy') +
      toggleRow(t('demo.empty'), t('demo.emptyHint'), sc.empty, 'demoEmpty') +
      '</div><p class="hint">' + t('demo.probeHint', { a: '192.168.1.81', b: '192.168.1.90', unk: '192.168.1.95' }) + '</p>' +
      (B.hasNative() ? '<div class="mt-4"><button class="btn primary big block" data-act="exitDemo">' + t('demo.exit') + '</button></div>' : '');
  }

  function cpDotsHtml(cols) {
    return '<span class="cp-dots">' + U.safeColors(cols).map(function (c) {
      return '<i style="background:' + esc(c) + '"></i>';
    }).join('') + '</span>';
  }

  function appSheet(sh) {
    var pack = S.s.scenePack || { version: 1, source: 'builtin', paletteCount: 0, url: '', customPalettes: [] };
    var upd = S.s.appUpdate;
    var curVer = (upd && upd.currentVersion) || S.s.appVersion || '1.2.1';
    var html = head(t('app.sheetTitle'), t('app.sheetSub'));

    /* 1. Custom color palettes (2..6 HEX stops) */
    var customs = pack.customPalettes || [];
    html += '<div class="sheet-section"><div class="section-h"><h3>' + t('pack.customTitle') + '</h3>' +
      (!sh.editingCp ? '<button class="text-btn" data-act="newCustomPalette">' + icon('plus', 's') + t('pack.addPalette') + '</button>' : '') +
      '</div>';
    if (customs.length) {
      html += '<div class="list">' + customs.map(function (cp) {
        return '<div class="row"><div class="row-l"><b>' + esc(cp.name) + '</b><span>' + cpDotsHtml(cp.colors) + '</span></div>' +
          '<div style="display:flex;gap:4px">' +
          '<button class="ibtn" data-act="editCustomPalette" data-arg="' + esc(cp.id) + '" aria-label="' + t('common.save') + '">' + icon('tune', 's') + '</button>' +
          '<button class="ibtn" data-act="deleteCustomPalette" data-arg="' + esc(cp.id) + '" aria-label="' + t('common.close') + '">' + icon('trash', 's') + '</button>' +
          '</div></div>';
      }).join('') + '</div>';
    } else if (!sh.editingCp) {
      html += '<p class="hint" style="margin:0">' + t('pack.customEmpty') + '</p>';
    }
    if (sh.editingCp) {
      var ed = sh.editingCp;
      var cpName = draftVal('cpName', ed.name || '');
      html += '<div class="card form-card mt-2">' +
        '<div class="field" style="margin-top:0"><label for="cpName">' + t('pack.nameLabel') + '</label>' +
        '<input id="cpName" class="input" data-input="sheetDraft" maxlength="40" autocomplete="off" placeholder="' + t('pack.namePlaceholder') + '" value="' + esc(cpName) + '"></div>' +
        '<div class="field"><span class="flabel">' + t('pack.colors') + '</span><div class="cp-edit-colors">' +
        ed.colors.map(function (hex, idx) {
          return '<span class="cp-slot"><input type="color" data-change="cpColor" data-idx="' + idx + '" value="' + esc(U.safeColor(hex, '#ff6b4a')) + '">' +
            (ed.colors.length > 2 ? '<button class="ibtn" data-act="cpRemoveColor" data-arg="' + idx + '" aria-label="' + t('pack.removeColor') + '">' + icon('close', 's') + '</button>' : '') +
            '</span>';
        }).join('') +
        (ed.colors.length < 6 ? '<button class="btn ghost sm" data-act="cpAddColor">' + icon('plus', 's') + t('pack.addColor') + '</button>' : '') +
        '</div></div>' +
        '<div class="actions mt-3">' +
        '<button class="btn primary" data-act="saveCustomPalette"' + (sh.packBusy ? ' disabled' : '') + '>' + t('pack.savePalette') + '</button>' +
        '<button class="btn ghost" data-act="cancelCustomPalette">' + t('common.close') + '</button>' +
        '</div></div>';
    }
    html += '</div>';

    /* 2. Declarative scene-pack.json (HTTPS update + JSON import/export + reset) */
    var srcLabel = pack.source === 'local' ? t('pack.sourceLocal') : t('pack.sourceBuiltin');
    var urlVal = draftVal('packUrl', pack.url || pack.defaultUrl || '');
    html += '<div class="sheet-section"><h3>' + t('pack.title') + '</h3>' +
      '<p class="hint" style="margin:0 0 8px">' + esc(t('pack.meta', { ver: pack.version || 1, source: srcLabel, count: pack.paletteCount || 0 })) + '</p>' +
      '<div class="field" style="margin-top:0"><label for="packUrl">' + t('pack.urlLabel') + '</label>' +
      '<input id="packUrl" class="input" data-input="sheetDraft" inputmode="url" autocomplete="off" autocapitalize="off" spellcheck="false" placeholder="' + t('pack.urlPlaceholder') + '" value="' + esc(urlVal) + '"></div>' +
      '<div class="actions mt-2" style="flex-wrap:wrap;gap:6px">' +
      '<button class="btn primary" data-act="updatePackUrl"' + (sh.packBusy ? ' disabled' : '') + '>' + icon('refresh', 's') + (sh.packBusy ? t('pack.updating') : t('pack.updateBtn')) + '</button>' +
      '<button class="btn ghost" data-act="exportPackJson">' + icon('share', 's') + t('pack.exportBtn') + '</button>' +
      '<button class="btn ghost" data-act="togglePackImport">' + icon('copy', 's') + t('pack.importBtn') + '</button>' +
      (pack.source === 'local' ? '<button class="btn ghost" data-act="resetPack">' + t('pack.resetBtn') + '</button>' : '') +
      '</div>';
    if (sh.showImport) {
      html += '<div class="card form-card mt-2">' +
        '<textarea id="packJsonInput" class="input pack-ta" data-input="sheetDraft" spellcheck="false" placeholder="' + t('pack.importPlaceholder') + '">' + esc(draftVal('packJsonInput', '')) + '</textarea>' +
        '<div class="actions mt-2"><button class="btn primary" data-act="applyPackImport"' + (sh.packBusy ? ' disabled' : '') + '>' + t('pack.importApply') + '</button></div></div>';
    }
    html += '</div>';

    /* 3. App self-update via GitHub Releases + PackageInstaller */
    var repoVal = draftVal('releaseRepo', (upd && upd.repo) || 'mtrskeen/garland');
    html += '<div class="sheet-section"><h3>' + t('upd.title') + '</h3><div class="list">' +
      row(t('upd.current', { ver: curVer }), upd && upd.available
        ? '<span style="color:var(--accent)">' + esc(t('upd.available', { ver: upd.latestVersion })) + '</span>'
        : esc(upd && !upd.silentError ? t('upd.noUpdates') : 'Garland')) +
      '</div>';
    if (upd && upd.available && upd.notes) {
      html += '<pre class="upd-notes">' + esc(upd.notes) + '</pre>';
    }
    html += '<div class="field"><label for="releaseRepo">' + t('upd.repoLabel') + '</label>' +
      '<input id="releaseRepo" class="input" data-input="sheetDraft" autocomplete="off" autocapitalize="off" spellcheck="false" value="' + esc(repoVal) + '"></div>' +
      '<div class="actions mt-2" style="flex-wrap:wrap;gap:6px">';
    if (upd && upd.available) {
      html += '<button class="btn primary" data-act="installAppUpdate"' + (sh.installBusy ? ' disabled' : '') + '>' +
        (sh.installBusy ? t('upd.installing') : esc(t('upd.installBtn', { ver: upd.latestVersion }))) + '</button>';
    }
    html += '<button class="btn ' + (upd && upd.available ? 'ghost' : 'primary') + '" data-act="checkAppUpdate"' + (sh.updBusy ? ' disabled' : '') + '>' +
      icon('refresh', 's') + (sh.updBusy ? t('upd.checking') : t('upd.checkBtn')) + '</button></div></div>';

    return html;
  }

  function openAppSheet(focusSection) {
    var sh = {
      kind: 'app',
      focus: focusSection || '',
      editingCp: focusSection === 'palette' ? { id: '', name: '', colors: ['#ff6b4a', '#8f7cf6', '#3fd0d4'] } : null,
      showImport: false,
      packBusy: false,
      updBusy: false,
      installBusy: false
    };
    S.s.sheet = sh;
    S.notify();
    B.call('scenepack.get', { share: false }).then(function (info) {
      S.s.scenePack = info;
      S.notify();
    }).catch(function () {});
  }

  function render(s) {
    var sh = s.sheet;
    if (!sh) return '';
    if (sh.kind === 'device') return s.devices[sh.id] ? deviceSheet(s.devices[sh.id]) : '';
    if (sh.kind === 'group') return groupSheet(sh.id);
    if (sh.kind === 'profile') return profileSheet(sh);
    if (sh.kind === 'app') return appSheet(sh);
    if (sh.kind === 'demo') return s.simulator && G.sim ? demoSheet() : '';
    return '';
  }

  function dev() { return S.s.devices[S.s.sheet.id]; }
  function fail(e) { UI.toast(S.errText(e)); }
  /* Hardware strip settings make a WLED controller restart to apply them. */
  var RESTART_KEYS = { colorOrder: 1, ledCount: 1, maxPowerMa: 1 };
  function setConfig(patch) {
    var d = dev();
    d.config = d.config || {};
    for (var k in patch) d.config[k] = patch[k];
    S.notify();
    var restart = S.isWifi(d) && Object.keys(patch).some(function (k) { return RESTART_KEYS[k]; });
    B.call('device.setConfig', Object.assign({ deviceId: d.id }, patch)).then(function () {
      if (restart) UI.toast(t('set.wledRestart'));
    }).catch(fail);
  }
  function wledConn() {
    var d = dev(), m = d.state.transportMeta || {};
    return Object.assign({ mode: S.isAp(d) ? 'ap' : 'lan', host: m.host || m.ip, apSsid: m.apSsid }, (d.config || {}).wledConn || {});
  }
  function demo(key, value) {
    if (!S.s.simulator) return;
    G.sim.setScenario(key, value);
    if (key === 'empty') S.home();
    setTimeout(function () { S.bootstrap(); }, 30);
  }
  function stepNumber(key, step, range) {
    var d = dev(), p = {};
    clearDraft(key);
    p[key] = U.clamp((+d.config[key] || 0) + (+step), range[0], range[1]);
    setConfig(p);
  }

  var actions = {
    closeSheet: function () { S.back(); },
    profileWizard: function () { wizardStart(S.s.sheet.id); },
    manualProfile: function () { S.s.ui.manualProfile = !S.s.ui.manualProfile; S.notify(); },
    wizAnswer: function (c) { wizardAnswer(c); },
    wizRestart: function () { wizardStart(S.s.sheet.id); },
    wizSave: function () {
      var w = S.s.sheet, d = S.s.devices[w.id];
      d.config = d.config || {};
      var prevOrder = d.config.colorOrder;
      d.config.colorOrder = w.result;
      w.saved = true;
      B.call('device.setConfig', { deviceId: w.id, colorOrder: w.result }).then(function () {
        return B.call('device.probeRawChannel', { deviceId: w.id, restore: true }).then(function () {
          UI.toast(t('wiz.saved', { order: w.result }));
        });
      }, function (err) {
        d.config.colorOrder = prevOrder;
        S.notify();
        fail(err);
        return B.call('device.probeRawChannel', { deviceId: w.id, restore: true }).catch(function () {});
      }).catch(fail);
      S.s.sheet = { kind: 'device', id: w.id };
      S.notify();
    },
    toggleGroup: function (gid) {
      var d = dev(), g = S.s.groups[gid];
      var members = g.members.indexOf(d.id) >= 0 ? g.members.filter(function (m) { return m !== d.id; }) : g.members.concat([d.id]);
      g.members = members; S.notify();
      B.call('group.save', { groupId: gid, name: g.name, members: members }).catch(fail);
    },
    colorOrder: function (v) { setConfig({ colorOrder: v }); },
    ledCount: function (step) { stepNumber('ledCount', step, ledRange(dev())); },
    lightType: function (v) {
      var d = dev(), curOrder = (d.config && d.config.colorOrder) || 'RGB';
      var nextOrder = normalizeColorOrder(curOrder, isRgbwLightType(v));
      var patch = { lightType: v };
      if (nextOrder !== curOrder) patch.colorOrder = nextOrder;
      setConfig(patch);
    },
    onPower: function (v) { setConfig({ onPowerState: v }); },
    timer: function (i) { var tm = dev().config.timers.slice(); tm[i] = Object.assign({}, tm[i], { enabled: !tm[i].enabled }); setConfig({ timers: tm }); },
    powerLimit: function () { setConfig({ maxPowerMa: dev().config.maxPowerMa > 0 ? 0 : POWER_STEPS[0] }); },
    maxPowerMa: function (step) { stepNumber('maxPowerMa', step, POWER_RANGE); },
    powerPreset: function (v) { setConfig({ maxPowerMa: +v }); },
    bootOn: function () { setConfig({ bootOn: !dev().config.bootOn }); },
    bootPreset: function (v) { setConfig({ bootPresetId: +v }); },
    nightlight: function () { var nl = Object.assign({ durMin: 30 }, dev().config.nightlight); nl.on = !nl.on; setConfig({ nightlight: nl }); },
    nlDur: function (step) { var nl = Object.assign({ on: false, durMin: 30 }, dev().config.nightlight); nl.durMin = U.clamp(nl.durMin + (+step), 1, 255); setConfig({ nightlight: nl }); },
    udpRecv: function () { var u = Object.assign({}, dev().config.udpSync); u.recv = !u.recv; setConfig({ udpSync: u }); },
    udpSend: function () { var u = Object.assign({}, dev().config.udpSync); u.send = !u.send; setConfig({ udpSync: u }); },
    connMode: function (mode) { var c = wledConn(); c.mode = mode; if (mode === 'ap' && !c.apSsid) c.apSsid = 'WLED-AP'; setConfig({ wledConn: c }); },
    joinAp: function () {
      var d = dev();
      var el = document.getElementById('apSsid');
      var typed = el ? el.value.trim() : '';
      var c = wledConn();
      var ssid = typed || c.apSsid || (d.state.transportMeta && d.state.transportMeta.apSsid) || 'WLED-AP';
      /* Avoid firing a concurrent device.setConfig before joinAp: setConfig emits stateChanged
         with connection='disconnected', which would race with joinAp's connecting state.
         Both Go core and simulator persist apSsid directly inside wled.connectAp. */
      if (typed && typed !== c.apSsid) {
        c.apSsid = typed;
        d.config = d.config || {};
        d.config.wledConn = c;
        if (d.state && d.state.transportMeta) d.state.transportMeta.apSsid = typed;
      }
      G.screens.home.joinAp(d, ssid);
    },
    leaveAp: function () {
      var d = dev();
      B.call('wled.disconnectAp', { deviceId: d.id }).then(function () {
        d.state.transportMeta.apJoined = false; d.state.connection = 'disconnected'; S.notify();
      }).catch(fail);
    },
    nativeSettings: function () {
      /* The core opens the controller's own /settings page in a separate in-app view. */
      B.call('wled.openNativeSettings', { deviceId: dev().id }).then(function () {
        if (S.s.simulator) UI.toast(t('set.nativeSettingsDemo'));
      }).catch(fail);
    },
    openDiag: function () { var id = S.s.sheet.id; S.go('diag', { id: id }); },
    removeDevice: function () {
      var d = dev();
      if (!window.confirm(t('set.removeConfirm', { name: d.name }))) return;
      B.call('device.remove', { deviceId: d.id }).then(function () {
        delete S.s.devices[d.id];
        S.s.order = S.s.order.filter(function (x) { return x !== d.id; });
        S.s.groupOrder.forEach(function (gid) { var g = S.s.groups[gid]; g.members = g.members.filter(function (m) { return m !== d.id; }); });
        S.s.favorites = S.s.favorites.filter(function (f) { return f.target.id !== d.id; });
        UI.toast(t('set.removed'));
        S.home();
      }).catch(fail);
    },
    member: function (id) {
      var dr = S.s.sheet.draft;
      dr.members = dr.members.indexOf(id) >= 0 ? dr.members.filter(function (m) { return m !== id; }) : dr.members.concat([id]);
      S.notify();
    },
    saveGroup: function () {
      var sh = S.s.sheet, dr = sh.draft;
      B.call('group.save', { groupId: sh.id || undefined, name: dr.name.trim(), members: dr.members }).then(function (g) {
        if (!S.s.groups[g.id]) S.s.groupOrder.push(g.id);
        S.s.groups[g.id] = g;
        S.initGroupState(g.id);
        S.s.sheet = null;
        UI.toast(sh.id ? t('grp.saved') : t('grp.created', { name: g.name }));
        S.notify();
      }).catch(fail);
    },
    deleteGroup: function () {
      var gid = S.s.sheet.id, g = S.s.groups[gid];
      if (!window.confirm(t('grp.deleteConfirm', { name: g.name }))) return;
      B.call('group.delete', { groupId: gid }).then(function () {
        delete S.s.groups[gid];
        S.s.groupOrder = S.s.groupOrder.filter(function (x) { return x !== gid; });
        S.s.favorites = S.s.favorites.filter(function (f) { return f.target.id !== gid; });
        UI.toast(t('grp.deleted'));
        S.home();
      }).catch(fail);
    },
    demoBle: function () { demo('adapter', G.sim.scenario().adapter === 'off' ? 'on' : 'off'); },
    demoPerm: function () { demo('adapter', G.sim.scenario().adapter === 'perm' ? 'on' : 'perm'); },
    demoLan: function () { demo('lan', G.sim.scenario().lan === 'on' ? 'off' : 'on'); },
    demoBusy: function () { demo('busyBanlanx', !G.sim.scenario().busyBanlanx); },
    demoEmpty: function () { demo('empty', !G.sim.scenario().empty); },
    exitDemo: function () { G.app.exitDemo(); },

    /* Scene pack & custom palettes */
    newCustomPalette: function () {
      var sh = S.s.sheet;
      if (!sh) return;
      clearDraft('cpName');
      sh.editingCp = { id: '', name: '', colors: ['#ff6b4a', '#8f7cf6', '#3fd0d4'] };
      S.notify();
    },
    editCustomPalette: function (id) {
      var sh = S.s.sheet, pack = S.s.scenePack;
      if (!sh || !pack) return;
      var found = (pack.customPalettes || []).filter(function (c) { return c.id === id; })[0];
      if (!found) return;
      clearDraft('cpName');
      sh.editingCp = { id: found.id, name: found.name, colors: found.colors.slice() };
      S.notify();
    },
    cancelCustomPalette: function () {
      if (!S.s.sheet) return;
      S.s.sheet.editingCp = null;
      clearDraft('cpName');
      S.notify();
    },
    cpAddColor: function () {
      var ed = S.s.sheet && S.s.sheet.editingCp;
      if (!ed || ed.colors.length >= 6) return;
      var extras = ['#ffd36b', '#5fd068', '#ff6fae', '#4d8bff'];
      ed.colors.push(extras[ed.colors.length % extras.length]);
      S.notify();
    },
    cpRemoveColor: function (idx) {
      var ed = S.s.sheet && S.s.sheet.editingCp;
      if (!ed || ed.colors.length <= 2) return;
      ed.colors.splice(+idx, 1);
      S.notify();
    },
    saveCustomPalette: function () {
      var sh = S.s.sheet, ed = sh && sh.editingCp;
      if (!sh || !ed) return;
      var el = document.getElementById('cpName');
      var name = String((el ? el.value : draftVal('cpName', ed.name)) || '').trim();
      if (!name) { UI.toast(t('pack.namePlaceholder')); return; }
      sh.packBusy = true; S.notify();
      B.call('scenepack.savePalette', { id: ed.id || undefined, name: name, colors: ed.colors }).then(function (res) {
        S.s.scenePack = res;
        sh.packBusy = false;
        sh.editingCp = null;
        clearDraft('cpName');
        UI.toast(t('pack.saved', { name: name }));
        S.notify();
      }).catch(function (e) { sh.packBusy = false; S.notify(); fail(e); });
    },
    deleteCustomPalette: function (id) {
      B.call('scenepack.deletePalette', { id: id }).then(function (res) {
        S.s.scenePack = res;
        UI.toast(t('pack.deleted'));
        S.notify();
      }).catch(fail);
    },
    updatePackUrl: function () {
      var sh = S.s.sheet;
      if (!sh) return;
      var el = document.getElementById('packUrl');
      var u = String((el ? el.value : draftVal('packUrl', '')) || '').trim();
      sh.packBusy = true; S.notify();
      B.call('scenepack.updateUrl', { url: u }).then(function (res) {
        S.s.scenePack = res;
        sh.packBusy = false;
        clearDraft('packUrl');
        UI.toast(t('pack.imported', { ver: res.version || 1 }));
        S.notify();
      }).catch(function (e) { sh.packBusy = false; S.notify(); fail(e); });
    },
    exportPackJson: function () {
      B.call('scenepack.get', { share: true }).then(function (res) {
        S.s.scenePack = res;
        if (res && res.json) {
          if (window.GarlandNative && typeof window.GarlandNative.copyText === 'function') {
            window.GarlandNative.copyText(res.json);
          } else if (navigator.clipboard && navigator.clipboard.writeText) {
            navigator.clipboard.writeText(res.json).catch(function () {});
          }
        }
        UI.toast(t('pack.exported'));
      }).catch(fail);
    },
    togglePackImport: function () {
      if (!S.s.sheet) return;
      S.s.sheet.showImport = !S.s.sheet.showImport;
      S.notify();
    },
    applyPackImport: function () {
      var sh = S.s.sheet;
      if (!sh) return;
      var el = document.getElementById('packJsonInput');
      var raw = String((el ? el.value : draftVal('packJsonInput', '')) || '').trim();
      if (!raw) { UI.toast(t('pack.importEmpty')); return; }
      sh.packBusy = true; S.notify();
      B.call('scenepack.import', { json: raw }).then(function (res) {
        S.s.scenePack = res;
        sh.packBusy = false;
        sh.showImport = false;
        clearDraft('packJsonInput');
        UI.toast(t('pack.imported', { ver: res.version || 1 }));
        S.notify();
      }).catch(function (e) { sh.packBusy = false; S.notify(); fail(e); });
    },
    resetPack: function () {
      B.call('scenepack.reset', { keepCustom: true }).then(function (res) {
        S.s.scenePack = res;
        UI.toast(t('pack.resetDone'));
        S.notify();
      }).catch(fail);
    },

    /* App self-update */
    checkAppUpdate: function () {
      var sh = S.s.sheet;
      if (!sh) return;
      var el = document.getElementById('releaseRepo');
      var repo = String((el ? el.value : draftVal('releaseRepo', '')) || '').trim();
      sh.updBusy = true; S.notify();
      B.call('app.checkUpdate', { force: true, repo: repo || undefined }).then(function (info) {
        S.s.appUpdate = info;
        S.s.updateBannerDismissed = false;
        sh.updBusy = false;
        clearDraft('releaseRepo');
        UI.toast(info && info.available ? t('upd.available', { ver: info.latestVersion }) : t('upd.noUpdates'));
        S.notify();
      }).catch(function (e) { sh.updBusy = false; S.notify(); fail(e); });
    },
    installAppUpdate: function () {
      var sh = S.s.sheet, upd = S.s.appUpdate;
      if (!sh || !upd || !upd.available) return;
      sh.installBusy = true; S.notify();
      B.call('app.installUpdate', { apkUrl: upd.apkUrl, sha256Url: upd.sha256Url }).then(function (res) {
        sh.installBusy = false;
        UI.toast(res && res.status === 'permission_required' ? t('upd.permToast') : t('upd.started'));
        S.notify();
      }).catch(function (e) { sh.installBusy = false; S.notify(); fail(e); });
    }
  };

  UI.onSlider('bootBri', function (id, v, commit) {
    if (!commit) return;
    setConfig({ bootBrightness: v });
  });

  /* Leaving the wizard without saving (cross, scrim, system back) returns the garland as it was. */
  S.onSheetClose(function (sh) {
    if (sh.kind === 'profile' && !sh.saved) B.call('device.probeRawChannel', { deviceId: sh.id, restore: true }).catch(fail);
  });

  /* Text and number fields commit on change (blur / IME done), not per keystroke. */
  function change(el) {
    var kind = el.getAttribute('data-change'), d = S.s.sheet && S.s.sheet.id ? dev() : null, v = el.value.trim();
    if (el.id) clearDraft(el.id);
    if (kind === 'rename') {
      if (!v || v === d.name) return;
      d.name = v;
      B.call('device.rename', { deviceId: d.id, name: v }).then(function () { S.notify(); }).catch(fail);
    } else if (kind === 'groupName') {
      S.s.sheet.draft.name = el.value;
      S.notify();
    } else if (kind === 'ledCount') {
      var r = ledRange(d);
      setConfig({ ledCount: U.clamp(Math.round(+v) || r[0], r[0], r[1]) });
    } else if (kind === 'maxPowerMa') {
      setConfig({ maxPowerMa: U.clamp(Math.round(+v) || POWER_RANGE[0], POWER_RANGE[0], POWER_RANGE[1]) });
    } else if (kind === 'nlDur') {
      var nl = Object.assign({ on: false, durMin: 30 }, d.config.nightlight); nl.durMin = U.clamp(Math.round(+v) || 1, 1, 255); setConfig({ nightlight: nl });
    } else if (kind === 'apSsid') {
      var c = wledConn(); if (!v || v === c.apSsid) return; c.apSsid = v;
      if (d.state && d.state.transportMeta) d.state.transportMeta.apSsid = v;
      setConfig({ wledConn: c });
    } else if (kind === 'lanHost') {
      var c2 = wledConn(); if (!v || v === c2.host) return; c2.host = v; setConfig({ wledConn: c2 });
    } else if (kind === 'cpColor') {
      var ed = S.s.sheet && S.s.sheet.editingCp;
      var idx = +el.getAttribute('data-idx');
      if (ed && idx >= 0 && idx < ed.colors.length) {
        ed.colors[idx] = el.value;
      }
    }
  }

  G.screens.sheet = { render: render, actions: actions, change: change, openAppSheet: openAppSheet };
})(window.G = window.G || {});
