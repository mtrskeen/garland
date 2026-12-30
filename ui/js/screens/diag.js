/* Screen 5: one-tap diagnostics and interactive intercept for unknown BLE & Wi-Fi garlands. */
(function (G) {
  'use strict';
  var U = G.util, S = G.store, B = G.bridge, UI = G.ui, icon = U.icon, esc = U.esc;
  var t = G.i18n.t;

  var REACTIONS = ['turned_on', 'changed_color', 'blinked', 'turned_off', 'other'];
  var sessionOpenMac = null;

  function cur() { return S.current(); }
  function targetId() { return cur().id; }
  function targetMode() {
    var c = cur();
    if (c.mode === 'wifi') return 'wifi';
    var d = S.s.devices[c.id];
    return d && S.isWifi(d) ? 'wled' : 'ble';
  }
  function dumpDeviceId() {
    return targetMode() === 'wifi' ? ('wifi:' + String(targetId() || '').toLowerCase()) : targetId();
  }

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

  function writableChars(gatt) {
    var out = [];
    if (!gatt || !gatt.services) return out;
    gatt.services.forEach(function (sv) {
      (sv.chars || []).forEach(function (ch) {
        if ((ch.props || []).indexOf('W') >= 0 || (ch.props || []).indexOf('WNR') >= 0) {
          out.push({ svc: sv.uuid, chr: ch.uuid, props: ch.props });
        }
      });
    });
    return out;
  }

  function selectDefaultChar(sess) {
    var dg = S.s.diag, list = writableChars(sess && sess.gatt);
    if (!list.length) { dg.selSvc = ''; dg.selChr = ''; return; }
    if (dg.selChr && list.some(function (x) { return x.chr === dg.selChr; })) return;
    var sug = (sess.classification && sess.classification.suggestedProbes) || [];
    var probes = sess.probes || [];
    for (var i = 0; i < sug.length; i++) {
      var pr = probes.filter(function (p) { return p.id === sug[i]; })[0];
      if (!pr || !pr.writeUuids) continue;
      for (var j = 0; j < list.length; j++) {
        if (pr.writeUuids.indexOf(String(list[j].chr).toLowerCase()) >= 0) {
          dg.selSvc = list[j].svc; dg.selChr = list[j].chr; return;
        }
      }
    }
    dg.selSvc = list[0].svc; dg.selChr = list[0].chr;
  }

  function classifierBlock(cls, extraMeta) {
    if (!cls) return '';
    var conf = cls.confidence || 'low';
    var badgeCls = conf === 'high' ? 'ok' : conf === 'medium' ? 'warn' : '';
    var html = '<div class="card mt-3"><div class="card-h"><h3>' + t('diag.classifier') + '</h3>' +
      '<span class="badge ' + badgeCls + '">' + esc(t('diag.conf_' + conf)) + '</span></div>' +
      '<div class="diag-pad"><div class="diag-guess">' + esc(cls.guessedFamily || t('diag.noClassifierMatch')) + '</div>' +
      (extraMeta ? '<div class="diag-meta">' + extraMeta + '</div>' : '') +
      (cls.reasons && cls.reasons.length ? '<ul class="diag-reasons">' + cls.reasons.map(function (r) { return '<li>' + esc(r) + '</li>'; }).join('') + '</ul>' : '') +
      '</div></div>';
    return html;
  }

  function deviceInfoBlock(info) {
    if (!info) return '';
    var rows = [];
    if (info.deviceName) rows.push([t('diag.devName'), info.deviceName]);
    if (info.manufacturer) rows.push([t('diag.manufacturer'), info.manufacturer]);
    if (info.modelNumber) rows.push([t('diag.model'), info.modelNumber]);
    if (info.firmwareRev) rows.push([t('diag.firmware'), info.firmwareRev, true]);
    if (info.hardwareRev) rows.push([t('diag.hardware'), info.hardwareRev, true]);
    if (info.softwareRev) rows.push([t('diag.software'), info.softwareRev, true]);
    if (info.serialNumber) rows.push([t('diag.serial'), info.serialNumber, true]);
    if (info.pnpId) rows.push(['PnP ID', info.pnpId, true]);
    if (info.appearance) rows.push([t('diag.appearance'), info.appearance, true]);
    if (!rows.length) return '';
    return '<div class="card mt-3"><div class="card-h"><h3>' + t('diag.deviceInfo') + '</h3></div>' + kv(rows) + '</div>';
  }

  function reactionBlock(dg, reactions) {
    var html = '<div class="card mt-3 diag-react-card"><div class="diag-pad">' +
      '<button class="btn primary big block" data-act="toggleReact">' + icon('bulb', 's') + t('diag.reactedBtn') + '</button>';
    if (dg.reactOpen) {
      html += '<div class="chips wrap mt-3">' + REACTIONS.map(function (k) {
        return '<button class="chip sm' + (dg.reactKind === k ? ' on' : '') + '" data-act="pickReact" data-arg="' + k + '" aria-pressed="' + (dg.reactKind === k) + '">' + t('diag.react_' + k) + '</button>';
      }).join('') + '</div>' +
      '<div class="field"><label for="diagReactNote">' + t('diag.reactNoteLabel') + '</label>' +
      '<input id="diagReactNote" class="input" data-input="diagReactNote" maxlength="200" placeholder="' + t('diag.reactNotePlaceholder') + '" value="' + esc(dg.reactNote || '') + '"></div>' +
      '<div class="mt-3"><button class="btn primary block" data-act="saveReact">' + icon('check', 's') + t('diag.reactSave') + '</button></div>';
    }
    if (reactions && reactions.length) {
      html += '<div class="diag-react-list mt-3">' + reactions.map(function (r) {
        return '<div class="diag-react-item"><b>' + esc(t('diag.react_' + (r.reaction || 'other'))) + '</b>' +
          (r.txHex ? '<span class="mono">' + esc((r.charUuid ? r.charUuid + ': ' : '') + r.txHex) + '</span>' : '') +
          (r.note ? '<span>' + esc(r.note) + '</span>' : '') + '</div>';
      }).join('') + '</div>';
    }
    return html + '</div></div>';
  }

  function probeBlock(dg, sess) {
    var wchars = writableChars(sess.gatt);
    if (!wchars.length) return '';
    var sug = (sess.classification && sess.classification.suggestedProbes) || [];
    var probes = (sess.probes || []).slice().sort(function (a, b) {
      var ia = sug.indexOf(a.id), ib = sug.indexOf(b.id);
      if (ia >= 0 && ib < 0) return -1;
      if (ib >= 0 && ia < 0) return 1;
      return ia - ib;
    });
    var visible = dg.allProbes ? probes : probes.slice(0, Math.max(2, sug.length || 2));

    var html = '<div class="card mt-3"><div class="card-h"><h3>' + t('diag.probesTitle') + '</h3></div><div class="diag-pad">' +
      '<div class="flabel">' + t('diag.targetChar') + '</div>' +
      '<div class="chips wrap mt-2">' + wchars.map(function (w) {
        var on = dg.selChr === w.chr;
        return '<button class="chip sm mono' + (on ? ' on' : '') + '" data-act="pickChar" data-arg="' + esc(w.svc + '|' + w.chr) + '" aria-pressed="' + on + '">' +
          esc(w.chr.toUpperCase()) + '</button>';
      }).join('') + '</div>';

    html += '<div class="probe-list mt-3">' + visible.map(function (pr) {
      var isSug = sug.indexOf(pr.id) >= 0;
      return '<div class="probe-row' + (isSug ? ' sug' : '') + '"><div class="probe-head"><b>' + esc(pr.name) + '</b>' +
        (isSug ? '<span class="badge ok">' + t('diag.suggested') + '</span>' : '') + '</div>' +
        '<div class="probe-btns">' + (pr.actions || []).map(function (a) {
          return '<button class="btn sm ghost" data-act="sendProbe" data-arg="' + esc(pr.id + ':' + a.action) + '"' + (dg.probeBusy ? ' disabled' : '') + '>' + esc(a.label) + '</button>';
        }).join('') + '</div></div>';
    }).join('') + '</div>';

    if (probes.length > visible.length || dg.allProbes) {
      html += '<button class="text-btn mt-2" data-act="toggleProbes">' + (dg.allProbes ? t('diag.lessProbes') : t('diag.moreProbes', { n: probes.length })) + '</button>';
    }

    html += '<form data-form="diagHex" class="inline-form mt-3">' +
      '<label class="sr" for="diagHex">' + t('diag.hexLabel') + '</label>' +
      '<input id="diagHex" class="input mono" data-input="diagHex" autocomplete="off" autocapitalize="off" spellcheck="false" placeholder="7E 00 04 F0 00 01 FF 00 EF" value="' + esc(dg.hex || '') + '">' +
      '<button class="btn primary" type="submit"' + (dg.probeBusy ? ' disabled' : '') + '>' + t('diag.sendHex') + '</button></form>' +
      '</div></div>';
    return html;
  }

  function gattTreeBlock(dg, gatt) {
    if (!gatt) return '';
    return '<div class="card mt-3"><div class="card-h"><h3>' + t('diag.gattTree', { mtu: gatt.mtu || 23 }) + '</h3></div><div class="tree">' +
      (gatt.services || []).map(function (sv) {
        return '<div class="svc"><div class="svc-uuid">' + esc(sv.uuid) + '</div>' + (sv.chars || []).map(function (c) {
          var canR = (c.props || []).indexOf('R') >= 0;
          var canW = (c.props || []).indexOf('W') >= 0 || (c.props || []).indexOf('WNR') >= 0;
          var picked = dg.selChr === c.uuid;
          var valLine = (c.valueHex || c.valueAscii)
            ? '<div class="chr-val">' + (c.valueAscii ? '<span class="chr-ascii">' + esc(c.valueAscii) + '</span>' : '') +
              (c.valueHex ? '<span class="mono muted">' + esc(c.valueHex) + '</span>' : '') + '</div>'
            : '';
          var tools = '';
          if (canR) tools += '<button class="chr-act" data-act="readChar" data-arg="' + esc(sv.uuid + '|' + c.uuid) + '">' + t('diag.readBtn') + '</button>';
          if (canW) tools += '<button class="chr-act' + (picked ? ' on' : '') + '" data-act="pickChar" data-arg="' + esc(sv.uuid + '|' + c.uuid) + '">' + (picked ? t('diag.selectedChar') : t('diag.writeBtn')) + '</button>';
          return '<div class="chr-wrap"><div class="chr"><span class="mono">' + esc(c.uuid) + (c.desc && c.desc.length ? ' · ' + esc(c.desc.join(', ')) : '') + '</span>' +
            '<span class="props">' + (c.props || []).map(function (p) { return '<i>' + esc(p) + '</i>'; }).join('') + '</span></div>' +
            valLine + (tools ? '<div class="chr-tools">' + tools + '</div>' : '') + '</div>';
        }).join('') + '</div>';
      }).join('') + '</div></div>';
  }

  function advBlock(a) {
    if (!a) return '';
    var rows = [
      ['MAC', a.mac, true], [t('diag.name'), a.name || '—'], ['RSSI', t('unit.dbm', { n: a.rssi || 0 })],
      ['Company ID', a.companyId || '—', true]
    ];
    if (a.serviceUuids && a.serviceUuids.length) rows.push(['Service UUID', a.serviceUuids.join(', ').toUpperCase(), true]);
    rows.push(['Service Data', a.serviceData || '—', true], ['Manufacturer', a.manufacturerData || '—', true], ['ScanRecord', a.scanRecordHex || '—', true]);
    if (a.classifier) rows.push({ why: a.classifier });
    return '<div class="card mt-3"><div class="card-h"><h3>' + t('diag.advertisement') + '</h3></div>' + kv(rows) + '</div>';
  }

  function wifiBlocks(dg, h) {
    var html = classifierBlock(h.classification, '<span class="mono">' + esc(h.host) + ' → ' + esc(h.resolvedIp) + '</span>');
    html += '<div class="card mt-3"><div class="card-h"><h3>' + t('diag.portsTitle') + '</h3></div><div class="diag-pad"><div class="chips wrap">' +
      (h.ports || []).map(function (p) {
        return '<span class="badge ' + (p.open ? 'ok' : '') + '">TCP ' + esc(String(p.port)) + ' · ' + esc(p.open ? t('diag.portOpen') : t('diag.portClosed')) + '</span>';
      }).join('') + '</div></div></div>';
    html += '<div class="card mt-3"><div class="card-h"><h3>' + t('diag.httpProbesTitle') + '</h3></div><div class="tree">' +
      (h.httpProbes || []).map(function (pr) {
        return '<div class="svc"><div class="chr"><span class="mono">' + esc(pr.path) + '</span><span class="badge ' + (pr.status >= 200 && pr.status < 400 ? 'ok' : '') + '">' +
          esc(pr.error ? t('diag.httpErr') : 'HTTP ' + pr.status) + '</span></div>' +
          (pr.server || pr.contentType ? '<div class="hint" style="margin:4px 0 0">' + esc([pr.server, pr.contentType].filter(Boolean).join(' · ')) + '</div>' : '') +
          (pr.preview ? '<pre class="http-pv mono">' + esc(pr.preview.slice(0, 600)) + '</pre>' : '') +
          (pr.error ? '<div class="hint" style="margin:4px 0 0">' + esc(pr.error) + '</div>' : '') + '</div>';
      }).join('') + '</div></div>';
    html += reactionBlock(dg, h.reactions || []);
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
    var id = targetId(), mode = targetMode(), d = s.devices[id], dg = s.diag;
    var name = mode === 'wifi' ? id : (d ? d.name : ((dg.session && dg.session.name) || (s.scan.found.filter(function (f) { return f.address === id; })[0] || {}).name || id));
    var title = mode === 'wled' ? t('diag.titleWled') : mode === 'wifi' ? t('diag.titleWifi') : t('diag.titleBle');
    var html = '<header class="bar"><button class="ibtn" data-act="back" aria-label="' + t('common.back') + '">' + icon('back') + '</button>' +
      '<div class="bar-title"><h2>' + title + '</h2><div class="bar-sub">' + esc(name) + '</div></div>' +
      '<button class="ibtn" data-act="share" aria-label="' + t('diag.share') + '">' + icon('share') + '</button></header>';
    html += '<div class="diag-cta"><button class="btn primary big block" data-act="capture"' + (dg.busy ? ' disabled' : '') + '>' + icon('copy') +
      (dg.busy ? t('diag.capturing') : mode === 'wled' ? t('diag.captureWled') : t('diag.capturePassport')) + '</button></div>';

    if (dg.error) {
      html += '<div class="notice err mt-3">' + icon('alert') + '<div><b>' + t('diag.sessionFailed') + '</b><p>' + esc(S.errText(dg.error)) + '</p>' +
        '<div class="actions"><button class="btn primary" data-act="retrySession">' + t('common.retry') + '</button></div></div></div>';
    } else if (mode === 'wled') {
      if (dg.dump && dg.deviceId === id) html += wledBlocks(dg.dump);
      else html += '<div class="card mt-3"><div class="log-empty">' + t('diag.loadingWled') + '</div></div>';
    } else if (mode === 'wifi') {
      if (dg.http && dg.deviceId === id) html += wifiBlocks(dg, dg.http);
      else html += '<div class="card mt-3"><div class="log-empty">' + t('diag.loadingWifi') + '</div></div>';
    } else {
      if (dg.session && dg.deviceId === id) {
        var sess = dg.session;
        var meta = '<span class="badge ok">' + t('diag.sessionLive') + '</span> <span class="badge mono">MTU ' + esc(String(sess.mtu || 23)) + '</span> ' +
          '<span class="badge">' + esc(t('diag.subCount', { n: (sess.subscribed || []).length })) + '</span>';
        html += classifierBlock(sess.classification, meta);
        html += deviceInfoBlock(sess.deviceInfo);
        html += probeBlock(dg, sess);
        html += reactionBlock(dg, sess.reactions || []);
        html += gattTreeBlock(dg, sess.gatt);
        html += advBlock(sess.advertisement);
      } else {
        html += '<div class="card mt-3"><div class="log-empty">' + t('diag.loadingBle') + '</div></div>';
      }
    }

    var logId = dumpDeviceId();
    var frames = dg.frames.filter(function (f) { return f.deviceId === logId || f.deviceId === id; });
    html += '<div class="card mt-3"><div class="card-h"><h3>' + (mode === 'wled' ? t('diag.logWled') : t('diag.logBle')) + '</h3><div class="tools">' +
      '<button class="ibtn" data-act="pauseLog" aria-label="' + (dg.paused ? t('diag.resume') : t('diag.pause')) + '">' + icon(dg.paused ? 'play' : 'pause', 's') + '</button>' +
      '<button class="ibtn" data-act="clearLog" aria-label="' + t('diag.clear') + '">' + icon('trash', 's') + '</button></div></div>' +
      '<div class="log" id="diagLog">' + (frames.length ? frames.map(function (f) { return frameHtml(f, false); }).join('') :
        '<div class="log-empty">' + t('diag.logEmpty') + '</div>') + '</div></div>';
    return '<section class="screen' + (s.dir === 'back' ? ' back' : '') + '">' + html + '</section>';
  }

  function enter() {
    var id = targetId(), mode = targetMode(), dg = S.s.diag;
    dg.deviceId = id; dg.mode = mode; dg.error = null; dg.session = null; dg.http = null; dg.dump = null;
    dg.selSvc = ''; dg.selChr = ''; dg.reactOpen = false; dg.reactNote = ''; dg.allProbes = false;
    if (G.sim && S.s.simulator) G.sim.setDiag(true);
    if (mode === 'wled') { capture(false); return; }
    if (mode === 'wifi') { openWifi(id); return; }
    openBle(id);
  }

  function openBle(id) {
    var dg = S.s.diag;
    dg.busy = true; dg.error = null; S.notify();
    B.call('diag.openSession', { deviceId: id }).then(function (sess) {
      if (targetId() !== id || cur().screen !== 'diag') {
        B.call('diag.closeSession', { deviceId: id }).catch(function () {});
        return;
      }
      sessionOpenMac = id;
      dg.busy = false; dg.session = sess; dg.deviceId = id;
      selectDefaultChar(sess);
      S.notify();
    }).catch(function (e) {
      dg.busy = false; dg.error = e; S.notify();
    });
  }

  function openWifi(host) {
    var dg = S.s.diag;
    dg.busy = true; dg.error = null; S.notify();
    B.call('diag.probeHttp', { host: host }).then(function (res) {
      if (targetId() !== host || cur().screen !== 'diag') return;
      dg.busy = false; dg.http = res; dg.deviceId = host; S.notify();
    }).catch(function (e) {
      dg.busy = false; dg.error = e; S.notify();
    });
  }

  function capture(copy) {
    var id = dumpDeviceId(), dg = S.s.diag;
    dg.busy = true; S.notify();
    return B.call('diag.captureDump', { deviceId: id }).then(function (dump) {
      dg.busy = false; dg.dump = dump; dg.deviceId = targetId();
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
    var id = targetId(), did = dumpDeviceId();
    if (f.deviceId !== id && f.deviceId !== did) return;
    var log = document.getElementById('diagLog');
    if (!log) return;
    var empty = log.querySelector('.log-empty');
    if (empty) empty.remove();
    log.insertAdjacentHTML('afterbegin', frameHtml(f, true));
    while (log.children.length > 200) log.removeChild(log.lastChild);
  }

  function leave() {
    if (G.sim) G.sim.setDiag(false);
    if (sessionOpenMac) {
      var mac = sessionOpenMac;
      sessionOpenMac = null;
      B.call('diag.closeSession', { deviceId: mac }).catch(function () {});
    }
    S.s.diag.dump = null; S.s.diag.session = null; S.s.diag.http = null;
    S.s.diag.deviceId = null; S.s.diag.busy = false; S.s.diag.error = null;
  }

  S.onScreenLeave(function (prev) {
    if (prev && prev.screen === 'diag') leave();
  });

  function sendProbeReq(params) {
    var dg = S.s.diag;
    dg.probeBusy = true; S.notify();
    B.call('diag.probeWrite', Object.assign({ deviceId: targetId(), serviceUuid: dg.selSvc, charUuid: dg.selChr }, params)).then(function () {
      dg.probeBusy = false; S.notify();
      UI.toast(t('diag.probeSent'));
    }).catch(function (e) {
      dg.probeBusy = false; S.notify(); UI.toast(S.errText(e));
    });
  }

  function submitHex(form) {
    var hex = (form.diagHex ? form.diagHex.value : S.s.diag.hex || '').trim();
    if (!hex) { UI.toast(t('diag.hexEmpty')); return; }
    S.s.diag.hex = hex;
    sendProbeReq({ hex: hex });
  }

  var actions = {
    back: function () { S.back(); },
    capture: function () { capture(true); },
    retrySession: function () { enter(); },
    share: function () {
      B.call('diag.captureDump', { deviceId: dumpDeviceId(), share: true }).then(function () {
        if (S.s.simulator) UI.toast(t('diag.shareSimHint'));
      }).catch(function (e) { UI.toast(S.errText(e)); });
    },
    pickChar: function (arg) {
      var parts = String(arg || '').split('|');
      S.s.diag.selSvc = parts[0] || ''; S.s.diag.selChr = parts[1] || '';
      S.notify();
    },
    readChar: function (arg) {
      var parts = String(arg || '').split('|');
      B.call('diag.readChar', { deviceId: targetId(), serviceUuid: parts[0] || '', charUuid: parts[1] || '' }).then(function (r) {
        var sess = S.s.diag.session;
        if (sess && sess.gatt && sess.gatt.services) {
          sess.gatt.services.forEach(function (sv) {
            (sv.chars || []).forEach(function (c) {
              if (c.uuid === parts[1]) { c.valueHex = r.hex || ''; c.valueAscii = r.ascii || ''; }
            });
          });
        }
        UI.toast(t('diag.readOk', { ch: String(parts[1] || '').toUpperCase() }));
        S.notify();
      }).catch(function (e) { UI.toast(S.errText(e)); });
    },
    sendProbe: function (arg) {
      var parts = String(arg || '').split(':');
      sendProbeReq({ probeId: parts[0], action: parts[1] || 'on' });
    },
    toggleProbes: function () { S.s.diag.allProbes = !S.s.diag.allProbes; S.notify(); },
    toggleReact: function () { S.s.diag.reactOpen = !S.s.diag.reactOpen; S.notify(); },
    pickReact: function (k) { S.s.diag.reactKind = k; S.notify(); },
    saveReact: function () {
      var dg = S.s.diag;
      B.call('diag.markReaction', { deviceId: dumpDeviceId(), reaction: dg.reactKind || 'turned_on', note: (dg.reactNote || '').trim() }).then(function (r) {
        if (dg.session) dg.session.reactions = r.reactions || [];
        if (dg.http) dg.http.reactions = r.reactions || [];
        dg.reactOpen = false; dg.reactNote = '';
        UI.toast(t('diag.reactSaved'));
        S.notify();
      }).catch(function (e) { UI.toast(S.errText(e)); });
    },
    pauseLog: function () { S.s.diag.paused = !S.s.diag.paused; S.notify(); },
    clearLog: function () {
      var id = targetId(), did = dumpDeviceId();
      S.s.diag.frames = S.s.diag.frames.filter(function (f) { return f.deviceId !== id && f.deviceId !== did; });
      S.notify();
    }
  };

  G.screens.diag = { render: render, actions: actions, appendFrame: appendFrame, enter: enter, capture: capture, leave: leave, submitHex: submitHex };
})(window.G = window.G || {});
