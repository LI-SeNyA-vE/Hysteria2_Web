import { randomUUID } from 'node:crypto'
import { account, certificate, day, expiry, GiB, iso, logLines, sampleAccounts, sampleProxies, server, services, version } from './fixtures.mjs'

export function fail(status, message) {
  throw Object.assign(new Error(message), { status })
}

const find = (rows, id) => rows.find(row => row.id === id) ?? fail(404, 'Запись не найдена')
const remove = (rows, id) => { rows.splice(rows.indexOf(find(rows, id)), 1) }
const allowed = u => u.isActive && (!u.expireAt || Date.parse(u.expireAt) > Date.now()) &&
  (!u.trafficLimitGb || u.trafficUsedGb < u.trafficLimitGb)
const label = node => node.displayName || node.name
const ports = { mtproto: 8443, socks5: 1080, https: 9443, http: 3128 }

export function createPanel(origin) {
  const main = server(1, 'main', 'Main', 'main_node1', '192.0.2.10', '@direct')
  const servers = [main, server(2, 'Selectel_RU', '', 'node1', '198.51.100.24', 'Vultr_NL'),
    server(3, 'Vultr_NL', '', 'node2', '203.0.113.56', '')]
  const panelLogs = logLines('panel')
  const logs = servers.map(s => logLines(label(s)))
  const certs = [certificate('panel.example.test'), certificate('ru.vpn.example.test')]
  const domains = { mainId: 1, main: certs[0], domain: certs[0].domain, suggested: 'vpn.example.test', zone: 'vpn.example.test' }
  const configs = servers.map(s => ({
    port: s.hy2Port, sni: certs[s.id - 1]?.domain ?? '', bandwidthUp: '', bandwidthDown: '',
    certSha256: String(s.id).repeat(64), obfsPassword: '', masqueradeUrl: '', transport: {},
  }))
  const routes = [1, 2].flatMap(entryId => [0, 3].map((exitId, i) => ({
    id: entryId * 2 - 1 + i, entryId, exitId, autoName: true, excluded: entryId === 2 && !exitId ? [2, 4] : [],
  })))
  let pairs = [{ id: 1, userId: 1, entryId: 1, exitId: 3, directName: 'Основной', cascadeName: 'Через Нидерланды' }]
  const users = sampleAccounts()
  const proxies = sampleProxies()
  const defaults = []
  let nextId = 100
  let subs = users.slice(0, 12).map((u, i) => ({
    ...subscription(i + 1, u, ['Телефон', 'Ноутбук', 'Планшет'][i % 3]),
    lastAccessedAt: i === 1 ? null : iso(-((i + 1) ** 2) * 60000), createdAt: iso(-(26 - i) * day),
  }))

  function subscription(id, user, name) {
    const token = randomUUID()
    return { id, userId: user.id, userName: user.name, name, token, url: origin + '/sub/' + token, createdAt: iso(), lastAccessedAt: null }
  }
  function uri(user, title, entry = user.serverId, profile = '') {
    const node = find(servers, entry)
    const config = configs[entry - 1]
    const query = new URLSearchParams({ sni: config.sni })
    if (config.obfsPassword) {
      query.set('obfs', 'salamander')
      query.set('obfs-password', config.obfsPassword)
    }
    return 'hysteria2://' + encodeURIComponent(user.name + profile) + ':' + user.password + '@' +
      node.publicIp + ':' + node.hy2Port + '/?' + query + '#' + encodeURIComponent(title)
  }
  function title(route) {
    if (!route.autoName) return route.name
    return label(find(servers, route.entryId)) + (route.exitId ? ' → ' + label(find(servers, route.exitId)) : ' · напрямую')
  }
  function download(token, record) {
    const sub = subs.find(s => s.token === token)
    if (!sub) fail(404, 'Подписка не найдена')
    const user = find(users, sub.userId)
    if (!user.isActive) fail(404, 'Доступ отключён')
    const assigned = pairs.filter(p => p.userId === user.id)
    const profiles = routes.length
      ? routes.filter(r => !r.excluded.includes(user.id)).map(r => uri(user, title(r), r.entryId, '-route-' + r.id))
      : assigned.length
        ? assigned.flatMap(p => [uri(user, p.directName, p.entryId, '-direct-' + p.id), uri(user, p.cascadeName, p.entryId, '-exit-' + p.id)])
        : [uri(user, sub.name)]
    if (!profiles.length) fail(422, 'Нет доступных маршрутов')
    if (record) sub.lastAccessedAt = iso()
    return Buffer.from(profiles.join('\n')).toString('base64')
  }
  function sampleBytes({ entryId, exitId }, tick) {
    if (entryId === main.id) return (exitId ? 320 + tick % 60 : 1240 + tick % 7 * 110) * 1024
    return (exitId ? 430 + tick % 50 : 560 + tick % 8 * 40) * 1024
  }
  function nodeStatus(node) {
    const exit = servers.find(s => s.exitReady && (!node.cascadeTarget || node.cascadeTarget === s.name))
    const paths = [{ id: 0, exitId: exit?.id ?? 0 }, ...routes.filter(r => r.entryId === node.id)]
    const routeChecks = node.supportsRoutes && node.hy2Running
      ? paths.map(({ id, exitId }) => ({ routeId: id, exitId, services: services(node.id, exitId) })) : []
    const intervalMs = 10000
    const tick = Math.floor(Date.now() / intervalMs)
    const mainRttMs = node === main ? undefined : (node.id === 2 ? 11 : 42) + tick % 3
    const checkedAt = new Date(tick * intervalMs).toISOString()
    const routeTraffic = node.supportsRoutes && node.hy2Running ? {
      checkedAt, intervalMs,
      routes: paths.filter(p => p.id).map(path => ({
        routeId: path.id, exitId: path.exitId, bytes: sampleBytes(path, tick),
      })),
    } : undefined
    // The exit also carries connections outside the subscription routes.
    const exitTraffic = node.role === 'node2' && node.hy2Running ? {
      checkedAt, intervalMs,
      bytes: routes.filter(r => r.exitId === node.id && find(servers, r.entryId).hy2Running)
        .reduce((sum, path) => sum + sampleBytes(path, tick), (28 + tick % 40) * 1024),
    } : undefined
    return { ...node, lastSeenAt: node === main ? null : iso(-3000), routeChecks, mainRttMs, routeTraffic, exitTraffic }
  }
  function savePair({ userId, entryId, exitId, directName, cascadeName }) {
    find(users, userId)
    if (!find(servers, entryId).supportsProfiles || !find(servers, exitId).exitReady) fail(400, 'Проверьте вход и выход')
    if (!directName || !cascadeName || directName.toLowerCase() === cascadeName.toLowerCase()) fail(400, 'Укажите два разных названия')
    const existing = pairs.find(p => p.userId === userId && p.entryId === entryId)
    const names = [directName, cascadeName]
    if (pairs.some(p => p !== existing && p.userId === userId && (names.includes(p.directName) || names.includes(p.cascadeName)))) {
      fail(409, 'Название уже есть в подписке')
    }
    const pair = existing ?? { id: nextId++ }
    if (!existing) pairs.push(pair)
    return Object.assign(pair, { userId, entryId, exitId, directName, cascadeName })
  }
  function checkRoute(id) {
    if (proxies.some(p => p.routeId === id)) fail(409, 'Маршрут используется прокси')
  }
  function saveRoute({ id, entryId, exitId, autoName, name, excluded = [] }) {
    if (!find(servers, entryId).supportsRoutes || (exitId && !find(servers, exitId).exitReady)) fail(400, 'Проверьте вход и выход')
    const existing = id ? find(routes, id) : null
    if (existing && (existing.entryId !== entryId || existing.exitId !== exitId)) checkRoute(id)
    const row = { id: id || nextId++, entryId, exitId, autoName, name, excluded }
    row.name = title(row)
    if (routes.some(r => r.id !== id && ((r.entryId === entryId && r.exitId === exitId) || title(r) === row.name))) {
      fail(409, 'Маршрут с таким путём или именем уже есть')
    }
    if (existing) Object.assign(existing, row)
    else routes.push(row)
    return row
  }

  function proxyView(p) {
    const host = p.kind === 'https' ? domains.domain : find(servers, p.serverId).publicIp
    const state = !p.enabled ? 'disabled' : Date.parse(p.expires) <= Date.now() ? 'expired'
      : p.limit && p.used >= p.limit ? 'limit' : p.serverId === 2 && p.port === 3128 ? 'busy' : 'running'
    const detail = state === 'busy' ? 'in_use' : p.kind === 'mtproto' && state === 'running' ? 'answered' : ''
    return { ...p, state, host, detail, alternative: state === 'busy' ? 3129 : undefined,
      services: state === 'running' ? services(p.serverId, p.exitId) : undefined,
      checked: iso(-5000), reported: iso(-3000), reachable: state === 'running', firewall: p.autoFirewall ? 'ufw' : 'manual' }
  }
  function savePort(serverId, { kind, previousPort, groupSize, autoFirewall, port }) {
    const group = proxies.filter(p => p.serverId === serverId && p.kind === kind)
    if (group.length !== groupSize || group.some(p => p.port !== previousPort)) fail(409, 'Состав общего порта изменился')
    if (group.length && port !== previousPort && group.some(p => proxyView(p).state === 'running')) fail(409, 'Сначала отключите доступы')
    if (port && [...proxies, ...defaults].some(p => p.serverId === serverId && p.kind !== kind && p.port === port)) fail(409, 'Порт уже занят')
    for (const p of group) Object.assign(p, { port, autoFirewall })
    const preset = defaults.find(p => p.serverId === serverId && p.kind === kind)
    if (preset) Object.assign(preset, { port, autoFirewall })
    else defaults.push({ serverId, kind, port, autoFirewall })
  }
  function saveProxy({ name, serverId, kind, days, limitGB, expires, revision, routeId, exitId }, existing) {
    if (!name || (existing && existing.revision !== revision)) fail(409, 'Проверьте имя и обновите список прокси')
    const nodeId = existing?.serverId ?? serverId
    find(servers, nodeId)
    const route = routeId ? find(routes, routeId) : null
    if ((route && route.entryId !== nodeId) || (route?.exitId ?? 0) !== exitId) fail(409, 'Проверьте маршрут')
    const fields = { name, routeId, exitId, limit: limitGB * GiB }
    if (existing) {
      Object.assign(existing, fields, { expires, revision: revision + 1 })
      return
    }
    if (!Object.hasOwn(ports, kind) || (kind === 'https' && serverId !== main.id)) fail(400, 'Проверьте протокол')
    const group = [...proxies, ...defaults].find(p => p.kind === kind && p.serverId === serverId)
    let port = group?.port || ports[kind]
    while ([...proxies, ...defaults].some(p => p.serverId === serverId && p.kind !== kind && p.port === port)) port++
    const id = nextId++
    proxies.unshift({ ...fields, id, serverId, kind, port, autoFirewall: group?.autoFirewall ?? true, revision: 1,
      enabled: true, used: 0, expires: expiry(days) })
    return { id }
  }

  function api(method, path, query, data) {
    const id = Number(path.split('/')[2])
    const action = method + ' ' + path.replace(/^\/(servers|users|subscriptions|vpn-routes|profile-pairs|proxies)\/\d+(?=\/|$)/, '/$1/:id')
    const hysteria = { installed: true, running: main.hy2Running, version: main.hy2Version, port: main.hy2Port }
    switch (action) {
      case 'GET /stats':
        return { totalUsers: users.length, activeUsers: users.filter(allowed).length,
          totalTrafficGb: users.reduce((sum, u) => sum + u.trafficUsedGb, 0), uptime: '14д 7ч 26м', hysteria }
      case 'GET /users': return users
      case 'POST /users': {
        if (!data.name || users.some(u => u.name === data.name)) fail(409, 'Проверьте имя пользователя, оно должно быть уникальным')
        if (!find(servers, data.serverId).supportsRoutes) fail(400, 'Выберите входной сервер')
        const user = account(nextId++, data.name, data.serverId, data.trafficLimitGb, data.expireDays)
        users.push(user)
        return user
      }
      case 'PUT /users/:id': {
        const user = find(users, id)
        for (const key of ['name', 'isActive', 'expireAt', 'trafficLimitGb']) {
          if (Object.hasOwn(data, key)) user[key] = data[key]
        }
        return user
      }
      case 'GET /users/:id/connection': {
        const user = find(users, id)
        return { uri: uri(user, user.name) }
      }
      case 'DELETE /users/:id':
        remove(users, id)
        subs = subs.filter(s => s.userId !== id)
        pairs = pairs.filter(p => p.userId !== id)
        for (const route of routes) route.excluded = route.excluded.filter(x => x !== id)
        return
      case 'GET /subscriptions': return subs
      case 'POST /subscriptions': {
        const sub = subscription(nextId++, find(users, data.userId), data.name)
        subs.push(sub)
        return sub
      }
      case 'DELETE /subscriptions/:id': return remove(subs, id)
      case 'GET /profile-pairs': return pairs
      case 'PUT /profile-pairs': return savePair(data)
      case 'DELETE /profile-pairs/:id': return remove(pairs, id)
      case 'GET /vpn-routes': return routes.map(r => ({ ...r, name: title(r) }))
      case 'PUT /vpn-routes': return saveRoute(data)
      case 'POST /vpn-routes/auto-names':
        for (const route of routes) route.autoName = true
        return
      case 'DELETE /vpn-routes/:id':
        checkRoute(id)
        return remove(routes, id)
      case 'GET /proxies': return proxies.map(proxyView)
      case 'GET /proxies/:id/access': {
        const p = proxyView(find(proxies, id))
        if (p.state !== 'running') fail(409, 'Прокси не запущен')
        return { ...p, login: 'demo' + id, secret: 'demo-key-' + id }
      }
      case 'POST /proxies': return saveProxy(data)
      case 'PUT /proxies/:id': return saveProxy(data, find(proxies, id))
      case 'PATCH /proxies/:id': {
        const proxy = find(proxies, id)
        if (typeof data.enabled === 'boolean') proxy.enabled = data.enabled
        else savePort(proxy.serverId, { ...proxy, previousPort: proxy.port, ...data })
        return
      }
      case 'DELETE /proxies/:id': return remove(proxies, id)
      case 'GET /proxy-ports': return defaults
      case 'PUT /servers/:id/proxy-ports': return savePort(id, data)
      case 'GET /servers': return servers.map(nodeStatus)
      case 'POST /servers/invites': return { token: 'demo-invite-' + randomUUID() }
      case 'PATCH /servers/:id':
        find(servers, id).displayName = data.displayName.trim()
        return
      case 'DELETE /servers/:id':
        if (id === main.id || proxies.some(p => p.serverId === id) ||
            [...routes, ...pairs].some(r => r.entryId === id || r.exitId === id)) fail(409, 'Сервер используется')
        return remove(servers, id)
      case 'PUT /servers/:id/route':
        find(servers, id).cascadeTarget = data.target
        return
      case 'GET /servers/:id/config': return configs[find(servers, id).id - 1]
      case 'PUT /servers/:id/config':
        find(servers, id).hy2Port = data.port
        configs[id - 1] = { ...data, certSha256: configs[id - 1].certSha256 }
        return
      case 'GET /logs': return { lines: query.get('source') === 'panel' ? panelLogs : logs[0] }
      case 'GET /servers/:id/logs': return { lines: logs[find(servers, id).id - 1] }
      case 'GET /domains': return domains
      case 'GET /servers/:id/tls/acme': return certs[id - 1] ?? fail(404, 'Сертификат не найден')
      case 'GET /domains/nodes/dns':
      case 'GET /servers/:id/tls/dns': {
        const domain = query.get('domain')
        // Simulate records only in the reserved test namespace, never resolve input.
        const ok = Boolean(domain?.endsWith('.example.test'))
        return { expected: [main.publicIp], actual: ok ? [main.publicIp] : [], ok,
          message: ok ? 'Запись ведёт на Main.' : 'Нет тестовой записи. Используйте имя в example.test.' }
      }
      case 'POST /domains/nodes':
        domains.zone = data.domain
        certs[1] = certificate('ru.' + data.domain)
        configs[1].sni = certs[1].domain
        return domains
      case 'POST /servers/:id/tls/acme':
        Object.assign(certs[id - 1], certificate(data.domain))
        configs[id - 1].sni = data.domain
        if (id === main.id) domains.domain = data.domain
        return certs[id - 1]
      case 'GET /hysteria/status': return hysteria
      case 'POST /hysteria/install':
      case 'POST /hysteria/start':
      case 'POST /hysteria/stop':
        main.hy2Running = path !== '/hysteria/stop'
        logs[0].push(iso() + ' INFO Hysteria2 ' + (main.hy2Running ? 'запущена' : 'остановлена'))
        return
      case 'POST /hysteria/cert/regenerate':
        configs[0].certSha256 = randomUUID().replaceAll('-', '').repeat(2)
        return { sha256: configs[0].certSha256 }
      case 'GET /update/version': return { currentVersion: version }
      case 'GET /update/check': return { currentVersion: version, latestVersion: version, updateAvailable: false, releaseUrl: '' }
      case 'POST /update/push-nodes':
      case 'POST /update/apply': return { version, message: 'Установлена последняя версия' }
      case 'POST /vpn-routes/refresh':
      case 'POST /proxies/refresh':
      case 'POST /hysteria/reload-config': return
      default: fail(404, 'Нет такой операции')
    }
  }

  return { api, download }
}
