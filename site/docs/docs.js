(function () {
  var root = document.documentElement;
  var modeButtons = [].slice.call(document.querySelectorAll('[data-set-mode]'));
  var schemeButtons = [].slice.call(document.querySelectorAll('[data-set-scheme]'));
  var tints = [].slice.call(document.querySelectorAll('meta[name="theme-color"]'));

  function systemDark() {
    return !!(window.matchMedia && window.matchMedia('(prefers-color-scheme: dark)').matches);
  }

  function effectiveMode() {
    return root.getAttribute('data-mode') || (systemDark() ? 'dark' : 'light');
  }

  function tint() {
    var c = getComputedStyle(root).getPropertyValue('--canvas').trim();
    if (c) {
      tints.forEach(function (m) {
        m.setAttribute('content', c);
      });
    }
  }

  function sync() {
    var mode = effectiveMode();
    var scheme = root.getAttribute('data-scheme') || 'ink';
    modeButtons.forEach(function (b) {
      b.setAttribute('aria-pressed', b.getAttribute('data-set-mode') === mode ? 'true' : 'false');
    });
    schemeButtons.forEach(function (b) {
      b.setAttribute('aria-pressed', b.getAttribute('data-set-scheme') === scheme ? 'true' : 'false');
    });
    tint();
  }

  function choose(attr, key, buttons) {
    buttons.forEach(function (b) {
      b.addEventListener('click', function () {
        var v = b.getAttribute('data-set-' + key);
        root.setAttribute(attr, v);
        try {
          localStorage.setItem('hearth-' + key, v);
        } catch (e) {}
        sync();
      });
    });
  }

  choose('data-mode', 'mode', modeButtons);
  choose('data-scheme', 'scheme', schemeButtons);
  if (window.matchMedia) {
    var mq = window.matchMedia('(prefers-color-scheme: dark)');
    if (mq.addEventListener) mq.addEventListener('change', sync);
  }
  sync();

  [].slice.call(document.querySelectorAll('.copy')).forEach(function (btn) {
    btn.addEventListener('click', function () {
      var from = btn.getAttribute('data-copy-from');
      var text = from ? ((document.getElementById(from) || {}).textContent || '') : (btn.getAttribute('data-copy') || '');
      var label = btn.querySelector('span') || btn;
      var old = label.textContent;
      function done(ok) {
        var isEn = (root.getAttribute('lang') || '').toLowerCase().indexOf('en') === 0;
        label.textContent = ok ? (isEn ? 'Copied' : '已复制') : (isEn ? 'Copy failed' : '复制失败');
        btn.disabled = true;
        setTimeout(function () {
          label.textContent = old;
          btn.disabled = false;
        }, 1400);
      }
      if (navigator.clipboard && navigator.clipboard.writeText) {
        navigator.clipboard.writeText(text.trim()).then(
          function () {
            done(true);
          },
          function () {
            done(false);
          }
        );
      } else {
        done(false);
      }
    });
  });
})();
