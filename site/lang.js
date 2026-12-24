(function () {
  var KEY = 'hearth-site-lang';
  var isGH = /\.github\.io$/.test(location.hostname);
  var prefix = isGH ? '/hearth' : '';

  function norm(tag) {
    if (!tag) return '';
    var s = String(tag).trim().toLowerCase().replace(/_/g, '-');
    if (s === 'zh' || s.indexOf('zh-') === 0) return 'zh-CN';
    if (s === 'en' || s.indexOf('en-') === 0) return 'en';
    if (s === 'ja' || s.indexOf('ja-') === 0) return 'ja';
    return '';
  }

  function currentPath() {
    var p = location.pathname;
    if (prefix && p.indexOf(prefix) === 0) p = p.slice(prefix.length) || '/';
    return p;
  }

  function toLangPath(path, lang) {
    var isEnPath = path === '/en' || path.indexOf('/en/') === 0;
    var rest = isEnPath ? (path.slice(3) || '/') : path;
    if (lang === 'en') return prefix + '/en' + (rest.charAt(0) === '/' ? rest : '/' + rest);
    return prefix + (rest.charAt(0) === '/' ? rest : '/' + rest);
  }

  function detectBrowserLang() {
    var list = (navigator.languages && navigator.languages.length) ? navigator.languages : [navigator.language || ''];
    for (var i = 0; i < list.length; i++) {
      var n = norm(list[i]);
      if (n === 'zh-CN') return 'zh-CN';
      if (n === 'en') return 'en';
    }
    return 'en';
  }

  var qLang = '';
  try {
    var params = new URLSearchParams(location.search);
    qLang = norm(params.get('lang'));
  } catch (e) {}

  var stored = '';
  try { stored = norm(localStorage.getItem(KEY)); } catch (e) {}

  if (qLang === 'en' || qLang === 'zh-CN') {
    try { localStorage.setItem(KEY, qLang); } catch (e) {}
    stored = qLang;
  }

  var path = currentPath();
  var pageLang = (path === '/en' || path.indexOf('/en/') === 0) ? 'en' : 'zh-CN';

  if (location.protocol !== 'file:') {
    var targetLang = stored || detectBrowserLang();
    if (!stored && pageLang === 'zh-CN' && targetLang === 'en') {
      location.replace(toLangPath(path, 'en') + location.hash);
      return;
    }
    if (qLang && qLang !== pageLang) {
      location.replace(toLangPath(path, qLang) + location.hash);
      return;
    }
  }

  document.addEventListener('DOMContentLoaded', function () {
    var links = [].slice.call(document.querySelectorAll('[data-switch-lang]'));
    links.forEach(function (el) {
      el.addEventListener('click', function () {
        var lang = norm(el.getAttribute('data-switch-lang'));
        if (lang) {
          try { localStorage.setItem(KEY, lang); } catch (e) {}
        }
      });
    });
  });
})();
