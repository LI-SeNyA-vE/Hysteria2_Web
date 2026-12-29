// Local preview only. Run "npm run build" then "node demo.mjs" in frontend.
// No upstream or database. Restart the process to reset the sample data.
import { createServer } from 'node:http'
import { readFile } from 'node:fs/promises'
import { randomUUID } from 'node:crypto'
import { createPanel, fail } from './demo/panel.mjs'

const port = Number(process.env.PORT ?? 4173)
if (!Number.isInteger(port) || port < 1024 || port > 65535) throw new Error('PORT должен быть от 1024 до 65535')
const host = '127.0.0.1'
const origin = `http://${host}:${port}`
const panel = createPanel(origin)
const pages = new Set(['/', '/login', '/users', '/subscriptions', '/servers', '/cascade', '/proxies', '/logs', '/settings'])
const types = { js: 'text/javascript', css: 'text/css', svg: 'image/svg+xml', woff2: 'font/woff2', png: 'image/png' }
const asset = /^\/assets\/[\w.-]+\.(js|css|svg|woff2|png)$/
const dist = new URL('./dist/', import.meta.url)
const index = new URL('index.html', dist)
let password = 'demo'
let token = randomUUID()

async function payload(req) {
  let text = ''
  req.setEncoding('utf8')
  for await (const chunk of req) {
    text += chunk
    if (text.length > 65536) fail(413, 'Слишком большой запрос')
  }
  if (!text) return {}
  const body = JSON.parse(text)
  if (!body || typeof body !== 'object' || Array.isArray(body)) fail(400, 'Неверный запрос')
  return body
}

createServer(async (req, res) => {
  function send(type, data, status = 200) {
    res.writeHead(status, { 'Content-Type': type })
    res.end(data)
  }
  function json(value, status) {
    send('application/json; charset=utf-8', JSON.stringify(value), status ?? (value === undefined ? 204 : 200))
  }
  res.setHeader('Cache-Control', 'no-store')
  res.setHeader('Referrer-Policy', 'no-referrer')
  res.setHeader('X-Content-Type-Options', 'nosniff')
  res.setHeader('Cross-Origin-Resource-Policy', 'same-origin')
  res.setHeader('Content-Security-Policy', "default-src 'self'; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
  try {
    if (req.headers.host !== `${host}:${port}` || (req.headers.origin && req.headers.origin !== origin)) {
      fail(403, 'Только локальный просмотр')
    }
    const url = new URL(req.url, origin)
    if (url.origin !== origin) fail(403, 'Недопустимый адрес')
    const { pathname, searchParams } = url
    if (req.method === 'GET' || req.method === 'HEAD') {
      if (pages.has(pathname)) return send('text/html; charset=utf-8', await readFile(index))
      if (pathname === '/mtg-license.txt') return send('text/plain; charset=utf-8', await readFile(new URL('mtg-license.txt', dist)))
      if (pathname === '/demo') return send('text/html', '<!doctype html><meta charset="utf-8"><script src="/demo.js"></script>')
      if (pathname === '/demo.js') return send('text/javascript',
        `localStorage.setItem('auth_token', '${token}'); location.replace('/');`)
      if (pathname.startsWith('/sub/')) return send('text/plain', panel.download(pathname.slice(5), req.method === 'GET'))
      const ext = asset.exec(pathname)?.[1] ?? (pathname === '/favicon.svg' || pathname === '/icons.svg' ? 'svg' : null)
      if (ext) return send(types[ext], await readFile(new URL(pathname.slice(1), dist)))
    }
    if (!pathname.startsWith('/api/')) fail(404, 'Нет такой страницы')
    const data = await payload(req)
    if (req.method === 'POST' && pathname === '/api/login') {
      if (data.password !== password) fail(401, 'Неверный пароль')
      return json({ token })
    }
    if (req.headers.authorization !== 'Bearer ' + token) fail(401, 'Войдите в панель')
    if (req.method === 'PUT' && pathname === '/api/password') {
      if (data.currentPassword !== password) fail(403, 'Неверный текущий пароль')
      if (typeof data.newPassword !== 'string' || Array.from(data.newPassword).length < 15 ||
          Buffer.byteLength(data.newPassword) > 72 || data.newPassword === password) fail(400, 'Проверьте новый пароль')
      password = data.newPassword
      token = randomUUID()
      return json()
    }
    json(panel.api(req.method, pathname.slice(4), searchParams, data))
  } catch (error) {
    const status = error.status ?? (error.code === 'ENOENT' ? 404 : 400)
    json({ message: error.status ? error.message : 'Не удалось обработать запрос' }, status)
  }
}).listen(port, host, () => console.log(`Локальная демоверсия ${origin}/demo · пароль demo`))
