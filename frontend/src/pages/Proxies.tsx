import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Cable, Plus, Send, Trash2 } from 'lucide-react'
import { QRCodeSVG } from 'qrcode.react'
import { ApiError } from '@/api/client'
import { createProxy, getAccess, getProxies, updateProxy, type Protocol, type ProxyInfo } from '@/api/proxies'
import { getServers } from '@/api/servers'
import { Button } from '@/components/ui/button'
import { Dialog } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { copyToClipboard, formatBytes } from '@/lib/utils'
import type { Server } from '@/types'

const protocols = { mtproto: 'Telegram · MTProto', socks5: 'SOCKS5', http: 'HTTP', https: 'HTTPS' }
const ports = { mtproto: 8443, socks5: 1080, http: 3128, https: 9443 }
const states: Record<string, string> = {
  pending: 'Ожидает запуска', running: 'Запущен', offline: 'Нет связи', busy: 'Порт занят',
  expired: 'Срок истёк', limit: 'Лимит исчерпан', disabled: 'Отключён', linux: 'Нужен Linux',
  address: 'Проверьте адрес и TLS', error: 'Ошибка запуска',
}
const firewallStates: Record<string, string> = {
  ufw: 'UFW разрешает порт', firewalld: 'firewalld разрешает порт',
  pending: 'Проверяем фаервол', manual: 'Ручное управление на сервере',
  inactive: 'UFW и firewalld не активны', existing: 'Сохранены правила администратора',
  error: 'Ошибка фаервола · проверьте логи', ambiguous: 'Несколько фаерволов или зон · правила сохранены',
}

function PortStatus({ proxy: p, main }: { proxy: ProxyInfo, main: boolean }) {
  const fresh = p.checked && Date.now() - Date.parse(p.checked) < 150000
  const from = main ? 'с ноды' : 'с Main'
  const state = p.autoFirewall ? (firewallStates[p.firewall ?? ''] ?? 'Обновите агент для автонастройки') : 'Ручная настройка порта'
  return <div className="text-sm text-sub mt-1">
    <span>{state} · </span>
    {fresh ? <span title={new Date(p.checked!).toLocaleString('ru')} className={p.reachable ? 'text-emerald-400' : 'text-amber-300'}>
      {p.reachable ? 'TCP доступен ' : 'TCP недоступен '}{from}
    </span> : <span>Нет свежей проверки {from}</span>}
    {fresh && !p.reachable && <p className="text-amber-300">Проверьте входящий TCP {p.port} у хостинга и ограничения по IP.</p>}
  </div>
}

const label = (s: Server) => s.displayName || (s.name === 'main' ? 'Main' : s.name)
const selectStyle = 'block w-full mt-2 rounded-xl bg-[#24242d] p-3 text-text border border-white/10'

export function Proxies() {
  const qc = useQueryClient()
  const refresh = () => qc.invalidateQueries({ queryKey: ['proxies'] })
  const nodes = useQuery({ queryKey: ['servers'], queryFn: getServers, refetchInterval: 30000 })
  const list = useQuery({ queryKey: ['proxies'], queryFn: getProxies, refetchInterval: 5000 })
  const action = useMutation({ mutationFn: updateProxy, onSuccess: refresh })
  const [creating, setCreating] = useState(false)
  const [access, setAccess] = useState<number>()
  const servers = nodes.data ?? []
  return <div className="min-h-screen">
    <div className="flex items-center justify-between gap-4 flex-wrap">
      <h1 className="text-2xl font-semibold">Прокси</h1>
      <Button disabled={!servers.length} onClick={() => setCreating(true)}><Plus size={16}/>Создать прокси</Button>
    </div>
    <p className="mt-2 mb-7 text-sub">Приложение подключается к выбранному серверу и выходит через него напрямую.</p>
    {[nodes.error, list.error, action.error].map((e, i) => e && <p role="alert" key={i} className="text-red-400">{e.message}</p>)}
    {list.isPending && <p>Загрузка…</p>}
    {list.data?.length === 0 && <div className="text-center rounded-2xl border border-white/10 py-16 px-6">
      <Cable className="mx-auto mb-4 text-sub" size={32}/>
      <h2 className="text-lg font-medium">Создайте первый прокси</h2>
      <p className="mt-2 text-sub">Для Telegram получите ссылку и QR-код. Для других приложений выберите SOCKS5, HTTP или HTTPS.</p>
    </div>}
    <div className="divide-y divide-white/10 rounded-2xl bg-white/[0.03]">
      {list.data?.map(p => {
        const node = servers.find(n => n.id === p.serverId)
        const Icon = p.kind === 'mtproto' ? Send : Cable
        return <section className="p-5 flex flex-wrap items-center gap-5" key={p.id}>
          <div className="grow min-w-0">
            <div className="flex items-center gap-2 flex-wrap"><Icon size={16}/><strong className="break-all">{p.name}</strong>
              <span className={p.state === 'running' ? 'text-emerald-400 text-sm' : 'text-amber-300 text-sm'}>{states[p.state] ?? p.state}</span>
            </div>
            <p className="text-sub mt-2 text-sm break-all">{protocols[p.kind]} · {node && label(node)} · {p.host || '—'} · TCP {p.port}</p>
            <p className="text-sub mt-1 text-sm">{formatBytes(p.used / 2 ** 30)} / {p.limit ? formatBytes(p.limit / 2 ** 30) : '∞'} · {p.expires ? 'До ' + new Date(p.expires).toLocaleString('ru') : 'Бессрочно'}</p>
            {p.state === 'running' && <PortStatus proxy={p} main={node?.name === 'main'}/>}
            <label className="mt-2 flex gap-2 items-center text-sm text-sub">
              <input type="checkbox" className="accent-violet-500" checked={p.autoFirewall} disabled={action.isPending}
                onChange={e => {
                  const autoFirewall = e.target.checked
                  if (confirm(autoFirewall ? 'Разрешить входящие подключения к TCP ' + p.port + ' для всех IP при запуске прокси?' : 'Убрать правило панели и перейти на ручное управление? Доступ к прокси может прерваться.'))
                    action.mutate({ id: p.id, change: { autoFirewall } })
                }}/>
              Настраивать фаервол автоматически
            </label>
          </div>
          <div className="flex flex-wrap gap-2">
            {(!p.enabled || p.state === 'busy') && <Button size="sm" variant="outline" disabled={action.isPending} onClick={() => {
              const value = prompt('Новый TCP-порт от 1024 до 65535. Понадобится обновить настройки в приложении.', String(p.alternative || p.port))
              if (!value) return
              const port = Number(value)
              if (!Number.isInteger(port) || port < 1024 || port > 65535) return alert('Допустимые порты от 1024 до 65535')
              action.mutate({ id: p.id, change: { port } })
            }}>Изменить порт</Button>}
            {p.state === 'busy' && !!p.alternative && <Button size="sm" disabled={action.isPending} onClick={() => action.mutate({ id: p.id, change: { port: p.alternative! } })}>Выбрать {p.alternative}</Button>}
            <Button size="sm" disabled={p.state !== 'running'} onClick={() => setAccess(p.id)}>Подключить</Button>
            {!['expired', 'limit'].includes(p.state) && <Button size="sm" variant="outline" disabled={action.isPending} onClick={() => action.mutate({ id: p.id, change: { enabled: !p.enabled } })}>{p.enabled ? 'Отключить' : 'Включить'}</Button>}
            <Button size="sm" variant="ghost" aria-label={'Удалить ' + p.name} disabled={action.isPending} onClick={() => {
              if (confirm('Удалить прокси «' + p.name + '»? Доступ прекратится при синхронизации.')) action.mutate({ id: p.id })
            }}><Trash2 size={16}/></Button>
          </div>
        </section>
      })}
    </div>
    {!!list.data?.length && <p className="text-sm text-sub mt-4">Удалённая нода применяет изменения при следующей синхронизации. Подтверждение запуска может занять до минуты. При потере связи доступ отключается через 90 секунд.</p>}
    {creating && <Create servers={servers} close={() => setCreating(false)} saved={refresh}/>}
    {access && <Access id={access} close={() => setAccess(undefined)}/>}
  </div>
}

function Warning({ kind }: { kind: Protocol }) {
  if (kind !== 'http' && kind !== 'socks5') return null
  return <p className="text-sm text-amber-300">Логин и пароль передаются без шифрования. В недоверенной сети используйте HTTPS или MTProto для Telegram.</p>
}

function Create({ servers, close, saved }: { servers: Server[], close: () => void, saved: () => void }) {
  const [kind, setKind] = useState<Protocol>('mtproto')
  const [port, setPort] = useState(String(ports.mtproto))
  const [id, setId] = useState(servers.find(s => s.supportsProxies)?.id)
  const node = servers.find(s => s.id === id)
  const create = useMutation({ mutationFn: createProxy, onSuccess: () => { saved(); close() } })
  const suggestion = create.error instanceof ApiError && create.error.suggestedPort
  return <Dialog open title="Новый прокси" onClose={close} className="max-h-[90dvh] overflow-y-auto">
    <form className="grid gap-4 text-sm text-sub" onSubmit={e => {
      e.preventDefault()
      const data = new FormData(e.currentTarget)
      if (node) create.mutate({ name: String(data.get('name')), kind, autoFirewall: data.has('autoFirewall'), serverId: node.id, port: Number(port), days: Number(data.get('days')), limitGB: Number(data.get('limit')) })
    }}>
      <label>Название<Input className="mt-2" required name="name" maxLength={80} placeholder="Например, Telegram для семьи"/></label>
      <label>Тип прокси<select className={selectStyle} value={kind} onChange={e => {
        const k = e.target.value as Protocol
        setKind(k); setPort(String(ports[k])); create.reset()
        if (k === 'https') setId(servers.find(s => s.name === 'main')?.id)
      }}>{Object.entries(protocols).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></label>
      <Warning kind={kind}/>
      {kind === 'https' && <p>Для HTTPS нужен доверенный сертификат на домен Main и поддержка HTTPS-прокси в приложении.</p>}
      <label>Сервер<select required className={selectStyle} value={id ?? ''} onChange={e => { setId(Number(e.target.value)); create.reset() }}>
        <option disabled value="">Выберите сервер</option>
        {servers.filter(s => kind !== 'https' || s.name === 'main').map(s => <option key={s.id} value={s.id} disabled={!s.supportsProxies}>{label(s)} · {s.publicIp}{!s.supportsProxies && ' · обновите агент'}</option>)}
      </select></label>
      <label>Порт TCP<Input type="number" className="mt-2" required min={1024} max={65535} value={port} onChange={e => { setPort(e.target.value); create.reset() }}/></label>
      <label className="flex items-center gap-2 text-text">
        <input type="checkbox" className="accent-violet-500" name="autoFirewall" defaultChecked/>
        Настраивать фаервол автоматически
      </label>
      <p>Панель разрешит TCP-порт для всех IP в активном UFW или firewalld и уберёт своё правило при остановке. Ограничения сервера и хостинга сохраняются.</p>
      <div className="grid grid-cols-2 gap-3">
        <label>Срок, дней<Input type="number" name="days" className="mt-2" min="0" max="3650" defaultValue="0"/></label>
        <label>Трафик, ГиБ<Input type="number" name="limit" className="mt-2" min="0" max="1000000" defaultValue="0"/></label>
      </div>
      <p>0 — без ограничения. Лимит общий для всех устройств.</p>
      {create.error && <p role="alert" className="text-red-400">{create.error.message}</p>}
      {suggestion && <Button type="button" variant="outline" onClick={() => { setPort(String(suggestion)); create.reset() }}>Выбрать порт {suggestion}</Button>}
      <Button type="submit" disabled={!node?.supportsProxies || create.isPending}>Создать прокси</Button>
    </form>
  </Dialog>
}

function Access({ id, close }: { id: number, close: () => void }) {
  const { data: p, error } = useQuery({ queryKey: ['proxy-access', id], queryFn: () => getAccess(id), gcTime: 0, retry: false })
  const [status, setStatus] = useState('')
  const copy = (value: string) => copyToClipboard(value).then(() => setStatus('Скопировано'), () => setStatus('Не удалось скопировать'))
  const telegram = p?.kind === 'mtproto'
  const link = p && telegram ? 'https://t.me/proxy?' + new URLSearchParams({ server: p.host, port: String(p.port), secret: p.secret }) : ''
  return <Dialog open title="Подключение" description={p?.name} onClose={close} className="max-h-[90dvh] overflow-y-auto">
    {error ? <p role="alert">{error.message}</p> : !p ? <p>Загрузка…</p> : <div className="grid gap-4 text-sm">
      {telegram ? <>
        <QRCodeSVG className="mx-auto bg-white p-3 rounded-xl w-full max-w-[280px] h-auto" size={280} value={link} marginSize={4}/>
        <p>Отсканируйте код камерой телефона или отправьте ссылку. В Telegram подтвердите подключение.</p>
        <Button onClick={() => copy(link)}>Скопировать ссылку Telegram</Button>
      </> : <>
        <Warning kind={p.kind}/>
        <p>Выберите {protocols[p.kind]} в настройках приложения. Нажмите на значение, чтобы скопировать его.</p>
        {Object.entries({ Сервер: p.host, Порт: String(p.port), Логин: p.login, Пароль: p.secret }).map(([name, value]) =>
          <button key={name} className="text-left rounded-lg px-3 py-2 bg-white/5 hover:bg-white/10" onClick={() => copy(value)}>
            <span className="block text-sub">{name}</span><code className="break-all">{value}</code>
          </button>)}
      </>}
      <p role="status" className="text-emerald-400">{status}</p>
      <p className="text-sub">Передавайте доступ только доверенным людям.</p>
    </div>}
  </Dialog>
}
