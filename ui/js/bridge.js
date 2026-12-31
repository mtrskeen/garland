/* Bridge API client (docs/functional-spec.md, Bridge API section).
   Transports, in order: window.GarlandBridge (WebViewCompat.addWebMessageListener),
   a WebMessagePort handed over with the "garland:port" message, or the built-in
   offline simulator when no native bridge exists (browser, preview, screenshots). */
(function (G) {
  'use strict';

  var METHODS = [
    'app.getBootstrap',
    'discovery.startScan', 'discovery.stopScan',
    'wled.probeHost', 'wled.connectAp', 'wled.disconnectAp', 'wled.openNativeSettings',
    'device.add', 'device.remove', 'device.rename',
    'device.connect', 'device.disconnect',
    'device.setPower', 'device.setBrightness', 'device.setColor', 'device.setCct',
    'device.setScene', 'device.setPalette', 'device.setPreset', 'device.setSegments',
    'device.setHardwareMic', 'device.setConfig', 'device.probeRawChannel',
    'group.save', 'group.delete', 'group.apply',
    'favorite.save', 'favorite.delete', 'favorite.apply',
    'diag.captureDump', 'diag.openSession', 'diag.closeSession',
    'diag.readChar', 'diag.probeWrite', 'diag.markReaction', 'diag.probeHttp',
    'scenepack.get', 'scenepack.import', 'scenepack.updateUrl',
    'scenepack.reset', 'scenepack.savePalette', 'scenepack.deletePalette',
    'app.checkUpdate', 'app.installUpdate'
  ];

  var EVENTS = [
    'ble.adapterState', 'lan.networkState', 'scan.discovered', 'device.connectionChanged',
    'device.stateChanged', 'device.catalogLoaded', 'group.partialFailure', 'diag.frame'
  ];

  var ERROR_CODES = [
    'BLE_ADAPTER_OFF', 'BLE_PERMISSIONS_DENIED', 'MIC_PERMISSION_DENIED', 'LAN_UNAVAILABLE', 'WLED_HOST_UNREACHABLE', 'WLED_AP_CONNECT_FAILED',
    'DEVICE_NOT_FOUND', 'DEVICE_DISCONNECTED',
    'DEVICE_BUSY_SINGLE_CONN', 'GATT_DISCOVERY_FAILED', 'GATT_WRITE_FAILED', 'GATT_TIMEOUT',
    'UNSUPPORTED_CAPABILITY', 'INVALID_PARAMS'
  ];

  /* UI-side coalescing window; the native queue additionally honours each device's minWriteIntervalMs. */
  var COALESCE_MS = 50;
  var TIMEOUT_MS = 10000;
  var METHOD_TIMEOUTS = {
    'wled.connectAp': 40000,
    'diag.openSession': 25000,
    'diag.probeHttp': 15000,
    'scenepack.updateUrl': 20000,
    'app.checkUpdate': 20000,
    'app.installUpdate': 100000
  };

  var transport = null;
  var nativeTransport = null;
  var manualDemo = false;
  var pending = {};
  var seq = 0;
  var listeners = {};
  var stats = { inputs: 0, sent: 0 };

  function emit(name, payload) {
    (listeners[name] || []).forEach(function (fn) {
      try { fn(payload); } catch (e) { setTimeout(function () { throw e; }); }
    });
  }

  function on(name, fn) { (listeners[name] = listeners[name] || []).push(fn); }

  function deliver(raw) {
    var msg;
    try { msg = typeof raw === 'string' ? JSON.parse(raw) : raw; } catch (e) { return; }
    if (!msg) return;
    if (msg.id && pending[msg.id]) {
      var p = pending[msg.id];
      delete pending[msg.id];
      clearTimeout(p.timer);
      if (msg.ok) p.resolve(msg.data || {});
      else p.reject(msg.error || { code: 'GATT_WRITE_FAILED', message: '' });
    } else if (msg.event) {
      emit(msg.event, msg.payload || {});
    }
  }

  function cancelPending() {
    Object.keys(pending).forEach(function (id) {
      clearTimeout(pending[id].timer);
      delete pending[id];
    });
    Object.keys(slots).forEach(function (k) {
      clearTimeout(slots[k].timer);
      delete slots[k];
    });
  }

  function attachNative() {
    var nb = window.GarlandBridge;
    if (!nb || typeof nb.postMessage !== 'function') return false;
    nativeTransport = { kind: 'native', send: function (s) { nb.postMessage(s); } };
    if (!manualDemo) transport = nativeTransport;
    var handler = function (e) { if (transport === nativeTransport) deliver(e && e.data !== undefined ? e.data : e); };
    if (typeof nb.addEventListener === 'function') nb.addEventListener('message', handler);
    else nb.onmessage = handler;
    return true;
  }

  window.addEventListener('message', function (e) {
    if (e.data !== 'garland:port' || !e.ports || !e.ports[0]) return;
    var port = e.ports[0];
    var pt = { kind: 'port', send: function (s) { port.postMessage(s); } };
    nativeTransport = pt;
    port.onmessage = function (ev) { if (transport === pt) deliver(ev.data); };
    if (!manualDemo) {
      transport = pt;
      emit('bridge.ready', { kind: 'port' });
    }
  });

  function useSimulator(sim) {
    var st = { kind: 'sim', send: function (s) { sim.receive(s, function (raw) { if (transport === st) deliver(raw); }); } };
    transport = st;
  }

  function enterDemo(sim) {
    manualDemo = true;
    cancelPending();
    useSimulator(sim);
  }

  function exitDemo() {
    if (!nativeTransport) return false;
    manualDemo = false;
    cancelPending();
    transport = nativeTransport;
    return true;
  }

  function call(method, params) {
    return new Promise(function (resolve, reject) {
      if (METHODS.indexOf(method) < 0) {
        reject({ code: 'INVALID_PARAMS', message: 'unknown method ' + method });
        return;
      }
      if (!transport) {
        reject({ code: 'DEVICE_DISCONNECTED', message: 'bridge not ready' });
        return;
      }
      var id = 'req_' + (++seq);
      var timeoutMs = METHOD_TIMEOUTS[method] || TIMEOUT_MS;
      pending[id] = {
        resolve: resolve, reject: reject,
        timer: setTimeout(function () {
          delete pending[id];
          reject({ code: 'GATT_TIMEOUT', message: method });
        }, timeoutMs)
      };
      stats.sent++;
      transport.send(JSON.stringify({ id: id, method: method, params: params || {} }));
    });
  }

  /* Coalescable setter: keeps only the latest value per key, sends at most once per COALESCE_MS,
     and sends the final value at once when params.commit is true (finger released). */
  var slots = {};
  function set(method, params, key) {
    stats.inputs++;
    key = key || method + '|' + (params.deviceId || params.groupId || '') + '|' + (params.action || '');
    var s = slots[key] || (slots[key] = { last: 0, timer: 0, params: null, method: method });
    s.params = params;
    s.method = method;
    var now = Date.now();
    if (params.commit) {
      clearTimeout(s.timer);
      flush(key);
      return;
    }
    if (s.timer) return;
    var wait = s.last + COALESCE_MS - now;
    if (wait <= 0) flush(key);
    else s.timer = setTimeout(function () { flush(key); }, wait);
  }

  function flush(key) {
    var s = slots[key];
    if (!s || !s.params) return;
    s.timer = 0;
    s.last = Date.now();
    var p = s.params;
    s.params = null;
    call(s.method, p).catch(function (err) { emit('bridge.error', { method: s.method, params: p, error: err }); });
  }

  G.bridge = {
    METHODS: METHODS, EVENTS: EVENTS, ERROR_CODES: ERROR_CODES, COALESCE_MS: COALESCE_MS,
    attachNative: attachNative, useSimulator: useSimulator,
    enterDemo: enterDemo, exitDemo: exitDemo,
    hasNative: function () { return !!nativeTransport; },
    isManualDemo: function () { return manualDemo; },
    call: call, set: set, on: on, emit: emit, stats: stats,
    kind: function () { return transport ? transport.kind : 'none'; }
  };
})(window.G = window.G || {});
