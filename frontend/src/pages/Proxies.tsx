import { RefreshStatus } from '@/components/RefreshStatus'
import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Cable, ChevronDown, ChevronRight, Globe, KeyRound, Lock, Plus, QrCode, Search, Send, Pencil, Trash2 } from 'lucide-react'
import { QRCodeSVG } from 'qrcode.react'
import type { VPNRoute } from '@/components/RouteEditor'
import { Link } from 'react-router-dom'
import { apiFetch } from '@/api/client'
import { createProxy, editProxy, getAccess, getProxies, getProxyPorts, protocols, updateProxy, type Protocol, type ProxyInfo } from '@/api/proxies'
import { getServers } from '@/api/servers'
import { Button } from '@/components/ui/button'
import { Card, CardHeader, CardTitle } from '@/components/ui/card'
import { Badge } from '@/components/ui/badge'
import { Switch } from '@/components/ui/switch'
import { Select } from '@/components/ui/select'
import { Dialog } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { copyToClipboard, formatBytes } from '@/lib/utils'
import { serviceReadings, type Reading } from '@/lib/proxyServices'
import type { Server } from '@/types'

const states: Record<string, string> = {
  route: 'Ожидает каскад', pending: 'Ожидает запуска', running: 'Запущен', offline: 'Нет связи', busy: 'Порт занят',
  expired: 'Срок истёк', limit: 'Лимит исчерпан', disabled: 'Отключён', linux: 'Нужен Linux',
  address: 'Проверьте адрес и TLS', error: 'Ошибка запуска',
}
const firewallStates: Record<string, string> = {
  ufw: 'UFW разрешает порт', firewalld: 'firewalld разрешает порт',
  pending: 'Проверяем фаервол', manual: 'Ручное управление на сервере',
  inactive: 'UFW и firewalld не активны', existing: 'Сохранены правила администратора',
  error: 'Ошибка фаервола · проверьте логи', ambiguous: 'Несколько фаерволов или зон · правила сохранены',
}

const telegramStates: Record<string, string> = {
  idle: 'Нет активности за 2 мин',
  connecting: 'Подключение к Telegram…',
  answered: 'Telegram ответил за последние 2 мин',
  rejected: 'Прокси отклонил подключение · проверьте время на устройстве',
  incomplete: 'Клиент не завершил подключение',
  dial_failed: 'Не удалось подключиться к Telegram',
  silent: 'От Telegram пока нет ответа',
}

function TelegramStatus({ proxy: p }: { proxy: ProxyInfo }) {
  if (p.kind !== 'mtproto' || p.state !== 'running' || !p.detail || !telegramStates[p.detail]) return null
  const tone = p.detail === 'answered' ? 'text-success'
    : ['idle', 'connecting'].includes(p.detail) ? 'text-sub' : 'text-warning'
  return <p className={`mt-1 text-xs ${tone}`} title={p.reported && 'Отчёт сервера за ' + new Date(p.reported).toLocaleTimeString('ru')}>
    <span className="text-sub">Ключ · </span>{telegramStates[p.detail]}
  </p>
}

function ResponseTime({ value, compact }: { value: Reading, compact?: boolean }) {
  if (value === undefined) return compact
    ? <span><span aria-hidden="true">—</span><span className="sr-only">Нет данных</span></span>
    : <span className="text-sub">Нет данных</span>
  if (value === 'partial') return <span className="text-warning">
    <span aria-hidden="true">1/2</span><span className="sr-only">Доступен один из двух сайтов</span>
  </span>
  if (typeof value === 'object') {
    const count = value.availableDCs
    return <span className={count === 5 ? 'text-success' : count === 0 ? 'text-danger' : 'text-warning'}>
      <span aria-hidden="true">{count}/5 ДЦ</span>
      <span className="sr-only">Дата-центров с ответом {count} из 5</span>
    </span>
  }
  if (value === 0) return <span className="text-danger">{compact ? 'нет' : 'Нет ответа'}</span>
  return <span className="text-success">{value} мс</span>
}

function ServiceStatus({ proxy: p, offline }: { proxy: ProxyInfo, offline: boolean }) {
  const checks = offline ? undefined : serviceReadings(p.kind, p.services)
  const telegramOnly = p.kind === 'mtproto'
  return <details className="group @container mt-2 min-w-36 text-xs text-sub tabular-nums">
    <summary className="flex flex-wrap items-center justify-between gap-1 min-h-7 rounded-md cursor-pointer list-none hover:text-text [&::-webkit-details-marker]:hidden">
      <span className="sr-only">Доступность сервисов через {p.name}. </span>
      <span className={checks && !telegramOnly ? 'grid min-w-0 flex-1 grid-cols-2 @[13rem]:grid-cols-3 gap-x-2 gap-y-1.5' : 'min-w-0 flex-1'}>
        {telegramOnly && 'Маршрут · '}
        {checks ? checks.summary.map(([name, value]) =>
          <span key={name} className={telegramOnly ? '' : 'flex flex-col @[23rem]:flex-row gap-x-1 whitespace-nowrap'}>
            {name} <ResponseTime value={value} compact/>
          </span>
        ) : (telegramOnly ? 'Telegram' : 'Сервисы') + ' · нет данных'}
      </span>
      <ChevronDown size={14} aria-hidden="true" className="shrink-0 group-open:rotate-180"/>
      {telegramOnly && checks && checks.details.length === 5 && (
        <span className="grid w-full grid-cols-2 @[12rem]:grid-cols-3 @[16rem]:grid-cols-5 gap-1 text-[11px] leading-4">
          {checks.details.map(([name, value]) =>
            <span key={name} className="flex flex-col">
              {name} <ResponseTime value={value} compact/>
            </span>
          )}
        </span>
      )}
    </summary>
    <div className="w-0 min-w-full mt-1 pt-2 border-t border-white/[.08] leading-relaxed space-y-2">
      {checks && !telegramOnly && <dl className="space-y-1">
        {checks.details.map(([name, value]) =>
          <div className="flex justify-between gap-2 flex-wrap" key={name}>
            <dt className="text-text">{name}</dt>
            <dd><ResponseTime value={value}/></dd>
          </div>
        )}
      </dl>}
      <p>Замер до дата-центров Telegram идёт от входного сервера через выбранный выход. Время от телефона до сервера сюда не входит.</p>
      {telegramOnly && <p>MTProto работает только с Telegram. Проверка маршрута не использует ваш ключ.</p>}
      {!telegramOnly && <>
        <p>RU — среднее время ответа двух сайтов. При отметке 1/2 только один прошёл проверку.</p>
        <p>Доступность веб-страниц не гарантирует вход в аккаунт, генерацию ответов или воспроизведение видео.</p>
      </>}
      <p>{checks && <>Проверено в <time dateTime={checks.checkedAt}>{new Date(checks.checkedAt).toLocaleTimeString('ru')}</time>. </>}
        Автопроверка каждые 2 мин.</p>
    </div>
  </details>
}

function BusyStatus({ proxy: p }: { proxy: ProxyInfo }) {
  const reason = p.detail === 'reserved' ? 'зарезервирован для служб панели'
    : p.detail === 'protocol' ? 'используется другим протоколом'
    : p.detail === 'in_use' ? 'уже прослушивается на сервере' : 'недоступен на сервере'
  return <div className="mt-1 text-xs text-sub">
    <p>TCP {p.port} {reason}</p>
    <Link className="block mt-1 text-indigo-300 hover:underline" to={portSettings(p.serverId, p.port)}>
      {p.alternative ? `Выбрать другой порт · TCP ${p.alternative}` : 'Выбрать другой порт'}
    </Link>
  </div>
}

function PortStatus({ proxy: p, main }: { proxy: ProxyInfo, main: boolean }) {
  const fresh = p.checked && Date.now() - Date.parse(p.checked) < 150000
  const from = main ? 'с ноды' : 'с Main'
  const state = p.autoFirewall ? (firewallStates[p.firewall ?? ''] ?? 'Обновите агент для автонастройки') : 'Ручная настройка порта'
  return <div className="text-xs text-sub mt-1 min-w-32">
    <span>{state} · </span>
    {fresh ? <span title={new Date(p.checked!).toLocaleString('ru')} className={p.reachable ? 'text-success' : 'text-warning'}>
      {p.reachable ? 'TCP доступен ' : 'TCP недоступен '}{from}
    </span> : <span>Ожидаем проверку {from}</span>}
    {fresh && !p.reachable && <p className="text-warning">Проверьте входящий TCP {p.port} у хостинга и ограничения по IP.</p>}
  </div>
}

const portSettings = (id: number, port?: number) => '/servers?server=' + id + '&tab=proxies' + (port ? '&port=' + port : '')
const label = (s: Server) => s.displayName || (s.name === 'main' ? 'Main' : s.name)

const choices = [
  { kind: 'mtproto', icon: Send, name: 'Telegram', detail: 'MTProto · подключение по ссылке или QR-коду' },
  { kind: 'socks5', icon: Cable, name: 'SOCKS5', detail: 'Для приложений с поддержкой SOCKS5 по TCP' },
  { kind: 'https', icon: Lock, name: 'HTTPS', detail: 'Защищённое подключение через домен Main' },
  { kind: 'http', icon: Globe, name: 'HTTP', detail: 'Для приложений без поддержки HTTPS-прокси' },
] as const

export function Proxies() {
  const qc = useQueryClient()
  const refresh = () => qc.invalidateQueries({ queryKey: ['proxies'] })
  const routes = useQuery({ queryKey: ['vpn-routes'], queryFn: () => apiFetch<VPNRoute[]>('/vpn-routes') })
  const nodes = useQuery({ queryKey: ['servers'], queryFn: getServers, refetchInterval: 30000 })
  const list = useQuery({ queryKey: ['proxies'], queryFn: getProxies, refetchInterval: 5000 })
  const action = useMutation({ mutationFn: updateProxy, onSuccess: refresh })
  const [creating, setCreating] = useState<Protocol>()
  const [search, setSearch] = useState('')
  const [dialog, setDialog] = useState<{ id: number, mode: 'access' | 'edit' | 'delete' }>()
  const close = () => setDialog(undefined)
  const servers = nodes.data ?? []
  const byId = new Map(servers.map(s => [s.id, s]))
  const items = list.data ?? []
  const selected = items.find(p => p.id === dialog?.id)
  const term = search.trim().toLowerCase()
  const filtered = items.filter(p => {
    const node = byId.get(p.serverId)
    return [p.name, p.host, p.port, protocols[p.kind], node && label(node), routes.data?.find(r => r.id === p.routeId)?.name].join(' ').toLowerCase().includes(term)
  })
  return <div className="min-h-screen px-5 py-7 md:px-12 md:py-10">
    <div className="flex items-center justify-between gap-4 flex-wrap mb-7">
      <div>
        <h1 className="text-[22px] font-semibold tracking-[-0.02em] text-text">Прокси</h1>
        <p className="mt-1.5 text-[13px] text-sub">Прямой выход или каскад через второй сервер. У каждого доступа свой ключ и лимит.</p>
      </div>
      <div className="flex items-center flex-wrap gap-2">
          <RefreshStatus sources={['proxies', 'vpn-routes', 'servers', 'proxy-ports']} probe />
          <Button disabled={!servers.length} onClick={() => setCreating('mtproto')}><Plus size={16}/>Создать прокси</Button>
        </div>
    </div>
    {[routes.error, nodes.error, list.error, action.error].map((e, i) => e && <p role="alert" key={i} className="mb-4 text-danger">{e.message}</p>)}
    {list.isPending && <p className="text-sub">Загрузка…</p>}
    {list.data && !items.length && <Card className="overflow-hidden">
      <CardHeader><CardTitle>Выберите тип подключения</CardTitle></CardHeader>
      {choices.map(({ kind, icon: Icon, name, detail }) =>
        <button key={kind} disabled={!servers.length} onClick={() => setCreating(kind)}
          className="flex items-center gap-4 px-7 py-5 border-t border-white/[.06] w-full text-left hover:bg-white/[.035] transition-colors disabled:opacity-50">
          <span className="grid place-items-center rounded-xl bg-[#7c6ff7]/10 text-[#a69efa] size-10 shrink-0"><Icon size={19}/></span>
          <span className="grow">
            <span className="block font-medium text-text">{name}</span>
            <span className="block mt-1 text-[13px] text-sub">{detail}</span>
          </span>
          <ChevronRight className="text-sub shrink-0" size={17}/>
        </button>)}
    </Card>}
    {!!items.length && <>
      <div className="relative mb-5 max-w-[300px]">
        <Search className="absolute left-3 top-1/2 -translate-y-1/2 size-4 text-dim pointer-events-none"/>
        <Input aria-label="Поиск прокси" placeholder="Название, сервер, порт или тип" value={search} onChange={e => setSearch(e.target.value)} className="pl-9"/>
      </div>
      <Card className="overflow-x-auto">
        <table className="w-full text-left text-sm">
          <thead><tr className="text-xs text-sub uppercase tracking-[.07em]">
            {['Прокси', 'Маршрут', 'Трафик и срок', 'Статус', ''].map(h =>
              <th key={h} className="px-4 first:pl-7 py-4 font-semibold">{h || <span className="sr-only">Действия</span>}</th>)}
          </tr></thead>
          <tbody>
            {!filtered.length && <tr><td colSpan={5} className="text-center p-10 text-sub">Ничего не найдено</td></tr>}
            {filtered.map(p => {
              const node = byId.get(p.serverId)
              const running = p.state === 'running'
              return <tr key={p.id} className="border-t border-white/[.06] hover:bg-white/[.025] transition-colors">
                <td className="pl-7 pr-4 py-5 min-w-36 max-w-60 [overflow-wrap:anywhere]">
                  <div className="font-medium">{p.name}</div>
                  <div className="mt-1 text-xs text-sub">{protocols[p.kind]}</div>
                </td>
                <td className="px-4 py-5 min-w-36 max-w-60 [overflow-wrap:anywhere]">
                  {p.routeId ? routes.data?.find(r => r.id === p.routeId)?.name ?? 'Маршрут №' + p.routeId : node ? label(node) + ' · напрямую' : '—'}
                  <div className="mt-1 text-xs text-sub">
                    {p.host || '—'} · <Link to={portSettings(p.serverId, p.port)} title="Порт и фаервол сервера" className="text-indigo-300 hover:underline">TCP {p.port}</Link>
                  </div>
                </td>
                <td className="px-4 py-5 whitespace-nowrap text-[13px]">
                  {formatBytes(p.used / 2 ** 30)} <span className="text-dim">/</span> {p.limit ? formatBytes(p.limit / 2 ** 30) : '∞'}
                  <div className="mt-1 text-xs text-sub">{p.expires ? 'До ' + new Date(p.expires).toLocaleString('ru', {dateStyle:'short',timeStyle:'short'}) : 'Бессрочно'}</div>
                </td>
                <td className="px-4 py-5">
                  <Badge dot variant={running ? 'success' : p.state === 'disabled' ? 'muted' : p.state === 'pending' ? 'warning' : 'danger'}>{states[p.state] ?? p.state}</Badge>
                  {p.state === 'busy' && <BusyStatus proxy={p}/>}
                  <TelegramStatus proxy={p}/>
                  {running && <PortStatus proxy={p} main={node?.name === 'main'}/>}
                  {running && <ServiceStatus proxy={p} offline={list.isError || list.fetchStatus === 'paused'}/>}
                </td>
                <td className="pl-2 pr-6 py-5">
                  <div className="flex items-center justify-end">
                    <Switch className="mr-3 shrink-0" label={'Включить ' + p.name} checked={p.enabled} disabled={action.isPending}
                      onCheckedChange={enabled => action.mutate({ id: p.id, change: { enabled } })}/>
                    <Button variant="ghost" size="icon" title="Подключить" aria-label={'Подключить ' + p.name} disabled={!running} onClick={() => setDialog({id:p.id, mode:'access'})}>
                      {p.kind === 'mtproto' ? <QrCode size={16}/> : <KeyRound size={16}/>}
                    </Button>
                    <Button variant="ghost" size="icon" title="Изменить доступ" aria-label={'Изменить доступ ' + p.name} onClick={() => setDialog({id:p.id, mode:'edit'})}><Pencil size={16}/></Button>
                    <Button variant="ghost" size="icon" title="Удалить" className="hover:!text-danger" aria-label={'Удалить ' + p.name} onClick={() => setDialog({id:p.id, mode:'delete'})}><Trash2 size={16}/></Button>
                  </div>
                </td>
              </tr>
            })}
          </tbody>
        </table>
      </Card>
      <p className="text-[13px] text-sub mt-4">Запуск на ноде занимает до минуты. При потере связи доступ отключается через 90 секунд.</p>
    </>}
    {creating && <ProxyEditor initial={creating} routes={routes.data ?? []} items={items} servers={servers} close={() => setCreating(undefined)} saved={refresh}/>}
    {selected && dialog?.mode === 'access' && (selected.state === 'running'
      ? <Access current={selected} close={close}/>
      : <Dialog open title="Подключение" onClose={close}><p>{states[selected.state] ?? selected.state}</p></Dialog>)}
    {selected && dialog?.mode === 'edit' && <ProxyEditor initial={selected.kind} editing={selected} routes={routes.data ?? []} items={items} servers={servers} close={close} saved={refresh}/>}
    {selected && dialog?.mode === 'delete' && <Dialog open title={'Удалить прокси «' + selected.name + '»?'} onClose={close}>
      <p className="text-sm text-sub">После синхронизации все устройства потеряют доступ к этому прокси.</p>
      {action.error && <p role="alert" className="text-danger">{action.error.message}</p>}
      <div className="mt-6 flex justify-end gap-3">
        <Button variant="outline" onClick={close}>Отмена</Button>
        <Button variant="danger" loading={action.isPending} onClick={() => action.mutate({id:selected.id}, {onSuccess:close})}>Удалить</Button>
      </div>
    </Dialog>}
  </div>
}

function Warning({ kind }: { kind: Protocol }) {
  if (kind !== 'http' && kind !== 'socks5') return null
  return <p className="text-sm text-warning">Логин и пароль передаются без шифрования. В недоверенной сети используйте HTTPS или MTProto для Telegram.</p>
}

function localTime(value?: string) {
  if (!value) return ''
  const date = new Date(value)
  return new Date(date.getTime() - date.getTimezoneOffset() * 60000).toISOString().slice(0, 16)
}

type EditorProps = {
  initial: Protocol
  editing?: ProxyInfo
  routes: VPNRoute[]
  items: ProxyInfo[]
  servers: Server[]
  close: () => void
  saved: () => void
}

function ProxyEditor({ initial, editing, servers, routes, items, close, saved }: EditorProps) {
  // A background status refresh must not replace the version being edited.
  const [original] = useState(editing)
  const [kind, setKind] = useState(initial)
  const [path, setPath] = useState(original ? (original.routeId ? 'route-' + original.routeId : 'direct-' + original.serverId) : '')
  const defaults = useQuery({ queryKey: ['proxy-ports'], queryFn: getProxyPorts, enabled: !original })
  const eligible = servers.filter(s => (!original || original.serverId === s.id) && (kind !== 'https' || s.name === 'main'))
  const paths = routes.filter(r => eligible.some(s => s.id === r.entryId))
  const route = paths.find(r => path === 'route-' + r.id)
  const node = eligible.find(s => route ? s.id === route.entryId : path === 'direct-' + s.id)
  const pref = defaults.data?.find(p => p.serverId === node?.id && p.kind === kind)
  const shared = node?.sharedProxies ? items.filter(p => p.serverId === node.id && p.kind === kind && (!pref?.port || pref.port === p.port))
    .sort((a, b) => a.id - b.id)[0] : undefined
  const port = original?.port ?? shared?.port ?? pref?.port
  const auto = shared?.autoFirewall ?? pref?.autoFirewall ?? true
  const incompatible = original && node && !node.proxyEdits
  const save = useMutation({
    mutationFn: async (data: FormData) => {
      if (!node) throw new Error('Выберите маршрут')
      const common = {
        name: String(data.get('name')).trim(), routeId: route?.id ?? 0,
        exitId: route?.exitId ?? 0, limitGB: Number(data.get('limit')),
      }
      if (original) {
        const value = String(data.get('expires'))
        const expires = value === localTime(original.expires) ? original.expires ?? null : value ? new Date(value).toISOString() : null
        await editProxy({ ...common, id: original.id, revision: original.revision ?? 0, expires })
      } else {
        await createProxy({ ...common, kind, serverId: node.id, days: Number(data.get('days')) })
      }
    },
    onSuccess: () => { saved(); close() },
  })
  const canSave = node?.supportsProxies && !incompatible && (original || defaults.data) && (!route || (node.sharedProxies && node.supportsRoutes))
  return <Dialog open title={original ? 'Изменить доступ' : 'Новый прокси'} onClose={() => !save.isPending && close()}
    className="max-h-[90dvh] overflow-y-auto">
    <form className="grid gap-4 text-sm text-sub" onSubmit={e => {
      e.preventDefault()
      if (canSave && !save.isPending) save.mutate(new FormData(e.currentTarget))
    }}>
      <Input label="Название" id="name" required name="name" defaultValue={original?.name} maxLength={80} placeholder="Например, Telegram для семьи"/>
      {original ? <div className="flex flex-wrap justify-between gap-2 text-[13px]">
        <span className="text-text">{protocols[kind]}</span>
        <Link className="text-indigo-300 hover:underline" to={portSettings(original.serverId, original.port)}>{original.host} · TCP {original.port}</Link>
      </div> : <Select label="Тип прокси" id="protocol" value={kind} onChange={e => {
        setKind(e.target.value as Protocol)
        setPath('')
        save.reset()
      }}>{Object.entries(protocols).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</Select>}
      {!original && <Warning kind={kind}/>}
      {!original && kind === 'https' && <p>Для HTTPS нужен доверенный сертификат на домен Main и поддержка HTTPS-прокси в приложении.</p>}
      <div>
        <Select id="path" label="Маршрут трафика" required value={path} onChange={e => { setPath(e.target.value); save.reset() }}>
          <option disabled value="">Выберите маршрут</option>
          {paths.map(r => {
            const entry = eligible.find(s => s.id === r.entryId)!
            const exit = servers.find(s => s.id === r.exitId)
            const unsupported = !entry.sharedProxies || !entry.supportsProxies || !entry.supportsRoutes
            const missing = r.exitId !== 0 && !exit?.exitReady
            return <option key={r.id} value={'route-' + r.id} disabled={unsupported || missing}>
              {r.name}{!r.autoName && ' · ' + label(entry) + ' → ' + (exit ? label(exit) : 'Интернет')}
              {unsupported ? ' · обновите сервер' : missing ? ' · выход не готов' : ''}
            </option>
          })}
          {eligible.filter(s => original?.routeId === 0 || !s.sharedProxies || !paths.some(r => r.entryId === s.id && !r.exitId)).map(s =>
            <option key={s.id} value={'direct-' + s.id} disabled={!s.supportsProxies}>{label(s)} · напрямую{!s.supportsProxies && ' · обновите агент'}</option>)}
        </Select>
        {original ? <p className="mt-2 text-[13px]">Можно сменить выход на том же сервере. Адрес, ключ и расход сохранятся.</p> :
          <Link to="/cascade" className="inline-block mt-2 text-[13px] text-indigo-300 hover:underline">Настроить маршруты</Link>}
      </div>
      {original ? <>
        <Input label="Действует до" type="datetime-local" id="expires" name="expires" defaultValue={localTime(original.expires)} hint="Местное время. Очистите поле для бессрочного доступа."/>
        <Input label="Лимит, ГиБ" id="limit" type="number" name="limit" required min={0} max={1000000} defaultValue={original.limit / 2 ** 30}
          hint={'Использовано ' + formatBytes((editing?.used ?? original.used) / 2 ** 30) + '. Ноль снимает ограничение.'}/>
      </> : <>
        <div className="grid grid-cols-2 gap-3">
          <Input label="Срок, дней" id="days" type="number" name="days" required min={0} max={3650} defaultValue={0}/>
          <Input label="Трафик, ГиБ" id="limit" type="number" name="limit" required min={0} max={1000000} defaultValue={0}/>
        </div>
        <p className="text-[13px]">0 — без ограничения. Лимит общий для устройств этого доступа.</p>
        {node && defaults.data && <div className="rounded-xl border border-white/10 bg-white/[.025] px-4 py-3 text-[13px]">
          <div className="flex flex-wrap justify-between gap-2">
            <span className="text-text">{shared ? 'Общий TCP ' + port : port ? 'TCP ' + port : 'Автовыбор порта'}</span>
            <Link to={portSettings(node.id, port)} className="text-indigo-300 hover:underline">Порты сервера</Link>
          </div>
          <p className="mt-1">{auto ? 'Панель разрешит подключения со всех IP в активном UFW или firewalld.' : 'Фаервол настроен вручную. Проверьте доступность порта.'}</p>
        </div>}
      </>}
      {incompatible && <p role="alert" className="text-warning">Обновите агент входного сервера для редактирования доступа.</p>}
      {!original && defaults.error && <p role="alert" className="text-danger">{defaults.error.message}</p>}
      {save.error && <p role="alert" className="text-danger">{save.error.message}</p>}
      <Button type="submit" disabled={!canSave || save.isPending} loading={save.isPending}>{original ? 'Сохранить изменения' : 'Создать прокси'}</Button>
    </form>
  </Dialog>
}

function Access({ current, close }: { current: ProxyInfo, close: () => void }) {
  const id = current.id
  const { data: p, error } = useQuery({ queryKey: ['proxy-access', id], queryFn: () => getAccess(id), gcTime: 0, retry: false })
  const [status, setStatus] = useState('')
  const copy = (value: string) => copyToClipboard(value).then(() => setStatus('Скопировано'), () => setStatus('Не удалось скопировать'))
  const telegram = p?.kind === 'mtproto'
  const link = p && telegram ? 'https://t.me/proxy?' + new URLSearchParams({ server: p.host, port: String(p.port), secret: p.secret }) : ''
  return <Dialog open title="Подключение" description={p?.name} onClose={close} className="max-h-[90dvh] overflow-y-auto">
    <div className="flex justify-end mb-3"><RefreshStatus sources={['proxies', 'proxy-access']} probe /></div>
    {error ? <p role="alert">{error.message}</p> : !p ? <p>Загрузка…</p> : <div className="grid gap-4 text-sm">
      {telegram ? <>
        <QRCodeSVG className="mx-auto bg-white p-3 rounded-xl w-full max-w-[280px] h-auto" size={280} value={link} marginSize={4}/>
        <p>Отсканируйте код камерой телефона или отправьте ссылку. В Telegram подтвердите подключение.</p>
        <p className="text-xs text-sub">У нескольких прокси может совпадать адрес и порт. Если вы пересоздали доступ, импортируйте новую ссылку с ключом.</p>
        <TelegramStatus proxy={current}/>
        <Button onClick={() => copy(link)}>Скопировать ссылку Telegram</Button>
      </> : <>
        <Warning kind={p.kind}/>
        <p>Выберите {protocols[p.kind]} в настройках приложения. Нажмите на значение, чтобы скопировать его.</p>
        {Object.entries({ Сервер: p.host, Порт: String(p.port), Логин: p.login, Пароль: p.secret }).map(([name, value]) =>
          <button key={name} className="text-left rounded-lg px-3 py-2 bg-white/5 hover:bg-white/10" onClick={() => copy(value)}>
            <span className="block text-sub">{name}</span><code className="break-all">{value}</code>
          </button>)}
      </>}
      <p role="status" className="text-success">{status}</p>
      <p className="text-sub">Передавайте доступ только доверенным людям.</p>
    </div>}
  </Dialog>
}
