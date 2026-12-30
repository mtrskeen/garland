/* Screen 3: discovery — Bluetooth scan and mDNS (_wled._tcp) at once, a WLED access point join,
   and adding WLED by address. */
(function (G) {
  'use strict';
  var U = G.util, S = G.store, B = G.bridge, UI = G.ui, icon = U.icon, esc = U.esc, t = G.i18n.t;
  var stopTimer = 0;
  var AP_DEFAULT_SSID = 'WLED-AP';

  function start() {
    var sc = S.s.scan;
    sc.found = []; sc.scanning = true; sc.error = null; sc.status = null;
    clearTimeout(stopTimer);
    B.call('discovery.startScan', { includeUnknown: true }).then(function (r) {
      sc.status = r || null;
      S.notify();
    }).catch(function (e) { sc.scanning = false; sc.error = e; S.notify(); });
    stopTimer = setTimeout(function () { sc.scanning = false; S.notify(); }, 8000);
    S.notify();
  }

  function stop() {
    var wasActive = !!stopTimer || S.s.scan.scanning;
    clearTimeout(stopTimer);
    stopTimer = 0;
    S.s.scan.scanning = false;
    if (wasActive) B.call('discovery.stopScan', {}).catch(function () {});
  }

  S.onScreenLeave(function (prev) {
    if (prev && prev.screen === 'scan') stop();
  });

  function foundRow(f) {
    var sc = S.s.scan, adding = sc.adding[f.address];
    var wifi = f.transport === 'wifi_lan';
    var sub = '<span class="badge">' + esc(S.familyName(f.family)) + '</span>' +
      (wifi ? '<span class="muted" style="display:inline-flex">' + icon('wifi', 's') + '</span>' + esc(f.ip || '') : UI.rssiBars(f.rssi)) +
      '<span class="model">' + esc(f.model || '') + '</span>';
    var warn = '';
    if (adding && adding.error) warn = '<div class="found-warn">' + esc(adding.error) + '</div>';
    else if (f.busy) warn = '<div class="found-warn">' + t('scan.maybeBusy') + '</div>';
    return '<div class="card found"><div class="found-text"><div class="found-name">' + esc(f.name || t('scan.noName')) + '</div>' +
      '<div class="found-sub">' + sub + '</div>' + warn + '</div>' +
      '<button class="btn primary" data-act="add" data-arg="' + esc(f.address) + '"' + (adding && adding.busy ? ' disabled' : '') + '>' +
      (adding && adding.busy ? t('scan.connecting') : adding && adding.error ? t('common.retry') : t('scan.add')) + '</button></div>';
  }

  function otherRow(f) {
    var meta = '<span class="mono">' + esc(f.address) + '</span>' + UI.rssiBars(f.rssi) + '<span class="muted">' + esc(t('unit.dbm', { n: f.rssi })) + '</span>';
    var badges = '';
    if (f.companyId && f.companyId !== '—') badges += '<span class="badge mono">' + esc(f.companyId) + '</span>';
    if (f.serviceUuids && f.serviceUuids.length) badges += '<span class="badge mono">' + esc(f.serviceUuids.slice(0, 2).join(', ').toUpperCase()) + '</span>';
    if (f.hint) badges += '<span class="badge hint-b">' + esc(f.hint) + '</span>';
    return '<div class="card found found-unk"><div class="found-text"><div class="found-name">' + esc(f.name || t('scan.noName')) + '</div>' +
      '<div class="found-sub">' + meta + '</div>' +
      (badges ? '<div class="found-tags">' + badges + '</div>' : '') + '</div>' +
      '<button class="btn ghost" data-act="dump" data-arg="' + esc(f.address) + '">' + icon('flask', 's') + t('scan.interceptBtn') + '</button></div>';
  }

  function notices(s) {
    var out = '';
    var e = s.scan.error;
    if (s.adapter === 'off' || (e && e.code === 'BLE_ADAPTER_OFF')) {
      out += '<div class="notice err">' + icon('bt') + '<div><b>' + t('home.bleOffTitle') + '</b><p>' + t('scan.bleOffText') + '</p>' +
        '<div class="actions"><button class="btn primary" data-act="retry">' + t('scan.bleOffAction') + '</button></div></div></div>';
    } else if (s.adapter === 'permissions_missing' || (e && e.code === 'BLE_PERMISSIONS_DENIED')) {
      out += '<div class="notice warn">' + icon('lock') + '<div><b>' + t('scan.permTitle') + '</b><p>' + t('scan.permText') + '</p>' +
        '<div class="actions"><button class="btn primary" data-act="retry">' + t('home.permAction') + '</button></div></div></div>';
    }
    if (s.lan === 'unavailable') {
      out += '<div class="notice warn">' + icon('wifi') + '<div><b>' + t('home.lanOffTitle') + '</b><p>' + t('scan.lanOffText') + '</p></div></div>';
    }
    return out ? '<div class="stack">' + out + '</div>' : '';
  }

  /* Field use: a WLED with no router raises its own network; the phone joins it without internet. */
  function accessPoint(s) {
    var a = s.scan.ap || {};
    return '<section class="section"><div class="section-h"><h3>' + t('scan.apTitle') + '</h3></div>' +
      '<div class="card form-card"><form data-form="ap" class="stack-form">' +
      '<label class="sr" for="apSsidNew">' + t('set.apSsid') + '</label>' +
      '<input id="apSsidNew" class="input" name="ssid" autocomplete="off" autocapitalize="off" spellcheck="false" value="' + esc(a.ssid == null ? AP_DEFAULT_SSID : a.ssid) + '">' +
      '<div class="inline-form"><label class="sr" for="apPass">' + t('scan.apPass') + '</label>' +
      '<input id="apPass" class="input" name="pass" type="password" autocomplete="off" placeholder="' + t('scan.apPassPlaceholder') + '" value="' + esc(a.pass || '') + '">' +
      '<button class="btn primary" type="submit"' + (a.busy ? ' disabled' : '') + '>' + (a.busy ? t('scan.connecting') : t('scan.apJoin')) + '</button></div></form>' +
      (a.error ? '<p class="form-err">' + esc(a.error) + '</p>' : '<p class="hint">' + t('scan.apHint') + '</p>') +
      '</div></section>';
  }

  function manual(s) {
    var m = s.scan.manual || {};
    var canWifiProbe = !m.busy && m.error && m.host;
    return '<section class="section"><div class="section-h"><h3>' + t('scan.manualTitle') + '</h3></div>' +
      '<div class="card form-card"><form data-form="probe" class="inline-form">' +
      '<label class="sr" for="wledHost">' + t('scan.manualLabel') + '</label>' +
      '<input id="wledHost" class="input" name="host" inputmode="url" autocomplete="off" autocapitalize="off" spellcheck="false" placeholder="192.168.1.90" value="' + esc(m.host || '') + '">' +
      '<button class="btn primary" type="submit"' + (m.busy ? ' disabled' : '') + '>' + (m.busy ? t('scan.checking') : t('scan.add')) + '</button></form>' +
      (m.error ? '<p class="form-err">' + esc(m.error) + '</p>' : '<p class="hint">' + t('scan.manualHint') + '</p>') +
      (canWifiProbe ? '<div class="mt-3"><button class="btn ghost block" data-act="probeWifi" data-arg="' + esc(m.host) + '">' + icon('pulse', 's') + t('scan.probeWifiBtn') + '</button></div>' : '') +
      '</div></section>';
  }

  function filterOthers(sc, others) {
    var q = (sc.query || '').trim().toLowerCase();
    return others.filter(function (f) {
      if (sc.hideWeak && f.rssi < -80) return false;
      if (sc.hideUnnamed && !(f.name && f.name.trim())) return false;
      if (!q) return true;
      var hay = [f.name || '', f.address || '', f.companyId || '', f.hint || '', (f.serviceUuids || []).join(' ')].join(' ').toLowerCase();
      return hay.indexOf(q) >= 0;
    });
  }

  function interceptSection(s, others) {
    var sc = s.scan;
    var filtered = filterOthers(sc, others);
    var html = '<section class="section"><div class="section-h"><h3>' + t('scan.interceptTitle') + '</h3>' +
      '<span class="badge">' + esc(String(others.length)) + '</span></div>' +
      '<div class="card form-card"><p class="hint" style="margin:0 0 10px">' + t('scan.interceptHint') + '</p>' +
      '<label class="sr" for="scanQuery">' + t('scan.filterPlaceholder') + '</label>' +
      '<input id="scanQuery" class="input" data-input="scanQuery" autocomplete="off" autocapitalize="off" spellcheck="false" placeholder="' + t('scan.filterPlaceholder') + '" value="' + esc(sc.query || '') + '">' +
      '<div class="chips wrap mt-2">' +
      '<button class="chip sm' + (sc.hideWeak ? ' on' : '') + '" data-act="toggleWeak" aria-pressed="' + (!!sc.hideWeak) + '">' + t('scan.filterWeak') + '</button>' +
      '<button class="chip sm' + (sc.hideUnnamed ? ' on' : '') + '" data-act="toggleUnnamed" aria-pressed="' + (!!sc.hideUnnamed) + '">' + t('scan.filterNamed') + '</button>' +
      '</div></div>';
    if (filtered.length) html += '<div class="stack mt-2">' + filtered.map(otherRow).join('') + '</div>';
    else html += '<div class="card form-card mt-2"><p class="hint" style="margin:0">' + (others.length ? t('scan.filterEmpty') : (sc.scanning ? t('scan.emptyScanning') : t('scan.othersEmpty'))) + '</p></div>';
    return html + '</section>';
  }

  function render(s) {
    var sc = s.scan;
    var compat = sc.found.filter(function (f) { return f.compatible; });
    var others = sc.found.filter(function (f) { return !f.compatible; });
    var html = '<header class="bar"><button class="ibtn" data-act="back" aria-label="' + t('common.back') + '">' + icon('back') + '</button>' +
      '<div class="bar-title"><h2>' + t('scan.title') + '</h2></div>' +
      '<button class="ibtn" data-act="retry" aria-label="' + t('scan.again') + '">' + icon('refresh') + '</button></header>';
    html += '<div class="radar' + (sc.scanning ? '' : ' idle') + '"><span class="radar-dot"></span>' +
      esc(sc.scanning ? t('scan.scanning') : t('scan.done', { n: compat.length })) + '</div>';
    html += notices(s);
    html += '<section class="section" style="margin-top:12px"><div class="section-h"><h3>' + t('scan.found') + '</h3></div>';
    if (compat.length) html += '<div class="stack">' + compat.map(foundRow).join('') + '</div>';
    else html += '<div class="card form-card"><p class="hint" style="margin:0">' + (sc.scanning ? t('scan.emptyScanning') : t('scan.emptyDone')) + '</p></div>';
    html += '</section>';
    html += accessPoint(s);
    html += manual(s);
    html += interceptSection(s, others);
    return '<section class="screen' + (s.dir === 'back' ? ' back' : '') + '">' + html + '</section>';
  }

  function addToList(d) {
    if (!S.s.devices[d.id]) S.s.order.push(d.id);
    S.s.devices[d.id] = d;
  }

  function addOne(addr) {
    var sc = S.s.scan;
    sc.adding[addr] = { busy: true };
    S.notify();
    B.call('device.add', { address: addr }).then(function (d) {
      delete sc.adding[addr];
      addToList(d);
      sc.found = sc.found.filter(function (f) { return f.address !== addr; });
      UI.toast(t('scan.added', { name: d.name }));
      S.notify();
    }).catch(function (e) {
      sc.adding[addr] = { error: e.code === 'DEVICE_BUSY_SINGLE_CONN' ? t('scan.busyRetry') : S.errText(e) };
      S.notify();
    });
  }

  var actions = {
    back: function () { S.back(); },
    retry: function () { start(); },
    add: function (addr) { addOne(addr); },
    toggleWeak: function () { S.s.scan.hideWeak = !S.s.scan.hideWeak; S.notify(); },
    toggleUnnamed: function () { S.s.scan.hideUnnamed = !S.s.scan.hideUnnamed; S.notify(); },
    dump: function (addr) { S.go('diag', { id: addr, mode: 'ble' }); },
    probeWifi: function (host) { S.go('diag', { id: host, mode: 'wifi' }); }
  };

  function submit(form) {
    var host = form.host.value.trim();
    var m = S.s.scan.manual = { host: host, busy: true };
    if (!host) { m.busy = false; m.error = t('scan.manualEmpty'); S.notify(); return; }
    S.notify();
    B.call('wled.probeHost', { host: host, add: true }).then(function (r) {
      S.s.scan.manual = {};
      addToList(r.device);
      UI.toast(r.added ? t('scan.addedWled', { name: r.device.name, ver: r.info.ver }) : t('scan.already'));
      S.notify();
    }).catch(function (e) {
      m.busy = false;
      m.error = e.code === 'WLED_HOST_UNREACHABLE' ? t('scan.manualUnreachable', { host: host }) : S.errText(e);
      S.notify();
    });
  }

  function submitAp(form) {
    var ssid = form.ssid.value.trim(), pass = form.pass.value;
    var a = S.s.scan.ap = { ssid: ssid, pass: pass, busy: true };
    if (!ssid) { a.busy = false; a.error = t('scan.apEmpty'); S.notify(); return; }
    S.notify();
    B.call('wled.connectAp', { ssid: ssid, passphrase: pass || undefined, add: true }).then(function (r) {
      S.s.scan.ap = {};
      if (r.device) addToList(r.device);
      UI.toast(r.added ? t('scan.apAdded', { name: r.device.name }) : t('home.apJoined', { ssid: ssid }));
      S.notify();
    }).catch(function (e) {
      a.busy = false;
      a.error = e.code === 'WLED_AP_CONNECT_FAILED' ? t('scan.apFailed', { ssid: ssid }) : S.errText(e);
      S.notify();
    });
  }

  G.screens.scan = { render: render, actions: actions, start: start, stop: stop, submit: submit, submitAp: submitAp };
})(window.G = window.G || {});
