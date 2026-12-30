import { useState } from 'react'
import { PanelLink as Link } from '@/components/layout/PanelLink'
import { useQuery } from '@tanstack/react-query'
import {
  Activity, ArrowRight, ArrowUpCircle, Cable, CheckCircle2, ChevronRight, CircleAlert, Clock3, Earth, UserRoundX,
  Globe2, KeyRound, Link2, Plus, Server, ShieldCheck, TriangleAlert, Users, Waypoints,
} from 'lucide-react'
import { getVPNRoutes } from '@/api/routes'
import { getServers, getStats, getDomains } from '@/api/servers'
import { getProxies } from '@/api/proxies'
import { checkUpdate, getPanelVersion } from '@/api/update'
import { Topology } from '@/components/Topology'
import { ServerList } from '@/components/ServerList'
import { PageHeader } from '@/components/shared/PageHeader'
import { RefreshStatus } from '@/components/RefreshStatus'
import { Button } from '@/components/ui/button'
import { Dialog } from '@/components/ui/dialog'
import { formatBytes } from '@/lib/utils'
import { isMain, isEntry, serverLink, serverTitle, proxyIssue, routeStatus, routeLabels, routeTone } from '@/lib/network'

const addActions = [
  { icon: Users, label: 'Пользователь', to: '/users?new=1' },
  { icon: Link2, label: 'Подписка', to: '/subscriptions?new=1' },
  { icon: Cable, label: 'Прокси', to: '/proxies?new=1' },
  { icon: Waypoints, label: 'Маршрут', to: '/cascade?new=1' },
  { icon: Server, label: 'Сервер', to: '/servers?new=1' },
]

type Notice = { label: string, detail: string, to: string, tone: 'danger' | 'warning' | 'info' }
function Notices({ items, close }: { items: Notice[], close?: () => void }) {
  return <div className="divide-y divide-line">
    {items.map(({ label, detail, to, tone }, i) => {
      const Icon = tone === 'danger' ? CircleAlert : tone === 'warning' ? TriangleAlert : to.startsWith('/users') ? UserRoundX : to.startsWith('/settings') ? ArrowUpCircle : Earth
      return <Link key={to + i} to={to} onClick={close} className="incident flex items-center py-4 px-5 gap-3 hover:bg-elevated">
        <span className={'grid size-9 shrink-0 place-items-center rounded-[10px] ' + (tone === 'danger' ? 'bg-danger/10 text-danger' : tone === 'warning' ? 'bg-warning/10 text-warning' : 'bg-accent/10 text-accent')}>
          <Icon size={18}/>
        </span>
        <div className="min-w-0 grow">
          <h3 className="font-medium text-sm">{label}</h3>
          <p className="mt-1 text-[13px] text-sub truncate" title={detail}>{detail}</p>
        </div>
        <ChevronRight className="text-dim shrink-0" size={16}/>
      </Link>
    })}
  </div>
}

export function Dashboard() {
  const [dialog, setDialog] = useState<'add' | 'alerts'>()
  const stats = useQuery({ queryKey: ['stats'], queryFn: getStats, refetchInterval: 10000 })
  const nodes = useQuery({ queryKey: ['servers'], queryFn: getServers, refetchInterval: 10000 })
  const routes = useQuery({ queryKey: ['vpn-routes'], queryFn: getVPNRoutes, refetchInterval: 30000 })
  const proxies = useQuery({ queryKey: ['proxies'], queryFn: getProxies, refetchInterval: 10000 })
  const domains = useQuery({ queryKey: ['domains'], queryFn: getDomains, refetchInterval: 60000 })
  const version = useQuery({ queryKey: ['panel-version'], queryFn: getPanelVersion })
  const update = useQuery({ queryKey: ['update-check'], queryFn: checkUpdate, retry: false, staleTime: 3600000, refetchInterval: 3600000 })
  const servers = nodes.data ?? []
  const main = servers.find(isMain)
  const data = stats.data
  const domain = domains.data
  const cert = domain?.main
  const online = servers.filter(s => s.connectionStatus === 'online').length
  const current = nodes.isSuccess && nodes.fetchStatus !== 'paused'
  const validRoutes = current && routes.isSuccess && routes.fetchStatus !== 'paused'
  const paths = (routes.data ?? []).map(r => routeStatus(r, servers, validRoutes))
  const notices: Notice[] = []
  const sources = [stats, nodes, routes, proxies, domains, version]
  const failed = sources.flatMap((q, i) => q.isError || q.fetchStatus === 'paused'
    ? [['сводка', 'серверы', 'маршруты', 'прокси', 'домены', 'версия панели'][i]] : [])
  const loading = sources.some(q => q.isPending && q.fetchStatus !== 'paused')
  if (current) for (const s of servers) {
    const issue = s.connectionStatus === 'offline' ? 'Нет связи с агентом'
      : s.connectionStatus === 'delayed' ? 'Задержка отчёта агента'
      : s.role !== 'main' && !s.hy2Running ? 'VPN не запущен' : ''
    if (issue) notices.push({ label: issue, detail: serverTitle(s), to: serverLink(s.id, s.connectionStatus === 'online' ? 'service' : 'logs'), tone: s.connectionStatus === 'delayed' ? 'warning' : 'danger' })
  }
  if (validRoutes) for (const path of paths) {
    if (path.state === 'working' || path.stopped) continue
    notices.push({ label: routeLabels[path.state], detail: path.route.name, to: '/cascade?route=' + path.route.id,
      tone: routeTone(path.state) === 'danger' ? 'danger' : 'warning' })
  }
  if (domains.isSuccess && cert) {
    const expires = cert.certExpiry ? Date.parse(cert.certExpiry) - Date.now() : Infinity
    const issue = cert.error || cert.state === 'error' ? 'Ошибка сертификата' : expires <= 0 ? 'Сертификат истёк'
      : expires <= 7 * 86400000 ? 'Сертификат скоро истечёт' : ''
    if (issue) notices.push({ label: issue, detail: cert.domain || 'Main', to: '/settings#main-domain', tone: expires > 0 && !cert.error ? 'warning' : 'danger' })
  }
  if (proxies.isSuccess && proxies.fetchStatus !== 'paused') for (const p of proxies.data) {
    const issue = proxyIssue(p)
    if (issue) notices.push({ label: issue, detail: 'Прокси «' + p.name + '»', to: '/proxies?check=' + p.id, tone: 'warning' })
  }
  if (update.isSuccess && update.data.updateAvailable) notices.push({ label: 'Доступно обновление', detail: update.data.latestVersion, to: '/settings#updates', tone: 'info' })
  const restricted = paths.filter(p => p.checks?.restricted || p.partial)
  if (restricted.length) notices.push({ label: 'Ограничения сервисов', detail: 'Затронуто маршрутов — ' + restricted.length, to: '/cascade?issues=1', tone: 'info' })
  if (stats.isSuccess && stats.data.totalUsers > stats.data.activeUsers) notices.push({ label: 'Без доступа к VPN', detail: 'Пользователей — ' + (stats.data.totalUsers - stats.data.activeUsers), to: '/users?status=blocked', tone: 'info' })
  const metrics = [
    { label: 'Серверы', value: current ? online : '—', total: current ? servers.length : undefined, detail: 'в сети', icon: Server, color: 'bg-accent/10 text-accent', to: '/servers' },
    { label: 'Пользователи', value: data?.activeUsers, total: data?.totalUsers, detail: 'с доступом', icon: Users, color: 'bg-violet/10 text-violet', to: '/users' },
    { label: 'Прокси', value: proxies.isSuccess && proxies.fetchStatus !== 'paused' ? proxies.data.filter(p => p.state === 'running').length : '—', total: proxies.data?.length, detail: 'запущено', icon: Cable, color: 'bg-success/10 text-success', to: '/proxies' },
    { label: 'Трафик VPN', value: data && formatBytes(data.totalTrafficGb), detail: 'всего', icon: Activity, color: 'bg-warning/10 text-warning', to: '/users' },
  ]
  const settings = [
    { label: 'Роль Main', detail: main ? main.role === 'main_node1' ? 'Панель и вход VPN' : 'Только панель' : '—', icon: Server, to: main ? serverLink(main.id) : '/servers' },
    { label: 'Домен и DNS', detail: domain ? domain.domain || 'Настроить' : '—', icon: Globe2, to: '/settings#main-domain' },
    { label: 'Сертификат TLS', detail: cert?.error || cert?.state === 'error' ? 'Ошибка' : cert?.certExpiry && Date.parse(cert.certExpiry) <= Date.now() ? 'Истёк' : cert?.state === 'active' ? 'Автопродление' : cert?.state === 'issuing' ? 'Выпуск…' : cert?.certSource === 'external' ? 'Внешний' : domain ? 'Настроить' : '—', icon: ShieldCheck, to: '/settings#main-domain' },
    { label: 'Обновления', detail: update.isError ? 'Проверить' : update.data?.updateAvailable ? 'Доступна ' + update.data.latestVersion : version.data?.currentVersion || '—', icon: ArrowUpCircle, to: '/settings#updates' },
  ]
  return <div className="page overview">
    <PageHeader title="Обзор сети"
      description={<span className="flex items-center gap-2"><Clock3 size={14}/>{stats.isError ? 'Нет свежей сводки' : stats.dataUpdatedAt ? 'Обновлено в ' + new Date(stats.dataUpdatedAt).toLocaleTimeString('ru') : 'Загружаем сводку…'}</span>}
      action={<>
        <RefreshStatus sources={['stats', 'servers', 'domains', 'panel-version', 'proxies', 'vpn-routes']} />
        <Button onClick={() => setDialog('add')}><Plus size={17}/>Добавить</Button>
      </>}/>
    {!!failed.length && <p role="alert" className="notice text-warning">Не удалось обновить данные ({failed.join(', ')}). Сохранённые значения могли устареть.</p>}
    {stats.isSuccess && data?.totalUsers === 0 && <div className="surface mb-5 p-5 flex flex-wrap items-center gap-4">
      <KeyRound size={20} className="text-accent"/><h2 className="font-semibold">Первое подключение</h2>
      <Link to="/settings#main-domain" className="text-link">Проверить DNS и TLS</Link>
      {!servers.some(isEntry) && <Link to="/servers?new=1" className="text-link">Подключить вход</Link>}
      <Link to="/users?new=1" className="text-link">Создать пользователя</Link>
      <Link to="/subscriptions?new=1" className="text-link">Выдать подписку</Link>
    </div>}
    <section aria-label="Сводка" className="metrics surface grid grid-cols-2 md:grid-cols-4 mb-5">
      {metrics.map(({ label, value, total, detail, icon: Icon, color, to }) => <Link key={label} to={to}
        className="group flex items-start gap-3 p-4 xl:p-5 relative border-line even:border-l md:not-first:border-l max-md:nth-[n+3]:border-t">
        <span className={'hidden sm:grid size-10 rounded-xl place-items-center shrink-0 ' + color}><Icon size={21} strokeWidth={1.85}/></span>
        <div className="min-w-0">
          <h2 className="text-sub text-[13px] font-medium group-hover:text-accent">{label}</h2>
          <div className="mt-1 flex gap-x-2 gap-y-0.5 flex-wrap items-baseline">
            <strong className="text-[23px] sm:text-[27px] leading-tight tracking-tight font-semibold">{value ?? '—'}
              {total !== undefined && <span className="text-dim text-lg font-normal"> / {total}</span>}
            </strong>
            <span className="text-xs text-sub">{detail}</span>
          </div>
        </div>
      </Link>)}
    </section>

    <div className="overview-grid grid gap-5 min-[1140px]:grid-cols-[minmax(0,2fr)_minmax(315px,1fr)] items-start">
      <section className="surface self-stretch max-[1140px]:order-2">
        <header className="section-heading">
          <h2>Схема маршрутов</h2>
          <Link className="text-link" to="/cascade">Все маршруты <ArrowRight size={15}/></Link>
        </header>
        {paths.length ? <Topology paths={paths} current={current}/> : <div className="route-grid min-h-56 p-6 text-center grid place-content-center gap-3">
          <Waypoints className="mx-auto text-accent" size={28}/>
          {!validRoutes ? <p>{loading ? 'Загрузка маршрутов…' : 'Схема недоступна'}</p> : <>
            <h3 className="font-semibold">Общих маршрутов пока нет</h3>
            <Link to="/cascade" className="text-link justify-center">Настроить пути для подписок</Link>
            <Link to="/cascade?tab=links" className="text-link justify-center">Одиночные ссылки</Link>
          </>}
        </div>}
      </section>
      <section className="surface self-stretch flex flex-col max-[1140px]:order-1">
        <header className="section-heading border-b border-line">
          <h2>Требует внимания</h2>
          {!!notices.length && <span className="px-2 py-0.5 rounded-md bg-hover text-sub font-medium text-xs">{notices.length}</span>}
        </header>
        {notices.length ? <Notices items={notices.slice(0, 3)}/> : <div className="p-6 text-sm text-sub flex items-center gap-2">
          {failed.length || loading ? 'Ожидаем свежие данные' : <><CheckCircle2 size={19} className="text-success"/>По текущим проверкам проблем нет</>}
        </div>}
        <div className="mt-auto flex flex-wrap gap-3 justify-between px-5 py-3.5 border-t border-line">
          <Link className="text-link" to="/logs">Открыть логи <ArrowRight size={14}/></Link>
          {notices.length > 3 && <button className="text-link" onClick={() => setDialog('alerts')}>Показать все</button>}
        </div>
      </section>
      <section className="surface self-stretch max-[1140px]:order-3">
        <header className="section-heading border-b border-line"><h2>Серверы</h2><Link to="/servers" className="text-link">Все серверы <ArrowRight size={15}/></Link></header>
        {servers.length ? <ServerList servers={servers.slice(0, 5)} current={current}/> : <div className="p-5 text-sm text-sub">
          {current ? <Link className="text-link" to="/servers?new=1">Подключить первый сервер</Link> : nodes.isPending ? 'Загрузка…' : 'Нет связи с панелью'}
        </div>}
      </section>
      <section className="surface max-[1140px]:order-4">
        <header className="section-heading border-b border-line">
          <h2>Панель</h2>
          <Link to="/settings" className="text-link">Настройки <ArrowRight size={15}/></Link>
        </header>
        <div className="panel-links divide-y divide-line px-5">
          {settings.map(({ label, detail, icon: Icon, to }) => <Link key={label} to={to} className="flex gap-2 py-3 items-center text-[13px] hover:text-accent">
            <Icon size={16} className="text-sub shrink-0"/><span className="shrink-0">{label}</span>
            <span className="ml-auto truncate text-sub" title={detail}>{detail}</span>
          </Link>)}
          <div className="py-3 text-xs text-sub flex gap-2 items-center"><Clock3 size={14}/>Время работы панели<span className="ml-auto">{data?.uptime ?? '—'}</span></div>
        </div>
      </section>
    </div>
    {dialog && <Dialog open title={dialog === 'add' ? 'Что добавить' : 'Требует внимания'} onClose={() => setDialog(undefined)}>
      {dialog === 'alerts' ? <Notices items={notices} close={() => setDialog(undefined)}/> : addActions.map(({ label, icon: Icon, to }) =>
        <Link key={to} to={to} onClick={() => setDialog(undefined)} className="nav-item py-3"><Icon className="text-accent" size={18}/>{label}<ChevronRight size={15} className="ml-auto"/></Link>)}
    </Dialog>}
  </div>
}
