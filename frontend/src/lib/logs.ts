export const levels = ['PANIC', 'FATAL', 'ERROR', 'WARN', 'INFO', 'DEBUG', 'TRACE'] as const
export type Level = typeof levels[number]
export type Order = 'new' | 'old' | 'severity'
export const defaults = { query: '', level: '', from: '', to: '', order: 'new' as Order }
export type Filters = typeof defaults

function inferLevel(message: string): Level {
  if (/\bpanic\b/i.test(message)) return 'PANIC'
  if (/\bfatal\b/i.test(message)) return 'FATAL'
  if (/\b(error|failed|failure|denied|timeout)\b|ошиб|не удалось|сбой|отказано/i.test(message)) return 'ERROR'
  if (/\bwarn(ing)?\b|предупреж|повтор через/i.test(message)) return 'WARN'
  return 'INFO'
}

export function parseLog(raw: string, index = 0) {
  // eslint-disable-next-line no-control-regex
  const text = raw.replace(/\x1b\[[0-9;]*m/g, '')
  const stamp = text.match(/^(\d{4}[-/]\d\d[-/]\d\d)[T ](\d\d:\d\d:\d\d)(\.\d+)?(Z|[+-]\d\d:\d\d)?(?=\s|$)/)
  const body = text.slice(stamp?.[0].length ?? 0).trimStart()
  const tag = body.match(/^\[?(PANIC|FATAL|ERROR|WARN(?:ING)?|INFO|DEBUG|TRACE)\]?(?:\s+|$)/i)
  const label = tag?.[1].toUpperCase()
  const level = label ? (label === 'WARNING' ? 'WARN' : label as Level) : inferLevel(body)
  // Compare the wall clock printed by the process. Go timestamps carry no zone.
  const time = stamp ? stamp[1].replaceAll('/', '-') + 'T' + stamp[2] + (stamp[3] ?? '') : ''
  return { index, text, time, stamp: stamp?.[0], level, inferred: !tag, message: body.slice(tag?.[0].length ?? 0) }
}
export type Entry = ReturnType<typeof parseLog>

export function selectLogs(entries: Entry[], filters: Filters) {
  const { from, to, order, level } = filters
  const query = filters.query.trim().toLowerCase()
  return entries.filter(row => {
    const minute = row.time.slice(0, 16)
    return (!level || row.level === level)
      && (!from || minute >= from)
      && (!to || (minute && minute <= to))
      && (!query || row.text.toLowerCase().includes(query))
  }).sort((a, b) => {
    if (order === 'severity' && a.level !== b.level) return levels.indexOf(a.level) - levels.indexOf(b.level)
    if (!a.time !== !b.time) return a.time ? -1 : 1
    const diff = a.time === b.time ? a.index - b.index : a.time < b.time ? -1 : 1
    return order === 'old' ? diff : -diff
  })
}
