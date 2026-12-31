/* Boot, rendering, event delegation, ambient light and the API the Android host calls. */
(function (G) {
  'use strict';
  var U = G.util, S = G.store, B = G.bridge, UI = G.ui, t = G.i18n.t;
  var root = document.documentElement;
  var app, sheetWrap, sheetEl, glowEl;
  var lastKey = '', lastPanel = '', lastSheetKey = '', sheetDeferred = false;

  /* ---------- theme ---------- */
  var THEME_KEY = 'garland.theme';
  function initTheme() {
    if (root.hasAttribute('data-theme')) return; /* host (or preview canvas) decided */
    var t = 'dark';
    try { t = localStorage.getItem(THEME_KEY) || 'dark'; } catch (e) { /* storage disabled */ }
    root.setAttribute('data-theme', t === 'light' ? 'light' : 'dark');
  }
  function setTheme(t) {
    root.setAttribute('data-theme', t === 'light' ? 'light' : 'dark');
    try { localStorage.setItem(THEME_KEY, t); } catch (e) { /* storage disabled */ }
    S.notify();
  }

  /* ---------- ambient light ---------- */
  var glowOff = null;
  function setGlow(rgb) {
    if (!glowEl) return;
    if (!rgb) { if (glowOff !== true) { glowEl.classList.add('off'); glowOff = true; } return; }
    root.style.setProperty('--glow-rgb', U.rgbStr(rgb));
    if (glowOff !== false) { glowEl.classList.remove('off'); glowOff = false; }
  }
  function glowFor(s) {
    var c = S.current();
    if (c.screen === 'home') return S.averageLight();
    if (c.screen === 'control') return c.kind === 'group' ? S.groupLight(c.id) : (s.devices[c.id] ? S.deviceLight(s.devices[c.id]) : null);
    if (c.screen === 'diag' && s.devices[c.id]) return S.deviceLight(s.devices[c.id]);
    return S.averageLight();
  }

  /* ---------- render ---------- */
  function keepScroll(container) {
    return U.$$('.chips, .members, .log, .swatches', container).map(function (el) { return [el.scrollLeft, el.scrollTop]; });
  }
  function restoreScroll(container, saved) {
    var els = U.$$('.chips, .members, .log, .swatches', container);
    if (els.length !== saved.length) return;
    els.forEach(function (el, i) { el.scrollLeft = saved[i][0]; el.scrollTop = saved[i][1]; });
  }

  function render(s) {
    if (!s.ready) return;
    var c = S.current();
    var scr = G.screens[c.screen];
    var key = c.screen + '|' + (c.kind || '') + '|' + (c.id || '') + '|' + s.stack.length;
    var navigated = key !== lastKey;

    var ae = document.activeElement;
    var isField = ae && (ae.tagName === 'INPUT' || ae.tagName === 'TEXTAREA');
    var focus = isField && ae.id ? { id: ae.id, v: ae.value, a: ae.selectionStart, b: ae.selectionEnd } : null;
    var editingScan = !navigated && c.screen === 'scan' && isField && app.contains(ae);

    if (editingScan && G.screens.scan && G.screens.scan.patchLists && G.screens.scan.patchLists()) {
      /* Preserve active form inputs on scan screen without rebuilding innerHTML. */
    } else {
      var saved = navigated ? [] : keepScroll(app);
      app.innerHTML = scr.render(s);
      var screenEl = app.firstElementChild;
      if (navigated && screenEl) screenEl.classList.add('anim');
      var panel = app.querySelector('.panel');
      var panelKey = key + '|' + (panel ? panel.getAttribute('data-panel') : '');
      if (panel && panelKey !== lastPanel && !navigated) panel.classList.add('anim');
      lastPanel = panelKey;
      if (!navigated) restoreScroll(app, saved);
    }

    var sheetHtml = G.screens.sheet.render(s);
    var sheetKey = s.sheet ? (s.sheet.kind + '|' + (s.sheet.id || '')) : '';
    if (sheetHtml) {
      var editingSheet = sheetKey === lastSheetKey && sheetWrap.classList.contains('open') && isField && sheetEl.contains(ae);
      if (editingSheet) {
        sheetDeferred = true;
      } else {
        sheetDeferred = false;
        var sSaved = keepScroll(sheetEl), top = sheetEl.scrollTop;
        sheetEl.innerHTML = sheetHtml;
        restoreScroll(sheetEl, sSaved);
        sheetEl.scrollTop = top;
        sheetWrap.classList.add('open');
        sheetWrap.setAttribute('aria-hidden', 'false');
        lastSheetKey = sheetKey;
      }
    } else if (sheetWrap.classList.contains('open')) {
      sheetWrap.classList.remove('open');
      sheetWrap.setAttribute('aria-hidden', 'true');
      lastSheetKey = '';
      sheetDeferred = false;
    }

    if (focus && !editingScan) {
      var el = document.getElementById(focus.id);
      if (el && el !== document.activeElement) { el.value = focus.v; el.focus(); try { el.setSelectionRange(focus.a, focus.b); } catch (e) { /* not a text input */ } }
    }

    fixWheels();
    setGlow(glowFor(s));
    onScroll();

    if (navigated) {
      lastKey = key;
      if (c.screen === 'scan') G.screens.scan.start();
      if (c.screen === 'diag') G.screens.diag.enter();
    }
  }

  /* The wheel's size depends on the viewport; place the thumb after layout. */
  function fixWheels() {
    U.$$('[data-wheel]').forEach(function (w) {
      var h = +w.getAttribute('data-h'), sat = +w.getAttribute('data-s');
      UI.placeWheelThumb(w, h, sat, U.hsv2rgb(h, sat, 1));
    });
  }

  function onScroll() {
    var bar = app && app.querySelector('.bar');
    if (bar) bar.classList.toggle('stuck', window.scrollY > 4);
  }

  /* ---------- events ---------- */
  function handlerFor(el) {
    var act = el.getAttribute('data-act');
    var inSheet = !!el.closest('.sheet');
    var primary = inSheet ? G.screens.sheet.actions : G.screens[S.current().screen].actions;
    return primary[act] || G.screens.sheet.actions[act] || null;
  }

  function bindEvents() {
    document.addEventListener('click', function (e) {
      var el = e.target.closest('[data-act]');
      if (!el || el.disabled) return;
      var fn = handlerFor(el);
      if (fn) { e.preventDefault(); fn(el.getAttribute('data-arg'), el); }
    });
    document.addEventListener('submit', function (e) {
      var f = e.target;
      if (f.getAttribute('data-form') === 'probe') { e.preventDefault(); G.screens.scan.submit(f); }
      if (f.getAttribute('data-form') === 'ap') { e.preventDefault(); G.screens.scan.submitAp(f); }
      if (f.getAttribute('data-form') === 'diagHex') { e.preventDefault(); G.screens.diag.submitHex(f); }
    });
    document.addEventListener('change', function (e) {
      if (e.target.hasAttribute && e.target.hasAttribute('data-change')) G.screens.sheet.change(e.target);
    });
    document.addEventListener('input', function (e) {
      var el = e.target;
      if (!el || !el.getAttribute) return;
      if (el.getAttribute('data-change') === 'groupName' && S.s.sheet && S.s.sheet.draft) {
        S.s.sheet.draft.name = el.value;
        var btn = sheetEl.querySelector('[data-act="saveGroup"]');
        if (btn) btn.disabled = !(el.value.trim() && S.s.sheet.draft.members.length);
      }
      var inp = el.getAttribute('data-input');
      if (inp === 'scanQuery') {
        S.s.scan.query = el.value;
        if (!(G.screens.scan && G.screens.scan.patchLists && G.screens.scan.patchLists())) S.notify();
      }
      else if (inp === 'apSsidNew') { S.s.scan.ap = S.s.scan.ap || {}; S.s.scan.ap.ssid = el.value; }
      else if (inp === 'apPass') { S.s.scan.ap = S.s.scan.ap || {}; S.s.scan.ap.pass = el.value; }
      else if (inp === 'wledHost') { S.s.scan.manual = S.s.scan.manual || {}; S.s.scan.manual.host = el.value; }
      else if (inp === 'sheetDraft' && S.s.sheet && el.id) {
        S.s.sheet.draftVals = S.s.sheet.draftVals || {};
        S.s.sheet.draftVals[el.id] = el.value;
      }
      else if (inp === 'diagHex') { S.s.diag.hex = el.value; }
      else if (inp === 'diagReactNote') { S.s.diag.reactNote = el.value; }
    });
    document.addEventListener('focusout', function (e) {
      if (sheetDeferred && e.target && (e.target.tagName === 'INPUT' || e.target.tagName === 'TEXTAREA') && sheetEl.contains(e.target)) {
        sheetDeferred = false;
        setTimeout(function () { S.notify(); }, 0);
      }
    });
    sheetWrap.querySelector('.sheet-scrim').addEventListener('click', function () { S.back(); });
    document.addEventListener('keydown', function (e) { if (e.key === 'Escape') S.back(); });
    window.addEventListener('scroll', onScroll, { passive: true });
    window.addEventListener('resize', fixWheels);
    B.on('bridge.error', function (p) { UI.toast(S.errText(p.error)); });
  }

  function resetRuntimeState() {
    S.s.sheet = null;
    S.s.stack = [{ screen: 'home' }];
    S.s.scan = { found: [], seen: {}, scanning: false, error: null, adding: {}, query: '', hideWeak: false, hideUnnamed: false };
    S.s.diag = { deviceId: null, mode: 'ble', session: null, http: null, frames: [], paused: false, dump: null, busy: false, error: null, selSvc: '', selChr: '', hex: '', probeBusy: false, reactOpen: false, reactKind: 'turned_on', reactNote: '' };
    S.s.partial = {};
    S.s.groupState = {};
    S.s.apSsid = null;
    S.s.customSwatches = [];
    S.s.scenePack = null;
    S.s.appUpdate = null;
    S.s.updateBannerDismissed = false;
    lastKey = '';
    lastSheetKey = '';
    sheetDeferred = false;
  }

  function leaveCurrent() {
    var cur = S.current();
    if (cur.screen === 'scan') G.screens.scan.stop();
    if (cur.screen === 'diag') G.screens.diag.leave();
  }

  function enterDemo() {
    if (!G.sim || S.s.simulator) return;
    leaveCurrent();
    if (typeof G.sim.reset === 'function') G.sim.reset();
    B.enterDemo(G.sim);
    resetRuntimeState();
    S.bootstrap().then(function () { UI.toast(t('demo.entered')); }).catch(function (e) { UI.toast(S.errText(e)); });
  }

  function exitDemo() {
    if (!S.s.simulator || !B.hasNative()) return;
    leaveCurrent();
    if (G.sim && typeof G.sim.stop === 'function') G.sim.stop();
    if (!B.exitDemo()) return;
    S.s.simulator = false;
    resetRuntimeState();
    S.bootstrap().then(function () { UI.toast(t('demo.exited')); }).catch(function (e) { UI.toast(S.errText(e)); });
  }

  /* ---------- boot ---------- */
  function boot() {
    app = document.getElementById('app');
    sheetWrap = document.getElementById('sheet');
    sheetEl = sheetWrap.querySelector('.sheet');
    glowEl = document.querySelector('.glow');
    G.i18n.setLocale(navigator.languages || [navigator.language]);
    initTheme();
    bindEvents();
    S.subscribe(render);

    var forceSim = /[?&]sim=1/.test(location.search);
    function go() {
      S.bootstrap().catch(function (e) {
        app.innerHTML = '<section class="screen"><div class="empty"><h2>' + t('app.startFailed') + '</h2><p>' + U.esc(S.errText(e)) + '</p></div></section>';
      });
    }
    if (!forceSim && B.attachNative()) { go(); return; }
    /* Give the host a moment to hand over a WebMessagePort; otherwise run the offline simulator.
       If the native WebMessagePort arrives later (>120 ms), switch away from simulator and re-bootstrap. */
    var booted = false;
    B.on('bridge.ready', function () {
      if (forceSim || B.isManualDemo()) return;
      booted = true;
      if (G.sim) {
        if (typeof G.sim.stop === 'function') G.sim.stop();
        else G.sim.setDiag(false);
      }
      S.s.simulator = false;
      resetRuntimeState();
      go();
    });
    setTimeout(function () {
      if (booted) return;
      booted = true;
      if (G.sim) B.useSimulator(G.sim);
      go();
    }, forceSim ? 0 : 120);
  }

  G.app = { setGlow: setGlow, setTheme: setTheme, enterDemo: enterDemo, exitDemo: exitDemo };

  /* Called by the Android host: back button (returns false when the app should close), theme,
     language and system bar insets. */
  window.GarlandUI = {
    back: function () { return S.back(); },
    setTheme: setTheme,
    setLocale: function (tag) { G.i18n.setLocale([tag]); S.notify(); },
    /* Edge-to-edge WebView: the host passes system bar heights in CSS pixels. */
    setInsets: function (top, bottom) {
      root.style.setProperty('--android-inset-top', (+top || 0) + 'px');
      root.style.setProperty('--android-inset-bottom', (+bottom || 0) + 'px');
    }
  };

  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', boot);
  else boot();
})(window.G = window.G || {});
