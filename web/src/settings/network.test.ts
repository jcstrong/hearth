import { test } from 'node:test'
import assert from 'node:assert/strict'
import type {
  AppNetwork,
  AppRemoteState,
  HearthRemoteState,
  NetworkState,
  TailnetStateName,
} from '../lib/types'
import {
  LAN_FOOTNOTE,
  OPERATOR_FIX,
  appsFootnote,
  appsMeta,
  bannerOf,
  clockText,
  kindLabel,
  lanCell,
  lanHostOf,
  lanView,
  listenText,
  openedViaLan,
  portOf,
  remoteCell,
  selfView,
  sortApps,
  tailnetGuide,
  tailnetLead,
  tailnetPill,
  tailnetUsable,
  type PageOrigin,
} from './network'

const LAN = '192.168.1.20'
const DNS = 'home-server.tailb07d66.ts.net'

const onLan: PageOrigin = { hostname: LAN, host: `${LAN}:7700`, secure: false }
const onLocal: PageOrigin = { hostname: 'localhost', host: 'localhost:7700', secure: false }
const onTailnet: PageOrigin = { hostname: DNS, host: DNS, secure: true }

function net(patch: Partial<NetworkState> = {}, hearth: Partial<NetworkState['hearth']> = {}): NetworkState {
  return {
    checked_at: new Date(2026, 10, 25, 14, 32).getTime(),
    tailscale: { state: 'connected', dns_name: DNS, https: true },
    hearth: { listen: '0.0.0.0:7700', lan_reachable: true, lan_addresses: [`http://${LAN}:7700/`, 'http://home-server:7700/'], remote_state: 'ok', managed: true, ...hearth },
    serve: { managed: 5, others: 2, broken: [] },
    apps: [],
    ...patch,
  }
}

function app(id: string, state: AppRemoteState, more: Partial<AppNetwork> = {}): AppNetwork {
  return { id, name: id, kind: 'service', lan_port: 8501, remote: { state, managed: true }, ...more }
}

test('openedViaLan: only a plain-HTTP page on a non-loopback address', () => {
  assert.ok(openedViaLan(onLan))
  assert.ok(!openedViaLan(onLocal))
  assert.ok(!openedViaLan({ hostname: '127.0.0.1', host: '127.0.0.1:7700', secure: false }))
  assert.ok(!openedViaLan({ hostname: '[::1]', host: '[::1]:7700', secure: false }))
  assert.ok(!openedViaLan(onTailnet), 'a page over the tailnet is not on the LAN')
  assert.ok(!openedViaLan({ hostname: '', host: '', secure: false }))
})

test('lanView: the address the page is open through comes first; over the tailnet the server candidates stand', () => {
  const viaLan = lanView(net(), onLan, 'home-server')
  assert.equal(viaLan.viaLan, true)
  assert.equal(viaLan.url, `http://${LAN}:7700/`)
  assert.deepEqual(viaLan.addresses, [`http://${LAN}:7700/`, 'http://home-server:7700/'], 'the page address is not repeated')
  assert.equal(viaLan.command, 'hearth serve --listen 0.0.0.0:7700')
  assert.equal(viaLan.port, '7700')
  assert.equal(viaLan.reachable, true)

  // A page on localhost is not proof of a LAN address: the server candidates are shown.
  const local = lanView(net(), onLocal, 'home-server')
  assert.equal(local.viaLan, false)
  assert.equal(local.url, `http://${LAN}:7700/`)
  assert.equal(local.addresses.length, 2)

  const tailnet = lanView(net(), onTailnet, 'home-server')
  assert.equal(tailnet.viaLan, false)
  assert.equal(tailnet.url, `http://${LAN}:7700/`, 'the tailnet name is not a LAN address')

  // Another port in the address bar is the one that works.
  const other = lanView(net(), { hostname: LAN, host: `${LAN}:7794`, secure: false }, 'home-server')
  assert.equal(other.url, `http://${LAN}:7794/`)
  assert.equal(other.port, '7700', 'the command still names the port serve was started with')

  // No candidate from the server: the host name of the machine stands in.
  const bare = lanView(net({}, { lan_addresses: [] }), onLocal, 'home-server')
  assert.equal(bare.url, 'http://home-server:7700/')
  assert.equal(lanView(net({}, { lan_addresses: [] }), onLocal, '').url, '')
  // An IPv6 listen address still gives its port.
  assert.equal(lanView(net({}, { listen: '[::]:7700' }), onLocal, '').port, '7700')
})

test('lanView: loopback-only shows the address it would have next to the command', () => {
  const loop = lanView(net({}, { listen: '127.0.0.1:7700', lan_reachable: false }), onLocal, 'home-server')
  assert.equal(loop.reachable, false)
  assert.equal(loop.listen, '127.0.0.1:7700')
  assert.equal(loop.url, `http://${LAN}:7700/`)
  assert.equal(loop.command, 'hearth serve --listen 0.0.0.0:7700')
})

test('lanHostOf: the host without its port, brackets around an IPv6 literal', () => {
  assert.equal(lanHostOf(lanView(net(), onLan, '')), LAN)
  assert.equal(lanHostOf(lanView(net({}, { lan_addresses: ['http://[fe80::1]:7700/'] }), onLocal, '')), '[fe80::1]')
  assert.equal(lanHostOf(lanView(net({}, { lan_addresses: [] }), onLocal, '')), '')
})

test('clockText', () => {
  const ms = new Date(2026, 10, 25, 14, 5).getTime()
  assert.equal(clockText(ms), '14:05')
  assert.equal(clockText(new Date(2026, 10, 25, 9, 32).getTime()), '09:32')
})

test('tailnetPill: the badge of each state; not configured is not a problem', () => {
  const table: [TailnetStateName, string, string][] = [
    ['connected', '已连接', 'ok'],
    ['no_https', '已连接', 'ok'],
    ['not_running', '未连接', 'warn'],
    ['denied', '无权限', 'bad'],
    ['unconfigured', '未配置', 'off'],
  ]
  for (const [state, label, tone] of table) {
    const p = tailnetPill(state)
    assert.equal(p.label, label, state)
    assert.equal(p.tone, tone, state)
  }
  assert.ok(tailnetPill('not_running').title, '未连接 explains itself')
})

test('tailnetLead: the server wording wins; a fallback for a server that sends none', () => {
  assert.deepEqual(tailnetLead(net(), DNS), { title: 'Tailscale', desc: `已连接 · ${DNS}` })
  const denied = net({ tailscale: { state: 'denied', https: false, detail: '已安装，但 Hearth 没有权限读写它的 serve 配置' } })
  assert.equal(tailnetLead(denied, '').desc, '已安装，但 Hearth 没有权限读写它的 serve 配置')
  assert.equal(tailnetLead(net({ tailscale: { state: 'unconfigured', https: false } }), '').desc, '连不上 Tailscale 的本地接口：没有安装，或没有在运行')
  assert.equal(tailnetLead(net({ tailscale: { state: 'not_running', https: true } }), '').desc, '已安装，但还没有登录，或已经停止')
})

test('tailnetGuide: a card body for each state that cannot write; none while connected', () => {
  const denied = tailnetGuide({ state: 'denied', https: false })
  assert.ok(denied && denied.warn.includes('operator'))
  assert.equal(denied.fix, OPERATOR_FIX)
  const stopped = tailnetGuide({ state: 'not_running', https: true })
  assert.equal(stopped?.fix, 'tailscale up')
  const bare = tailnetGuide({ state: 'unconfigured', https: false })
  assert.equal(bare?.warn, '', 'no warning sign for a machine without Tailscale')
  assert.equal(bare?.fix, OPERATOR_FIX)
  // What the server says to run is what is offered.
  assert.equal(tailnetGuide({ state: 'not_running', https: true, fix: 'tailscale up --operator=$USER' })?.fix, 'tailscale up --operator=$USER')
  assert.equal(tailnetGuide({ state: 'connected', https: true }), null)
  assert.equal(tailnetGuide({ state: 'no_https', https: false }), null)
})

test('selfView: Hearth own entry, state by state', () => {
  const self = (state: HearthRemoteState, more: Partial<NetworkState['hearth']> = {}, warnings?: string[]) =>
    selfView(net({ warnings }, { remote_state: state, ...more }))
  const URL_ = `https://${DNS}/`

  assert.deepEqual(self('ok', { remote_url: URL_, remote_port: 443 }), {
    state: 'ok', url: URL_, manual: false, pill: null, note: '', action: null, fix: '',
  })
  const manual = self('manual', { remote_url: URL_, managed: false })
  assert.equal(manual.manual, true)
  assert.equal(manual.url, URL_, 'a user-made entry is an address all the same')
  assert.match(manual.note, /手动添加/)
  assert.equal(manual.action, null, 'nothing to write: the entry is not Hearth\'s')

  const broken = self('broken', { remote_url: URL_ })
  assert.equal(broken.pill?.tone, 'warn')
  assert.equal(broken.action, 'reexpose')
  const brokenManual = self('broken', { remote_url: URL_, managed: false })
  assert.equal(brokenManual.manual, true)
  assert.equal(brokenManual.action, null, 'a user-made entry is never rewritten')

  const removed = self('removed')
  assert.equal(removed.url, '', 'a removed entry is not an address')
  assert.equal(removed.action, 'reexpose')
  assert.match(removed.note, /不会自动补回/)

  assert.equal(self('changed').action, null)
  const funnel = self('funnel', { remote_port: 443 }, ['Hearth 的远程地址没有写入：端口 443 上开着 Funnel（对公网开放）。'])
  assert.equal(funnel.pill?.tone, 'bad')
  assert.equal(funnel.action, null, 'the button cannot succeed on a Funnel port')
  assert.match(funnel.note, /443 上开着 Funnel/)
  assert.equal(funnel.fix, 'tailscale funnel --https=443 off')
  assert.equal(self('funnel', { remote_port: 443 }).note, '这个端口允许 Funnel（对公网开放）。Hearth 没有登录，不会把自己写到这个端口。')

  assert.equal(self('none').pill?.label, '等待写入')

  // Nothing is on the tailnet: the row has nothing to say.
  const off = selfView(net({ tailscale: { state: 'unconfigured', https: false } }, { remote_state: 'none' }))
  assert.equal(off.url, '')
  assert.equal(off.pill, null)
  assert.equal(tailnetUsable(net().tailscale), true)
  assert.equal(tailnetUsable(net({ tailscale: { state: 'no_https', https: false } }).tailscale), false)
})

test('remoteCell: every state of an app, and a blank column while Tailscale is not usable', () => {
  const remote = `https://${DNS}:8501/`
  const cell = (state: AppRemoteState, more: Partial<AppNetwork['remote']> = {}) => remoteCell(app('x', state, { remote: { state, managed: true, port: 8501, url: remote, ...more } }), true)
  const blank = remoteCell(app('x', 'exposed'), false)
  assert.equal(blank.kind, 'blank')

  const exposed = cell('exposed')
  assert.deepEqual([exposed.kind, exposed.pill, exposed.port, exposed.url, exposed.note, exposed.action, exposed.unexpose], ['address', { label: '已暴露', tone: 'ok' }, 8501, remote, undefined, null, true])
  const manual = cell('manual', { managed: false })
  assert.deepEqual([manual.kind, manual.pill.label, manual.url, manual.action, manual.unexpose], ['address', '已暴露', remote, null, false], 'a user-made HTTPS entry is exposed all the same with no upgrade button')
  assert.match(manual.note ?? '', /手动添加/, 'in the same badge style, with one line saying whose it is')
  const directHttp = remoteCell(
    app('x', 'manual', {
      kind: 'link',
      local_url: 'http://192.168.1.10:8333/',
      lan_port: undefined,
      remote: { state: 'manual', managed: false, port: 8333, url: 'http://100.90.80.9:8333/' },
    }),
    true,
  )
  assert.deepEqual([directHttp.kind, directHttp.action, directHttp.unexpose], ['address', 'upgrade', false], 'local HTTP direct app offers upgrade to https')
  assert.match(directHttp.note ?? '', /Tailscale IP 直连/)
  const externalHttp = remoteCell(
    app('x', 'manual', {
      kind: 'link',
      local_url: undefined,
      lan_port: undefined,
      remote: { state: 'manual', managed: false, port: 8333, url: 'http://100.90.80.9:8333/' },
    }),
    true,
  )
  assert.equal(externalHttp.action, null, 'non-local HTTP manual entry does not offer upgrade')
  assert.deepEqual([cell('broken').kind, cell('broken').pill.tone, cell('broken').url, cell('broken').unexpose], ['address', 'warn', remote, true])
  assert.deepEqual([cell('changed').kind, cell('changed').pill.label, cell('changed').unexpose], ['pill', '被手动改过', true])
  assert.deepEqual([cell('removed').kind, cell('removed').action, cell('removed').unexpose], ['button', 'reexpose', true])
  assert.deepEqual([cell('manual_pending').kind, cell('manual_pending').action, cell('manual_pending').pill.label, cell('manual_pending').unexpose], ['button', 'expose', '未暴露', false])
  assert.deepEqual([cell('no_expose').kind, cell('no_expose').action, cell('no_expose').pill.label, cell('no_expose').pill.tone, cell('no_expose').unexpose], ['button', 'expose', '不暴露', 'off', false])
  assert.ok(!cell('no_expose').pill.title?.includes('发布时'), 'title stays accurate after unexpose')
  for (const state of ['funnel', 'self', 'external', 'auto_pending'] as AppRemoteState[]) {
    assert.equal(cell(state).kind, 'pill', state)
    assert.equal(cell(state).action, null, state)
    assert.equal(cell(state).unexpose, false, state)
  }
  assert.equal(cell('funnel').pill.tone, 'bad')
  // An old server that sends no port: it is read from the address.
  assert.equal(remoteCell(app('x', 'exposed', { remote: { state: 'exposed', managed: true, url: `https://${DNS}:8444/` } }), true).port, 8444)
})

test('portOf', () => {
  assert.equal(portOf('https://box.ts.net:8443/'), 8443)
  assert.equal(portOf('https://box.ts.net/'), undefined, '443 is not written, and not assumed')
  assert.equal(portOf(undefined), undefined)
  assert.equal(portOf('::not a url'), undefined)
})

test('lanCell: host:port for an app of this machine, a word for the rest', () => {
  assert.deepEqual(lanCell(app('x', 'exposed'), LAN), { kind: 'address', text: `${LAN}:8501`, url: `http://${LAN}:8501/` })
  assert.deepEqual(lanCell(app('x', 'exposed', { lan_port: undefined }), LAN), { kind: 'text', text: '同 Hearth' })
  assert.deepEqual(lanCell(app('x', 'external', { kind: 'link', lan_port: undefined }), LAN), { kind: 'text', text: '不经 Hearth' })
  assert.deepEqual(lanCell(app('x', 'exposed'), ''), { kind: 'text', text: '端口 8501' }, 'no host known: the port alone')
  assert.equal(lanCell(app('x', 'exposed'), '[fe80::1]').url, 'http://[fe80::1]:8501/')
})

test('the table: order, the sentence beside the title, the footnote', () => {
  const apps = [app('b', 'exposed', { name: '家' }), app('a', 'self', { name: '阿' }), app('c', 'manual', { name: '进' })]
  assert.deepEqual(sortApps(apps).map((a) => a.name), ['阿', '家', '进'])
  assert.equal(apps[0].id, 'b', 'the input is not reordered')
  assert.equal(appsMeta(apps, true), '3 个应用 · 2 个已暴露到 tailnet')
  assert.equal(appsMeta([app('a', 'self', { name: 'a' })], true), '1 个应用')
  assert.equal(appsMeta(apps, false), '3 个应用')
  assert.match(appsFootnote(true, 'connected'), /只有 Hearth 自己创建的条目会被改动/)
  assert.match(appsFootnote(false, 'no_https'), /开启 HTTPS 证书后/)
  assert.match(appsFootnote(false, 'denied'), /读不到 Tailscale 的配置/)
  assert.match(appsFootnote(false, 'unconfigured'), /配置 Tailscale 后/)
  assert.match(LAN_FOOTNOTE, /8500–8599/)
})

test('bannerOf: one thing at a time, the most pressing', () => {
  const viaLan = lanView(net(), onLan, 'home-server')
  assert.equal(bannerOf(net(), viaLan), null, 'all is well')

  const denied = net({ tailscale: { state: 'denied', https: false } }, { lan_reachable: false })
  const deniedBanner = bannerOf(denied, lanView(denied, onLan, ''))
  assert.deepEqual([deniedBanner?.tone, deniedBanner?.title, deniedBanner?.action], ['bad', 'Hearth 没有 Tailscale 权限', 'recheck'], 'no permission comes before the LAN')

  const loop = net({}, { listen: '127.0.0.1:7700', lan_reachable: false })
  const loopBanner = bannerOf(loop, lanView(loop, onLocal, ''))
  assert.deepEqual([loopBanner?.tone, loopBanner?.title, loopBanner?.desc, loopBanner?.action], ['warn', '局域网设备访问不到 Hearth', '现在只监听 127.0.0.1:7700', 'copy-command'])

  const funnel = net({ warnings: ['Hearth 的远程地址没有写入：端口 443 上开着 Funnel（对公网开放）。'] }, { remote_state: 'funnel' })
  const funnelBanner = bannerOf(funnel, viaLan)
  assert.deepEqual([funnelBanner?.tone, funnelBanner?.title, funnelBanner?.action], ['bad', 'Hearth 的远程地址没有写入', null])

  const removed = bannerOf(net({}, { remote_state: 'removed' }), viaLan)
  assert.deepEqual([removed?.title, removed?.action], ['Hearth 还没有远程地址', 'reexpose'])
  const broken = bannerOf(net({}, { remote_state: 'broken' }), viaLan)
  assert.deepEqual([broken?.title, broken?.action], ['Hearth 的远程地址打不开', 'reexpose'])
  for (const state of ['ok', 'manual', 'changed', 'none'] as HearthRemoteState[]) {
    assert.equal(bannerOf(net({}, { remote_state: state }), viaLan), null, state)
  }
  // A user-made entry that leads nowhere is not Hearth's to rewrite: the card says so, the banner does not push a button.
  const manualBroken = bannerOf(net({}, { remote_state: 'broken', managed: false }), viaLan)
  assert.equal(manualBroken, null)
  assert.equal(bannerOf(net({}, { remote_state: 'broken' }), viaLan)?.action, 'reexpose', "Hearth's own entry can be put back")
})

test('kindLabel and listenText', () => {
  assert.equal(kindLabel({ kind: 'link' }), '链接')
  assert.equal(kindLabel({ kind: 'static' }), '静态页面')
  assert.equal(kindLabel({ kind: 'builtin' }), '官方')
  assert.equal(kindLabel({ kind: 'service' }), '本机服务')
  assert.equal(listenText(net().hearth), '监听 0.0.0.0:7700 · 同一网络里的手机和电脑直接打开')
  assert.equal(listenText(net({}, { listen: '127.0.0.1:7700', lan_reachable: false }).hearth), '只监听 127.0.0.1:7700 · 局域网里的设备访问不到')
})
