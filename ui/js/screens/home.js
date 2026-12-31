/* Screen 1: home — standalone garlands first, quick favourites, optional groups, first run. */
(function (G) {
  'use strict';
  var S = G.store, B = G.bridge, UI = G.ui, U = G.util, icon = U.icon, esc = U.esc, t = G.i18n.t;

  function adapterNotices(s) {
    var out = '';
    if (s.adapter === 'off') {
      out += '<div class="notice err">' + icon('bt') + '<div><b>' + t('home.bleOffTitle') + '</b><p>' + t('home.bleOffText') + '</p>' +
        '<div class="actions"><button class="btn primary" data-act="enableBle">' + t('home.bleOffAction') + '</button></div></div></div>';
    } else if (s.adapter === 'permissions_missing') {
      var canAppSet = !!(window.GarlandNative && typeof window.GarlandNative.openAppSettings === 'function');
      out += '<div class="notice warn">' + icon('lock') + '<div><b>' + t('home.permTitle') + '</b><p>' + t('home.permText') + '</p>' +
        '<div class="actions"><button class="btn primary" data-act="enableBle">' + t('home.permAction') + '</button>' +
        (canAppSet ? '<button class="btn ghost" data-act="openAppSettings">' + t('scan.openAppSettings') + '</button>' : '') + '</div></div></div>';
    }
    if (s.lan === 'unavailable' && s.order.some(function (id) { var d = s.devices[id]; return S.isWifi(d) && !S.isAp(d); })) {
      out += '<div class="notice warn">' + icon('wifi') + '<div><b>' + t('home.lanOffTitle') + '</b><p>' + t('home.lanOffText') + '</p></div></div>';
    }
    return out ? '<div class="stack mt-2">' + out + '</div>' : '';
  }

  function favChips(s) {
    if (!s.favorites.length) return '';
    return '<section class="section"><div class="section-h"><h3>' + t('home.favorites') + '</h3></div><div class="chips">' +
      s.favorites.map(function (f) {
        var pv = U.safeColors(f.preview);
        var bg = pv.length > 1 ? 'conic-gradient(' + pv.concat([pv[0]]).join(',') + ')' : pv[0];
        return '<button class="chip" data-act="fav" data-arg="' + esc(f.id) + '"><span class="sw" style="background:' + bg + '"></span>' + esc(f.name) + '</button>';
      }).join('') + '</div></section>';
  }

  function groupCard(gid) {
    var s = S.s, g = s.groups[gid], gs = s.groupState[gid], ms = S.members(gid);
    var online = ms.filter(function (d) { return d.state.connection === 'ready'; }).length;
    var failed = s.partial[gid] || [];
    var light = S.groupLight(gid);
    var meta = esc(t('unit.garlands', { n: ms.length })) + ' · ' + esc(online < ms.length ? t('home.groupOnline', { n: online }) : t('home.groupAllOnline'));
    if (failed.length) meta = '<span style="color:var(--warn)">' + esc(t('home.groupFailed', { n: failed.length })) + '</span> · ' + meta;
    return '<div class="card gcard"><div class="gcard-top">' +
      '<button class="gcard-main" data-act="openGroup" data-arg="' + esc(gid) + '">' + UI.orb(S.groupPaint(gid), { large: true, mic: gs.mode === 'mic' && gs.power }) +
      '<span class="gcard-text"><span class="gcard-name">' + esc(g.name) + '</span><span class="gcard-meta">' + meta + '</span></span></button>' +
      UI.toggle(gs.power, 'grpPower', gid, t('common.powerOf', { name: g.name }), !online) + '</div>' +
      UI.slider({ kind: 'gbright', arg: gid, value: gs.brightness, label: t('common.brightness'), icon: 'sun', fill: light, thin: true, disabled: !gs.power || !online }) +
      '</div>';
  }

  /* Every garland is a complete card on its own: power, brightness and, for a WLED that runs its
     own access point, a one-tap join of that network. */
  function deviceCard(id) {
    var d = S.s.devices[id], st = d.state, ready = st.connection === 'ready', join = S.apNeedsJoin(d);
    var dot = join ? '' : S.connDot(st.connection);
    var sub = (dot ? '<span class="dot ' + dot + '"></span>' : '') + esc(S.familyName(d.family) + ' · ' + S.modeText(d));
    var right = join ? '' : UI.toggle(st.power && ready, 'devPower', id, t('common.powerOf', { name: d.name }), !ready);
    var html = '<div class="card dcard' + (ready ? '' : ' dim') + '"><div class="gcard-top">' +
      '<button class="gcard-main" data-act="openDevice" data-arg="' + esc(id) + '">' + UI.orb(S.devicePaint(d), { mic: st.activeMode === 'hardware_mic' && st.power && ready }) +
      '<span class="gcard-text"><span class="drow-name">' + esc(d.name) + '</span><span class="drow-sub">' + sub + '</span></span>' +
      '<span class="muted" title="' + (S.isWifi(d) ? 'Wi-Fi' : 'Bluetooth') + '">' + icon(S.isWifi(d) ? 'wifi' : 'bt', 's') + '</span></button>' + right + '</div>';
    if (join) {
      var joining = st.connection === 'connecting' || st.connection === 'ap_connecting';
      html += '<button class="btn primary block sm mt-3" data-act="joinAp" data-arg="' + esc(id) + '"' + (joining ? ' disabled' : '') + '>' +
        icon('wifi', 's') + esc(joining ? t('scan.connecting') : t('home.apJoinTo', { ssid: st.transportMeta.apSsid })) + '</button>';
    } else if (ready) {
      var locked = st.activeMode === 'hardware_mic' && !d.caps.supportsMicBrightness;
      html += UI.slider({ kind: 'dbright', arg: id, value: st.brightness, label: t('common.brightness'), icon: 'sun', fill: S.deviceLight(d), thin: true, disabled: !st.power || locked });
    }
    return html + '</div>';
  }

  function demoPill() {
    return '<button class="demo-pill" data-act="demo"><span class="dot"></span>' + t('home.demo') + '</button>';
  }

  function demoEntryBtn(full) {
    if (!G.sim) return '';
    return full
      ? '<button class="btn ghost mt-3" data-act="enterDemo">' + icon('flask', 's') + t('home.demoEnter') + '</button>'
      : '<button class="demo-pill" data-act="enterDemo">' + icon('flask', 's') + t('home.demoEnterShort') + '</button>';
  }

  function demoBanner(s) {
    if (!s.simulator) return '';
    return '<div class="demo-bar"><button class="demo-bar-main" data-act="demo"><span class="dot warn"></span><b>' + t('home.demo') + '</b><span>' + t('home.demoBarHint') + '</span></button>' +
      (B.hasNative() ? '<button class="btn ghost sm" data-act="exitDemo">' + t('demo.exitShort') + '</button>' : '') + '</div>';
  }

  function updateBanner(s) {
    var u = s.appUpdate;
    if (!u || !u.available || s.updateBannerDismissed) return '';
    return '<div class="upd-bar"><div class="upd-bar-main">' + icon('refresh', 's') +
      '<div><b>' + esc(t('upd.bannerTitle', { ver: u.latestVersion })) + '</b><span>' + esc(t('upd.current', { ver: u.currentVersion || s.appVersion })) + '</span></div></div>' +
      '<button class="btn primary sm" data-act="openAppSheet">' + t('upd.open') + '</button>' +
      '<button class="ibtn" data-act="dismissUpdate" aria-label="' + t('common.close') + '">' + icon('close', 's') + '</button></div>';
  }

  function empty(s) {
    return '<section class="screen' + (s.dir === 'back' ? ' back' : '') + '">' + demoBanner(s) + updateBanner(s) + '<div class="empty">' +
      '<div class="empty-art"><span></span><span></span><span></span>' + icon('bulb') + '</div>' +
      '<h2>' + t('home.emptyTitle') + '</h2>' +
      '<p>' + t('home.emptyText') + '</p>' +
      '<div class="perm">' +
      '<div class="perm-row">' + icon('bt') + '<span><b>' + t('home.permBleTitle') + '</b>' + t('home.permBleText') + '</span></div>' +
      '<div class="perm-row">' + icon('wifi') + '<span><b>' + t('home.permWifiTitle') + '</b>' + t('home.permWifiText') + '</span></div>' +
      '</div>' +
      '<button class="btn primary big" data-act="scan">' + icon('plus') + t('home.find') + '</button>' +
      '<div class="mt-3" style="display:flex;gap:6px;flex-wrap:wrap;justify-content:center">' +
      '<button class="demo-pill" data-act="openAppSheet">' + icon('tune', 's') + t('app.catalogBtn') + '</button>' +
      (s.simulator ? demoPill() + (B.hasNative() ? '<button class="btn ghost sm" data-act="exitDemo">' + t('demo.exit') + '</button>' : '')
        : demoEntryBtn(false)) + '</div>' +
      '</div></section>';
  }

  function render(s) {
    if (!s.order.length && !s.groupOrder.length) return empty(s);
    var lit = s.order.filter(function (id) { var d = s.devices[id]; return d.state.power && d.state.connection === 'ready'; }).length;
    var head = demoBanner(s) + '<header class="home-head"><div><h1>' + t('home.title') + '</h1><p>' +
      (lit ? esc(t('home.litOf', { n: lit, total: s.order.length })) : t('home.allOff')) + '</p></div>' +
      '<div class="home-actions">' +
      '<button class="ibtn filled' + (lit ? ' on' : '') + '" data-act="powerAll" aria-label="' + (lit ? t('home.allOffAction') : t('home.allOnAction')) + '">' + icon('power') + '</button>' +
      '<button class="ibtn filled" data-act="scan" aria-label="' + t('home.add') + '">' + icon('plus') + '</button></div></header>';

    /* Groups are optional: without any, the section takes no space and only the "+ group" action remains. */
    var canGroup = s.order.length >= 2;
    var devs = '<section class="section"><div class="section-h"><h3>' + t('home.garlands') + '</h3>' +
      (canGroup && !s.groupOrder.length ? '<button class="text-btn" data-act="newGroup">' + icon('plus', 's') + t('home.newGroupShort') + '</button>' : '') +
      '</div><div class="stack">' + s.order.map(deviceCard).join('') + '</div></section>';

    var groups = s.groupOrder.length ? '<section class="section"><div class="section-h"><h3>' + t('home.groups') + '</h3>' +
      '<button class="ibtn" data-act="newGroup" aria-label="' + t('home.newGroup') + '">' + icon('plus', 's') + '</button></div>' +
      '<div class="stack">' + s.groupOrder.map(groupCard).join('') + '</div></section>' : '';

    var foot = '<div class="center mt-5" style="display:flex;justify-content:center;gap:4px;flex-wrap:wrap">' +
      '<button class="demo-pill" data-act="openAppSheet">' + icon('tune', 's') + t('app.catalogBtn') + '</button>' +
      '<button class="demo-pill" data-act="theme">' + icon('moon', 's') + (document.documentElement.getAttribute('data-theme') === 'light' ? t('home.themeLight') : t('home.themeDark')) + '</button>' +
      (s.simulator ? demoPill() : demoEntryBtn(false)) + '</div>';

    return '<section class="screen' + (s.dir === 'back' ? ' back' : '') + '">' + head + updateBanner(s) + adapterNotices(s) + devs + favChips(s) + groups + foot + '</section>';
  }

  function readyDevices() { return S.s.order.map(function (id) { return S.s.devices[id]; }).filter(function (d) { return d.state.connection === 'ready'; }); }

  function setDevicePower(d, on) {
    d.state.power = on;
    return B.call('device.setPower', { deviceId: d.id, on: on }).catch(function (e) { UI.toast(S.errText(e)); });
  }

  function setGroupPower(gid, on) {
    S.s.groupState[gid].power = on;
    S.members(gid).forEach(function (d) { if (d.state.connection === 'ready') d.state.power = on; });
    delete S.s.partial[gid];
    S.notify();
    return B.call('group.apply', { groupId: gid, action: 'power', on: on }).catch(function (e) { UI.toast(S.errText(e)); });
  }

  /* Join the controller's own access point (no internet); the core binds WLED sockets to it. */
  function joinAp(d, ssidOverride) {
    if (!d) return Promise.resolve();
    if (d.state.connection === 'connecting' || d.state.connection === 'ap_connecting') return Promise.resolve();
    var m = d.state.transportMeta || (d.state.transportMeta = { kind: 'wifi', wledMode: 'ap' });
    var ssid = String(ssidOverride || m.apSsid || ((d.config && d.config.wledConn) ? d.config.wledConn.apSsid : '') || 'WLED-AP').trim();
    m.apSsid = ssid;
    d.state.connection = 'connecting'; S.notify();
    return B.call('wled.connectAp', { deviceId: d.id, ssid: ssid }).then(function (r) {
      m.apJoined = true; if (r && r.ip) m.ip = r.ip;
      d.state.connection = 'ready'; S.notify();
      UI.toast(t('home.apJoined', { ssid: ssid }));
    }).catch(function (e) {
      d.state.connection = 'disconnected'; S.notify();
      if (e && e.code === 'WLED_HOST_UNREACHABLE') {
        UI.toast(t('scan.apHostUnreachable', { ssid: ssid, detail: e.message || '' }));
      } else {
        UI.toast(S.errText(e));
      }
    });
  }

  var actions = {
    scan: function () { S.go('scan'); },
    enableBle: function () {
      /* The native core shows the Android system prompt (enable Bluetooth / grant permission) on scan start. */
      B.call('discovery.startScan', { includeUnknown: false }).then(function () { B.call('discovery.stopScan', {}); }).catch(function (e) { UI.toast(S.errText(e)); });
    },
    openAppSettings: function () {
      if (window.GarlandNative && typeof window.GarlandNative.openAppSettings === 'function') window.GarlandNative.openAppSettings();
    },
    powerAll: function () {
      var ds = readyDevices();
      var on = !ds.some(function (d) { return d.state.power; });
      ds.forEach(function (d) { setDevicePower(d, on); });
      S.s.groupOrder.forEach(function (gid) { S.s.groupState[gid].power = on; });
      S.notify();
      UI.toast(on ? t('home.allOnToast') : t('home.allOffToast'));
    },
    devPower: function (id) { var d = S.s.devices[id]; setDevicePower(d, !d.state.power); S.notify(); },
    grpPower: function (gid) { setGroupPower(gid, !S.s.groupState[gid].power); },
    joinAp: function (id) { joinAp(S.s.devices[id]); },
    openDevice: function (id) { prepareUi(S.s.devices[id]); S.go('control', { kind: 'device', id: id }); },
    openGroup: function (gid) { S.s.ui.tab = 'color'; S.go('control', { kind: 'group', id: gid }); },
    fav: function (id) {
      var f = S.s.favorites.filter(function (x) { return x.id === id; })[0];
      B.call('favorite.apply', { favoriteId: id }).then(function () {
        var gs = f && f.target && f.target.kind === 'group' ? S.s.groupState[f.target.id] : null;
        if (gs) {
          gs.power = true;
          var snap = f.snapshot || null;
          if (snap) {
            var p = snap.preset ? S.presetById(snap.preset) : null;
            if (p && p.mic) { gs.mode = 'mic'; gs.micOn = true; gs.micPresetId = p.id; }
            else if (p) { gs.mode = 'preset'; gs.presetId = p.id; }
            if (snap.brightness != null) gs.brightness = snap.brightness;
          }
        }
        UI.toast(t('home.favApplied', { name: f ? f.name : '' }));
        S.notify();
      }).catch(function (e) { UI.toast(S.errText(e)); });
    },
    newGroup: function () { S.s.sheet = { kind: 'group', id: null }; S.notify(); },
    openAppSheet: function () { G.screens.sheet.openAppSheet(); },
    dismissUpdate: function () { S.s.updateBannerDismissed = true; S.notify(); },
    demo: function () { S.s.sheet = { kind: 'demo' }; S.notify(); },
    enterDemo: function () { G.app.enterDemo(); },
    exitDemo: function () { G.app.exitDemo(); },
    theme: function () {
      var light = document.documentElement.getAttribute('data-theme') !== 'light';
      G.app.setTheme(light ? 'light' : 'dark');
    }
  };

  function defaultTab(d) {
    if (d.state.activeMode === 'scene' || d.state.activeMode === 'preset') return 'scenes';
    if (d.state.activeMode === 'hardware_mic') return 'mic';
    return 'color';
  }

  /* Open a device on the panel that matches what it is doing now. */
  function prepareUi(d) {
    var u = S.s.ui;
    u.tab = defaultTab(d);
    u.colorMode = d.state.activeMode === 'white_cct' ? 'white' : 'rgb';
    u.slot = 0;
    u.sceneCat = 'all';
    u.wledView = d.state.activeMode === 'preset' ? 'presets' : 'effects';
  }

  UI.onSlider('gbright', function (gid, v, commit) {
    var gs = S.s.groupState[gid];
    gs.brightness = v;
    S.members(gid).forEach(function (d) { if (d.state.connection === 'ready' && !(d.state.activeMode === 'hardware_mic' && !d.caps.supportsMicBrightness)) d.state.brightness = v; });
    B.set('group.apply', { groupId: gid, action: 'brightness', pct: v, commit: commit });
    if (commit) S.notify();
  });

  UI.onSlider('dbright', function (id, v, commit) {
    var d = S.s.devices[id];
    d.state.brightness = v;
    B.set('device.setBrightness', { deviceId: id, pct: v, commit: commit });
    if (commit) S.notify();
  });

  G.screens = G.screens || {};
  G.screens.home = { render: render, actions: actions, defaultTab: defaultTab, prepareUi: prepareUi, joinAp: joinAp };
})(window.G = window.G || {});
