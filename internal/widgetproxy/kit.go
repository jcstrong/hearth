package widgetproxy

import (
	"net/http"
)

// NewKitHandler serves GET /w/_kit/kit.css: the stylesheet of one
// mode and device, cache-revalidated every time.
func NewKitHandler(k Kit) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mode, device, _, _ := normParams(r)
		css, err := k.KitCSS(r.Context(), mode, device == "phone")
		if err != nil {
			http.Error(w, "widget kit unavailable: "+err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write([]byte(css))
	})
}

// NewKitJSHandler serves GET /w/_kit/kit.js: the self-measurement script
// injected into widget HTML pages so sandboxed widgets report overflow and
// emptiness to the outer home screen frame.
func NewKitJSHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = w.Write([]byte(kitJS))
		}
	})
}

const kitJS = `(function () {
  'use strict';
  var de = document.documentElement;
  var sp;
  try {
    sp = new URLSearchParams(window.location.search || '');
  } catch (_) {
    sp = null;
  }

  function pickSize() {
    var s = sp ? sp.get('size') : '';
    if (s === 's' || s === 'm' || s === 'l' || s === 'xl') return s;
    s = de ? de.getAttribute('data-size') : '';
    return (s === 's' || s === 'm' || s === 'l' || s === 'xl') ? s : '';
  }

  function pickDevice() {
    var d = sp ? sp.get('device') : '';
    if (d === 'desktop' || d === 'tablet' || d === 'phone') return d;
    d = de ? de.getAttribute('data-device') : '';
    return (d === 'desktop' || d === 'tablet' || d === 'phone') ? d : 'desktop';
  }

  var initialSize = pickSize();
  if (de && initialSize && !de.hasAttribute('data-size') && !de.hasAttribute('data-builtin')) {
    de.setAttribute('data-size', initialSize);
  }

  var runtimeError = '';
  function recordRuntimeError(raw) {
    if (runtimeError) return;
    var msg = String(raw || '').replace(/\s+/g, ' ').trim();
    if (!msg) return;
    if (msg.length > 200) msg = msg.slice(0, 200);
    runtimeError = msg;
    scheduleThrottled();
  }

  window.addEventListener('error', function (e) {
    if (!e) return;
    var msg = e.message || (e.error && e.error.message) || 'runtime error';
    recordRuntimeError(msg);
  });

  window.addEventListener('unhandledrejection', function (e) {
    var r = e && e.reason;
    var msg = (r && r.message) ? r.message : (r != null ? String(r) : 'unhandled rejection');
    recordRuntimeError(msg);
  });

  function isVisibleEl(el) {
    if (!el || !el.getBoundingClientRect) return false;
    var r = el.getBoundingClientRect();
    if (r.width <= 0 || r.height <= 0) return false;
    if (window.getComputedStyle) {
      var cs = window.getComputedStyle(el);
      if (cs && (cs.display === 'none' || cs.visibility === 'hidden')) return false;
    }
    if (el.tagName === 'IMG' && el.complete && el.naturalWidth === 0 && !el.getAttribute('alt')) {
      return false;
    }
    return true;
  }

  function hasVisibleSkeleton() {
    var bd = document.body;
    if (!bd || !bd.querySelectorAll) return false;
    var nodes = bd.querySelectorAll('.skel,[data-skeleton],[aria-busy="true"]');
    for (var i = 0; i < nodes.length; i++) {
      if (isVisibleEl(nodes[i])) return true;
    }
    return false;
  }

  function isEmptyPage() {
    var bd = document.body;
    if (!bd) return true;
    var txt = typeof bd.innerText === 'string' ? bd.innerText : '';
    if (txt.replace(/\s+/g, '').length > 0) return false;
    var nodes = bd.querySelectorAll('img,svg,canvas,video,input:not([type="hidden"]),button,select,textarea');
    for (var i = 0; i < nodes.length; i++) {
      if (isVisibleEl(nodes[i])) return false;
    }
    return true;
  }

  function measureInnerOverflowY() {
    var bd = document.body;
    if (!bd || !bd.querySelectorAll || !window.getComputedStyle) return 0;
    var maxOy = 0;
    var nodes = bd.querySelectorAll('*');
    for (var i = 0; i < nodes.length; i++) {
      var el = nodes[i];
      if (!el || el.namespaceURI === 'http://www.w3.org/2000/svg') continue;
      var tag = el.tagName;
      if (tag === 'SVG' || tag === 'SCRIPT' || tag === 'STYLE' || tag === 'IMG' || tag === 'VIDEO' || tag === 'CANVAS') continue;
      if (el.hasAttribute && el.hasAttribute('data-clip')) continue;
      if (el.clientHeight <= 10) continue;
      var cs = window.getComputedStyle(el);
      if (!cs || cs.display === 'none' || cs.visibility === 'hidden') continue;
      if (cs.overflowY !== 'hidden' && cs.overflowY !== 'clip') continue;
      if (cs.textOverflow === 'ellipsis') continue;
      var clamp = cs.webkitLineClamp || (cs.getPropertyValue ? cs.getPropertyValue('-webkit-line-clamp') : '');
      if (clamp && clamp !== 'none' && clamp !== '0') continue;
      var diff = Math.round(el.scrollHeight - el.clientHeight);
      if (diff > 2 && diff > maxOy) maxOy = diff;
    }
    return maxOy;
  }

  function measure() {
    var bd = document.body;
    var ox = 0;
    var oy = 0;
    if (de) {
      ox = Math.max(ox, Math.round(de.scrollWidth - de.clientWidth));
      oy = Math.max(oy, Math.round(de.scrollHeight - de.clientHeight));
    }
    if (bd) {
      ox = Math.max(ox, Math.round(bd.scrollWidth - bd.clientWidth));
      oy = Math.max(oy, Math.round(bd.scrollHeight - bd.clientHeight));
    }
    oy = Math.max(oy, measureInnerOverflowY());
    if (!isFinite(ox) || ox < 0) ox = 0;
    if (!isFinite(oy) || oy < 0) oy = 0;
    var msg = {
      type: 'hearth:widget-report',
      size: pickSize(),
      device: pickDevice(),
      viewport: (window.innerWidth || 0) + 'x' + (window.innerHeight || 0),
      overflow_x: ox,
      overflow_y: oy,
      empty: isEmptyPage()
    };
    if (runtimeError) msg.runtime_error = runtimeError;
    return msg;
  }

  var lastKey = '';
  var sentOnce = false;
  function send(force, allowSkeletonSkip) {
    if (!de || de.clientWidth <= 0 || de.clientHeight <= 0 || (window.innerWidth || 0) <= 0 || (window.innerHeight || 0) <= 0) return;
    var msg = measure();
    if (allowSkeletonSkip && msg.empty && hasVisibleSkeleton()) return;
    var key = msg.size + '|' + msg.device + '|' + msg.viewport + '|' + msg.overflow_x + '|' + msg.overflow_y + '|' + msg.empty + '|' + (msg.runtime_error || '');
    if (!force && sentOnce && key === lastKey) return;
    sentOnce = true;
    lastKey = key;
    if (window.parent && window.parent !== window) {
      window.parent.postMessage(msg, '*');
    }
  }

  var timer = 0;
  function scheduleThrottled() {
    if (timer) return;
    timer = window.setTimeout(function () {
      timer = 0;
      send(false, !sentOnce);
    }, 200);
  }

  var started = false;
  var fallbackTimer = 0;
  function start() {
    if (started) {
      send(false, false);
      return;
    }
    started = true;
    if (fallbackTimer) {
      window.clearTimeout(fallbackTimer);
      fallbackTimer = 0;
    }
    send(true, true);
    window.setTimeout(function () { send(false, true); }, 150);
    window.setTimeout(function () { send(false, true); }, 600);
    window.setTimeout(function () { send(!sentOnce, false); }, 1500);
    window.addEventListener('resize', scheduleThrottled);
    if (typeof ResizeObserver === 'function') {
      try {
        var ro = new ResizeObserver(scheduleThrottled);
        if (de) ro.observe(de);
        if (document.body) ro.observe(document.body);
      } catch (_) {}
    }
    if (typeof MutationObserver === 'function' && document.body) {
      try {
        var mo = new MutationObserver(scheduleThrottled);
        mo.observe(document.body, { childList: true, subtree: true, characterData: true });
      } catch (_) {}
    }
  }

  document.addEventListener('click', function (e) {
    if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
    var el = e.target;
    while (el && el.nodeType === 1 && el.tagName !== 'A' && el.tagName !== 'AREA') {
      el = el.parentElement;
    }
    if (!el || !el.getAttribute) return;
    var raw = el.getAttribute('href');
    if (!raw) return;
    if (raw.charAt(0) === '#') {
      e.preventDefault();
      if (raw.length === 1) {
        window.scrollTo(0, 0);
      } else {
        var id = raw.slice(1);
        try { id = decodeURIComponent(id); } catch (_) {}
        var tgt = document.getElementById(id) || document.getElementsByName(id)[0];
        if (tgt && tgt.scrollIntoView) tgt.scrollIntoView();
      }
      try { window.location.hash = raw; } catch (_) {}
    } else if (raw.charAt(0) === '?') {
      e.preventDefault();
      window.location.href = window.location.pathname + raw;
    }
  });

  function isTextOrMediaTarget(el) {
    if (!el || el.nodeType !== 1) return false;
    if (el.isContentEditable) return true;
    var tag = el.tagName;
    return tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || tag === 'VIDEO' || tag === 'AUDIO';
  }

  window.addEventListener('keydown', function (e) {
    if (!window.parent || window.parent === window) return;
    if (!e || e.defaultPrevented || e.isComposing || e.repeat) return;
    if (e.ctrlKey || e.metaKey || e.altKey) return;
    if (e.key === 'Escape') {
      e.preventDefault();
      window.parent.postMessage({ type: 'hearth:close-preview' }, '*');
      return;
    }
    if (e.key === ' ' && !e.shiftKey) {
      if (isTextOrMediaTarget(e.target) || isTextOrMediaTarget(document.activeElement)) return;
      e.preventDefault();
      window.parent.postMessage({ type: 'hearth:close-preview' }, '*');
    }
  });

  var actionListeners = [];
  window.addEventListener('message', function (e) {
    if (!e || e.source !== window.parent) return;
    var d = e.data;
    if (!d || typeof d !== 'object' || d.type !== 'hearth:preview-action' || typeof d.id !== 'string') return;
    var list = actionListeners.slice();
    for (var i = 0; i < list.length; i++) {
      try {
        list[i](d.id);
      } catch (err) {
        recordRuntimeError((err && err.message) ? err.message : err);
      }
    }
  });

  function setPreviewActions(actions) {
    if (!window.parent || window.parent === window) return;
    var list = [];
    if (Array.isArray(actions)) {
      for (var i = 0; i < actions.length && list.length < 4; i++) {
        var a = actions[i];
        if (!a || typeof a !== 'object') continue;
        var item = {
          id: typeof a.id === 'string' ? a.id : '',
          label: typeof a.label === 'string' ? a.label : '',
          active: a.active === true,
          disabled: a.disabled === true
        };
        if (typeof a.title === 'string') item.title = a.title;
        list.push(item);
      }
    }
    window.parent.postMessage({ type: 'hearth:preview-actions', actions: list }, '*');
  }

  function setPreviewAspect(wOrRatio, h) {
    if (!window.parent || window.parent === window) return;
    if (wOrRatio == null || wOrRatio === '' || wOrRatio === 'auto' || wOrRatio === 0) {
      window.parent.postMessage({ type: 'hearth:preview-aspect', ratio: null }, '*');
      return;
    }
    if (typeof wOrRatio === 'number' && typeof h === 'number') {
      if (isFinite(wOrRatio) && isFinite(h) && wOrRatio > 0 && h > 0) {
        window.parent.postMessage({ type: 'hearth:preview-aspect', ratio: wOrRatio / h }, '*');
      }
      return;
    }
    if (typeof wOrRatio === 'number') {
      if (isFinite(wOrRatio) && wOrRatio > 0) {
        window.parent.postMessage({ type: 'hearth:preview-aspect', ratio: wOrRatio }, '*');
      }
      return;
    }
    if (typeof wOrRatio === 'string') {
      window.parent.postMessage({ type: 'hearth:preview-aspect', ratio: wOrRatio }, '*');
    }
  }

  window.hearth = window.hearth || {};
  window.hearth.preview = {
    setAspect: setPreviewAspect,
    resetAspect: function () { setPreviewAspect(null); }
  };
  window.hearth.previewBar = {
    set: setPreviewActions,
    clear: function () { setPreviewActions([]); },
    onAction: function (fn) {
      if (typeof fn !== 'function') return function () {};
      actionListeners.push(fn);
      return function () {
        var idx = actionListeners.indexOf(fn);
        if (idx >= 0) actionListeners.splice(idx, 1);
      };
    }
  };

  if (document.readyState === 'complete') {
    start();
  } else {
    window.addEventListener('load', start, { once: true });
    if (document.readyState === 'loading') {
      document.addEventListener('DOMContentLoaded', function () {
        if (!started) fallbackTimer = window.setTimeout(start, 1000);
      }, { once: true });
    } else {
      fallbackTimer = window.setTimeout(start, 1000);
    }
  }
})();
`
