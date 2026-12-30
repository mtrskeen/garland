/* Screen 5: one-tap diagnostics — BLE GATT dump or WLED /json snapshot, plus the live frame log. */
(function (G) {
  'use strict';
  var U = G.util, S = G.store, B = G.bridge, UI = G.ui, icon = U.icon, esc = U.esc;
  var t = G.i18n.t;

  function targetId() { return S.current().id; }

  function time(ts) {
    var d = new Date(ts);
    function p(n, w) { n = String(n); while (n.length < (w || 2)) n = '0' + n; return n; }
    return p(d.getHours()) + ':' + p(d.getMinutes()) + ':' + p(d.getSeconds()) + '.' + p(d.getMilliseconds(), 3);
  }

  function frameHtml(f, fresh) {
    return '<div class="frame' + (fresh ? ' new' : '') + '"><time>' + time(f.ts) + '</time>' +
      '<span class="dir ' + (f.dir === 'TX' ? 'tx' : 'rx') + '">' + esc(f.dir) + '</span>' +
      '<span class="ch">' + esc(f.char) + '</span>' +
      '<span class="hex">' + esc(f.hex) + '</span>' + (f.note ? '<span class="note">' + esc(f.note) + '</span>' : '') + '</div>';
  }

  function kv(rows) {
    return '<dl class="kv">' + rows.map(function (r) {
      if (r.why) return '<div class="why">' + esc(r.why) + '</div>';
      return '<dt>' + esc(r[0]) + '</dt><dd' + (r[2] ? ' class="mono"' : '') + '>' + esc(r[1]) + '</dd>';
    }).join('') + '</dl>';
  }

  function uptime(sec) {
    var h = Math.floor(sec / 3600), d = Math.floor(h / 24);
    return d ? t('diag.uptimeDays', { d: d, h: h % 24 }) : t('diag.uptimeHours', { h: h, m: Math.floor((sec % 3600) / 60) });
  }

  function bleBlocks(dump) {
    var a = dump.advertisement, g = dump.gatt;
    var html = '<div class="card mt-3"><div class="card-h"><h3>' + t('diag.advertisement') + '</h3></div>' + kv([
      ['MAC', a.mac, true], [t('diag.name'), a.name || '—'], ['RSSI', t('unit.dbm', { n: a.rssi })], ['Company ID', a.companyId, true],
      ['Service Data', a.serviceData, true], ['Manufacturer', a.manufacturerData, true], ['ScanRecord', a.scanRecordHex, true],
      { why: a.classifier || t('diag.noClassifierMatch') }
    ]) + '</div>';
    html += '<div class="card mt-3"><div class="card-h"><h3>' + t('diag.gattTree', { mtu: g.mtu }) + '</h3></div><div class="tree">' + g.services.map(function (sv) {
      return '<div class="svc"><div class="svc-uuid">' + esc(sv.uuid) + '</div>' + sv.chars.map(function (c) {
        return '<div class="chr"><span class="mono">' + esc(c.uuid) + (c.desc ? ' · ' + esc(c.desc.join(', ')) : '') + '</span><span class="props">' +
          c.props.map(function (p) { return '<i>' + esc(p) + '</i>'; }).join('') + '</span></div>';
      }).join('') + '</div>';
    }).join('') + '</div></div>';
    return html;
  }

  function wledBlocks(dump) {
    var dv = dump.device, inf = dump.info, st = dump.state || {};
    var html = '<div class="card mt-3"><div class="card-h"><h3>' + t('diag.network') + '</h3></div>' + kv([
      ['IP', dv.ip, true], [t('diag.hostname'), dv.host, true], ['WebSocket', dv.websocket === 'live' ? t('diag.wsLive') : t('diag.wsClosed')], ['MAC', inf.mac, true]
    ]) + '</div>';
    html += '<div class="card mt-3"><div class="card-h"><h3>/json/info</h3></div>' + kv([
      [t('diag.firmware'), 'WLED ' + inf.ver], [t('diag.platform'), String(inf.arch).toUpperCase()], [t('diag.leds'), String(inf.leds.count)],
      ['FPS', String(inf.leds.fps)], ['Wi-Fi', inf.wifi.signal + '% · ' + t('unit.dbm', { n: inf.wifi.rssi })], [t('diag.uptime'), uptime(inf.uptime)],
      [t('diag.freeMemory'), t('unit.kb', { n: Math.round(inf.freeheap / 1024) })]
    ]) + '</div>';
    html += '<div class="card mt-3"><div class="card-h"><h3>/json/state</h3></div><div class="tree mono" style="overflow-wrap:anywhere">' + esc(JSON.stringify(st)) + '</div></div>';
    if (dump.cfg) html += '<div class="card mt-3"><div class="card-h"><h3>/json/cfg</h3></div><div class="tree mono" style="overflow-wrap:anywhere">' + esc(JSON.stringify(dump.cfg)) + '</div></div>';
    return html;
  }

  function render(s) {
    var id = targetId(), d = s.devices[id], dg = s.diag;
    var wled = d && S.isWifi(d);
    var name = d ? d.name : ((s.scan.found.filter(function (f) { return f.address === id; })[0] || {}).name || id);
    var html = '<header class="bar"><button class="ibtn" data-act="back" aria-label="' + t('common.back') + '">' + icon('back') + '</button>' +
      '<div class="bar-title"><h2>' + (wled ? t('diag.titleWled') : t('diag.titleBle')) + '</h2><div class="bar-sub">' + esc(name) + '</div></div>' +
      '<button class="ibtn" data-act="share" aria-label="' + t('diag.share') + '">' + icon('share') + '</button></header>';
    html += '<div class="diag-cta"><button class="btn primary big block" data-act="capture"' + (dg.busy ? ' disabled' : '') + '>' + icon('copy') +
      (dg.busy ? t('diag.capturing') : wled ? t('diag.captureWled') : t('diag.captureBle')) + '</button></div>';
    if (dg.dump && dg.deviceId === id) html += dg.dump.schema.indexOf('wled') >= 0 ? wledBlocks(dg.dump) : bleBlocks(dg.dump);
    else html += '<div class="card mt-3"><div class="log-empty">' + (wled ? t('diag.loadingWled') : t('diag.loadingBle')) + '</div></div>';
    var frames = dg.frames.filter(function (f) { return f.deviceId === id; });
    html += '<div class="card mt-3"><div class="card-h"><h3>' + (wled ? t('diag.logWled') : t('diag.logBle')) + '</h3><div class="tools">' +
      '<button class="ibtn" data-act="pauseLog" aria-label="' + (dg.paused ? t('diag.resume') : t('diag.pause')) + '">' + icon(dg.paused ? 'play' : 'pause', 's') + '</button>' +
      '<button class="ibtn" data-act="clearLog" aria-label="' + t('diag.clear') + '">' + icon('trash', 's') + '</button></div></div>' +
      '<div class="log" id="diagLog">' + (frames.length ? frames.map(function (f) { return frameHtml(f, false); }).join('') :
        '<div class="log-empty">' + t('diag.logEmpty') + '</div>') + '</div></div>';
    return '<section class="screen' + (s.dir === 'back' ? ' back' : '') + '">' + html + '</section>';
  }

  function capture(copy) {
    var id = targetId(), dg = S.s.diag;
    dg.busy = true; S.notify();
    return B.call('diag.captureDump', { deviceId: id }).then(function (dump) {
      dg.busy = false; dg.dump = dump; dg.deviceId = id;
      S.notify();
      if (copy) {
        var json = JSON.stringify(dump, null, 2);
        copyText(json).then(function () { UI.toast(t('diag.copied', { size: (json.length / 1024).toLocaleString(G.i18n.locale(), { minimumFractionDigits: 1, maximumFractionDigits: 1 }) })); },
          function () { UI.toast(t('diag.copyFailed')); });
      }
      return dump;
    }).catch(function (e) { dg.busy = false; S.notify(); UI.toast(S.errText(e)); });
  }

  function copyText(text) {
    if (window.GarlandNative && typeof window.GarlandNative.copyText === 'function') {
      try { window.GarlandNative.copyText(text); return Promise.resolve(); } catch (e) { /* fallback */ }
    }
    if (navigator.clipboard && navigator.clipboard.writeText) return navigator.clipboard.writeText(text).catch(function () { return legacyCopy(text); });
    return legacyCopy(text);
  }
  function legacyCopy(text) {
    return new Promise(function (resolve, reject) {
      var ta = document.createElement('textarea');
      ta.value = text; ta.setAttribute('readonly', ''); ta.style.position = 'fixed'; ta.style.opacity = '0';
      document.body.appendChild(ta); ta.select();
      var ok = false;
      try { ok = document.execCommand('copy'); } catch (e) { ok = false; }
      document.body.removeChild(ta);
      if (ok) resolve(); else reject();
    });
  }

  function appendFrame(f) {
    if (f.deviceId !== targetId()) return;
    var log = document.getElementById('diagLog');
    if (!log) return;
    var empty = log.querySelector('.log-empty');
    if (empty) empty.remove();
    log.insertAdjacentHTML('afterbegin', frameHtml(f, true));
    while (log.children.length > 50) log.removeChild(log.lastChild);
  }

  function leave() {
    if (G.sim) G.sim.setDiag(false);
    S.s.diag.dump = null;
    S.s.diag.deviceId = null;
    S.s.diag.busy = false;
  }

  S.onScreenLeave(function (prev) {
    if (prev && prev.screen === 'diag') leave();
  });

  var actions = {
    back: function () { S.back(); },
    capture: function () { capture(true); },
    share: function () {
      /* Native core opens the Android share sheet when share: true is passed. */
      B.call('diag.captureDump', { deviceId: targetId(), share: true }).then(function () {
        if (S.s.simulator) UI.toast(t('diag.shareSimHint'));
      }).catch(function (e) { UI.toast(S.errText(e)); });
    },
    pauseLog: function () { S.s.diag.paused = !S.s.diag.paused; S.notify(); },
    clearLog: function () { var id = targetId(); S.s.diag.frames = S.s.diag.frames.filter(function (f) { return f.deviceId !== id; }); S.notify(); }
  };

  G.screens.diag = { render: render, actions: actions, appendFrame: appendFrame, capture: capture, leave: leave };
})(window.G = window.G || {});
