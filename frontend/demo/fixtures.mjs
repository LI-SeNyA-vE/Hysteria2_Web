export const version = 'v2.1.55'
export const GiB = 2 ** 30
export const day = 86_400_000
export const iso = (offset = 0) => new Date(Date.now() + offset).toISOString()
export const expiry = days => days ? iso(days * day) : null

export function server(id, name, displayName, role, publicIp, cascadeTarget) {
  return {
    id, name, displayName, role, publicIp, cascadeTarget, panelVersion: version,
    panelUrl: id === 1 ? 'https://panel.example.test' : '', createdAt: iso(-90 * day),
    connectionStatus: 'online', hy2Port: 443, hy2Running: true, hy2Version: 'v2.14.0',
    exitReady: role === 'node2', supportsRoutes: role !== 'node2', supportsProfiles: role !== 'node2',
    supportsProxies: true, sharedProxies: true, proxyEdits: true,
  }
}

export function certificate(domain) {
  return {
    domain, state: 'active', managedTls: true, certSource: 'panel',
    certIssuer: 'Let’s Encrypt', certExpiry: expiry(62),
  }
}

export function services(entryId, exitId) {
  const nl = entryId === 3 || exitId === 3
  const ms = nl ? 29 + entryId * 4 : 16 + entryId * 3
  return {
    checkedAt: iso(-8000), exitCountry: nl ? 'NL' : 'RU',
    telegram: ms, telegramDCs: [ms, ms + 6, ms - 3, ms + 8, ms - 1],
    lenta: nl ? 62 : 14, rambler: nl ? 58 : 12, github: ms + 13, youtube: ms + 4,
    chatgpt: ms + 12, gemini: ms + 7,
  }
}

export function account(id, name, serverId, trafficLimitGb, days, trafficUsedGb = 0) {
  return {
    id, name, serverId, trafficLimitGb, trafficUsedGb, expireAt: expiry(days), isActive: true,
    uuid: 'demo-user-' + id, password: 'demo-' + id, createdAt: iso(),
  }
}

export function sampleAccounts() {
  const names = [
    'Алексей Орлов', 'Мария Белова', 'Никита Волков', 'Софья Крылова', 'Михаил Власов', 'Анна Новикова',
    'Лев Макаров', 'Ольга Морозова', 'Артём Смирнов', 'Ирина Белова', 'Константин Жуков', 'Дарья Волкова',
    'Даниил Лебедев', 'Алиса Никитина', 'Степан Павлов', 'Елена Кузнецова', 'Виктор Егоров', 'Вера Лисина',
  ]
  return names.map((name, i) => ({
    ...account(i + 1, name, i % 2 + 1, [500, 300, 100, 0, 200, 500][i % 6],
      i === 4 ? -1 : [28, 3, 0, 36, 10, 65][i % 6],
      i === 2 ? 100 : [184, 273, 16, 348, 91, 125][i % 6] + i / 2),
    createdAt: iso(-(90 - i * 3) * day), isActive: i !== 7,
  }))
}

export function sampleProxies() {
  return [
    ['Telegram · телефон', 'mtproto', 1, 8443, 2, 12, 30],
    ['Telegram · планшет', 'mtproto', 1, 8443, 2, 4, 0],
    ['Рабочий ноутбук', 'socks5', 2, 1080, 0, 42, 100],
    ['Браузер', 'https', 1, 9443, 0, 27, 80],
    ['Офис', 'http', 2, 3128, 0, 0, 0],
    ['Резервный', 'socks5', 3, 1080, 0, 3, 25],
  ].map(([name, kind, serverId, port, routeId, used, limit], i) => ({
    id: 6 - i, name, kind, serverId, port, routeId, exitId: routeId ? 3 : 0,
    used: used * GiB, limit: limit * GiB, expires: expiry(limit ? 15 + i : 0),
    enabled: true, autoFirewall: true, revision: 1,
  }))
}

export function logLines(source) {
  const messages = source === 'panel' ? [
    'INFO Панель запущена', 'INFO Сертификат panel.example.test действителен',
    'INFO Агент Selectel_RU подключён с 198.51.100.24', 'INFO Агент Vultr_NL подключён с 203.0.113.56',
    'INFO Маршруты синхронизированы', 'WARN Повторная проверка TCP 3128 на Selectel_RU',
    'ERROR Selectel_RU · TCP 3128 уже используется', 'INFO Статусы VPN обновлены',
  ] : [
    'INFO ' + source + ' · Hysteria2 запущена', 'INFO Конфигурация загружена',
    'INFO Входящее подключение 192.0.2.87', 'WARN Потеря пакетов при подключении 192.0.2.47',
    ...(source === 'Selectel_RU' ? ['ERROR HTTP · TCP 3128 уже используется на Selectel_RU'] : []),
    'INFO Установлена новая сессия', 'INFO Соединение закрыто клиентом',
  ]
  return messages.map((message, i) => iso((i - messages.length) * 15000).replace(/\.\d{3}Z$/, 'Z') + ' ' + message)
}
