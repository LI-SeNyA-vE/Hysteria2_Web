import { PageHeader } from '@/components/shared/PageHeader'
import { RefreshStatus } from '@/components/RefreshStatus'
import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Cable, ChevronRight, Copy, Globe, KeyRound, Lock, Plus, QrCode, Search, Send, Pencil, Trash2, ScrollText, SlidersHorizontal, X } from 'lucide-react'
import { QRCodeSVG } from 'qrcode.react'
import { usePanelNavigate, type PanelDialogProps } from '@/lib/dialogNavigation'
import { PanelLink as Link } from '@/components/layout/PanelLink'
import { useSearchParams } from 'react-router-dom'
import { getVPNRoutes, type VPNRoute } from '@/api/routes'
import { createProxy, editProxy, getAccess, getProxies, getProxyPorts, protocols, updateProxy, type Protocol, type ProxyInfo } from '@/api/proxies'
import { getServers } from '@/api/servers'
import { Button } from '@/components/ui/button'
import { Badge } from '@/components/ui/badge'
import { Switch } from '@/components/ui/switch'
import { Select } from '@/components/ui/select'
import { Dialog } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { cn, copyToClipboard, formatBytes } from '@/lib/utils'
import { proxyIssue, serverLink, serverTitle } from '@/lib/network'
import { ServiceChecks, ServiceSummary } from '@/components/ServiceChecks'
import { serviceAvailability, serviceReadings } from '@/lib/proxyServices'
import type { Server } from '@/types'

const states: Record<string, string> = {
  route: 'Ожидает каскад', pending: 'Ожидает запуска', running: 'Запущен', offline: 'Нет связи', busy: 'Порт занят',
  expired: 'Срок истёк', limit: 'Лимит исчерпан', disabled: 'Отключён', linux: 'Нужен Linux',
  address: 'Ошибка адреса', error: 'Ошибка запуска',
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

function BusyStatus({ proxy: p }: { proxy: ProxyInfo }) {
  const reason = p.detail === 'reserved' ? 'зарезервирован для служб панели'
    : p.detail === 'protocol' ? 'используется другим протоколом'
    : p.detail === 'in_use' ? 'уже прослушивается на сервере' : 'недоступен на сервере'
  return <div className="mt-1 text-xs text-sub">
    <p>TCP {p.port} {reason}</p>
    <Link className="block mt-1 text-accent hover:underline" to={portSettings(p.serverId, p.port)}>
      {p.alternative ? `Выбрать другой порт · TCP ${p.alternative}` : 'Выбрать другой порт'}
    </Link>
  </div>
}

function portChecked(p: ProxyInfo) {
  if (!p.checked) return false
  const age = Date.now() - Date.parse(p.checked)
  return age >= -15_000 && age < 150_000
}

function PortStatus({ proxy: p, node }: { proxy: ProxyInfo, node?: Server }) {
  const fresh = portChecked(p)
  const from = !node ? '' : node.name === 'main' ? 'с узла' : 'с Main'
  const state = p.autoFirewall ? (firewallStates[p.firewall ?? ''] ?? 'Нет отчёта о фаерволе') : 'Ручная настройка фаервола'
  return <div className="text-xs text-sub mt-1 min-w-32">
    <span className={p.firewall === 'error' || p.firewall === 'ambiguous' ? 'text-warning' : undefined}>{state} · </span>
    {fresh ? <span title={new Date(p.checked!).toLocaleString('ru')} className={p.reachable ? 'text-success' : 'text-warning'}>
      {p.reachable ? 'TCP доступен ' : 'TCP недоступен '}{from}
    </span> : <span>Ожидаем проверку {from}</span>}
    {fresh && !p.reachable && <p className="text-warning">Проверьте входящий TCP {p.port} у хостинга и ограничения по IP.</p>}
  </div>
}

const portSettings = (id: number, port?: number) => serverLink(id, 'proxies') + (port ? '&port=' + port : '')

const statusHints: Record<string, string> = {
  route: 'Сервер ожидает туннель до выхода. Проверьте маршрут и логи входного сервера.',
  pending: 'Ждём подтверждения от сервера. Запуск может занять до минуты.',
  offline: 'Нет свежего отчёта. При потере связи с Main доступ отключается через 90 секунд. Проверьте сервер.',
  expired: 'Продлите срок в настройках доступа. Ключ сохранится.',
  limit: 'Увеличьте лимит или снимите ограничение в настройках доступа.',
  disabled: 'Включите доступ в списке прокси, чтобы снова использовать этот ключ.',
  linux: 'Для запуска прокси на этом сервере требуется Linux.',
  error: 'Сервер не смог запустить прокси. Подробности смотрите в логах.',
}

function StatusBadge({ state }: { state: string }) {
  return <Badge dot variant={state === 'running' ? 'success' : state === 'disabled' ? 'muted' : ['pending', 'route'].includes(state) ? 'warning' : 'danger'}>
    {states[state] ?? 'Нет данных'}
  </Badge>
}

function diagnostic(p: ProxyInfo, node: Server | undefined, offline: boolean) {
  const running = p.state === 'running' && !offline
  // Only a matching cascade can supersede an earlier proxy measurement.
  const tunnel = (running || p.state === 'route') && p.exitId && p.routeId
    ? node?.routeChecks?.find(c => c.routeId === p.routeId && c.exitId === p.exitId)?.tunnelState
    : undefined
  const checks = running && !tunnel ? serviceReadings(p.kind, p.services) : undefined
  const warning = tunnel === 'failed' ? 'Туннель прерван'
    : tunnel === 'connecting' ? 'Туннель подключается'
    : running ? proxyIssue(p) : undefined
  const network = serviceAvailability(checks)
  const attention = !offline && (running
    ? !!warning || checks?.restricted || network === 'partial' || network === 'none'
    : !['disabled', 'pending'].includes(p.state))
  return { running, tunnel, warning, attention, checks }
}

type Diagnostic = ReturnType<typeof diagnostic>

function ProxyStatus({ proxy: p, offline, report, open }: {
  proxy: ProxyInfo, offline: boolean, report: Diagnostic, open: () => void,
}) {
  return <button type="button" aria-haspopup="dialog" onClick={open} title="Проверить подключение"
    className="group flex items-center justify-between gap-1 rounded-lg text-left -mx-1.5 px-1.5 py-1 hover:bg-hover">
    <span className="sr-only">Проверка прокси {p.name}. </span>
    <span className="flex flex-col items-start gap-1">
      {offline ? <Badge variant="muted">Нет данных</Badge>
        : report.warning ? <Badge dot variant={report.tunnel === 'failed' ? 'danger' : 'warning'}>{report.warning}</Badge>
        : <StatusBadge state={p.state}/>}
      {report.running && <span className="text-xs text-sub">
        {report.warning ? 'Прокси запущен' : <ServiceSummary checks={report.checks}/>}
      </span>}
    </span>
    <ChevronRight className="shrink-0 text-sub group-hover:text-accent" size={15} aria-hidden="true"/>
  </button>
}

function ProxyCheckDialog({ proxy: p, node, path, shared, offline, report, close }: {
  proxy: ProxyInfo, node?: Server, path: string, shared: number, offline: boolean, report: Diagnostic, close: () => void,
}) {
  const hint = p.state === 'address'
    ? p.kind === 'https' ? 'Проверьте домен Main и доверенный сертификат.' : 'Проверьте публичный адрес сервера.'
    : statusHints[p.state]
  return <Dialog open title="Проверка прокси" description={p.name} onClose={close} className="max-w-2xl">
    <div className="flex flex-wrap gap-3 justify-between items-center">
      {offline ? <Badge variant="muted">Нет данных</Badge> : <StatusBadge state={p.state}/>}
      <RefreshStatus sources={['proxies', 'servers', 'proxy-ports', 'vpn-routes']} probe/>
    </div>
    <div className="my-4 space-y-3 rounded-xl bg-elevated p-4 text-[13px] [overflow-wrap:anywhere]">
      <div>
        <p className="font-medium text-text">{protocols[p.kind]} · {p.host || 'Нет адреса'} · TCP {p.port}</p>
        <p className="text-sub">{path}</p>
        {shared > 1 && <p className="text-sub">Доступов на порту — {shared}. У каждого свой ключ и лимит.</p>}
      </div>
      {offline ? <p role="alert" className="text-warning">Нет связи с панелью. Статус мог измениться.</p> : <>
        {p.state === 'busy' && <BusyStatus proxy={p}/>}
        {hint && <p className={p.state === 'disabled' || p.state === 'pending' ? 'text-sub' : 'text-warning'}>{hint}</p>}
        {report.running && <PortStatus proxy={p} node={node}/>}
        {report.tunnel && <p className="font-medium text-warning">{report.warning}</p>}
        <TelegramStatus proxy={p}/>
      </>}
      <div className="flex flex-wrap items-center gap-x-5 gap-y-2 border-t border-line pt-3 font-medium text-accent">
        <Link className="inline-flex items-center gap-1.5 hover:underline" to={portSettings(p.serverId, p.port)}>
          <SlidersHorizontal size={15}/>Настройки порта
        </Link>
        <Link className="inline-flex items-center gap-1.5 hover:underline" to={serverLink(p.serverId, 'logs')}>
          <ScrollText size={15}/>Логи сервера
        </Link>
        {!!p.routeId && <Link className="hover:underline" to={'/cascade?route=' + p.routeId}>Открыть маршрут</Link>}
      </div>
    </div>
    {report.running && !report.tunnel && <>
      <ServiceChecks checks={report.checks}/>
    </>}
  </Dialog>
}

const choices = [
  { kind: 'mtproto', icon: Send, name: 'Telegram', detail: 'MTProto · подключение по ссылке или QR-коду' },
  { kind: 'socks5', icon: Cable, name: 'SOCKS5', detail: 'Для приложений с поддержкой SOCKS5 по TCP' },
  { kind: 'https', icon: Lock, name: 'HTTPS', detail: 'Защищённое подключение через домен Main' },
  { kind: 'http', icon: Globe, name: 'HTTP', detail: 'Для приложений без поддержки HTTPS-прокси' },
] as const

const portKey = (p: ProxyInfo) => p.serverId + ':' + p.port
const columns = 'gap-x-4 px-4 sm:px-5 @min-[860px]:grid-cols-[minmax(0,1.25fr)_minmax(0,1fr)_minmax(0,1fr)_minmax(0,1.1fr)_158px]'
const linkStyle = 'inline-flex items-center gap-1 text-xs text-accent hover:underline'

function useProxyData() {
  const qc = useQueryClient()
  const refresh = () => qc.invalidateQueries({ queryKey: ['proxies'] })
  const routes = useQuery({ queryKey: ['vpn-routes'], queryFn: getVPNRoutes })
  const nodes = useQuery({ queryKey: ['servers'], queryFn: getServers, refetchInterval: 10000 })
  const list = useQuery({ queryKey: ['proxies'], queryFn: getProxies, refetchInterval: 5000 })
  const servers = nodes.data ?? []
  const byId = new Map(servers.map(s => [s.id, s]))
  const items = list.data ?? []
  const offline = list.isError || list.fetchStatus === 'paused'
  const loaded = !!list.data && !!nodes.data && !!routes.data
  const ready = loaded && !offline && !nodes.isError && !routes.isError
  const groups = new Map<string, number>()
  const rows = items.map(p => {
    const node = byId.get(p.serverId)
    const exit = byId.get(p.exitId)
    const entryName = node ? serverTitle(node) : 'Сервер №' + p.serverId
    const path = entryName + (p.exitId ? ' → ' + (exit ? serverTitle(exit) : 'Выход №' + p.exitId) : ' · напрямую')
    const route = routes.data?.find(r => r.id === p.routeId)
    const report = diagnostic(p, nodes.isSuccess ? node : undefined, offline)
    groups.set(portKey(p), (groups.get(portKey(p)) ?? 0) + 1)
    return { p, node, path, route, report }
  })
  return { routes, nodes, list, servers, byId, items, offline, loaded, ready, groups, rows, refresh }
}

export function ProxyDialog({ params, close }: PanelDialogProps) {
  const { routes, nodes, list, servers, items, offline, loaded, ready, groups, rows, refresh } = useProxyData()
  const creating = params.get('new') === '1'
  const initial = choices.find(c => c.kind === params.get('kind'))?.kind ?? 'mtproto'
  const selected = rows.find(row => row.p.id === Number(params.get('check')))
  if (!creating && selected) return <ProxyCheckDialog proxy={selected.p} node={selected.node} path={selected.path}
    shared={groups.get(portKey(selected.p))!} report={selected.report} offline={offline} close={close}/>
  if (creating ? !loaded : !list.isSuccess) {
    const failed = [nodes, routes, list].some(q => q.isError || q.fetchStatus === 'paused')
    return <Dialog open title={creating ? 'Новый прокси' : 'Проверка прокси'} onClose={close}>
      {failed ? 'Не удалось обновить данные. Проверьте связь с Main.' : 'Загружаем доступы…'}
    </Dialog>
  }
  if (!creating) return <Dialog open title="Прокси не найден" onClose={close}>
    <p className="text-sm text-sub">Доступ мог быть удалён. Проверьте список прокси.</p>
  </Dialog>
  if (!servers.length) return <Dialog open title="Новый прокси" onClose={close}>
    Для создания прокси <Link className="text-accent hover:underline" to="/servers?new=1">подключите сервер</Link>.
  </Dialog>
  return <ProxyEditor initial={initial} routes={routes.data ?? []} items={items} servers={servers} close={close}
    ready={ready} saved={() => { close(); void refresh() }}/>
}

export function Proxies() {
  const open = usePanelNavigate()
  const { routes, nodes, list, servers, byId, items, offline, ready, groups, rows, refresh } = useProxyData()
  const action = useMutation({ mutationFn: updateProxy, onSuccess: refresh })
  const [params, setParams] = useSearchParams()
  const [search, setSearch] = useState('')
  const [protocol, setProtocol] = useState('')
  const [status, setStatus] = useState('')
  const [dialog, setDialog] = useState<{ id: number, mode: 'access' | 'edit' | 'delete' }>()
  const serverId = Number(params.get('server'))
  const port = Number(params.get('port'))
  const canCreate = ready && !!servers.length
  const term = search.trim().toLowerCase()
  const selected = rows.find(row => row.p.id === dialog?.id)
  const selectedServer = byId.get(serverId)
  const filtered = rows.filter(({ p, node, path, route, report }) => {
    if ((serverId && p.serverId !== serverId) || (port && p.port !== port) || (protocol && p.kind !== protocol)) return false
    if (status && (status === 'attention' ? !report.attention : offline || p.state !== status)) return false
    return [p.name, p.host, p.port, protocols[p.kind], node?.name, path, route?.name].join(' ').toLowerCase().includes(term)
  })

  function resetFilters() {
    setStatus('')
    setProtocol('')
    setSearch('')
    if (serverId || port) setParams({}, { replace: true })
  }

  const close = () => setDialog(undefined)

  return <div className="page">
    <PageHeader title="Прокси" description="У каждого доступа свой ключ и лимит, даже на общем порту."
      action={<>
        <RefreshStatus sources={['proxies', 'vpn-routes', 'servers', 'proxy-ports']} probe/>
        <Button disabled={!canCreate} onClick={() => open('/proxies?new=1')}><Plus size={16}/>Создать прокси</Button>
      </>}/>
    {[routes.error, nodes.error, list.error, action.error].map((e, i) => e && <p role="alert" key={i} className="mb-4 text-sm text-danger">{e.message}</p>)}
    {list.fetchStatus === 'paused' ? <p role="alert" className="mb-4 text-sm text-warning">Нет связи с панелью. Статусы могут устареть.</p>
      : list.isPending && <p className="surface p-5 text-sm text-sub">Загружаем доступы…</p>}
    {nodes.isSuccess && !servers.length && <p className="mb-4 text-sm text-sub">
      Для создания прокси <Link className="text-accent hover:underline" to="/servers">подключите сервер</Link>.
    </p>}
    {list.data && !items.length && <section className="surface overflow-hidden">
      <h2 className="px-5 py-4 font-semibold">Выберите тип подключения</h2>
      {choices.map(({ kind, icon: Icon, name, detail }) =>
        <button key={kind} disabled={!canCreate} onClick={() => open('/proxies?new=1&kind=' + kind)}
          className="flex items-center gap-3 px-5 py-4 border-t border-line w-full text-left hover:bg-hover disabled:opacity-50">
          <span className="grid place-items-center rounded-xl bg-accent/10 text-accent size-10 shrink-0"><Icon size={19}/></span>
          <span className="grow">
            <span className="block font-medium text-text">{name}</span>
            <span className="block mt-1 text-[13px] text-sub">{detail}</span>
          </span>
          <ChevronRight className="text-sub shrink-0" size={17}/>
        </button>)}
    </section>}
    {!!items.length && <section aria-label="Доступы к прокси" className="surface @container">
      <div className="flex flex-wrap items-center gap-3 p-4 border-b border-line">
        <div className="relative min-w-0 grow basis-60 sm:max-w-sm sm:mr-auto">
          <Search className="absolute left-3 top-1/2 -translate-y-1/2 text-dim pointer-events-none" size={16}/>
          <Input type="search" aria-label="Поиск прокси" placeholder="Название, сервер или порт" value={search} onChange={e => setSearch(e.target.value)} className="pl-9"/>
        </div>
        <div className="flex min-w-0 flex-wrap gap-2 grow basis-72 sm:grow-0 sm:basis-86">
          <div className="min-w-0 flex-[1_1_100px]">
            <Select aria-label="Протокол" value={protocol} onChange={e => setProtocol(e.target.value)}>
              <option value="">Все типы</option>
              {choices.map(c => <option value={c.kind} key={c.kind}>{c.kind === 'mtproto' ? 'MTProto' : c.name}</option>)}
            </Select>
          </div>
          <div className="min-w-0 flex-[1_1_148px]">
            <Select aria-label="Статус" value={status} onChange={e => setStatus(e.target.value)}>
              <option value="">Все статусы</option>
              <option value="attention">Проверить{!offline && ' (' + rows.filter(row => row.report.attention).length + ')'}</option>
              <option value="running">Запущены</option>
              <option value="pending">Ожидают запуска</option>
              <option value="disabled">Отключены</option>
            </Select>
          </div>
        </div>
      </div>
      {(!!serverId || !!port || !!term || !!protocol || !!status) && <div className="flex flex-wrap items-center gap-3 border-b border-line px-5 py-2 text-[13px] text-sub">
        {!!serverId && <span className="[overflow-wrap:anywhere]">{selectedServer ? serverTitle(selectedServer) : 'Сервер №' + serverId}</span>}
        {!!port && <span>TCP {port}</span>}
        <span aria-live="polite">{filtered.length} из {items.length}</span>
        <button className="ml-auto inline-flex items-center gap-1 text-accent hover:underline" onClick={resetFilters}><X size={14}/>Сбросить</button>
      </div>}
      <div aria-hidden className={cn(columns, 'hidden @min-[860px]:grid py-3 bg-elevated text-xs font-medium text-sub border-b border-line')}>
        <span>Доступ</span><span>Маршрут и порт</span><span>Трафик и срок</span><span>Диагностика</span><span className="text-right">Действия</span>
      </div>
      {!filtered.length && <p className="text-center p-8 text-sm text-sub">Совпадений нет. Измените запрос или сбросьте фильтры.</p>}
      <ul className="divide-y divide-line">
        {filtered.map(({ p, path, route, report }) => {
          const Icon = choices.find(c => c.kind === p.kind)?.icon ?? Cable
          const shared = groups.get(portKey(p))!
          const check = () => open('/proxies?check=' + p.id)
          return <li key={p.id} className={cn(columns, 'grid grid-cols-2 @min-[590px]:grid-cols-3 items-center gap-y-3 py-4 text-sm [overflow-wrap:anywhere]')}>
            <button type="button" className="col-span-2 @min-[590px]:col-span-1 flex items-center gap-2.5 text-left hover:text-accent"
              onClick={check} aria-haspopup="dialog" title="Открыть диагностику">
              <span className="grid place-items-center shrink-0 size-9 rounded-xl bg-accent/10 text-accent"><Icon size={17}/></span>
              <span className="min-w-0">
                <span className="block font-semibold">{p.name}</span>
                <span className="block mt-0.5 text-xs text-sub">{protocols[p.kind]}</span>
              </span>
            </button>
            <div className="min-w-0">
              <div className="mb-1 text-xs text-dim @min-[860px]:hidden">Маршрут и порт</div>
              <div title={path} className="text-[13px]">{route?.name || path}</div>
              <Link className={linkStyle} title="Настройки порта" to={portSettings(p.serverId, p.port)}>
                {shared > 1 ? 'Общий TCP ' : 'TCP '}{p.port}
              </Link>
            </div>
            <div className="tabular-nums text-[13px]">
              <div className="mb-1 text-xs text-dim @min-[860px]:hidden">Трафик и срок</div>
              <div className={p.state === 'limit' ? 'text-danger' : undefined}>
                {formatBytes(p.used / 2 ** 30)} <span className="text-dim">/</span> {p.limit ? formatBytes(p.limit / 2 ** 30) : '∞'}
              </div>
              <div className={cn('mt-0.5 text-xs', p.state === 'expired' ? 'text-danger' : 'text-sub')}>{p.expires
                ? 'До ' + new Date(p.expires).toLocaleString('ru', { dateStyle: 'short', timeStyle: 'short' }) : 'Бессрочно'}</div>
            </div>
            <div className="col-span-2 @min-[352px]:col-span-1">
              <ProxyStatus proxy={p} offline={offline} report={report} open={check}/>
            </div>
            <div className="col-span-2 @min-[352px]:col-span-1 @min-[590px]:col-span-2 @min-[860px]:col-span-1 flex items-center justify-end">
              <Switch className="mr-auto @min-[352px]:mr-1 @min-[390px]:mr-2 shrink-0" label={'Включить ' + p.name} checked={p.enabled} disabled={action.isPending || offline}
                onCheckedChange={enabled => action.mutate({ id: p.id, change: { enabled } })}/>
              <Button variant="ghost" size="icon" title="Подключить" aria-label={'Подключить ' + p.name} disabled={!report.running} onClick={() => setDialog({ id: p.id, mode: 'access' })}>
                {p.kind === 'mtproto' ? <QrCode size={16}/> : <KeyRound size={16}/>}
              </Button>
              <Button variant="ghost" size="icon" title="Изменить доступ" disabled={!ready} aria-label={'Изменить доступ ' + p.name} onClick={() => setDialog({ id: p.id, mode: 'edit' })}><Pencil size={16}/></Button>
              <Button variant="ghost" size="icon" title="Удалить" disabled={offline || action.isPending} className="hover:text-danger" aria-label={'Удалить ' + p.name}
                onClick={() => { action.reset(); setDialog({ id: p.id, mode: 'delete' }) }}><Trash2 size={16}/></Button>
            </div>
          </li>
        })}
      </ul>
    </section>}
    {selected && dialog?.mode === 'access' && (selected.report.running
      ? <Access current={selected.p} close={close}/>
      : <Dialog open title="Подключение" onClose={close}><p>{offline ? 'Нет связи с панелью' : states[selected.p.state] ?? selected.p.state}</p></Dialog>)}
    {selected && dialog?.mode === 'edit' && <ProxyEditor initial={selected.p.kind} editing={selected.p} routes={routes.data ?? []}
      items={items} servers={servers} close={close} ready={ready} saved={() => { close(); void refresh() }}/>}
    {selected && dialog?.mode === 'delete' && <Dialog open title={'Удалить прокси «' + selected.p.name + '»?'} onClose={() => !action.isPending && close()}>
      <p className="text-sm text-sub">После синхронизации устройства с этим ключом потеряют доступ. Другие ключи на том же порту сохранятся.</p>
      {action.error && <p role="alert" className="text-danger">{action.error.message}</p>}
      <div className="mt-6 flex justify-end gap-3">
        <Button variant="outline" disabled={action.isPending} onClick={close}>Отмена</Button>
        <Button variant="danger" disabled={offline} loading={action.isPending} onClick={() => action.mutate({ id: selected.p.id }, { onSuccess: close })}>Удалить</Button>
      </div>
    </Dialog>}
  </div>
}

function Warning({ kind }: { kind: Protocol }) {
  if (kind !== 'http' && kind !== 'socks5') return null
  return <p className="rounded-lg bg-warning/10 px-3 py-2 text-[13px] text-warning">Логин и пароль передаются без шифрования. В недоверенной сети используйте HTTPS или MTProto для Telegram.</p>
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
  ready: boolean
  close: () => void
  saved: () => void
}

function ProxyEditor({ initial, editing, servers, routes, items, close, saved, ready }: EditorProps) {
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
    onSuccess: saved,
  })
  const missingExit = !!route?.exitId && !servers.find(s => s.id === route.exitId)?.exitReady
  const canSave = ready && node?.supportsProxies && !incompatible && (original || defaults.isSuccess)
    && (!route || (node.sharedProxies && node.supportsRoutes && !missingExit))
  return <Dialog open title={original ? 'Изменить доступ' : 'Новый прокси'} onClose={() => !save.isPending && close()}>
    <form className="grid grid-cols-1 gap-4 text-sm text-sub" onSubmit={e => {
      e.preventDefault()
      if (canSave && !save.isPending) save.mutate(new FormData(e.currentTarget))
    }}>
      <Input label="Название" id="name" required name="name" defaultValue={original?.name} maxLength={80} placeholder="Например, Telegram для семьи" pattern=".*\S.*"/>
      {original ? <div className="flex flex-wrap justify-between gap-2 text-[13px]">
        <span className="text-text">{protocols[kind]}</span>
        <Link className="text-accent hover:underline" to={portSettings(original.serverId, original.port)}>{original.host} · TCP {original.port}</Link>
      </div> : <Select label="Тип прокси" id="protocol" value={kind} onChange={e => {
        setKind(e.target.value as Protocol)
        setPath('')
        save.reset()
      }}>{Object.entries(protocols).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</Select>}
      {!original && <Warning kind={kind}/>}
      {!original && kind === 'https' && <p className="text-[13px]">Для HTTPS нужен <Link to="/#main-domain" className="text-accent hover:underline">доверенный сертификат Main</Link> и поддержка HTTPS-прокси в приложении.</p>}
      <div>
        <Select id="path" label="Маршрут трафика" required value={path} onChange={e => { setPath(e.target.value); save.reset() }}>
          <option disabled value="">Выберите маршрут</option>
          {!!path && !node && <option value={path} disabled>Маршрут недоступен</option>}
          {paths.map(r => {
            const entry = eligible.find(s => s.id === r.entryId)!
            const exit = servers.find(s => s.id === r.exitId)
            const unsupported = !entry.sharedProxies || !entry.supportsProxies || !entry.supportsRoutes
            const missing = r.exitId !== 0 && !exit?.exitReady
            return <option key={r.id} value={'route-' + r.id} disabled={unsupported || missing}>
              {r.name}{!r.autoName && ' · ' + serverTitle(entry) + ' → ' + (exit ? serverTitle(exit) : 'Интернет')}
              {unsupported ? ' · обновите сервер' : missing ? ' · выход не готов' : ''}
            </option>
          })}
          {eligible.filter(s => original?.routeId === 0 || !s.sharedProxies || !paths.some(r => r.entryId === s.id && !r.exitId)).map(s =>
            <option key={s.id} value={'direct-' + s.id} disabled={!s.supportsProxies}>{serverTitle(s)} · напрямую{!s.supportsProxies && ' · обновите агент'}</option>)}
        </Select>
        {original ? <p className="mt-2 text-[13px]">Можно сменить выход на том же сервере. Адрес, ключ и расход сохранятся.</p> :
          <Link to="/cascade" className="inline-block mt-2 text-[13px] text-accent hover:underline">Настроить маршруты</Link>}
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
        <p className="text-xs">Оставьте 0 для доступа без ограничений. Лимит общий для всех устройств с этим ключом.</p>
        {node && defaults.data && <div className="rounded-xl border border-line bg-elevated px-4 py-3 text-[13px]">
          <div className="flex flex-wrap justify-between gap-2">
            <span className="text-text">{shared ? 'Общий TCP ' + port : port ? 'TCP ' + port : 'Автовыбор порта'}</span>
            <Link to={portSettings(node.id, port)} className="text-accent hover:underline">Порты сервера</Link>
          </div>
          {shared && <p className="mt-1">На этом порту появится отдельный ключ со своим лимитом.</p>}
          <p className="mt-1">{auto ? 'Панель разрешит подключения со всех IP в активном UFW или firewalld.' : 'Фаервол настроен вручную. Проверьте доступность порта.'}</p>
        </div>}
      </>}
      {incompatible && <p role="alert" className="text-warning">Обновите агент входного сервера для редактирования доступа.</p>}
      {!ready && <p role="alert" className="text-warning">Не удалось обновить данные серверов. Проверьте связь с панелью.</p>}
      {!original && defaults.error && <p role="alert" className="text-danger">{defaults.error.message}</p>}
      {save.error && <p role="alert" className="text-danger">{save.error.message}</p>}
      <div className="flex flex-wrap justify-end gap-2">
        <Button type="button" variant="outline" disabled={save.isPending} onClick={close}>Отмена</Button>
        <Button type="submit" disabled={!canSave} loading={save.isPending}>{original ? 'Сохранить изменения' : 'Создать прокси'}</Button>
      </div>
    </form>
  </Dialog>
}

function Access({ current, close }: { current: ProxyInfo, close: () => void }) {
  const id = current.id
  const { data: p, error } = useQuery({ queryKey: ['proxy-access', id], queryFn: () => getAccess(id), gcTime: 0, retry: false })
  const [copied, setCopied] = useState<string>()
  const copy = (field: string, value: string) => copyToClipboard(value).then(() => setCopied(field), () => setCopied(''))
  const telegram = p?.kind === 'mtproto'
  const link = p && telegram ? 'https://t.me/proxy?' + new URLSearchParams({ server: p.host, port: String(p.port), secret: p.secret }) : ''
  return <Dialog open title="Подключение" description={current.name} onClose={close}>
    <div className="flex flex-wrap gap-2 items-center justify-between mb-4">
      <Badge>{protocols[current.kind]}</Badge>
      <RefreshStatus sources={['proxies', 'proxy-access']} probe />
    </div>
    {error ? <p role="alert" className="text-danger">{error.message}</p> : !p ? <p>Загрузка…</p> : <div className="grid grid-cols-1 gap-3 text-sm">
      {telegram ? <>
        <QRCodeSVG title="Ссылка на прокси Telegram" className="mx-auto bg-white rounded-xl w-full max-w-[260px] h-auto" size={260} value={link} marginSize={4}/>
        <p>Отсканируйте код камерой телефона и подтвердите подключение в Telegram.</p>
        <p className="text-xs text-sub">У нескольких прокси может совпадать адрес и порт. Если вы пересоздали доступ, импортируйте новую ссылку с ключом.</p>
        <TelegramStatus proxy={current}/>
        <Button onClick={() => copy('Ссылка Telegram', link)}><Copy size={16}/>Скопировать ссылку Telegram</Button>
      </> : <>
        <Warning kind={p.kind}/>
        <p>Выберите {protocols[p.kind]} в настройках приложения и скопируйте значения.</p>
        <div className="rounded-xl border border-line divide-y divide-line overflow-hidden">
          {Object.entries({ Сервер: p.host, Порт: String(p.port), Логин: p.login, Пароль: p.secret }).map(([name, value]) =>
            <button key={name} aria-label={'Скопировать ' + name.toLowerCase()}
              className="flex items-center justify-between gap-3 w-full text-left px-4 py-2.5 hover:bg-hover" onClick={() => copy(name, value)}>
              <span className="min-w-0"><span className="block text-xs text-sub">{name}</span><code className="break-all">{value}</code></span>
              <Copy size={15} className="shrink-0 text-accent"/>
            </button>)}
        </div>
      </>}
      {copied === '' && <p role="alert" className="text-danger">Не удалось скопировать. Проверьте доступ к буферу обмена.</p>}
      {copied && <p role="status" className="text-success">Скопировано · {copied}</p>}
      <p className="text-xs text-sub">Передавайте доступ только доверенным людям.</p>
    </div>}
  </Dialog>
}
