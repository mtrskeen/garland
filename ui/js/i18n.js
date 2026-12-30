/* Interface text. Every visible string comes from a locale dictionary (js/locales/*.js) by key:
   G.i18n.t('home.title'), with {name} placeholders and plural forms chosen by Intl.PluralRules.
   Russian is the default and fallback; adding a language means adding one dictionary file. */
(function (G) {
  'use strict';

  var FALLBACK = 'ru';
  var dicts = {};
  var locale = FALLBACK;
  var rules = {};

  function add(tag, dict) {
    var d = dicts[tag] || (dicts[tag] = {});
    for (var k in dict) d[k] = dict[k];
  }

  function pluralCategory(n) {
    if (!rules[locale]) {
      try { rules[locale] = new Intl.PluralRules(locale); } catch (e) { rules[locale] = null; }
    }
    if (rules[locale]) return rules[locale].select(n);
    var m10 = n % 10, m100 = n % 100;
    if (m10 === 1 && m100 !== 11) return 'one';
    if (m10 >= 2 && m10 <= 4 && (m100 < 12 || m100 > 14)) return 'few';
    return 'many';
  }

  function lookup(key) {
    var d = dicts[locale];
    if (d && d[key] != null) return d[key];
    d = dicts[FALLBACK];
    return d && d[key] != null ? d[key] : key;
  }

  function format(str, params) {
    if (!params) return str;
    return str.replace(/\{(\w+)\}/g, function (m, k) { return params[k] != null ? params[k] : m; });
  }

  /* t(key, params): plural entries are objects { one, few, many, other } and use params.n. */
  function t(key, params) {
    var v = lookup(key);
    if (typeof v === 'object') {
      var n = params && params.n != null ? +params.n : 0;
      v = v[pluralCategory(n)] || v.other || v.many || '';
    }
    return format(String(v), params);
  }

  /* Picks the first available dictionary for the given language tags (e.g. navigator.languages). */
  function setLocale(tags) {
    tags = [].concat(tags || []);
    for (var i = 0; i < tags.length; i++) {
      var tag = String(tags[i] || '').toLowerCase();
      var base = tag.split('-')[0];
      if (dicts[tag]) { locale = tag; break; }
      if (dicts[base]) { locale = base; break; }
    }
    document.documentElement.setAttribute('lang', locale);
    return locale;
  }

  G.i18n = { add: add, t: t, setLocale: setLocale, locale: function () { return locale; } };
})(window.G = window.G || {});
