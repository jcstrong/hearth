/* Hearth landing page interactive Hero demo (static, zero dependencies).
 * Mirrors web/src/ Topbar, horizontal bands, hover-to-Space quick look,
 * context menu and read-only settings dialog using the site's theme tokens.
 */
(function () {
  var root = document.documentElement;
  var SCHEME_NAMES = { ink: '纸墨', celadon: '青瓷', ultramarine: '群青', dusk: '暮紫' };
  var MODE_NAMES = { light: '亮色', dark: '暗色', night: '夜间' };
  var SIZE_ORDER = ['icon', 's', 'm', 'l', 'xl'];
  var SIZE_LABELS = { icon: '图标', s: 'S', m: 'M', l: 'L', xl: 'XL' };

  var ICONS = {
    gear: '<svg viewBox="0 0 24 24"><circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.7 1.7 0 0 0 .3 1.8l.1.1a2 2 0 1 1-2.8 2.8l-.1-.1a1.7 1.7 0 0 0-1.8-.3 1.7 1.7 0 0 0-1 1.5V21a2 2 0 1 1-4 0v-.1a1.7 1.7 0 0 0-1.1-1.5 1.7 1.7 0 0 0-1.8.3l-.1.1a2 2 0 1 1-2.8-2.8l.1-.1a1.7 1.7 0 0 0 .3-1.8 1.7 1.7 0 0 0-1.5-1H3a2 2 0 1 1 0-4h.1a1.7 1.7 0 0 0 1.5-1.1 1.7 1.7 0 0 0-.3-1.8l-.1-.1a2 2 0 1 1 2.8-2.8l.1.1a1.7 1.7 0 0 0 1.8.3H9a1.7 1.7 0 0 0 1-1.5V3a2 2 0 1 1 4 0v.1a1.7 1.7 0 0 0 1 1.5 1.7 1.7 0 0 0 1.8-.3l.1-.1a2 2 0 1 1 2.8 2.8l-.1.1a1.7 1.7 0 0 0-.3 1.8V9a1.7 1.7 0 0 0 1.5 1H21a2 2 0 1 1 0 4h-.1a1.7 1.7 0 0 0-1.5 1z"/></svg>',
    bell: '<svg viewBox="0 0 24 24"><path d="M6 16V11a6 6 0 1 1 12 0v5l1.5 2h-15z"/><path d="M10 20.5a2 2 0 0 0 4 0"/></svg>',
    globe: '<svg viewBox="0 0 24 24"><circle cx="12" cy="12" r="8.5"/><path d="M3.5 12h17"/><path d="M12 3.5c2.3 2.3 3.5 5.2 3.5 8.5s-1.2 6.2-3.5 8.5c-2.3-2.3-3.5-5.2-3.5-8.5S9.7 5.8 12 3.5z"/></svg>',
    pulse: '<svg viewBox="0 0 24 24"><path d="M3 12h4l2.5-6.5 4.5 13 2.5-6.5H21"/></svg>',
    sliders: '<svg viewBox="0 0 24 24"><path d="M6 4v6.5M6 15.5V20M12 4v2.5M12 11.5V20M18 4v9.5M18 18.5V20"/><circle cx="6" cy="13" r="2"/><circle cx="12" cy="9" r="2"/><circle cx="18" cy="16" r="2"/></svg>',
    time: '<svg viewBox="0 0 24 24"><path d="M3 12a9 9 0 1 0 3-6.7L3 8"/><path d="M3 3.5V8h4.5"/><path d="M12 7.5V12l3 1.8"/></svg>',
    code: '<svg viewBox="0 0 24 24"><path d="m8.5 7.5-4.5 4.5 4.5 4.5"/><path d="m15.5 7.5 4.5 4.5-4.5 4.5"/></svg>',
    moon: '<svg viewBox="0 0 24 24"><path d="M20 14.6A8.6 8.6 0 0 1 9.4 4a8.6 8.6 0 1 0 10.6 10.6z"/></svg>',
    close: '<svg viewBox="0 0 24 24"><path d="M6.5 6.5l11 11M17.5 6.5l-11 11"/></svg>',
    hearth: '<svg viewBox="0 0 24 24"><path d="M3.5 10.2 12 3.5l8.5 6.7V19.5a1.5 1.5 0 0 1-1.5 1.5H5a1.5 1.5 0 0 1-1.5-1.5z" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round"/><path d="M12 10c1.7 1.5 2.9 3 2.9 4.7a2.9 2.9 0 0 1-5.8 0c0-1 .5-1.8 1.1-2.5.1.8.6 1.4 1.2 1.6-.3-1.5.1-2.7.6-3.8z" fill="#D9581A"/></svg>'
  };

  /* Generic demo metadata for Hero apps (no private hosts or ports). */
  var APPS = {
    system: {
      id: 'system', name: '机器状态', kind: '官方应用', source: '内置', size: 'xl', sizes: ['s', 'm', 'l', 'xl'],
      addr: '/apps/system/', lan: 'http://192.168.1.20:7700/apps/system/', remote: 'https://home.tailnet-name.ts.net/apps/system/',
      desc: '实时查看主机 CPU、内存、负载、磁盘挂载与网络曲线。',
      workdir: '内置只读采集（/proc · /sys）', unit: 'hearth.service',
      integrations: [{ name: 'hoststat', kind: '本地采集', target: '/proc/stat · /proc/meminfo', note: '5 分钟趋势与逐核占用' }],
      notifyNote: '系统高负载或磁盘空间不足时可选接入告警'
    },
    containers: {
      id: 'containers', name: '容器', kind: '官方应用', source: '内置', size: 'm', sizes: ['s', 'm', 'l'],
      addr: '/apps/containers/', lan: 'http://192.168.1.20:7700/apps/containers/', remote: 'https://home.tailnet-name.ts.net/apps/containers/',
      desc: '通过 Docker Socket 只读展示宿主机全部容器运行状态与内存排行。',
      workdir: '内置只读采集（Docker Socket）', unit: 'hearth.service',
      integrations: [{ name: 'docker', kind: '本地接口', target: 'unix:///var/run/docker.sock', note: '只读列举容器状态' }],
      notifyNote: '关键容器异常退出时推送提醒'
    },
    certs: {
      id: 'certs', name: '证书到期提醒', kind: 'Agent 发布', source: '本地服务', size: 's', sizes: ['s', 'm'],
      addr: '192.168.1.20:8501', lan: 'http://192.168.1.20:8501/', remote: 'https://home.tailnet-name.ts.net:8443/',
      desc: '每日巡检自用域名的 TLS 证书有效期，到期前 7 天自动推送手机提醒。',
      workdir: '/home/jun/apps/ssl-watch', unit: 'ssl-watch.service',
      integrations: [
        { name: 'tls-probe', kind: 'CLI / 守护', target: '127.0.0.1:9301/api/hearth/summary', note: '每日 09:00 巡检' },
        { name: 'cloudflare', kind: 'HTTP API', target: 'https://api.cloudflare.com/client/v4/', note: '密钥掩码 •••• 7a2f（只写不读）' }
      ],
      notifyNote: '证书剩余 ≤ 7 天时每天 09:00 提醒，去重窗口 24 小时'
    },
    backup: {
      id: 'backup', name: '每日备份巡检', kind: 'Agent 发布', source: '本地服务', size: 'm', sizes: ['s', 'm'],
      addr: '192.168.1.20:8502', lan: 'http://192.168.1.20:8502/', remote: 'https://home.tailnet-name.ts.net:8444/',
      desc: '汇总凌晨 restic 增量备份日志与校验结果，失败时推送告警。',
      workdir: '/home/jun/apps/backup-watch', unit: 'backup-watch.service',
      integrations: [{ name: 'restic-log', kind: '本地文件', target: '/var/log/backup/latest.json', note: '只读解析最近 30 天记录' }],
      notifyNote: '备份完成发送常规摘要，校验失败立即高优提醒'
    },
    power: {
      id: 'power', name: '家庭用电', kind: 'Agent 发布', source: '静态托管', size: 's', sizes: ['s', 'm'],
      addr: '192.168.1.20:8503', lan: 'http://192.168.1.20:8503/', remote: 'https://home.tailnet-name.ts.net:8445/',
      desc: '汇总 Home Assistant 计量插座数据，按天与按月统计电费趋势。',
      workdir: '/home/jun/apps/home-power', unit: 'Hearth 静态托管（保留 3 个版本）',
      integrations: [{ name: 'home-assistant', kind: 'HTTP API', target: 'http://127.0.0.1:8123/api/', note: '同源只读代理 · 密钥掩码 •••• 4c91' }],
      notifyNote: '单日用电超过 25 度时提醒'
    },
    notify: {
      id: 'notify', name: '通知', kind: '官方能力', source: '内置', size: 'm', sizes: ['m'],
      addr: '/api/notify', lan: 'http://192.168.1.20:7700/', remote: 'https://home.tailnet-name.ts.net/',
      desc: '统一接收脚本、自建服务与 Bark 兼容推送，集中管理免打扰与静音。',
      workdir: '~/.local/share/hearth', unit: 'hearth.service',
      integrations: [{ name: 'bark-compat', kind: '本地入口', target: '/bark/<notify_key>/<title>/<body>', note: '兼容存量脚本免改造接入' }],
      notifyNote: '免打扰默认 00:30–07:30，结束自动推汇总'
    },
    ups: {
      id: 'ups', name: 'UPS 供电', kind: 'Agent 发布', source: '本地服务', size: 's', sizes: ['s'],
      addr: '192.168.1.20:8504', lan: 'http://192.168.1.20:8504/', remote: 'https://home.tailnet-name.ts.net:8446/',
      desc: '读取 NUT upsc 实时电量、负载功率与预估续航时间。',
      workdir: '/home/jun/apps/ups-panel', unit: 'ups-panel.service',
      integrations: [{ name: 'nut-upsc', kind: '本机 CLI', target: 'upsc ups@localhost', note: '每 30 秒采样' }],
      notifyNote: '市电断开切换到电池供电时立即推送'
    },
    downloads: {
      id: 'downloads', name: '下载队列', kind: 'Agent 发布', source: '静态托管', size: 'm', sizes: ['m', 'l'],
      addr: '192.168.1.20:8505', lan: 'http://192.168.1.20:8505/', remote: 'https://home.tailnet-name.ts.net:8447/',
      desc: '聚合 qBittorrent 活跃下载速度与最近完成任务。',
      workdir: '/home/jun/apps/dl-board', unit: 'Hearth 静态托管',
      integrations: [{ name: 'qbittorrent', kind: 'HTTP API', target: 'http://127.0.0.1:8080/api/v2/', note: '同源只读代理' }],
      notifyNote: '大型任务下载完成时推送通知'
    },
    speedtest: {
      id: 'speedtest', name: '宽带测速', kind: 'Agent 发布', source: '本地服务', size: 's', sizes: ['s'],
      addr: '192.168.1.20:8506', lan: 'http://192.168.1.20:8506/', remote: 'https://home.tailnet-name.ts.net:8448/',
      desc: '每 6 小时定时记录宽带上下行速率与延迟波动。',
      workdir: '/home/jun/apps/speed-log', unit: 'speed-log.timer',
      integrations: [{ name: 'speedtest-cli', kind: '本机 CLI', target: 'speedtest --format=json', note: '结果落盘本地 SQLite' }],
      notifyNote: '下行低于 300 Mbps 时告警'
    },
    jellyfin: { id: 'jellyfin', name: 'Jellyfin', kind: '发现 · Docker', source: 'Docker', size: 'icon', sizes: [], addr: '192.168.1.20:8096', lan: 'http://192.168.1.20:8096/', remote: 'http://100.64.0.10:8096/', desc: '家庭影音媒体库与跨端播放服务。', workdir: 'Docker 容器 jellyfin', unit: 'jellyfin/jellyfin:latest', integrations: [], notifyNote: '未接入通知' },
    immich: { id: 'immich', name: 'Immich', kind: '发现 · Docker', source: 'Docker', size: 'icon', sizes: [], addr: '192.168.1.20:2283', lan: 'http://192.168.1.20:2283/', remote: 'http://100.64.0.10:2283/', desc: '自托管手机相册自动备份与智能检索。', workdir: 'Docker 容器 immich-server', unit: 'ghcr.io/immich-app/immich-server', integrations: [], notifyNote: '未接入通知' },
    qbittorrent: { id: 'qbittorrent', name: 'qBittorrent', kind: '发现 · Docker', source: 'Docker', size: 'icon', sizes: [], addr: '192.168.1.20:8080', lan: 'http://192.168.1.20:8080/', remote: 'http://100.64.0.10:8080/', desc: '轻量 BT/PT 下载管理界面。', workdir: 'Docker 容器 qbittorrent', unit: 'lscr.io/linuxserver/qbittorrent', integrations: [], notifyNote: '未接入通知' },
    'home-assistant': { id: 'home-assistant', name: 'Home Assistant', kind: '发现 · 端口', source: '端口', size: 'icon', sizes: [], addr: '192.168.1.20:8123', lan: 'http://192.168.1.20:8123/', remote: 'http://100.64.0.10:8123/', desc: '全屋智能家居自动化中枢。', workdir: '本机端口 8123', unit: 'home-assistant.service', integrations: [], notifyNote: '未接入通知' },
    nextcloud: { id: 'nextcloud', name: 'Nextcloud', kind: '发现 · Docker', source: 'Docker', size: 'icon', sizes: [], addr: '192.168.1.20:8088', lan: 'http://192.168.1.20:8088/', remote: 'http://100.64.0.10:8088/', desc: '私有云盘、日历与联系人同步。', workdir: 'Docker 容器 nextcloud', unit: 'nextcloud:stable', integrations: [], notifyNote: '未接入通知' },
    portainer: { id: 'portainer', name: 'Portainer', kind: '发现 · Docker', source: 'Docker', size: 'icon', sizes: [], addr: '192.168.1.20:9000', lan: 'http://192.168.1.20:9000/', remote: 'http://100.64.0.10:9000/', desc: 'Docker 容器与 Compose 堆栈管理面板。', workdir: 'Docker 容器 portainer', unit: 'portainer/portainer-ce', integrations: [], notifyNote: '未接入通知' },
    grafana: { id: 'grafana', name: 'Grafana', kind: '发现 · Docker', source: 'Docker', size: 'icon', sizes: [], addr: '192.168.1.20:3000', lan: 'http://192.168.1.20:3000/', remote: 'http://100.64.0.10:3000/', desc: '时序指标可视化与监控大盘。', workdir: 'Docker 容器 grafana', unit: 'grafana/grafana', integrations: [], notifyNote: '未接入通知' },
    'pi-hole': { id: 'pi-hole', name: 'Pi-hole', kind: '发现 · Docker', source: 'Docker', size: 'icon', sizes: [], addr: '192.168.1.20:8053', lan: 'http://192.168.1.20:8053/admin', remote: 'http://100.64.0.10:8053/admin', desc: '局域网 DNS 广告拦截与查询统计。', workdir: 'Docker 容器 pihole', unit: 'pihole/pihole', integrations: [], notifyNote: '未接入通知' },
    tailscale: { id: 'tailscale', name: 'Tailscale', kind: '发现 · 端口', source: '端口', size: 'icon', sizes: [], addr: 'home.tailnet-name.ts.net', lan: 'http://192.168.1.20:5252/', remote: 'https://login.tailscale.com/admin/', desc: '私有 Mesh 组网与零配置远程 HTTPS。', workdir: '本机 tailscaled', unit: 'tailscaled.service', integrations: [], notifyNote: '未接入通知' },
    syncthing: { id: 'syncthing', name: 'Syncthing', kind: '发现 · 端口', source: '端口', size: 'icon', sizes: [], addr: '192.168.1.20:8384', lan: 'http://192.168.1.20:8384/', remote: 'http://100.64.0.10:8384/', desc: '跨设备点对点实时文件同步。', workdir: '本机端口 8384', unit: 'syncthing.service', integrations: [], notifyNote: '未接入通知' },
    sonarr: { id: 'sonarr', name: 'Sonarr', kind: '发现 · Docker', source: 'Docker', size: 'icon', sizes: [], addr: '192.168.1.20:8989', lan: 'http://192.168.1.20:8989/', remote: 'http://100.64.0.10:8989/', desc: '剧集自动追更与整理。', workdir: 'Docker 容器 sonarr', unit: 'lscr.io/linuxserver/sonarr', integrations: [], notifyNote: '未接入通知' },
    navidrome: { id: 'navidrome', name: 'Navidrome', kind: '发现 · Docker', source: 'Docker', size: 'icon', sizes: [], addr: '192.168.1.20:4533', lan: 'http://192.168.1.20:4533/', remote: 'http://100.64.0.10:4533/', desc: '轻量个人音乐流媒体服务器。', workdir: 'Docker 容器 navidrome', unit: 'deluan/navidrome', integrations: [], notifyNote: '未接入通知' },
    gitea: { id: 'gitea', name: 'Gitea', kind: '发现 · Docker', source: 'Docker', size: 'icon', sizes: [], addr: '192.168.1.20:3001', lan: 'http://192.168.1.20:3001/', remote: 'http://100.64.0.10:3001/', desc: '自托管轻量 Git 代码仓库与 CI。', workdir: 'Docker 容器 gitea', unit: 'gitea/gitea', integrations: [], notifyNote: '未接入通知' },
    paperless: { id: 'paperless', name: 'Paperless', kind: '发现 · Docker', source: 'Docker', size: 'icon', sizes: [], addr: '192.168.1.20:8010', lan: 'http://192.168.1.20:8010/', remote: 'http://100.64.0.10:8010/', desc: '票据与文档 OCR 自动归档与全文检索。', workdir: 'Docker 容器 paperless-ngx', unit: 'ghcr.io/paperless-ngx/paperless-ngx', integrations: [], notifyNote: '未接入通知' },
    vaultwarden: { id: 'vaultwarden', name: 'Vaultwarden', kind: '发现 · Docker', source: 'Docker', size: 'icon', sizes: [], addr: '192.168.1.20:8222', lan: 'http://192.168.1.20:8222/', remote: 'https://home.tailnet-name.ts.net:8449/', desc: '自托管密码库（Bitwarden 协议兼容）。', workdir: 'Docker 容器 vaultwarden', unit: 'vaultwarden/server', integrations: [], notifyNote: '未接入通知' }
  };

  function esc(str) {
    return String(str == null ? '' : str)
      .replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
  }
  function clamp(v, lo, hi) { return Math.min(hi, Math.max(lo, v)); }

  /* ==================== 1. Theme & Scheme Sync ==================== */
  /* Product board theme (data-mode / data-scheme) is decoupled from the
   * landing page shell (data-site-mode) so playing with Hearth's 4 schemes
   * and 3 modes only repaints the product demos, never the website itself. */
  var modeButtons = [].slice.call(document.querySelectorAll('[data-set-mode]'));
  var schemeButtons = [].slice.call(document.querySelectorAll('[data-set-scheme]'));
  var hsModeButtons = [].slice.call(document.querySelectorAll('[data-hs-mode]'));
  var hsSchemeButtons = [].slice.call(document.querySelectorAll('[data-hs-scheme]'));
  var siteModeButtons = [].slice.call(document.querySelectorAll('[data-set-site-mode]'));
  var schemeName = document.querySelector('[data-scheme-name]');
  var tints = [].slice.call(document.querySelectorAll('meta[name="theme-color"]'));
  var fadeTimer = 0;

  function systemDark() {
    return !!(window.matchMedia && window.matchMedia('(prefers-color-scheme: dark)').matches);
  }
  function effectiveSiteMode() {
    return root.getAttribute('data-site-mode') || (systemDark() ? 'dark' : 'light');
  }
  function effectiveMode() {
    return root.getAttribute('data-mode') || 'light';
  }
  function effectiveScheme() {
    return root.getAttribute('data-scheme') || 'ink';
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
  function syncTheme() {
    var siteMode = effectiveSiteMode();
    var mode = effectiveMode();
    var scheme = effectiveScheme();
    siteModeButtons.forEach(function (b) { b.setAttribute('aria-pressed', b.getAttribute('data-set-site-mode') === siteMode ? 'true' : 'false'); });
    modeButtons.forEach(function (b) { b.setAttribute('aria-pressed', b.getAttribute('data-set-mode') === mode ? 'true' : 'false'); });
    schemeButtons.forEach(function (b) { b.setAttribute('aria-pressed', b.getAttribute('data-set-scheme') === scheme ? 'true' : 'false'); });
    hsModeButtons.forEach(function (b) { b.setAttribute('aria-checked', b.getAttribute('data-hs-mode') === mode ? 'true' : 'false'); });
    hsSchemeButtons.forEach(function (b) { b.setAttribute('aria-checked', b.getAttribute('data-hs-scheme') === scheme ? 'true' : 'false'); });
    if (schemeName) schemeName.textContent = SCHEME_NAMES[scheme] || SCHEME_NAMES.ink;
    tint();
    if (!stDialog.hidden && stCurrentRoute === 'general') renderSettingsBody();
  }
  function setSiteMode(v) {
    crossfade();
    root.setAttribute('data-site-mode', v);
    try { localStorage.setItem('hearth-site-mode', v); } catch (e) {}
    syncTheme();
  }
  function setMode(v) {
    crossfade();
    root.setAttribute('data-mode', v);
    try { localStorage.setItem('hearth-mode', v); } catch (e) {}
    syncTheme();
  }
  function setScheme(v) {
    crossfade();
    root.setAttribute('data-scheme', v);
    try { localStorage.setItem('hearth-scheme', v); } catch (e) {}
    syncTheme();
  }
  siteModeButtons.forEach(function (b) { b.addEventListener('click', function () { setSiteMode(b.getAttribute('data-set-site-mode')); }); });
  modeButtons.forEach(function (b) { b.addEventListener('click', function () { setMode(b.getAttribute('data-set-mode')); }); });
  schemeButtons.forEach(function (b) { b.addEventListener('click', function () { setScheme(b.getAttribute('data-set-scheme')); }); });
  hsModeButtons.forEach(function (b) { b.addEventListener('click', function () { setMode(b.getAttribute('data-hs-mode')); }); });
  hsSchemeButtons.forEach(function (b) { b.addEventListener('click', function () { setScheme(b.getAttribute('data-hs-scheme')); }); });
  if (window.matchMedia) {
    var mq = window.matchMedia('(prefers-color-scheme: dark)');
    if (mq.addEventListener) mq.addEventListener('change', syncTheme);
  }

  /* ==================== 2. Copy Buttons & Toast ==================== */
  var toast = document.getElementById('toast');
  var toastTimer = 0;
  function showToast(text) {
    toast.textContent = text;
    toast.hidden = false;
    clearTimeout(toastTimer);
    toastTimer = setTimeout(function () { toast.hidden = true; }, 2800);
  }
  function copyText(text, okMsg) {
    if (navigator.clipboard && navigator.clipboard.writeText) {
      navigator.clipboard.writeText(text).then(function () { showToast(okMsg || '已复制'); }, function () { showToast(okMsg || '示意：已复制'); });
    } else {
      showToast(okMsg || '示意：已复制');
    }
  }
  function openApp(app) {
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
        label.textContent = ok ? '已复制' : '复制失败，请手动复制';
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
    var want = !ql.hidden || !stDialog.hidden;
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

    /* Horizontal wheel & Shift+wheel inside the board without trapping native trackpad momentum or normal vertical page scroll */
    scroller.addEventListener('wheel', function (e) {
      if (e.ctrlKey) return;
      var max = scroller.scrollWidth - scroller.clientWidth;
      if (max <= 4) return;
      if (e.deltaX !== 0) {
        if (Math.abs(e.deltaX) < Math.abs(e.deltaY)) return;
        var atEdge = (e.deltaX > 0 && scroller.scrollLeft >= max - 1) || (e.deltaX < 0 && scroller.scrollLeft <= 1);
        if (atEdge) e.preventDefault();
        return;
      }
      if (e.shiftKey && e.deltaY !== 0) {
        e.preventDefault();
        scroller.scrollLeft = clamp(scroller.scrollLeft + e.deltaY, 0, max);
      }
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

  function appIconHTML(appId, cls) {
    var tile = document.querySelector('.hero-screen .tile[data-app="' + appId + '"]');
    if (tile) return tileIconHTML(tile, cls);
    return '<span class="' + cls + '">' + ICONS.hearth + '</span>';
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
    if (qlTag) qlTag.textContent = tpl ? (tile.classList.contains('is-agent') ? 'Agent 预览页' : '交互预览') : '应用概览';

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
            '<div class="hs-ac-status"><i class="dot ok" aria-hidden="true"></i><span>运行中 · ' + esc(app.kind) + '</span></div>' +
            '<div class="hs-ac-desc">' + esc(app.desc) + '</div>' +
            '<div class="hs-ac-url">' + esc(app.lan) + '</div>' +
          '</div>' +
        '</div>';
    }

    box.setAttribute('aria-label', '预览 ' + tileName(tile));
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
    card.setAttribute('aria-label', tileName(card) + '，空格预览');
    card.addEventListener('click', function () {
      if (dragJustEnded) return;
      openQuickLook(card);
    });
  });

  [].slice.call(document.querySelectorAll('.hero-screen .tile.icon')).forEach(function (tile) {
    tile.setAttribute('role', 'button');
    tile.setAttribute('tabindex', '0');
    tile.setAttribute('aria-label', tileName(tile) + '，空格预览，回车打开');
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
      /* Mirror web/src/home/keyboard.ts: moving pointer onto a board tile blurs a topbar button so Space acts on the hovered card */
      if (ql.hidden && stDialog.hidden && menuEl.hidden && !activePop) {
        var active = document.activeElement;
        if (active instanceof HTMLElement && active.closest('.hs-top') !== null) active.blur();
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

  /* ==================== 6. Topbar Popovers (Bell & Appearance) ==================== */
  var popScrim = document.getElementById('hs-pop-scrim');
  var bellBtn = document.querySelector('[data-hs-bell]');
  var settingsBtn = document.querySelector('[data-hs-settings]');
  var healthBtn = document.querySelector('[data-hs-health]');
  var appearanceBtn = document.querySelector('[data-hs-appearance]');
  var bellPanel = document.getElementById('hs-bell');
  var drawerPanel = document.getElementById('hs-drawer');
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
    if (drawerPanel) drawerPanel.hidden = true;
    if (popScrim) popScrim.hidden = true;
    if (bellBtn) bellBtn.setAttribute('aria-expanded', 'false');
    if (appearanceBtn) appearanceBtn.setAttribute('aria-expanded', 'false');
    activePop = null;
  }

  function togglePopover(which) {
    closeContextMenu();
    if (activePop === which) { closeTopPopovers(); return; }
    closeTopPopovers();
    activePop = which;
    popScrim.hidden = false;
    if (which === 'bell') {
      bellBtn.setAttribute('aria-expanded', 'true');
      anchorPanel(bellPanel, bellBtn);
    } else if (which === 'appearance') {
      appearanceBtn.setAttribute('aria-expanded', 'true');
      anchorPanel(drawerPanel, appearanceBtn);
    }
  }

  if (popScrim) popScrim.addEventListener('click', closeTopPopovers);
  if (bellBtn) bellBtn.addEventListener('click', function () { togglePopover('bell'); });
  if (appearanceBtn) appearanceBtn.addEventListener('click', function () { togglePopover('appearance'); });
  if (settingsBtn) settingsBtn.addEventListener('click', function () { openSettings('general', settingsBtn); });
  if (healthBtn) healthBtn.addEventListener('click', function () { openSettings('diagnostics', healthBtn); });

  [].slice.call(document.querySelectorAll('[data-hs-close-drawer]')).forEach(function (b) {
    b.addEventListener('click', closeTopPopovers);
  });
  [].slice.call(document.querySelectorAll('[data-hs-open-settings]')).forEach(function (b) {
    b.addEventListener('click', function () {
      var target = b.getAttribute('data-hs-open-settings') || 'general';
      closeTopPopovers();
      openSettings(target, b);
    });
  });
  [].slice.call(document.querySelectorAll('[data-hs-bell-item]')).forEach(function (row) {
    function act() {
      var title = row.getAttribute('data-hs-bell-item') || '通知';
      closeTopPopovers();
      showToast('示意：在 Hearth 里，点击「' + title + '」会直达对应应用页面');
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

    menuEl.innerHTML =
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
      '<button type="button" role="menuitem" class="hs-mi" data-m-act="settings">应用设置…</button>' +
      '<hr>' +
      '<button type="button" role="menuitem" class="hs-mi danger" data-m-act="remove">从主屏移除</button>';

    menuEl.setAttribute('aria-label', app.name + ' 菜单');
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
      showToast('示意：在 Hearth 里，已将「' + app.name + '」切换为 ' + SIZE_LABELS[sz] + ' 尺寸');
      return;
    }
    if (act === 'copy-addr') {
      closeContextMenu(true);
      copyText(app.lan, '已复制地址：' + app.addr);
    } else if (act === 'open') {
      closeContextMenu(true);
      openApp(app);
    } else if (act === 'preview') {
      closeContextMenu(false);
      openQuickLook(tile);
    } else if (act === 'copy-id') {
      closeContextMenu(true);
      copyText(app.id, '已复制 App ID：' + app.id);
    } else if (act === 'agent') {
      closeContextMenu(true);
      copyText('为 Hearth 应用 ' + app.id + '（' + app.name + '）制作或优化主屏组件与预览页（任务单 HT1-DEMO）。', '示意：已复制给 Agent 的提示词');
    } else if (act === 'settings') {
      closeContextMenu(false);
      openSettings('app:' + app.id, tile);
    } else if (act === 'remove') {
      closeContextMenu(true);
      showToast('示意：只读演示不修改主屏；正式版支持一键移除与 10 秒撤销');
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
      var insideDrawer = drawerPanel && e.target instanceof Node && drawerPanel.contains(e.target);
      if (!insideBell && !insideDrawer) closeTopPopovers();
    }
  }, true);
  window.addEventListener('resize', function () {
    closeContextMenu(false);
    closeTopPopovers();
  });

  /* ==================== 8. Read-only Settings Dialog (mirrors web/src/settings/) ==================== */
  var stScrim = document.getElementById('st-scrim');
  var stDialog = document.getElementById('st-dialog');
  var stSide = document.getElementById('st-side');
  var stTitle = document.getElementById('st-title');
  var stBody = document.getElementById('st-body');
  var stBack = document.getElementById('st-back');
  var stClose = document.getElementById('st-close');
  var stCurrentRoute = 'general';
  var stOpener = null;

  var SIDE_APP_IDS = ['system', 'containers', 'certs', 'backup', 'power', 'jellyfin', 'immich', 'qbittorrent', 'home-assistant'];

  function renderSettingsSide() {
    var hearthEntries = [
      { id: 'general', label: '通用', icon: ICONS.gear },
      { id: 'notify', label: '通知', icon: ICONS.bell },
      { id: 'network', label: '网络与远程访问', icon: ICONS.globe },
      { id: 'diagnostics', label: '诊断', icon: ICONS.pulse }
    ];
    var appIds = SIDE_APP_IDS.slice();
    if (stCurrentRoute.indexOf('app:') === 0) {
      var curId = stCurrentRoute.slice(4);
      if (appIds.indexOf(curId) < 0 && APPS[curId]) appIds.unshift(curId);
    }

    var html =
      '<div class="st-side-head"><h2>设置</h2><button type="button" class="st-hbtn" data-st-close aria-label="关闭">' + ICONS.close + '</button></div>' +
      '<div class="st-grp">Hearth</div>' +
      hearthEntries.map(function (en) {
        var cur = stCurrentRoute === en.id ? ' aria-current="page"' : '';
        return '<button type="button" class="st-nav" data-st-route="' + en.id + '"' + cur + '><span class="st-ni">' + en.icon + '</span><span>' + en.label + '</span></button>';
      }).join('') +
      '<div class="st-grp">应用</div>' +
      appIds.map(function (id) {
        var a = APPS[id];
        if (!a) return '';
        var cur = stCurrentRoute === 'app:' + id ? ' aria-current="page"' : '';
        return '<button type="button" class="st-nav" data-st-route="app:' + esc(id) + '"' + cur + '>' + appIconHTML(id, 'st-ni') + '<span>' + esc(a.name) + '</span></button>';
      }).join('');
    stSide.innerHTML = html;
  }

  function renderGeneralPage() {
    var modeText = MODE_NAMES[effectiveMode()] || '亮色';
    var schemeText = SCHEME_NAMES[effectiveScheme()] || '纸墨';
    return (
      '<section>' +
        '<div class="st-sec-hd"><h3>主屏</h3><span class="st-m">更改自动保存</span></div>' +
        '<div class="st-card">' +
          '<div class="st-frow"><span class="st-lb">主屏名称</span><div><input class="st-inp" value="Jun&#39;s Hearth" readonly aria-label="主屏名称"><div class="st-subhint">显示在主屏左上角；留空则用主机名 home-server</div></div></div>' +
          '<div class="st-frow"><span class="st-lb">Favicon</span><div style="display:flex;align-items:center;gap:10px">' +
            '<span class="st-ic28" style="background:none">' + ICONS.hearth + '</span>' +
            '<div class="st-tx" style="flex:1"><div class="st-tt">Hearth 图标</div><div class="st-ds">浏览器标签页上显示的图标</div></div>' +
            '<button type="button" class="st-btn" disabled>更换</button>' +
          '</div></div>' +
        '</div>' +
      '</section>' +
      '<section>' +
        '<div class="st-sec-hd"><h3>外观</h3><span class="st-m">编辑主屏时也能打开</span></div>' +
        '<div class="st-card">' +
          '<button type="button" class="st-lead tap" data-st-open-appearance>' +
            '<span class="st-ic28">' + ICONS.sliders + '</span>' +
            '<div class="st-tx"><div class="st-tt"><span>外观</span><span class="st-pill acc">' + esc(modeText) + '</span></div><div class="st-ds">' + esc(schemeText) + ' · 色阶 · 圆角 12 · 间距 12</div></div>' +
            '<span class="st-m">切换 ›</span>' +
          '</button>' +
        '</div>' +
        '<p class="st-fn">配色、卡片形态、圆角与间距都在这里改。夜间是手动模式：选了才生效，不随系统切换。</p>' +
      '</section>' +
      '<section>' +
        '<div class="st-sec-hd"><h3>布局快照</h3><span class="st-m">保留最近 10 份</span></div>' +
        '<div class="st-card"><div class="st-lead">' +
          '<span class="st-ic28">' + ICONS.time + '</span>' +
          '<div class="st-tx"><div class="st-tt">布局快照</div><div class="st-ds">主屏停止变动 10 分钟后自动留档，随时预览并一键还原</div></div>' +
          '<button type="button" class="st-btn" disabled>查看快照</button>' +
        '</div></div>' +
      '</section>' +
      '<section>' +
        '<div class="st-sec-hd"><h3>连接 AI Agent</h3><span class="st-m">MCP / CLI / SSH</span></div>' +
        '<div class="st-card"><div class="st-lead">' +
          '<span class="st-ic28">' + ICONS.code + '</span>' +
          '<div class="st-tx"><div class="st-tt">连接 AI Agent</div><div class="st-ds">复制指令发给 Agent，自动完成 SSH 免密连接与 MCP 挂载</div></div>' +
          '<button type="button" class="st-btn pri" disabled>复制接入指令</button>' +
        '</div></div>' +
      '</section>' +
      '<section>' +
        '<div class="st-sec-hd"><h3>关于</h3></div>' +
        '<div class="st-card"><dl class="st-kv">' +
          '<dt>版本</dt><dd>v0.1.0</dd>' +
          '<dt>主机名</dt><dd>home-server</dd>' +
          '<dt>数据目录</dt><dd><code class="st-code">~/.local/share/hearth</code></dd>' +
        '</dl></div>' +
      '</section>'
    );
  }

  function renderNotifyPage() {
    return (
      '<section>' +
        '<div class="st-sec-hd"><h3>推送出口</h3><span class="st-m">Web Push + Bark</span></div>' +
        '<div class="st-card">' +
          '<div class="st-lead">' +
            '<span class="st-ic28">' + ICONS.bell + '</span>' +
            '<div class="st-tx"><div class="st-tt"><span>Web Push · 此设备</span><span class="st-pill ok">已订阅</span></div><div class="st-ds">经 Tailscale HTTPS 接收浏览器原生推送</div></div>' +
            '<button type="button" class="st-tgl" role="switch" aria-checked="true" aria-label="Web Push 开关" disabled></button>' +
          '</div>' +
          '<div class="st-rowb">' +
            '<div class="st-tx"><div class="st-tt"><span>Bark · Jun 的 iPhone</span><span class="st-pill ok">可用</span></div><div class="st-ds">纯局域网下直达手机，兼容 /bark 路由</div></div>' +
            '<button type="button" class="st-btn" disabled>发送测试</button>' +
          '</div>' +
        '</div>' +
      '</section>' +
      '<section>' +
        '<div class="st-sec-hd"><h3>免打扰</h3><span class="st-m">最多 12 个时段</span></div>' +
        '<div class="st-card">' +
          '<div class="st-lead">' +
            '<span class="st-ic28">' + ICONS.moon + '</span>' +
            '<div class="st-tx"><div class="st-tt"><span>夜间免打扰</span><span class="st-pill">已开启</span></div><div class="st-ds">时段内消息静默入库，结束时推送一条合并汇总</div></div>' +
            '<button type="button" class="st-tgl" role="switch" aria-checked="true" aria-label="免打扰开关" disabled></button>' +
          '</div>' +
          '<div class="st-sub"><div class="st-detail-line"><span class="st-lb">默认时段</span><span class="st-times"><input class="st-inp" value="00:30" readonly aria-label="开始时间"><span>—</span><input class="st-inp" value="07:30" readonly aria-label="结束时间"></span></div></div>' +
        '</div>' +
      '</section>'
    );
  }

  function renderNetworkPage() {
    return (
      '<section>' +
        '<div class="st-sec-hd"><h3>Tailscale 远程访问</h3><span class="st-m">LocalAPI 自动对账</span></div>' +
        '<div class="st-card">' +
          '<div class="st-lead">' +
            '<span class="st-ic28">' + ICONS.globe + '</span>' +
            '<div class="st-tx"><div class="st-tt"><span>主屏远程 HTTPS</span><span class="st-pill ok">已开启</span></div><div class="st-ds"><code class="st-code">https://home.tailnet-name.ts.net/</code></div></div>' +
            '<button type="button" class="st-tgl" role="switch" aria-checked="true" aria-label="远程访问开关" disabled></button>' +
          '</div>' +
        '</div>' +
        '<p class="st-fn">只管理 Hearth 自身创建的托管条目，绝不修改手写的 tailscale serve 规则，并自动拒绝公网 Funnel 端口。</p>' +
      '</section>' +
      '<section>' +
        '<div class="st-sec-hd"><h3>端口分配记录</h3><span class="st-m">三段互不重叠</span></div>' +
        '<div class="st-card">' +
          '<div class="st-rowb"><div class="st-tx"><div class="st-tt">证书到期提醒</div><div class="st-ds">局域网 <code class="st-code">8501</code> · 远程 <code class="st-code">8443</code></div></div><span class="st-pill ok">在线</span></div>' +
          '<div class="st-rowb"><div class="st-tx"><div class="st-tt">每日备份巡检</div><div class="st-ds">局域网 <code class="st-code">8502</code> · 远程 <code class="st-code">8444</code></div></div><span class="st-pill ok">在线</span></div>' +
          '<div class="st-rowb"><div class="st-tx"><div class="st-tt">家庭用电</div><div class="st-ds">静态内部 <code class="st-code">17801</code> · 局域网 <code class="st-code">8503</code></div></div><span class="st-pill ok">在线</span></div>' +
        '</div>' +
      '</section>'
    );
  }

  function renderDiagnosticsPage() {
    var checks = [
      ['systemd 用户服务', '运行中 · hearth.service', '正常'],
      ['linger 常驻', '已开启，退出 SSH 保持运行', '正常'],
      ['本机端口扫描', '只读扫描 /proc/net/tcp', '正常'],
      ['Docker 容器发现', '已识别 14 个容器', '正常'],
      ['Tailscale 远程访问', 'MagicDNS 与 HTTPS 证书就绪', '正常'],
      ['通知出口', 'Web Push 与 Bark 均可达', '正常']
    ];
    return (
      '<section>' +
        '<div class="st-card"><div class="st-lead">' +
          '<span class="st-ic28">' + ICONS.pulse + '</span>' +
          '<div class="st-tx"><div class="st-tt"><span>一切正常</span><span class="st-pill ok">6 / 6 通过</span></div><div class="st-ds">对应命令 hearth doctor，随时一键排查服务与网络状态</div></div>' +
          '<button type="button" class="st-btn" disabled>重新检测</button>' +
        '</div></div>' +
      '</section>' +
      '<section>' +
        '<div class="st-sec-hd"><h3>检查项</h3></div>' +
        '<div class="st-card">' +
          checks.map(function (c) {
            return '<div class="st-chk"><i class="dot ok" aria-hidden="true"></i><div class="st-tx"><div class="st-tt">' + c[0] + '</div><div class="st-ds">' + c[1] + '</div></div><span class="st-word">' + c[2] + '</span></div>';
          }).join('') +
        '</div>' +
      '</section>'
    );
  }

  function renderAppPage(app) {
    var sizes = app.sizes || [];
    var sizeRows = ['s', 'm', 'l', 'xl'].map(function (s) {
      var has = sizes.indexOf(s) >= 0;
      return '<div class="st-sz-row">' +
        '<span class="st-sz-badge' + (has ? '' : ' empty') + '">' + SIZE_LABELS[s] + '</span>' +
        '<div class="st-tx"><div class="st-tt">' + (has ? (s === app.size ? '当前主屏卡片' : '已配置该尺寸组件') : '未配置') + '</div><div class="st-ds">' + (has ? '自动跟随主题令牌并通过静态与渲染检查' : '可交给 Agent 补充或直接在网页框选') + '</div></div>' +
        '<span class="st-m">' + (has ? '已启用' : '未启用') + '</span>' +
      '</div>';
    }).join('');

    var igRows = (app.integrations && app.integrations.length > 0)
      ? app.integrations.map(function (it) {
          return '<div class="st-rowb"><div class="st-tx"><div class="st-tt"><span>' + esc(it.name) + '</span><span class="st-pill">' + esc(it.kind) + '</span></div><div class="st-ds"><code class="st-code">' + esc(it.target) + '</code> · ' + esc(it.note) + '</div></div></div>';
        }).join('')
      : '<div class="st-rowb"><div class="st-tx"><div class="st-tt">还没有登记数据来源</div><div class="st-ds">登记上游 API、本机 CLI 或本地数据文件后，下次换会话 Agent 也能直接接手</div></div></div>';

    return (
      '<div class="st-hero">' +
        appIconHTML(app.id, 'st-app-ic') +
        '<div class="st-app-id">' +
          '<div class="st-nm2"><b>' + esc(app.name) + '</b><span class="st-pill">' + esc(app.kind) + '</span><span class="st-pill">' + esc(app.source) + '</span></div>' +
          '<div class="st-meta">' + (app.size === 'icon' ? '图标入口' : SIZE_LABELS[app.size] + ' 号卡片 · 支持空格预览') + ' · 运行中</div>' +
        '</div>' +
        '<div class="st-hero-act">' +
          '<button type="button" class="st-btn pri" disabled>复制给 Agent</button>' +
          '<button type="button" class="st-btn" disabled>打开应用 ↗</button>' +
        '</div>' +
      '</div>' +
      '<section>' +
        '<div class="st-sec-hd"><h3>基本信息</h3><span class="st-m">只读示意</span></div>' +
        '<div class="st-card">' +
          '<div class="st-frow"><span class="st-lb">名称</span><input class="st-inp" value="' + esc(app.name) + '" readonly aria-label="应用名称"></div>' +
          '<div class="st-frow"><span class="st-lb">局域网地址</span><div><code class="st-code">' + esc(app.lan) + '</code></div></div>' +
          '<div class="st-frow"><span class="st-lb">远程地址</span><div><code class="st-code">' + esc(app.remote) + '</code></div></div>' +
          '<div class="st-frow"><span class="st-lb">说明</span><input class="st-inp" value="' + esc(app.desc) + '" readonly aria-label="应用说明"></div>' +
        '</div>' +
      '</section>' +
      '<section>' +
        '<div class="st-sec-hd"><h3>组件</h3><span class="st-m">' + sizes.length + ' / 4 个尺寸已配置</span></div>' +
        '<div class="st-card">' + sizeRows + '</div>' +
      '</section>' +
      '<section>' +
        '<div class="st-sec-hd"><h3>数据来源与集成</h3><span class="st-m">密钥只写不读</span></div>' +
        '<div class="st-card">' + igRows + '</div>' +
      '</section>' +
      '<section>' +
        '<div class="st-sec-hd"><h3>通知与静音</h3><span class="st-m">Web Push + Bark</span></div>' +
        '<div class="st-card"><div class="st-sub">' +
          '<div class="st-detail-line"><span class="st-lb">通知说明</span><span>' + esc(app.notifyNote) + '</span></div>' +
          '<div class="st-detail-line"><span class="st-lb">通知 key</span><code class="st-code">htk_••••</code><span>仅生成时展示完整值</span></div>' +
          '<div class="st-detail-line"><span class="st-lb">静音</span><div class="hs-pn-seg"><button type="button" aria-checked="true" disabled>不静音</button><button type="button" aria-checked="false" disabled>1 小时</button><button type="button" aria-checked="false" disabled>8 小时</button><button type="button" aria-checked="false" disabled>一直静音</button></div></div>' +
        '</div></div>' +
      '</section>' +
      '<section>' +
        '<div class="st-sec-hd"><h3>应用信息</h3></div>' +
        '<div class="st-card"><dl class="st-kv">' +
          '<dt>App ID</dt><dd><code class="st-code">' + esc(app.id) + '</code></dd>' +
          '<dt>源码 / 来源</dt><dd><code class="st-code">' + esc(app.workdir) + '</code></dd>' +
          '<dt>运行单元</dt><dd><code class="st-code">' + esc(app.unit) + '</code></dd>' +
        '</dl></div>' +
      '</section>'
    );
  }

  function renderSettingsBody() {
    if (stCurrentRoute === 'general') {
      stTitle.textContent = '通用';
      stBody.innerHTML = renderGeneralPage();
    } else if (stCurrentRoute === 'notify') {
      stTitle.textContent = '通知';
      stBody.innerHTML = renderNotifyPage();
    } else if (stCurrentRoute === 'network') {
      stTitle.textContent = '网络与远程访问';
      stBody.innerHTML = renderNetworkPage();
    } else if (stCurrentRoute === 'diagnostics') {
      stTitle.textContent = '诊断';
      stBody.innerHTML = renderDiagnosticsPage();
    } else if (stCurrentRoute.indexOf('app:') === 0) {
      var app = APPS[stCurrentRoute.slice(4)];
      stTitle.textContent = app ? app.name : '应用';
      stBody.innerHTML = app ? renderAppPage(app) : '';
    }
    stBody.scrollTop = 0;
  }

  function openSettings(route, openerEl) {
    closeContextMenu(false);
    closeTopPopovers();
    stCurrentRoute = route || 'general';
    stOpener = openerEl || (document.activeElement instanceof HTMLElement ? document.activeElement : null);
    stDialog.setAttribute('data-view', 'detail');
    renderSettingsSide();
    renderSettingsBody();
    stScrim.hidden = false;
    stDialog.hidden = false;
    if (settingsBtn) settingsBtn.setAttribute('aria-expanded', 'true');
    syncScrollLock();
    stDialog.focus({ preventScroll: true });
  }

  function closeSettings() {
    if (stDialog.hidden) return;
    stScrim.hidden = true;
    stDialog.hidden = true;
    if (settingsBtn) settingsBtn.setAttribute('aria-expanded', 'false');
    syncScrollLock();
    if (stOpener && stOpener.isConnected && stOpener.tabIndex >= 0) {
      stOpener.focus({ preventScroll: true });
    }
    stOpener = null;
  }

  stScrim.addEventListener('click', closeSettings);
  stClose.addEventListener('click', closeSettings);
  stBack.addEventListener('click', function () { stDialog.setAttribute('data-view', 'list'); });
  stSide.addEventListener('click', function (e) {
    if (e.target.closest('[data-st-close]')) { closeSettings(); return; }
    var nav = e.target.closest('[data-st-route]');
    if (!nav) return;
    stCurrentRoute = nav.getAttribute('data-st-route');
    stDialog.setAttribute('data-view', 'detail');
    renderSettingsSide();
    renderSettingsBody();
  });
  stBody.addEventListener('click', function (e) {
    if (e.target.closest('[data-st-open-appearance]')) {
      closeSettings();
      if (appearanceBtn) togglePopover('appearance');
    }
  });

  /* ==================== 9. Global Keyboard Handling (mirrors web/src/home/keyboard.ts) ==================== */
  function isEditable(el) {
    if (!(el instanceof HTMLElement)) return false;
    if (el.isContentEditable) return true;
    var tag = el.tagName;
    if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT') return !el.readOnly && !el.disabled;
    return false;
  }

  function isOutsideInteractiveControl(el) {
    if (!(el instanceof Element)) return false;
    if (el.closest('.hero-screen .tile[data-app]')) return false;
    return el.closest('button, a[href], input, textarea, select, summary, [contenteditable="true"]') !== null;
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

    /* 3. Settings dialog */
    if (!stDialog.hidden) {
      if (e.key === 'Escape') { e.preventDefault(); closeSettings(); }
      else if (e.key === 'Tab') {
        var stStops = [].slice.call(stDialog.querySelectorAll('button:not(:disabled), input:not(:disabled)')).filter(function (el) {
          return el.getClientRects().length > 0 && el.tabIndex !== -1;
        });
        if (stStops.length > 0) {
          var stFirst = stStops[0];
          var stLast = stStops[stStops.length - 1];
          var stActive = document.activeElement;
          if (e.shiftKey && (stActive === stFirst || stActive === stDialog || !stDialog.contains(stActive))) { e.preventDefault(); stLast.focus(); }
          else if (!e.shiftKey && (stActive === stLast || !stDialog.contains(stActive))) { e.preventDefault(); stFirst.focus(); }
        }
      }
      return;
    }

    /* 4. Topbar popovers (bell / appearance) */
    if (activePop) {
      if (e.key === 'Escape') { e.preventDefault(); closeTopPopovers(); }
      return;
    }

    if (e.ctrlKey || e.metaKey || e.altKey) return;
    if (isEditable(e.target)) return;

    /* 5. Hover-to-Space quick look (works immediately on hover without prior click) */
    if (e.key === ' ' && !e.shiftKey) {
      if (isOutsideInteractiveControl(e.target)) return;
      var hovered = tileAtPointer();
      var activeTile = e.target instanceof Element ? e.target.closest('.hero-screen .tile[data-app]') : null;
      var target = hovered || activeTile;
      if (target) {
        e.preventDefault();
        if (!e.repeat) openQuickLook(target);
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
