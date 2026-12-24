/* Hearth landing page interactive Hero demo (static, zero dependencies).
 * Mirrors web/src/ Topbar, horizontal bands, hover-to-Space quick look,
 * and context menu using the site's theme tokens.
 */
(function () {
  var root = document.documentElement;
  var IS_EN = (root.lang || '').toLowerCase().indexOf('en') === 0;
  var SIZE_ORDER = ['icon', 's', 'm', 'l', 'xl'];
  var SIZE_LABELS = { icon: IS_EN ? 'Icon' : '图标', s: 'S', m: 'M', l: 'L', xl: 'XL' };

  /* Generic demo metadata for Hero apps (no private hosts or ports). */
  var APPS = IS_EN ? {
    system: { id: 'system', name: 'System', kind: 'Official App', size: 'xl', sizes: ['s', 'm', 'l', 'xl'], addr: '/apps/system/', lan: 'http://192.168.1.20:7700/apps/system/', desc: 'Live CPU, memory, load, disk mounts, and network charts for this host.' },
    containers: { id: 'containers', name: 'Containers', kind: 'Official App', size: 'm', sizes: ['s', 'm', 'l'], addr: '/apps/containers/', lan: 'http://192.168.1.20:7700/apps/containers/', desc: 'Read-only Docker container statuses and memory usage via Docker Socket.' },
    certs: { id: 'certs', name: 'Certificate Expiry', kind: 'Agent Published', size: 's', sizes: ['s', 'm'], addr: 'certs.lan:8501', lan: 'http://certs.lan:8501/', desc: 'Daily TLS certificate check for personal domains with mobile alerts 7 days before expiry.' },
    backup: { id: 'backup', name: 'Daily Backup Check', kind: 'Agent Published', size: 'm', sizes: ['s', 'm'], addr: 'backup.lan:8502', lan: 'http://backup.lan:8502/', desc: 'Summarizes nightly restic incremental backup logs and verification, alerting on failure.' },
    power: { id: 'power', name: 'Home Power', kind: 'Agent Published', size: 's', sizes: ['s', 'm'], addr: 'power.lan:8503', lan: 'http://power.lan:8503/', desc: 'Aggregates Home Assistant smart plug metrics into daily and monthly cost trends.' },
    media: { id: 'media', name: 'Media Library', kind: 'Agent Published', size: 'l', sizes: ['l'], addr: 'jellyfin.lan:8096', lan: 'http://jellyfin.lan:8096/', desc: 'Recently added Jellyfin movies and shows with an interactive preview to resume playback.' },
    ups: { id: 'ups', name: 'UPS Power', kind: 'Agent Published', size: 's', sizes: ['s'], addr: 'ups.lan:8504', lan: 'http://ups.lan:8504/', desc: 'Reads NUT upsc battery charge, load wattage, and estimated runtime.' },
    downloads: { id: 'downloads', name: 'Downloads', kind: 'Agent Published', size: 'm', sizes: ['m', 'l'], addr: 'downloads.lan:8505', lan: 'http://downloads.lan:8505/', desc: 'Aggregates active qBittorrent speeds and recently completed torrents.' },
    speedtest: { id: 'speedtest', name: 'Speedtest', kind: 'Agent Published', size: 's', sizes: ['s'], addr: 'speedtest.lan:8506', lan: 'http://speedtest.lan:8506/', desc: 'Logs download/upload speeds and latency every 6 hours.' },
    jellyfin: { id: 'jellyfin', name: 'Jellyfin', kind: 'Discovered · Docker', size: 'icon', sizes: [], addr: '192.168.1.20:8096', lan: 'http://192.168.1.20:8096/', desc: 'Home media server and cross-device streaming.' },
    immich: { id: 'immich', name: 'Immich', kind: 'Discovered · Docker', size: 'icon', sizes: [], addr: '192.168.1.20:2283', lan: 'http://192.168.1.20:2283/', desc: 'Self-hosted mobile photo backup and smart search.' },
    qbittorrent: { id: 'qbittorrent', name: 'qBittorrent', kind: 'Discovered · Docker', size: 'icon', sizes: [], addr: '192.168.1.20:8080', lan: 'http://192.168.1.20:8080/', desc: 'Lightweight BitTorrent web client.' },
    'home-assistant': { id: 'home-assistant', name: 'Home Assistant', kind: 'Discovered · Port', size: 'icon', sizes: [], addr: '192.168.1.20:8123', lan: 'http://192.168.1.20:8123/', desc: 'Whole-home smart automation hub.' },
    nextcloud: { id: 'nextcloud', name: 'Nextcloud', kind: 'Discovered · Docker', size: 'icon', sizes: [], addr: '192.168.1.20:8088', lan: 'http://192.168.1.20:8088/', desc: 'Private cloud drive, calendar, and contacts sync.' },
    portainer: { id: 'portainer', name: 'Portainer', kind: 'Discovered · Docker', size: 'icon', sizes: [], addr: '192.168.1.20:9000', lan: 'http://192.168.1.20:9000/', desc: 'Docker container and Compose stack management UI.' },
    grafana: { id: 'grafana', name: 'Grafana', kind: 'Discovered · Docker', size: 'icon', sizes: [], addr: '192.168.1.20:3000', lan: 'http://192.168.1.20:3000/', desc: 'Time-series visualization and monitoring dashboards.' },
    'pi-hole': { id: 'pi-hole', name: 'Pi-hole', kind: 'Discovered · Docker', size: 'icon', sizes: [], addr: '192.168.1.20:8053', lan: 'http://192.168.1.20:8053/admin', desc: 'LAN-wide DNS ad blocking and query analytics.' },
    tailscale: { id: 'tailscale', name: 'Tailscale', kind: 'Discovered · Port', size: 'icon', sizes: [], addr: 'home.tailnet-name.ts.net', lan: 'http://192.168.1.20:5252/', desc: 'Private mesh VPN and zero-config remote HTTPS.' },
    syncthing: { id: 'syncthing', name: 'Syncthing', kind: 'Discovered · Port', size: 'icon', sizes: [], addr: '192.168.1.20:8384', lan: 'http://192.168.1.20:8384/', desc: 'Continuous peer-to-peer file synchronization.' },
    sonarr: { id: 'sonarr', name: 'Sonarr', kind: 'Discovered · Docker', size: 'icon', sizes: [], addr: '192.168.1.20:8989', lan: 'http://192.168.1.20:8989/', desc: 'Automated TV series tracking and organization.' },
    navidrome: { id: 'navidrome', name: 'Navidrome', kind: 'Discovered · Docker', size: 'icon', sizes: [], addr: '192.168.1.20:4533', lan: 'http://192.168.1.20:4533/', desc: 'Lightweight personal music streaming server.' },
    gitea: { id: 'gitea', name: 'Gitea', kind: 'Discovered · Docker', size: 'icon', sizes: [], addr: '192.168.1.20:3001', lan: 'http://192.168.1.20:3001/', desc: 'Self-hosted lightweight Git forge and CI.' },
    paperless: { id: 'paperless', name: 'Paperless', kind: 'Discovered · Docker', size: 'icon', sizes: [], addr: '192.168.1.20:8010', lan: 'http://192.168.1.20:8010/', desc: 'OCR document archiving and full-text search.' },
    vaultwarden: { id: 'vaultwarden', name: 'Vaultwarden', kind: 'Discovered · Docker', size: 'icon', sizes: [], addr: '192.168.1.20:8222', lan: 'http://192.168.1.20:8222/', desc: 'Self-hosted Bitwarden-compatible password vault.' },
    'uptime-kuma': { id: 'uptime-kuma', name: 'Uptime Kuma', kind: 'Discovered · Docker', size: 'icon', sizes: [], addr: '192.168.1.20:3002', lan: 'http://192.168.1.20:3002/', desc: 'Self-hosted uptime monitoring and status pages.' },
    radarr: { id: 'radarr', name: 'Radarr', kind: 'Discovered · Docker', size: 'icon', sizes: [], addr: '192.168.1.20:7878', lan: 'http://192.168.1.20:7878/', desc: 'Automated movie tracking and organization.' }
  } : {
    system: { id: 'system', name: '机器状态', kind: '官方应用', size: 'xl', sizes: ['s', 'm', 'l', 'xl'], addr: '/apps/system/', lan: 'http://192.168.1.20:7700/apps/system/', desc: '实时查看主机 CPU、内存、负载、磁盘挂载与网络曲线。' },
    containers: { id: 'containers', name: '容器', kind: '官方应用', size: 'm', sizes: ['s', 'm', 'l'], addr: '/apps/containers/', lan: 'http://192.168.1.20:7700/apps/containers/', desc: '通过 Docker Socket 只读展示宿主机全部容器运行状态与内存排行。' },
    certs: { id: 'certs', name: '证书到期提醒', kind: 'Agent 发布', size: 's', sizes: ['s', 'm'], addr: 'certs.lan:8501', lan: 'http://certs.lan:8501/', desc: '每日巡检自用域名的 TLS 证书有效期，到期前 7 天自动推送手机提醒。' },
    backup: { id: 'backup', name: '每日备份巡检', kind: 'Agent 发布', size: 'm', sizes: ['s', 'm'], addr: 'backup.lan:8502', lan: 'http://backup.lan:8502/', desc: '汇总凌晨 restic 增量备份日志与校验结果，失败时推送告警。' },
    power: { id: 'power', name: '家庭用电', kind: 'Agent 发布', size: 's', sizes: ['s', 'm'], addr: 'power.lan:8503', lan: 'http://power.lan:8503/', desc: '汇总 Home Assistant 计量插座数据，按天与按月统计电费趋势。' },
    media: { id: 'media', name: '影音库', kind: 'Agent 发布', size: 'l', sizes: ['l'], addr: 'jellyfin.lan:8096', lan: 'http://jellyfin.lan:8096/', desc: 'Jellyfin 最近添加的影片与剧集，配交互预览页，点条目继续播放。' },
    ups: { id: 'ups', name: 'UPS 供电', kind: 'Agent 发布', size: 's', sizes: ['s'], addr: 'ups.lan:8504', lan: 'http://ups.lan:8504/', desc: '读取 NUT upsc 实时电量、负载功率与预估续航时间。' },
    downloads: { id: 'downloads', name: '下载队列', kind: 'Agent 发布', size: 'm', sizes: ['m', 'l'], addr: 'downloads.lan:8505', lan: 'http://downloads.lan:8505/', desc: '聚合 qBittorrent 活跃下载速度与最近完成任务。' },
    speedtest: { id: 'speedtest', name: '宽带测速', kind: 'Agent 发布', size: 's', sizes: ['s'], addr: 'speedtest.lan:8506', lan: 'http://speedtest.lan:8506/', desc: '每 6 小时定时记录宽带上下行速率与延迟波动。' },
    jellyfin: { id: 'jellyfin', name: 'Jellyfin', kind: '发现 · Docker', size: 'icon', sizes: [], addr: '192.168.1.20:8096', lan: 'http://192.168.1.20:8096/', desc: '家庭影音媒体库与跨端播放服务。' },
    immich: { id: 'immich', name: 'Immich', kind: '发现 · Docker', size: 'icon', sizes: [], addr: '192.168.1.20:2283', lan: 'http://192.168.1.20:2283/', desc: '自托管手机相册自动备份与智能检索。' },
    qbittorrent: { id: 'qbittorrent', name: 'qBittorrent', kind: '发现 · Docker', size: 'icon', sizes: [], addr: '192.168.1.20:8080', lan: 'http://192.168.1.20:8080/', desc: '轻量 BT/PT 下载管理界面。' },
    'home-assistant': { id: 'home-assistant', name: 'Home Assistant', kind: '发现 · 端口', size: 'icon', sizes: [], addr: '192.168.1.20:8123', lan: 'http://192.168.1.20:8123/', desc: '全屋智能家居自动化中枢。' },
    nextcloud: { id: 'nextcloud', name: 'Nextcloud', kind: '发现 · Docker', size: 'icon', sizes: [], addr: '192.168.1.20:8088', lan: 'http://192.168.1.20:8088/', desc: '私有云盘、日历与联系人同步。' },
    portainer: { id: 'portainer', name: 'Portainer', kind: '发现 · Docker', size: 'icon', sizes: [], addr: '192.168.1.20:9000', lan: 'http://192.168.1.20:9000/', desc: 'Docker 容器与 Compose 堆栈管理面板。' },
    grafana: { id: 'grafana', name: 'Grafana', kind: '发现 · Docker', size: 'icon', sizes: [], addr: '192.168.1.20:3000', lan: 'http://192.168.1.20:3000/', desc: '时序指标可视化与监控大盘。' },
    'pi-hole': { id: 'pi-hole', name: 'Pi-hole', kind: '发现 · Docker', size: 'icon', sizes: [], addr: '192.168.1.20:8053', lan: 'http://192.168.1.20:8053/admin', desc: '局域网 DNS 广告拦截与查询统计。' },
    tailscale: { id: 'tailscale', name: 'Tailscale', kind: '发现 · 端口', size: 'icon', sizes: [], addr: 'home.tailnet-name.ts.net', lan: 'http://192.168.1.20:5252/', desc: '私有 Mesh 组网与零配置远程 HTTPS。' },
    syncthing: { id: 'syncthing', name: 'Syncthing', kind: '发现 · 端口', size: 'icon', sizes: [], addr: '192.168.1.20:8384', lan: 'http://192.168.1.20:8384/', desc: '跨设备点对点实时文件同步。' },
    sonarr: { id: 'sonarr', name: 'Sonarr', kind: '发现 · Docker', size: 'icon', sizes: [], addr: '192.168.1.20:8989', lan: 'http://192.168.1.20:8989/', desc: '剧集自动追更与整理。' },
    navidrome: { id: 'navidrome', name: 'Navidrome', kind: '发现 · Docker', size: 'icon', sizes: [], addr: '192.168.1.20:4533', lan: 'http://192.168.1.20:4533/', desc: '轻量个人音乐流媒体服务器。' },
    gitea: { id: 'gitea', name: 'Gitea', kind: '发现 · Docker', size: 'icon', sizes: [], addr: '192.168.1.20:3001', lan: 'http://192.168.1.20:3001/', desc: '自托管轻量 Git 代码仓库与 CI。' },
    paperless: { id: 'paperless', name: 'Paperless', kind: '发现 · Docker', size: 'icon', sizes: [], addr: '192.168.1.20:8010', lan: 'http://192.168.1.20:8010/', desc: '票据与文档 OCR 自动归档与全文检索。' },
    vaultwarden: { id: 'vaultwarden', name: 'Vaultwarden', kind: '发现 · Docker', size: 'icon', sizes: [], addr: '192.168.1.20:8222', lan: 'http://192.168.1.20:8222/', desc: '自托管密码库（Bitwarden 协议兼容）。' },
    'uptime-kuma': { id: 'uptime-kuma', name: 'Uptime Kuma', kind: '发现 · Docker', size: 'icon', sizes: [], addr: '192.168.1.20:3002', lan: 'http://192.168.1.20:3002/', desc: '自托管服务可用性监控与状态页。' },
    radarr: { id: 'radarr', name: 'Radarr', kind: '发现 · Docker', size: 'icon', sizes: [], addr: '192.168.1.20:7878', lan: 'http://192.168.1.20:7878/', desc: '电影自动追更与整理。' }
  };

  function esc(str) {
    return String(str == null ? '' : str)
      .replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
  }
  function clamp(v, lo, hi) { return Math.min(hi, Math.max(lo, v)); }

  /* ==================== 1. Theme & Scheme Sync ==================== */
  /* Product board is fixed to ink (纸墨) and stays synced with the landing
   * page's light/dark mode (data-site-mode -> data-mode). */
  var siteModeButtons = [].slice.call(document.querySelectorAll('[data-set-site-mode]'));
  var tints = [].slice.call(document.querySelectorAll('meta[name="theme-color"]'));
  var fadeTimer = 0;

  function systemDark() {
    return !!(window.matchMedia && window.matchMedia('(prefers-color-scheme: dark)').matches);
  }
  function effectiveSiteMode() {
    return root.getAttribute('data-site-mode') || (systemDark() ? 'dark' : 'light');
  }
  function tint() {
    var src = document.body && document.body.classList.contains('landing') ? document.body : root;
    var c = getComputedStyle(src).getPropertyValue('--site-bg').trim() || getComputedStyle(root).getPropertyValue('--canvas').trim();
    if (c) tints.forEach(function (m) { m.setAttribute('content', c); });
  }
  function crossfade() {
    root.classList.add('theming');
    clearTimeout(fadeTimer);
    fadeTimer = setTimeout(function () { root.classList.remove('theming'); }, 240);
  }
  /* Pictures bound to the site mode (data-light / data-dark on the <img>): only
   * the file of the current mode is ever fetched, because a hidden lazy <img>
   * is fetched by browsers all the same. One with .gen-still is the last frame
   * of an animation and stands in for it under prefers-reduced-motion: reduce,
   * where the animation itself (.gen-anim) gets no file at all. */
  var modePics = [].slice.call(document.querySelectorAll('img[data-light][data-dark]'));
  var motionMQ = window.matchMedia ? window.matchMedia('(prefers-reduced-motion: reduce)') : null;
  function syncModePics() {
    var mode = effectiveSiteMode();
    var still = !!(motionMQ && motionMQ.matches);
    modePics.forEach(function (img) {
      var isStill = img.classList.contains('gen-still');
      var url = img.getAttribute(mode === 'dark' ? 'data-dark' : 'data-light');
      if ((isStill && still) || (!isStill && !still)) {
        if (img.getAttribute('src') !== url) img.setAttribute('src', url);
      } else if (img.hasAttribute('src')) {
        img.removeAttribute('src');
      }
    });
  }
  if (motionMQ && motionMQ.addEventListener) motionMQ.addEventListener('change', syncModePics);

  function syncTheme() {
    var siteMode = effectiveSiteMode();
    root.setAttribute('data-scheme', 'ink');
    siteModeButtons.forEach(function (b) { b.setAttribute('aria-pressed', b.getAttribute('data-set-site-mode') === siteMode ? 'true' : 'false'); });
    tint();
    syncModePics();
  }
  function setSiteMode(v) {
    crossfade();
    root.setAttribute('data-site-mode', v);
    root.setAttribute('data-mode', v);
    try { localStorage.setItem('hearth-site-mode', v); } catch (e) {}
    syncTheme();
  }
  siteModeButtons.forEach(function (b) { b.addEventListener('click', function () { setSiteMode(b.getAttribute('data-set-site-mode')); }); });
  if (window.matchMedia) {
    var mq = window.matchMedia('(prefers-color-scheme: dark)');
    if (mq.addEventListener) mq.addEventListener('change', syncTheme);
  }

  /* ==================== 2. Copy Buttons & Toast ==================== */
  var DEMO_CTA_TOAST = IS_EN ? '⬆️ Click Quick Start to try Hearth yourself ⬆️' : '⬆️点击 快速开始 按钮体验你的Hearth⬆️';
  var toast = document.getElementById('toast');
  var toastTimer = 0;
  function showToast(text) {
    toast.textContent = text;
    toast.hidden = false;
    clearTimeout(toastTimer);
    toastTimer = setTimeout(function () { toast.hidden = true; }, 2800);
  }
  function copyText(text, okMsg) {
    var fallback = IS_EN ? 'Demo: Copied' : '示意：已复制';
    if (navigator.clipboard && navigator.clipboard.writeText) {
      navigator.clipboard.writeText(text).then(function () { showToast(okMsg || (IS_EN ? 'Copied' : '已复制')); }, function () { showToast(okMsg || fallback); });
    } else {
      showToast(okMsg || fallback);
    }
  }
  function openApp(app) {
    if (IS_EN) {
      var suffix = app && app.name ? '"' + app.name + '"' : 'the app';
      showToast('Demo: In Hearth, this opens ' + suffix + ' in a new tab');
      return;
    }
    var suffix = app && app.name ? '「' + app.name + '」' : '应用';
    showToast('示意：在 Hearth 里，这一步会在新标签页打开' + suffix);
  }

  [].slice.call(document.querySelectorAll('.copy')).forEach(function (btn) {
    btn.addEventListener('click', function () {
      var from = btn.getAttribute('data-copy-from');
      var text = from ? (document.getElementById(from) || {}).textContent || '' : btn.getAttribute('data-copy') || '';
      var label = btn.querySelector('span') || btn;
      var old = label.textContent;
      function done(ok) {
        label.textContent = ok ? (IS_EN ? 'Copied' : '已复制') : (IS_EN ? 'Copy failed — copy manually' : '复制失败，请手动复制');
        btn.disabled = true;
        setTimeout(function () { label.textContent = old; btn.disabled = false; }, 1400);
      }
      if (navigator.clipboard && navigator.clipboard.writeText) {
        navigator.clipboard.writeText(text.trim()).then(function () { done(true); }, function () { done(false); });
      } else {
        done(false);
      }
    });
  });

  /* ==================== 3. Shared Scroll Lock & Modal Layering ==================== */
  var around = [].slice.call(document.querySelectorAll('body > header, body > main, body > footer'));
  var scrollLocked = false;
  function syncScrollLock() {
    var want = !ql.hidden;
    if (want === scrollLocked) return;
    scrollLocked = want;
    if (want) {
      var bar = window.innerWidth - root.clientWidth;
      root.style.overflow = 'hidden';
      if (bar > 0) root.style.paddingRight = bar + 'px';
      around.forEach(function (el) { el.setAttribute('inert', ''); });
    } else {
      root.style.overflow = '';
      root.style.paddingRight = '';
      around.forEach(function (el) { el.removeAttribute('inert'); });
    }
  }

  /* ==================== 4. Horizontal Board Scroll, Drag & Position Bar ==================== */
  var scroller = document.getElementById('hs-scroller');
  var screenEl = scroller ? scroller.closest('.screen') : null; /* the whole board, top bar included: the wheel is the board's wherever the pointer is on it */
  var posBar = document.getElementById('hs-pos');
  var posThumb = document.getElementById('hs-pos-thumb');
  var cueLeft = document.getElementById('hs-cue-left');
  var cueRight = document.getElementById('hs-cue-right');
  var dragJustEnded = false;

  function updateScrollUI() {
    if (!scroller) return;
    var cw = scroller.clientWidth;
    var sw = scroller.scrollWidth;
    var sl = scroller.scrollLeft;
    var max = sw - cw;
    var scrollable = max > 4;
    if (scrollable && sl > 2) scroller.setAttribute('data-fade-left', '');
    else scroller.removeAttribute('data-fade-left');
    if (scrollable && sl < max - 2) scroller.setAttribute('data-fade-right', '');
    else scroller.removeAttribute('data-fade-right');

    if (cueLeft) cueLeft.hidden = !(scrollable && sl > 8);
    if (cueRight) cueRight.hidden = !(scrollable && sl < max - 8);

    if (posBar && posThumb) {
      posBar.hidden = !scrollable;
      if (scrollable) {
        var track = 160;
        var thumbW = clamp((track * cw) / sw, 24, track);
        var ratio = clamp(sl / max, 0, 1);
        posThumb.style.width = thumbW.toFixed(1) + 'px';
        posThumb.style.left = ((track - thumbW) * ratio).toFixed(1) + 'px';
      }
    }
  }

  if (scroller) {
    scroller.addEventListener('scroll', updateScrollUI, { passive: true });
    scroller.addEventListener('dragstart', function (e) { e.preventDefault(); });
    window.addEventListener('resize', updateScrollUI);

    /* The wheel belongs to the board while the pointer is on it, top bar included: a wheel notch
       or a vertical swipe moves the board sideways, as on the real board, instead of scrolling
       the page past it. At either end of the board the page takes over again, so the board never
       traps the page. Ctrl+wheel stays with the browser (zoom). */
    screenEl.addEventListener('wheel', function (e) {
      if (e.ctrlKey) return;
      var max = scroller.scrollWidth - scroller.clientWidth;
      if (max <= 4) return;
      var dx = e.deltaX, dy = e.deltaY;
      var delta = Math.abs(dx) >= Math.abs(dy) ? dx : dy;
      if (!delta) return;
      if (e.deltaMode === 1) delta *= 16;
      else if (e.deltaMode === 2) delta *= scroller.clientHeight;
      var atEdge = (delta > 0 && scroller.scrollLeft >= max - 1) || (delta < 0 && scroller.scrollLeft <= 1);
      if (atEdge) return;
      e.preventDefault();
      scroller.scrollLeft = clamp(scroller.scrollLeft + delta, 0, max);
    }, { passive: false });

    /* Mouse drag-to-scroll horizontally; touch keeps native smooth horizontal swipe */
    var dragging = false;
    var dragMoved = false;
    var dragStartX = 0;
    var dragStartScroll = 0;
    scroller.addEventListener('pointerdown', function (e) {
      if (e.pointerType !== 'mouse' || e.button !== 0) return;
      if (scroller.scrollWidth - scroller.clientWidth <= 4) return;
      dragging = true;
      dragMoved = false;
      dragStartX = e.clientX;
      dragStartScroll = scroller.scrollLeft;
    });
    window.addEventListener('pointermove', function (e) {
      if (!dragging) return;
      var dx = e.clientX - dragStartX;
      if (!dragMoved && Math.abs(dx) > 5) {
        dragMoved = true;
        scroller.classList.add('is-dragging');
      }
      if (dragMoved) {
        scroller.scrollLeft = dragStartScroll - dx;
      }
    });
    function finishDrag() {
      if (!dragging) return;
      dragging = false;
      scroller.classList.remove('is-dragging');
      if (dragMoved) {
        dragJustEnded = true;
        setTimeout(function () { dragJustEnded = false; }, 40);
      }
    }
    window.addEventListener('pointerup', finishDrag);
    window.addEventListener('pointercancel', finishDrag);

    if (cueRight) {
      cueRight.addEventListener('click', function () {
        var step = Math.max(260, Math.round(scroller.clientWidth * 0.6));
        scroller.scrollTo({ left: scroller.scrollLeft + step, behavior: 'smooth' });
      });
    }
    if (cueLeft) {
      cueLeft.addEventListener('click', function () {
        var step = Math.max(260, Math.round(scroller.clientWidth * 0.6));
        scroller.scrollTo({ left: Math.max(0, scroller.scrollLeft - step), behavior: 'smooth' });
      });
    }
    if (posBar) {
      var posDragging = false;
      function jumpPos(clientX) {
        var r = posBar.getBoundingClientRect();
        var max = scroller.scrollWidth - scroller.clientWidth;
        if (max <= 0 || r.width <= 0) return;
        var thumbW = clamp((r.width * scroller.clientWidth) / scroller.scrollWidth, 24, r.width);
        var span = r.width - thumbW;
        if (span <= 0) return;
        var ratio = clamp((clientX - r.left - thumbW / 2) / span, 0, 1);
        scroller.scrollLeft = ratio * max;
      }
      posBar.addEventListener('pointerdown', function (e) {
        if (e.button !== 0) return;
        posDragging = true;
        if (posBar.setPointerCapture) posBar.setPointerCapture(e.pointerId);
        jumpPos(e.clientX);
      });
      posBar.addEventListener('pointermove', function (e) { if (posDragging) jumpPos(e.clientX); });
      posBar.addEventListener('pointerup', function () { posDragging = false; });
      posBar.addEventListener('pointercancel', function () { posDragging = false; });
    }
    updateScrollUI();
  }

  /* ==================== 5. Quick Look (hover-to-Space + click + keyboard) ==================== */
  var allTiles = [].slice.call(document.querySelectorAll('.hero-screen .tile[data-app]'));
  var qlCards = [].slice.call(document.querySelectorAll('.hero-screen .tile[data-ql]'));
  var ql = document.getElementById('quicklook');
  var box = ql.querySelector('.ql-box');
  var page = ql.querySelector('.ql-page');
  var mini = ql.querySelector('.ql-mini');
  var qlTag = ql.querySelector('.ql-tag');
  var CLOSE_MS = 190;
  var qlOpener = null;
  var qlCurrentApp = null;
  var closeTimer = 0;

  function tileApp(tile) {
    return tile ? APPS[tile.getAttribute('data-app')] || null : null;
  }
  function tileName(tile) {
    var a = tileApp(tile);
    return (a && a.name) || tile.getAttribute('data-name') || '';
  }

  function tileIconHTML(tile, cls) {
    var builtin = tile && tile.querySelector('.builtin');
    if (builtin) {
      var isGlyph = builtin.classList.contains('glyph');
      var st = builtin.getAttribute('style');
      return '<span class="' + cls + (isGlyph ? ' glyph' : '') + '"' + (st ? ' style="' + esc(st) + '"' : '') + '>' + builtin.innerHTML + '</span>';
    }
    var img = tile && tile.querySelector('.logo img');
    if (img) {
      return '<span class="' + cls + ' is-img"><img src="' + esc(img.getAttribute('src')) + '" alt=""></span>';
    }
    return '<span class="' + cls + '"></span>';
  }

  function drawChart(series, cap) {
    var chart = page.querySelector('.ql-chart');
    if (!chart || !series) return;
    chart.innerHTML = series.map(function (h, i) {
      return '<i' + (i === series.length - 1 ? ' class="now"' : '') + ' style="height:' + Number(h) + '%"></i>';
    }).join('');
    var c = page.querySelector('[data-ql-cap]');
    if (c && cap) c.textContent = cap;
  }

  function openQuickLook(tile) {
    if (!tile) return;
    closeContextMenu();
    closeTopPopovers();
    var app = tileApp(tile);
    var qlId = tile.getAttribute('data-ql');
    var tpl = qlId ? document.querySelector('template[data-ql="' + qlId + '"]') : null;

    clearTimeout(closeTimer);
    ql.classList.remove('is-closing');
    box.classList.remove('is-closing');
    qlOpener = tile;
    qlCurrentApp = app;

    box.querySelector('.ql-name').textContent = tileName(tile);
    if (qlTag) qlTag.textContent = tpl ? (tile.classList.contains('is-agent') ? (IS_EN ? 'Agent Preview' : 'Agent 预览页') : (IS_EN ? 'Quick Preview' : '交互预览')) : (IS_EN ? 'App Overview' : '应用概览');

    /* Clear any leftover inline style (--mg-*) before copying the new tile's icon */
    mini.removeAttribute('style');
    var builtin = tile.querySelector('.builtin');
    var logoImg = tile.querySelector('.logo img');
    if (builtin) {
      mini.className = builtin.classList.contains('glyph') ? 'ql-mini glyph' : 'ql-mini';
      mini.innerHTML = builtin.innerHTML;
      if (builtin.getAttribute('style')) mini.setAttribute('style', builtin.getAttribute('style'));
    } else if (logoImg) {
      mini.className = 'ql-mini is-img';
      mini.innerHTML = '<img src="' + esc(logoImg.getAttribute('src')) + '" alt="" style="width:14px;height:14px;object-fit:contain">';
    } else {
      mini.className = 'ql-mini';
      mini.innerHTML = '';
    }

    page.innerHTML = '';
    if (tpl) {
      page.appendChild(tpl.content.cloneNode(true));
      var on = page.querySelector('.ql-pill[aria-pressed="true"]');
      if (on && on.getAttribute('data-chart')) {
        drawChart(on.getAttribute('data-chart').split(','), on.getAttribute('data-cap'));
      }
    } else if (app) {
      page.innerHTML =
        '<div class="hs-appcard">' +
          tileIconHTML(tile, 'hs-ac-logo') +
          '<div class="hs-ac-text">' +
            '<div class="hs-ac-name">' + esc(app.name) + '</div>' +
            '<div class="hs-ac-status"><i class="dot ok" aria-hidden="true"></i><span>' + (IS_EN ? 'Running · ' : '运行中 · ') + esc(app.kind) + '</span></div>' +
            '<div class="hs-ac-desc">' + esc(app.desc) + '</div>' +
            '<div class="hs-ac-url">' + esc(app.lan) + '</div>' +
          '</div>' +
        '</div>';
    }

    box.setAttribute('aria-label', (IS_EN ? 'Preview ' : '预览 ') + tileName(tile));
    qlCards.forEach(function (c) { c.setAttribute('aria-expanded', c === tile ? 'true' : 'false'); });

    /* Measure resting box without stale transform, then animate from the target tile */
    box.style.removeProperty('--dx');
    box.style.removeProperty('--dy');
    box.style.removeProperty('--sx');
    box.style.removeProperty('--sy');
    ql.style.animation = 'none';
    box.style.animation = 'none';
    ql.hidden = false;
    var a = tile.getBoundingClientRect();
    var b = box.getBoundingClientRect();
    if (a.width > 0 && b.width > 0) {
      box.style.setProperty('--dx', Math.round(a.left + a.width / 2 - (b.left + b.width / 2)) + 'px');
      box.style.setProperty('--dy', Math.round(a.top + a.height / 2 - (b.top + b.height / 2)) + 'px');
      box.style.setProperty('--sx', clamp(a.width / b.width, 0.06, 1));
      box.style.setProperty('--sy', clamp(a.height / b.height, 0.06, 1));
    }
    void box.offsetWidth;
    ql.style.animation = '';
    box.style.animation = '';
    syncScrollLock();
    box.focus({ preventScroll: true });
  }

  function closeQuickLook(restoreFocus) {
    if (ql.hidden || ql.classList.contains('is-closing')) return;
    ql.classList.add('is-closing');
    box.classList.add('is-closing');
    var done = false;
    function end(e) {
      if (e && e.target !== box) return;
      if (done) return;
      done = true;
      clearTimeout(closeTimer);
      box.removeEventListener('animationend', end);
      ql.hidden = true;
      ql.classList.remove('is-closing');
      box.classList.remove('is-closing');
      syncScrollLock();
      if (qlOpener) {
        qlOpener.setAttribute('aria-expanded', 'false');
        if (restoreFocus !== false && qlOpener.tabIndex >= 0) {
          qlOpener.focus({ preventScroll: true });
        }
      }
    }
    box.addEventListener('animationend', end);
    closeTimer = setTimeout(end, CLOSE_MS + 60);
  }

  qlCards.forEach(function (card) {
    card.classList.add('look');
    card.setAttribute('role', 'button');
    card.setAttribute('tabindex', '0');
    card.setAttribute('aria-haspopup', 'dialog');
    card.setAttribute('aria-expanded', 'false');
    card.setAttribute('aria-label', tileName(card) + (IS_EN ? ', Space to preview' : '，空格预览'));
    card.addEventListener('click', function () {
      if (dragJustEnded) return;
      openQuickLook(card);
    });
  });

  [].slice.call(document.querySelectorAll('.hero-screen .tile.icon')).forEach(function (tile) {
    tile.setAttribute('role', 'button');
    tile.setAttribute('tabindex', '0');
    tile.setAttribute('aria-label', tileName(tile) + (IS_EN ? ', Space to preview, Enter to open' : '，空格预览，回车打开'));
    tile.addEventListener('click', function () {
      if (dragJustEnded) return;
      openApp(tileApp(tile));
    });
  });

  box.querySelectorAll('.ql-bar button').forEach(function (b, i) {
    b.addEventListener('click', function () {
      if (i === 0) openApp(qlCurrentApp);
      else closeQuickLook();
    });
  });
  ql.addEventListener('click', function (e) { if (e.target === ql) closeQuickLook(); });

  page.addEventListener('click', function (e) {
    var pill = e.target.closest('.ql-pill');
    if (!pill) return;
    [].forEach.call(pill.parentNode.querySelectorAll('.ql-pill'), function (b) {
      b.setAttribute('aria-pressed', b === pill ? 'true' : 'false');
    });
    var show = pill.getAttribute('data-show');
    if (show) {
      [].forEach.call(page.querySelectorAll('.ql-rows > li'), function (li) {
        li.hidden = show !== 'all' && li.getAttribute('data-g') !== show;
      });
    }
    if (pill.getAttribute('data-chart')) {
      drawChart(pill.getAttribute('data-chart').split(','), pill.getAttribute('data-cap'));
    }
  });

  /* Track hovered tile accurately so Space works immediately on hover without prior click */
  var hoveredTile = null;
  var pointerX = null;
  var pointerY = null;
  window.addEventListener('pointermove', function (e) {
    pointerX = e.clientX;
    pointerY = e.clientY;
    var t = e.target instanceof Element ? e.target.closest('.hero-screen .tile[data-app]') : null;
    hoveredTile = t;
  }, { passive: true });
  window.addEventListener('mouseover', function (e) {
    var t = e.target instanceof Element ? e.target.closest('.hero-screen .tile[data-app]') : null;
    if (t) {
      hoveredTile = t;
      /* Mirror web/src/home/keyboard.ts: moving pointer onto a board tile blurs a topbar button
         or a site nav link (say, the Demo link just clicked) so Space acts on the hovered card */
      if (ql.hidden && menuEl.hidden && !activePop) {
        var active = document.activeElement;
        if (active instanceof HTMLElement && active.closest('.hs-top, header.top') !== null) active.blur();
      }
    }
  }, { passive: true });
  window.addEventListener('mouseout', function (e) {
    if (!e.relatedTarget) { hoveredTile = null; pointerX = null; pointerY = null; return; }
    if (hoveredTile && !(e.relatedTarget instanceof Node && hoveredTile.contains(e.relatedTarget))) {
      hoveredTile = e.relatedTarget instanceof Element ? e.relatedTarget.closest('.hero-screen .tile[data-app]') : null;
    }
  }, { passive: true });

  function tileAtPointer() {
    var cssHover = document.querySelector('.hero-screen .tile[data-app]:hover');
    if (cssHover) return cssHover;
    if (pointerX !== null && pointerY !== null) {
      var el = document.elementFromPoint(pointerX, pointerY);
      return el ? el.closest('.hero-screen .tile[data-app]') : null;
    }
    if (hoveredTile && hoveredTile.isConnected) return hoveredTile;
    return null;
  }

  /* Whether the pointer is on the demo (the hero screen), whatever part of it */
  var demoScreen = document.querySelector('.hero-screen');
  function pointerOnDemo() {
    if (pointerX === null || pointerY === null || !demoScreen) return false;
    var r = demoScreen.getBoundingClientRect();
    return pointerX >= r.left && pointerX <= r.right && pointerY >= r.top && pointerY <= r.bottom;
  }
  var hintTimer = 0;
  function demoHint() {
    if (hintTimer) return;
    hintTimer = setTimeout(function () { hintTimer = 0; }, 1600);
    showToast(IS_EN ? 'Hover over a card and press Space to preview' : '把鼠标移到一张卡片上，再按空格预览');
  }

  /* ==================== 6. Topbar Popovers (Bell) ==================== */
  var popScrim = document.getElementById('hs-pop-scrim');
  var bellBtn = document.querySelector('[data-hs-bell]');
  var settingsBtn = document.querySelector('[data-hs-settings]');
  var healthBtn = document.querySelector('[data-hs-health]');
  var appearanceBtn = document.querySelector('[data-hs-appearance]');
  var bellPanel = document.getElementById('hs-bell');
  var activePop = null;

  function anchorPanel(panel, btn) {
    panel.style.visibility = 'hidden';
    panel.hidden = false;
    var br = btn.getBoundingClientRect();
    var pw = panel.offsetWidth;
    var ph = panel.offsetHeight;
    var left = clamp(br.right - pw, 12, window.innerWidth - pw - 12);
    var top = br.bottom + 8;
    if (top + ph > window.innerHeight - 12) top = Math.max(12, window.innerHeight - ph - 12);
    panel.style.left = Math.round(left) + 'px';
    panel.style.top = Math.round(top) + 'px';
    panel.style.visibility = '';
  }

  function closeTopPopovers() {
    if (!activePop) return;
    if (bellPanel) bellPanel.hidden = true;
    if (popScrim) popScrim.hidden = true;
    if (bellBtn) bellBtn.setAttribute('aria-expanded', 'false');
    activePop = null;
  }

  function togglePopover(which) {
    closeContextMenu();
    if (activePop === which) { closeTopPopovers(); return; }
    closeTopPopovers();
    if (which !== 'bell' || !bellPanel || !bellBtn) return;
    activePop = which;
    popScrim.hidden = false;
    bellBtn.setAttribute('aria-expanded', 'true');
    anchorPanel(bellPanel, bellBtn);
  }

  function promptQuickStart() {
    closeContextMenu(false);
    closeTopPopovers();
    showToast(DEMO_CTA_TOAST);
  }

  if (popScrim) popScrim.addEventListener('click', closeTopPopovers);
  if (bellBtn) bellBtn.addEventListener('click', function () { togglePopover('bell'); });
  if (appearanceBtn) appearanceBtn.addEventListener('click', promptQuickStart);
  if (settingsBtn) settingsBtn.addEventListener('click', promptQuickStart);
  if (healthBtn) healthBtn.addEventListener('click', promptQuickStart);

  [].slice.call(document.querySelectorAll('[data-hs-open-settings]')).forEach(function (b) {
    b.addEventListener('click', promptQuickStart);
  });
  [].slice.call(document.querySelectorAll('[data-hs-bell-item]')).forEach(function (row) {
    function act() {
      var title = row.getAttribute('data-hs-bell-item') || (IS_EN ? 'Notification' : '通知');
      closeTopPopovers();
      showToast(IS_EN ? 'Demo: In Hearth, clicking "' + title + '" jumps directly to the app' : '示意：在 Hearth 里，点击「' + title + '」会直达对应应用页面');
    }
    row.addEventListener('click', act);
    row.addEventListener('keydown', function (e) {
      if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); act(); }
    });
  });

  /* ==================== 7. Context Menu (mirrors web/src/home/ContextMenu.tsx) ==================== */
  var menuEl = document.getElementById('hs-menu');
  var menuTile = null;
  var menuScrollSettled = false;
  var menuSettleTimer = 0;

  function placeMenu(x, y, mw, mh) {
    var margin = 8;
    var vw = window.innerWidth;
    var vh = window.innerHeight;
    function fit(pos, size, limit) {
      var p = pos + size + margin <= limit ? pos : pos - size;
      p = Math.min(p, limit - size - margin);
      return Math.max(p, margin);
    }
    return { left: Math.round(fit(x, mw, vw)), top: Math.round(fit(y, mh, vh)) };
  }

  function closeContextMenu(restoreFocus) {
    if (menuEl.hidden) return;
    menuEl.hidden = true;
    clearTimeout(menuSettleTimer);
    if (menuTile) {
      menuTile.classList.remove('is-selected');
      if (restoreFocus && menuTile.tabIndex >= 0) menuTile.focus({ preventScroll: true });
      menuTile = null;
    }
  }

  function openContextMenu(tile, x, y) {
    var app = tileApp(tile);
    if (!app) return;
    closeTopPopovers();
    closeContextMenu(false);
    menuTile = tile;
    tile.classList.add('is-selected');
    var curSize = tile.getAttribute('data-size') || app.size || 'icon';
    var declared = app.sizes || [];

    var sizesHtml = SIZE_ORDER.map(function (s) {
      var isOn = s === curSize;
      var has = s === 'icon' || declared.indexOf(s) >= 0;
      var cls = (isOn ? 'on' : '') + (!has ? (isOn ? ' missing' : 'missing') : '');
      return '<button type="button" role="menuitemradio" aria-checked="' + (isOn ? 'true' : 'false') + '" class="' + cls + '" data-m-size="' + s + '">' + SIZE_LABELS[s] + '</button>';
    }).join('');

    menuEl.innerHTML = IS_EN ? (
      '<button type="button" role="menuitem" class="hs-m-hd" data-m-act="copy-addr" title="Click to copy address">' +
        tileIconHTML(tile, 'hs-m-logo') +
        '<div class="hs-m-text"><b>' + esc(app.name) + '</b><span><i class="dot ok" aria-hidden="true"></i>Running · ' + esc(app.addr) + '</span></div>' +
      '</button>' +
      '<hr>' +
      '<button type="button" role="menuitem" class="hs-mi" data-m-act="open">Open App<span class="r">↗</span></button>' +
      '<button type="button" role="menuitem" class="hs-mi" data-m-act="preview">Preview<span class="r">Space</span></button>' +
      '<button type="button" role="menuitem" class="hs-mi" data-m-act="copy-id">Copy App ID<span class="r">' + esc(app.id) + '</span></button>' +
      '<button type="button" role="menuitem" class="hs-mi" data-m-act="agent">Copy Prompt for Agent</button>' +
      '<hr>' +
      '<div class="hs-sz-label">Display As</div>' +
      '<div class="hs-m-sizes" role="group" aria-label="Display As">' + sizesHtml + '</div>' +
      '<hr>' +
      '<button type="button" role="menuitem" class="hs-mi" data-m-act="settings" aria-disabled="true">App Settings…</button>' +
      '<hr>' +
      '<button type="button" role="menuitem" class="hs-mi danger" data-m-act="remove">Remove from Home</button>'
    ) : (
      '<button type="button" role="menuitem" class="hs-m-hd" data-m-act="copy-addr" title="点击复制地址">' +
        tileIconHTML(tile, 'hs-m-logo') +
        '<div class="hs-m-text"><b>' + esc(app.name) + '</b><span><i class="dot ok" aria-hidden="true"></i>运行中 · ' + esc(app.addr) + '</span></div>' +
      '</button>' +
      '<hr>' +
      '<button type="button" role="menuitem" class="hs-mi" data-m-act="open">打开应用<span class="r">↗</span></button>' +
      '<button type="button" role="menuitem" class="hs-mi" data-m-act="preview">预览<span class="r">空格</span></button>' +
      '<button type="button" role="menuitem" class="hs-mi" data-m-act="copy-id">复制 App ID<span class="r">' + esc(app.id) + '</span></button>' +
      '<button type="button" role="menuitem" class="hs-mi" data-m-act="agent">复制给 Agent 的提示词</button>' +
      '<hr>' +
      '<div class="hs-sz-label">显示为</div>' +
      '<div class="hs-m-sizes" role="group" aria-label="显示为">' + sizesHtml + '</div>' +
      '<hr>' +
      '<button type="button" role="menuitem" class="hs-mi" data-m-act="settings" aria-disabled="true">应用设置…</button>' +
      '<hr>' +
      '<button type="button" role="menuitem" class="hs-mi danger" data-m-act="remove">从主屏移除</button>'
    );

    menuEl.setAttribute('aria-label', app.name + (IS_EN ? ' menu' : ' 菜单'));
    menuEl.style.visibility = 'hidden';
    menuEl.hidden = false;
    var p = placeMenu(x, y, menuEl.offsetWidth, menuEl.offsetHeight);
    menuEl.style.left = p.left + 'px';
    menuEl.style.top = p.top + 'px';
    menuEl.style.visibility = '';
    menuScrollSettled = false;
    clearTimeout(menuSettleTimer);
    menuSettleTimer = setTimeout(function () { menuScrollSettled = true; }, 100);
    var first = menuEl.querySelector('[role^="menuitem"]');
    if (first) first.focus({ preventScroll: true });
  }

  allTiles.forEach(function (tile) {
    tile.addEventListener('contextmenu', function (e) {
      e.preventDefault();
      e.stopPropagation();
      openContextMenu(tile, e.clientX, e.clientY);
    });
  });

  menuEl.addEventListener('contextmenu', function (e) { e.preventDefault(); });
  menuEl.addEventListener('click', function (e) {
    var btn = e.target.closest('button');
    if (!btn || !menuTile) return;
    var tile = menuTile;
    var app = tileApp(tile);
    var act = btn.getAttribute('data-m-act');
    var sz = btn.getAttribute('data-m-size');
    if (sz) {
      closeContextMenu(true);
      showToast(IS_EN
        ? 'Demo: In Hearth, switched "' + app.name + '" to ' + SIZE_LABELS[sz] + ' size'
        : '示意：在 Hearth 里，已将「' + app.name + '」切换为 ' + SIZE_LABELS[sz] + ' 尺寸');
      return;
    }
    if (act === 'copy-addr') {
      closeContextMenu(true);
      copyText(app.lan, (IS_EN ? 'Copied address: ' : '已复制地址：') + app.addr);
    } else if (act === 'open') {
      closeContextMenu(true);
      openApp(app);
    } else if (act === 'preview') {
      closeContextMenu(false);
      openQuickLook(tile);
    } else if (act === 'copy-id') {
      closeContextMenu(true);
      copyText(app.id, (IS_EN ? 'Copied App ID: ' : '已复制 App ID：') + app.id);
    } else if (act === 'agent') {
      closeContextMenu(true);
      copyText(
        IS_EN
          ? 'Create or update the home widget and preview page for Hearth app ' + app.id + ' (' + app.name + ') (ticket HT1-DEMO).'
          : '为 Hearth 应用 ' + app.id + '（' + app.name + '）制作或优化主屏组件与预览页（任务单 HT1-DEMO）。',
        IS_EN ? 'Demo: Copied Agent prompt' : '示意：已复制给 Agent 的提示词'
      );
    } else if (act === 'settings') {
      closeContextMenu(true);
      showToast(DEMO_CTA_TOAST);
    } else if (act === 'remove') {
      closeContextMenu(true);
      showToast(IS_EN ? 'Demo: Read-only preview; the full app supports one-click removal with 10s undo' : '示意：只读演示不修改主屏；正式版支持一键移除与 10 秒撤销');
    }
  });

  menuEl.addEventListener('keydown', function (e) {
    var items = [].slice.call(menuEl.querySelectorAll('[role^="menuitem"]'));
    var idx = items.indexOf(document.activeElement);
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault();
      var delta = e.key === 'ArrowDown' ? 1 : -1;
      var next = idx < 0 ? (delta > 0 ? 0 : items.length - 1) : (idx + delta + items.length) % items.length;
      items[next].focus({ preventScroll: true });
    } else if (e.key === 'Escape' || e.key === 'Tab') {
      e.preventDefault();
      closeContextMenu(true);
    }
  });

  document.addEventListener('pointerdown', function (e) {
    if (!menuEl.hidden && !(e.target instanceof Node && menuEl.contains(e.target))) {
      closeContextMenu(false);
    }
  }, true);
  window.addEventListener('scroll', function (e) {
    hoveredTile = null;
    if (!menuEl.hidden && menuScrollSettled && !(e.target instanceof Node && menuEl.contains(e.target))) {
      closeContextMenu(false);
    }
    if (activePop) {
      var insideBell = bellPanel && e.target instanceof Node && bellPanel.contains(e.target);
      if (!insideBell) closeTopPopovers();
    }
  }, true);
  window.addEventListener('resize', function () {
    closeContextMenu(false);
    closeTopPopovers();
  });

  /* ==================== 8. Global Keyboard Handling (mirrors web/src/home/keyboard.ts) ==================== */
  function isEditable(el) {
    if (!(el instanceof HTMLElement)) return false;
    if (el.isContentEditable) return true;
    var tag = el.tagName;
    if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT') return !el.readOnly && !el.disabled;
    return false;
  }

  document.addEventListener('keydown', function (e) {
    if (e.defaultPrevented || e.isComposing) return;

    /* 1. Context menu */
    if (!menuEl.hidden) {
      if (e.key === 'Escape') { e.preventDefault(); closeContextMenu(true); }
      return;
    }

    /* 2. Quick Look open: Esc or Space closes; Enter opens app; Tab traps focus */
    if (!ql.hidden) {
      var onBtn = e.target instanceof Element && !!e.target.closest('button');
      if (e.key === 'Escape') {
        e.preventDefault();
        closeQuickLook();
      } else if (e.key === ' ' && !onBtn) {
        e.preventDefault();
        if (!e.repeat) closeQuickLook();
      } else if (e.key === 'Enter' && !onBtn) {
        e.preventDefault();
        if (!e.repeat) openApp(qlCurrentApp);
      } else if (e.key === 'Tab') {
        var stops = box.querySelectorAll('button:not(:disabled)');
        if (stops.length > 0) {
          var first = stops[0];
          var last = stops[stops.length - 1];
          var active = document.activeElement;
          if (e.shiftKey && (active === first || active === box)) { e.preventDefault(); last.focus(); }
          else if (!e.shiftKey && (active === last || active === box)) { e.preventDefault(); first.focus(); }
        }
      }
      return;
    }

    /* 3. Topbar popover (bell) */
    if (activePop) {
      if (e.key === 'Escape') { e.preventDefault(); closeTopPopovers(); }
      return;
    }

    if (e.ctrlKey || e.metaKey || e.altKey) return;
    if (isEditable(e.target)) return;

    /* 4. Hover-to-Space quick look (works immediately on hover without prior click).
       With the pointer on the demo, Space is the demo's: over a tile it opens that tile's
       preview, elsewhere on the demo the press is swallowed with a hint. It never scrolls the
       page from inside the demo. */
    if (e.key === ' ' && !e.shiftKey) {
      var hovered = tileAtPointer();
      var activeTile = e.target instanceof Element ? e.target.closest('.hero-screen .tile[data-app]') : null;
      var target = hovered || activeTile;
      if (target) {
        e.preventDefault();
        if (!e.repeat) openQuickLook(target);
        return;
      }
      if (pointerOnDemo()) {
        e.preventDefault();
        if (!e.repeat) demoHint();
      }
      return;
    }

    /* Enter on a focused tile opens its preview (cards) or app toast (icons) */
    if (e.key === 'Enter' && !e.repeat && e.target instanceof Element) {
      var focusedCard = e.target.closest('.hero-screen .tile[data-ql]');
      if (focusedCard) {
        e.preventDefault();
        openQuickLook(focusedCard);
        return;
      }
      var focusedIcon = e.target.closest('.hero-screen .tile.icon[data-app]');
      if (focusedIcon) {
        e.preventDefault();
        openApp(tileApp(focusedIcon));
      }
    }
  });

  syncTheme();
})();
