/* UI building blocks and the gesture engine for sliders and the colour wheel. */
(function (G) {
  'use strict';
  var U = G.util, icon = U.icon, esc = U.esc, t = G.i18n.t;

  function toggle(on, act, arg, label, disabled) {
    return '<button class="tgl" role="switch" aria-checked="' + (!!on) + '" aria-label="' + esc(label) + '" data-act="' + act + '"' +
      (arg != null ? ' data-arg="' + esc(arg) + '"' : '') + (disabled ? ' disabled' : '') + '></button>';
  }

  function luminance(c) { return (0.2126 * c.r + 0.7152 * c.g + 0.0722 * c.b) / 255; }

  /* o: kind, arg, value, min, max, label, icon, unit, fill {r,g,b}, track (css), thin, disabled, step */
  function slider(o) {
    var min = o.min == null ? 0 : o.min, max = o.max == null ? 100 : o.max;
    var f = (U.clamp(o.value, min, max) - min) / (max - min);
    var cls = 'slider' + (o.thin ? ' thin' : '') + (o.track ? ' track' : '') + (o.disabled ? ' disabled' : '') + (o.fill ? '' : ' neutral');
    var style = '';
    if (o.fill) style += '--fill-rgb:' + U.rgbStr(o.fill) + ';';
    if (o.track) style += '--track:' + o.track + ';';
    var unit = o.unit == null ? '%' : o.unit;
    return '<div class="' + cls + '" style="' + style + '" data-slider="' + o.kind + '"' + (o.arg != null ? ' data-arg="' + esc(o.arg) + '"' : '') +
      ' data-min="' + min + '" data-max="' + max + '" data-value="' + o.value + '" data-unit="' + esc(unit) + '"' +
      (o.fmt ? ' data-fmt="' + o.fmt + '"' : '') +
      ' role="slider" tabindex="0" aria-label="' + esc(o.label) + '" aria-valuemin="' + min + '" aria-valuemax="' + max + '" aria-valuenow="' + o.value + '">' +
      '<div class="slider-fill" style="transform:scaleX(' + f.toFixed(4) + ')"></div>' +
      '<div class="slider-edge" style="transform:translateX(' + (f * 100).toFixed(2) + '%)"></div>' +
      '<div class="slider-row"><span class="lbl">' + (o.icon ? icon(o.icon, 's') : '') + esc(o.label) + '</span>' +
      '<span class="val">' + esc(fmtVal(o.value, unit, o.fmt)) + '</span></div></div>';
  }

  function fmtVal(v, unit, fmt) {
    if (fmt === 'kelvin') return U.kelvin(v) + ' K';
    if (fmt === 'speed') return v < 34 ? t('common.slow') : v < 67 ? t('common.medium') : t('common.fast');
    return v + unit;
  }

  function seg(items, active, act, cls) {
    var idx = Math.max(0, items.map(function (i) { return i.id; }).indexOf(active));
    var n = items.length;
    return '<div class="seg' + (cls ? ' ' + cls : '') + '" role="tablist">' +
      '<span class="seg-ind" style="width:calc((100% - 8px) / ' + n + ');transform:translateX(' + (idx * 100) + '%)"></span>' +
      items.map(function (i) {
        return '<button role="tab" aria-selected="' + (i.id === active) + '" data-act="' + act + '" data-arg="' + esc(i.id) + '">' +
          (i.icon ? icon(i.icon, 's') : '') + esc(i.label) + '</button>';
      }).join('') + '</div>';
  }

  function orb(paint, opts) {
    opts = opts || {};
    var inner = opts.mic ? '<span class="eq"><i></i><i></i><i></i><i></i></span>' : opts.icon ? icon(opts.icon) : '';
    var safe = paint && !/url\s*\(/i.test(paint) && /^(?:(?:conic|linear)-gradient\(|rgba?\(|#)[0-9a-zA-Z#,.%\s()-]+$/.test(paint) ? paint : '';
    return '<span class="orb' + (opts.large ? ' orb-l' : '') + (safe ? '' : ' off') + '" style="' + (safe ? 'background:' + esc(safe) : '') + '">' + inner + '</span>';
  }

  function rssiBars(rssi) {
    var n = rssi > -60 ? 4 : rssi > -70 ? 3 : rssi > -80 ? 2 : 1;
    var out = '<span class="rssi" title="' + esc(t('unit.dbm', { n: rssi })) + '">';
    for (var i = 1; i <= 4; i++) out += '<i class="' + (i <= n ? 'on' : '') + '"></i>';
    return out + '</span>';
  }

  /* ---------- toast ---------- */
  var toastTimer = 0;
  function toast(msg) {
    var el = document.getElementById('toast');
    el.textContent = msg;
    el.classList.add('show');
    clearTimeout(toastTimer);
    toastTimer = setTimeout(function () { el.classList.remove('show'); }, 2200);
  }

  /* ---------- gesture engine ---------- */
  var sliderHandlers = {};
  var wheelHandler = null;

  function paintSlider(el, v) {
    var min = +el.dataset.min, max = +el.dataset.max;
    var f = (v - min) / (max - min);
    el.dataset.value = v;
    el.setAttribute('aria-valuenow', v);
    el.firstChild.style.transform = 'scaleX(' + f.toFixed(4) + ')';
    el.children[1].style.transform = 'translateX(' + (f * 100).toFixed(2) + '%)';
    var val = el.querySelector('.val');
    if (val) val.textContent = fmtVal(v, el.dataset.unit, el.dataset.fmt);
  }

  function fire(el, v, commit) {
    var h = sliderHandlers[el.dataset.slider];
    if (h) h(el.dataset.arg, v, commit, el);
  }

  function startSlider(el, e) {
    if (el.classList.contains('disabled')) return;
    var rect = el.getBoundingClientRect();
    var min = +el.dataset.min, max = +el.dataset.max;
    var startX = e.clientX, startY = e.clientY, startV = +el.dataset.value;
    var dragging = false, last = startV, pendingX = null, raf = 0;
    var pid = e.pointerId;

    function valueAt(x) {
      return Math.round(U.clamp(startV + (x - startX) / rect.width * (max - min), min, max));
    }
    function frame() {
      raf = 0;
      if (pendingX == null) return;
      var v = valueAt(pendingX);
      pendingX = null;
      if (v !== last) { last = v; paintSlider(el, v); fire(el, v, false); }
    }
    function move(ev) {
      if (ev.pointerId !== pid) return;
      if (!dragging) {
        var dx = Math.abs(ev.clientX - startX), dy = Math.abs(ev.clientY - startY);
        if (dx < 5 || dx < dy) return;
        dragging = true;
        G.store.hold();
        try { el.setPointerCapture(pid); } catch (err) { /* ignore */ }
      }
      pendingX = ev.clientX;
      if (!raf) raf = requestAnimationFrame(frame);
    }
    function end(ev, cancelled) {
      if (ev.pointerId !== pid) return;
      window.removeEventListener('pointermove', move);
      window.removeEventListener('pointerup', up);
      window.removeEventListener('pointercancel', cancel);
      if (raf) cancelAnimationFrame(raf);
      if (dragging) {
        var v = valueAt(ev.clientX == null ? startX : ev.clientX);
        if (cancelled) v = last;
        paintSlider(el, v); fire(el, v, true);
        G.store.release();
      } else if (!cancelled) {
        /* A tap jumps to the tapped position. */
        var f = U.clamp((ev.clientX - rect.left) / rect.width, 0, 1);
        var tv = Math.round(min + f * (max - min));
        paintSlider(el, tv); fire(el, tv, true);
      }
    }
    function up(ev) { end(ev, false); }
    function cancel(ev) { end(ev, true); }
    window.addEventListener('pointermove', move);
    window.addEventListener('pointerup', up);
    window.addEventListener('pointercancel', cancel);
  }

  function wheelPos(el, h, s) {
    var r = el.clientWidth / 2;
    var a = (h - 90) * Math.PI / 180;
    return { x: Math.cos(a) * s * r, y: Math.sin(a) * s * r };
  }

  function placeWheelThumb(el, h, s, rgb) {
    var t = el.firstChild, p = wheelPos(el, h, s);
    t.style.transform = 'translate(' + p.x.toFixed(1) + 'px,' + p.y.toFixed(1) + 'px)';
    t.style.background = U.rgbCss(rgb);
  }

  function startWheel(el, e) {
    e.preventDefault();
    var rect = el.getBoundingClientRect();
    var cx = rect.left + rect.width / 2, cy = rect.top + rect.height / 2, r = rect.width / 2;
    var pid = e.pointerId, raf = 0, pending = null;
    try { el.setPointerCapture(pid); } catch (err) { /* ignore */ }
    G.store.hold();
    function hs(x, y) {
      var dx = x - cx, dy = y - cy;
      var h = Math.atan2(dy, dx) * 180 / Math.PI + 90;
      if (h < 0) h += 360;
      return { h: h, s: U.clamp(Math.sqrt(dx * dx + dy * dy) / r, 0, 1) };
    }
    function apply(pt, commit) {
      var c = hs(pt[0], pt[1]);
      var rgb = U.hsv2rgb(c.h, c.s, 1);
      placeWheelThumb(el, c.h, c.s, rgb);
      if (wheelHandler) wheelHandler(el.dataset.arg, rgb, commit);
    }
    function frame() { raf = 0; if (pending) { apply(pending, false); pending = null; } }
    function move(ev) { if (ev.pointerId !== pid) return; pending = [ev.clientX, ev.clientY]; if (!raf) raf = requestAnimationFrame(frame); }
    function up(ev) {
      if (ev.pointerId !== pid) return;
      window.removeEventListener('pointermove', move);
      window.removeEventListener('pointerup', up);
      window.removeEventListener('pointercancel', up);
      if (raf) cancelAnimationFrame(raf);
      apply([ev.clientX, ev.clientY], true);
      G.store.release();
    }
    apply([e.clientX, e.clientY], false);
    window.addEventListener('pointermove', move);
    window.addEventListener('pointerup', up);
    window.addEventListener('pointercancel', up);
  }

  document.addEventListener('pointerdown', function (e) {
    if (e.button > 0) return;
    var w = e.target.closest('[data-wheel]');
    if (w) { startWheel(w, e); return; }
    var s = e.target.closest('[data-slider]');
    if (s) startSlider(s, e);
  });

  document.addEventListener('keydown', function (e) {
    var el = e.target.closest && e.target.closest('[data-slider]');
    if (!el) return;
    var step = { ArrowRight: 5, ArrowUp: 5, ArrowLeft: -5, ArrowDown: -5 }[e.key];
    if (!step) return;
    e.preventDefault();
    var v = U.clamp(+el.dataset.value + step, +el.dataset.min, +el.dataset.max);
    paintSlider(el, v); fire(el, v, true);
  });

  G.ui = {
    toggle: toggle, slider: slider, seg: seg, orb: orb, rssiBars: rssiBars, toast: toast,
    luminance: luminance, placeWheelThumb: placeWheelThumb, paintSlider: paintSlider,
    onSlider: function (kind, fn) { sliderHandlers[kind] = fn; },
    onWheel: function (fn) { wheelHandler = fn; }
  };
})(window.G = window.G || {});
