import type { Protocol, ProxyServices } from '@/api/proxies'

// Zero means the route was tested but the service did not respond.
export type Reading = number | 'partial' | 'captcha' | undefined
type Row = [name: string, value: Reading]

function measured(ms?: number) {
  return ms !== undefined && Number.isInteger(ms) && ms >= 0 && ms <= 10000 ? ms : undefined
}

function site(ms?: number) {
  return ms === -1 ? 'captcha' : measured(ms)
}

function russianSites(yandex: ReturnType<typeof site>, mail: ReturnType<typeof site>): Reading {
  if (yandex === undefined || mail === undefined) return
  if (yandex === 'captcha' || mail === 'captcha') {
    return (typeof yandex === 'number' && yandex > 0) || (typeof mail === 'number' && mail > 0) ? 'partial' : 'captcha'
  }
  if ((yandex === 0) !== (mail === 0)) return 'partial'
  return Math.round((yandex + mail) / 2)
}

export function serviceReadings(kind: Protocol, data?: ProxyServices, now = Date.now()) {
  if (!data) return
  const age = now - Date.parse(data.checkedAt)
  if (!Number.isFinite(age) || age < -15000 || age > 180000) return

  const telegram = measured(data.telegram)
  const details: Row[] = [['Telegram · MTProto', telegram]]
  const summary: Row[] = []
  if (kind === 'mtproto') {
    summary.push(['Только Telegram', telegram])
  } else {
    const yandex = site(data.yandex)
    const mail = site(data.mail)
    const youtube = measured(data.youtube)
    summary.push(['RU', russianSites(yandex, mail)], ['TG', telegram], ['YouTube', youtube])
    details.unshift(['ya.ru', yandex], ['mail.ru', mail])
    details.push(['YouTube', youtube])
  }
  return { checkedAt: data.checkedAt, summary, details }
}
