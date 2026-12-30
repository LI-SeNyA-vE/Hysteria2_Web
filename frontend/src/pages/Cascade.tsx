import { PageHeader } from '@/components/shared/PageHeader'
import { ProfilePairs } from '@/components/ProfilePairs'
import { isEntry, serverTitle as title, serverLink, routeStatus, routeLabels, routeTone, type RouteStatus } from '@/lib/network'
import { RefreshStatus } from '@/components/RefreshStatus'
import { ServiceChecks, ServiceSummary } from '@/components/ServiceChecks'
import { routeReadings } from '@/lib/proxyServices'
import { RouteEditor } from '@/components/RouteEditor'
import { getVPNRoutes, resetRouteNames, type VPNRoute } from '@/api/routes'
import { getUsers } from '@/api/users'
import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowRight, ChevronDown, Globe2, Pencil, Plus, Server as ServerIcon, Waypoints } from 'lucide-react'
import { usePanelNavigate, type PanelDialogProps } from '@/lib/dialogNavigation'
import { PanelLink as Link } from '@/components/layout/PanelLink'
import { useSearchParams } from 'react-router-dom'
import { getServers, saveRoute } from '@/api/servers'
import { Dialog } from '@/components/ui/dialog'
import { Button } from '@/components/ui/button'
import { Badge } from '@/components/ui/badge'
import type { Server } from '@/types'
import { formatRate, mainRTT, sampleVolume } from '@/lib/topology'


function Health({ server, current }: { server: Server, current: boolean }) {
  const { hy2Running, lastSeenAt, role } = server
  const status = current ? server.connectionStatus : undefined
  const hint = !current ? 'Не удалось получить свежий статус'
    : role === 'main_node1' ? 'Состояние службы VPN на Main'
    : lastSeenAt ? 'Последний отчёт агента · ' + new Date(lastSeenAt).toLocaleString('ru') : 'Отчётов от агента ещё нет'
  const state = status === 'offline' ? 'Нет связи с агентом' : status === 'delayed' ? 'Задержка отчёта'
    : status !== 'online' ? 'Нет данных' : hy2Running ? 'Служба VPN запущена' : 'Служба VPN остановлена'
  return <span title={hint} className="inline-flex items-center gap-1.5 text-xs text-sub">
    <span className={`size-1.5 shrink-0 rounded-full ${status === 'offline' ? 'bg-danger' : status === 'online' && hy2Running ? 'bg-success' : 'bg-warning'}`} />
    {state}
  </span>
}

function Line() {
  return <div aria-hidden className="flex items-center justify-center @max-[590px]:h-8 @max-[590px]:rotate-90 @max-[590px]:w-8">
    <div className="grow border-t border-dashed border-current opacity-60" />
    <ArrowRight className="size-4 -ml-1" />
  </div>
}

function RouteChecks({ name, entry, exit, routeId, current }: {
  name: string, entry: Server, exit?: Server, routeId: number, current: boolean,
}) {
  const report = current ? routeReadings(entry, exit, { entryId: entry.id, routeId, exitId: exit?.id ?? 0 }) : undefined
  const checks = report?.checks
  const kind = exit ? 'Каскад' : 'Прямой выход'
  const stopped = current && [entry, exit].find(s => s?.connectionStatus === 'online' && !s.hy2Running)
  const states = {
    working: ['success', kind + ' работает', 'По этому пути ответил хотя бы один тестовый сервис.'],
    unanswered: ['warning', kind + ' · нет ответа', 'При проверке ни один сервис не ответил. Причина неизвестна.'],
    unknown: ['muted', kind + ' · нет данных', checks
      ? 'Проверены не все сервисы. Пока нет подтверждения, что путь работает.'
      : 'Нет свежей проверки этого пути. Обновите статусы.'],
    connecting: ['warning', 'Каскад подключается', 'Входной сервер устанавливает туннель до выходного.'],
    failed: ['danger', 'Каскад прерван', 'Не удалось установить туннель. Входной сервер повторит попытку автоматически.'],
    stopped: ['danger', kind + ' недоступен', stopped && 'Служба VPN остановлена на ' + title(stopped) + '.'],
  } as const
  const [variant, label, explanation] = states[stopped ? 'stopped' : report?.state ?? 'unknown']
  const segment = title(entry) + ' → ' + (exit ? title(exit) : 'Интернет')
  const hint = segment + (exit && checks ? ' → Интернет' : '') + ' · ' + explanation
  return <details className="group mt-3">
    <summary title={hint} className="flex items-center flex-wrap gap-x-2 gap-y-1 py-1.5 w-fit list-none cursor-pointer text-xs text-sub hover:text-text [&::-webkit-details-marker]:hidden">
      <span className="sr-only">Проверка маршрута {name}. </span>
      <Badge variant={variant} className={variant === 'muted' ? 'text-sub!' : undefined}>{label}</Badge>
      <span className="inline-flex items-center gap-1">
        {checks ? <ServiceSummary checks={checks} route/> : 'Подробнее'}
        <ChevronDown size={14} className="group-open:rotate-180" aria-hidden="true"/>
      </span>
    </summary>
    <div className="mt-1 pt-3 border-t border-line space-y-3">
      <p className="text-xs text-sub [overflow-wrap:anywhere]">{hint}</p>
      {exit && report?.state === 'failed' && <p className="text-xs text-sub [overflow-wrap:anywhere]">
        Проверьте, разрешён ли входящий трафик от {title(entry)} на порт UDP {exit.hy2Port} сервера {title(exit)}.{' '}
        <Link className="text-accent hover:underline" to={`/servers?server=${entry.id}&tab=logs`}>Логи входного сервера</Link>
      </p>}
      {report?.state !== 'failed' && <Link className="text-link" to={serverLink(entry.id, 'logs')}>Логи входного сервера</Link>}
      {checks && <ServiceChecks checks={checks}/>}
    </div>
  </details>
}

function RouteRow({ entry, exits, assigned, current }: { entry: Server, exits: Server[], assigned?: number, current: boolean }) {
  const qc = useQueryClient()
  const [draft, setDraft] = useState<string>()
  const target = draft ?? entry.cascadeTarget
  const dirty = target !== entry.cascadeTarget
  const automatic = target === ''
  const exit = automatic ? exits[0] : exits.find(s => s.name === target && target !== '@direct')
  const direct = target === '@direct' || (automatic && !exit?.exitReady)
  const blocked = !direct && !exit?.exitReady
  const save = useMutation({
    mutationFn: (next: string) => saveRoute(entry.id, next),
    onSuccess: async () => {
      await qc.invalidateQueries({ queryKey: ['servers'] })
      setDraft(undefined)
    },
  })
  const label = direct ? 'Напрямую' : exit ? title(exit) : target
  const address = direct ? entry.publicIp : exit?.publicIp
  const tone = blocked ? 'text-warning' : direct ? 'text-success' : 'text-accent'
  return (
    <section aria-label={`Маршрут ${title(entry)}`} className="p-4 sm:p-6">
      <div className="flex items-center justify-between gap-3 mb-5 text-xs">
        <span className="text-sub">{entry.role === 'main_node1' ? 'Main + Узел 1' : 'Узел 1'}
          {assigned !== undefined && <span className="ml-3">Пользователей · {assigned}</span>}
        </span>
        <span className={tone}>{dirty ? 'Предпросмотр' : automatic ? 'Автовыбор' : direct ? 'Прямой выход' : 'Через Узел 2'}</span>
      </div>
      <div className={`grid items-center @min-[590px]:grid-cols-[minmax(0,1.1fr)_8%_minmax(0,1.35fr)_8%_minmax(0,1fr)] ${tone}`}>
        <div className="min-w-0 flex items-center gap-3">
          <ServerIcon className="size-5 shrink-0 text-sub" />
          <div className="min-w-0">
            <h2 className="text-text font-semibold break-all">{title(entry)}</h2>
            <p className="text-sub text-xs break-all my-1">{entry.publicIp || 'Нет адреса'}</p>
            <Health server={entry} current={current} />
          </div>
        </div>
        <Line />
        <div className="relative flex items-center gap-3 rounded-xl border border-current/30 bg-current/5 p-3 focus-within:ring-2 focus-within:ring-accent hover:border-current">
          {direct ? <ArrowRight className="size-5 shrink-0" /> : <Waypoints className="size-5 shrink-0" />}
          <div className="min-w-0 grow">
            <div className="text-xs">{automatic ? 'Автовыбор' : direct ? 'Прямой выход' : 'Узел 2'}</div>
            <div className="font-semibold text-text break-all my-0.5">{label}</div>
            {!direct && exit && <Health server={exit} current={current} />}
          </div>
          <ChevronDown className="size-4 shrink-0" />
          <select aria-label={`Выход для ${title(entry)}`} value={target} disabled={save.isPending}
            className="absolute inset-0 w-full h-full opacity-0 cursor-pointer"
            onChange={e => { setDraft(e.target.value); save.reset() }}>
            <option value="@direct">Напрямую в интернет</option>
            <option value="">Авто · первый Узел 2</option>
            {blocked && !exit && <option disabled value={target}>{target} · отсутствует</option>}
            {exits.map(s => <option key={s.id} value={s.name} disabled={!s.exitReady}>
              {title(s)} · {s.publicIp} {!s.exitReady ? '· не готов' : s.connectionStatus === 'delayed' ? '· задержка связи' : s.connectionStatus === 'offline' ? '· нет связи' : ''}
            </option>)}
          </select>
        </div>
        <Line />
        <div className="flex items-center gap-3 @min-[590px]:pl-2">
          <Globe2 className="size-6 shrink-0" />
          <div className="min-w-0">
            <div className="font-medium text-text">Интернет</div>
            <div className="text-xs text-sub break-all mt-1">{blocked ? 'Выход недоступен' : address || 'Нет адреса'}</div>
          </div>
        </div>
      </div>
      {automatic && <p className="mt-4 text-xs text-sub">Автоматически выбирается первый добавленный Узел 2. Пока у него нет адреса или сертификата, трафик идёт напрямую.</p>}
      {blocked && <p className="mt-4 text-sm text-warning">Узел 2 недоступен. Выберите другой выход.</p>}
      {current && !direct && exit?.exitReady && (exit.connectionStatus === 'offline' || !exit.hy2Running) &&
        <p className="mt-4 text-sm text-warning">Проверьте выходной сервер. При обрыве связи прямого выхода не будет.</p>}
      {!dirty && !blocked && !save.isPending && !save.isError && <RouteChecks name={title(entry)}
        entry={entry} exit={direct ? undefined : exit} routeId={0} current={current}/>}
      {dirty && <div className="mt-5 flex flex-wrap items-center gap-2">
        <p className="mr-auto text-xs text-sub">Изменение затронет все одиночные ссылки на {title(entry)}. Возможен краткий разрыв соединения.</p>
        <Button size="sm" variant="ghost" disabled={save.isPending} onClick={() => { setDraft(undefined); save.reset() }}>Отмена</Button>
        <Button size="sm" loading={save.isPending} disabled={blocked || save.isPending} onClick={() => save.mutate(target)}>Сохранить маршрут</Button>
      </div>}
      <div aria-live="polite">
        {save.error && <p className="text-sm text-danger mt-3">{save.error.message}</p>}
        {save.isSuccess && !dirty && <p className="text-xs text-success mt-3">Сохранено. Узел получит маршрут при следующей синхронизации.</p>}
      </div>
    </section>
  )
}

function RouteDetails({ path, current, onClose }: { path: RouteStatus, current: boolean, onClose: () => void }) {
  const { entry, exit, state, checks, route, stopped } = path
  const notes = {
    working: 'По этому пути ответил хотя бы один тестовый сервис.',
    failed: 'Вход не смог установить туннель. Проверьте доступ от входного сервера к ' + (exit ? 'UDP ' + exit.hy2Port + ' на ' + title(exit) : 'выходу') + '.',
    connecting: 'Входной сервер устанавливает туннель до выхода.',
    stopped: 'Запустите службу VPN на сервере ' + (stopped && title(stopped)) + '.',
    unavailable: 'Проверьте поддержку маршрутов на входе, адрес и сертификат выхода.',
    unknown: 'Недостаточно свежих данных. Проверьте связь с узлами и обновите статусы.',
    unanswered: 'Ни один сервис не ответил. Проверьте журнал входного сервера.',
  }
  return <Dialog open title={route.name} description={route.exitId ? 'Каскад' : 'Прямой выход'} className="max-w-3xl" onClose={onClose}>
    <div className="space-y-5">
      <div className="flex flex-wrap gap-3 items-center justify-between">
        <Badge dot variant={routeTone(state)}>{routeLabels[state]}</Badge>
        <RefreshStatus sources={['servers','vpn-routes']} probe="routes"/>
      </div>
      <div className={exit ? 'grid gap-3 sm:grid-cols-2' : ''}>
        {[entry, exit].map((s, i) => {
          if (!s) return null
          const ms = mainRTT(s, current)
          return <div key={s.id} className="bg-elevated rounded-xl p-3 min-w-0">
            <div className="text-xs text-sub">{i ? 'Выход' : 'Вход'} · {s.publicIp}</div>
            <Link to={serverLink(s.id)} className="block my-1 font-semibold text-sm text-accent hover:underline">{title(s)}</Link>
            <Health server={s} current={current}/>
            {ms && <p className="text-xs text-sub mt-1">Задержка до Main · {ms} мс</p>}
            <Link className="block mt-2 text-[13px] text-accent hover:underline" to={serverLink(s.id, 'logs')}>Логи {i ? 'выходного' : 'входного'} сервера</Link>
          </div>
        })}
      </div>
      <div className="text-[13px] text-sub flex flex-wrap gap-x-3 gap-y-1 justify-between">
        <span>Средняя скорость по подпискам · <strong className="text-text">{path.traffic ? formatRate(path.traffic) : 'Нет замера'}</strong></span>
        {path.traffic && <span>{sampleVolume(path.traffic)}</span>}
        {path.traffic && <time dateTime={path.traffic.checkedAt}>Замер в {new Date(path.traffic.checkedAt).toLocaleTimeString('ru')}</time>}
        {path.traffic?.bytes === 0 && <p className="w-full">{path.traffic.lastActiveAt
          ? <>Последний замер с трафиком · <time dateTime={path.traffic.lastActiveAt}>{new Date(path.traffic.lastActiveAt).toLocaleString('ru')}</time></>
          : 'За этот интервал по подпискам не передавали данные.'}</p>}
      </div>
      <p className={'text-sm ' + (routeTone(state) === 'danger' ? 'text-danger' : 'text-sub')}>{notes[state]}</p>
      {checks && <ServiceChecks checks={checks}/>}
    </div>
  </Dialog>
}

export function Cascade() {
  const [params, setParams] = useSearchParams()
  const single = params.get('tab') === 'links'
  const filter = Number(params.get('user'))
  const issues = params.get('issues') === '1'
  const open = usePanelNavigate()
  const [edit, setEdit] = useState<VPNRoute>()
  const { query, list, users, servers, entries, exits, routes, current, fresh, ready } = useRouteData()
  const qc = useQueryClient()
  const [confirmReset, setConfirmReset] = useState(false)
  const customCount = routes.filter(route => !route.autoName).length
  const reset = useMutation({
    mutationFn: resetRouteNames,
    onSuccess: async () => {
      await qc.invalidateQueries({ queryKey: ['vpn-routes'] })
      setConfirmReset(false)
    },
  })
  const paths = routes.map(r => routeStatus(r, servers, fresh))
  const visible = paths.filter(p => (!filter || !p.route.excluded?.includes(filter)) &&
    (!issues || p.partial || p.checks?.restricted || p.state !== 'working'))
  function change(key: string, value?: string) {
    const next = new URLSearchParams(params)
    if (value) next.set(key, value)
    else next.delete(key)
    setParams(next, { replace: !value })
  }
  return <div className="page @container">
    <PageHeader title="Маршруты" description={single ? 'Один выход для всех одиночных ссылок каждого входного сервера.' : 'Каждый маршрут становится отдельным профилем в подписке.'}
      action={<>
        <RefreshStatus sources={['servers', 'vpn-routes', 'users', 'profile-pairs']} probe="routes" />
        {!single && <Button onClick={() => open('/cascade?new=1')} disabled={!ready || !entries.length}><Plus size={16}/>Добавить маршрут</Button>}
      </>}/>
    <nav aria-label="Тип подключения" className="flex gap-1 p-1 rounded-xl w-fit bg-hover mb-5">
      {['Подписки', 'Одиночные ссылки'].map((name, i) => (
        <button key={name} aria-pressed={single === (i === 1)}
          onClick={() => setParams(i ? { tab: 'links' } : {})}
          className="px-3 py-2 text-[13px] rounded-lg font-medium text-sub hover:text-text aria-pressed:bg-layer aria-pressed:shadow-xs aria-pressed:text-accent">
          {name}
        </button>
      ))}
    </nav>
    {(query.isError || users.isError || (!single && list.isError)) && <p role="alert" className="notice text-danger">Не удалось обновить данные. Проверьте связь с Main.</p>}
    {(query.isPending || (!single && (list.isPending || users.isPending))) && <p className="text-sub">Загружаем маршруты…</p>}
    {query.isSuccess && !entries.length && <div className="surface p-5 text-sm">
      Для маршрута нужен входной узел. <Link className="text-link" to="/servers?new=1">Подключить сервер</Link>
    </div>}
    {single && <div>
      {!!entries.length && <div className="surface divide-y divide-line">
        {entries.map(e => <RouteRow key={e.id} entry={e} exits={exits} current={current}
          assigned={users.data?.filter(u => u.serverId === e.id || (!u.serverId && e.role === 'main_node1')).length} />)}
      </div>}
      <p className="mt-4 text-[13px] text-sub">Назначить входной сервер при создании пользователя и скопировать ссылку можно в разделе <Link className="text-accent" to="/users">«Пользователи»</Link>.</p>
    </div>}
    {!single && <>
      {ready && !routes.length && <>
        <div className="surface p-5 mt-4"><h2 className="font-semibold">Нет общих маршрутов</h2>
          <p className="mt-2 text-sm text-sub">Добавьте прямой выход или каскад. Можно использовать один вход для разных выходов. Первый общий маршрут заменит в подписках индивидуальные профили.</p>
        </div>
        <ProfilePairs users={users.data ?? []} entries={entries} exits={exits}/>
      </>}
      {!!routes.length && <section className="surface divide-y divide-line">
        <div className="flex items-center flex-wrap gap-3 p-4">
          <label className="text-sm flex items-center flex-wrap gap-2 min-w-0">Доступ
            <select className="control max-w-[190px]" value={filter || 0} onChange={e => change('user', Number(e.target.value) ? e.target.value : undefined)}>
              <option value={0}>Все маршруты</option>
              {users.data?.map(u => <option value={u.id} key={u.id}>{u.name}</option>)}
            </select>
          </label>
          <button type="button" onClick={() => change('issues', issues ? undefined : '1')} aria-pressed={issues}
            className="control text-[13px] aria-pressed:bg-active aria-pressed:text-accent aria-pressed:border-accent/50">Требуют проверки</button>
          <span className="ml-auto text-[13px] text-sub">{visible.length} из {paths.length}</span>
        </div>
        {!visible.length && <div className="p-6 text-sm text-sub">
          <p>{issues ? 'Нет маршрутов с такими условиями.' : 'Пользователю не назначены маршруты. Откройте весь список и измените доступ.'}</p>
          <button className="text-link mt-2" onClick={() => setParams({})}>Сбросить фильтры</button>
        </div>}
        {visible.map(({ route: r, state, checks, entry, exit }) => <article key={r.id}
          className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-3 py-4 px-4 sm:px-5 @min-[760px]:grid-cols-[minmax(0,1.35fr)_minmax(0,.8fr)_minmax(0,1fr)_auto] hover:bg-elevated">
          <button className="flex items-center gap-3 text-left min-w-0" onClick={() => open('/cascade?route=' + r.id)}>
            <span className={'grid size-10 shrink-0 place-items-center rounded-xl ' + (r.exitId ? 'bg-accent/10 text-accent' : 'bg-success/10 text-success')}>
              {r.exitId ? <Waypoints size={19}/> : <Globe2 size={19}/>}
            </span>
            <span className="min-w-0">
              <strong className="block break-words font-semibold text-sm">{r.name}</strong>
              <span className="text-xs text-sub break-words">{!r.autoName ? (entry ? title(entry) : 'Нет входа') + ' → ' + (exit ? title(exit) : r.exitId ? 'Нет выхода' : 'Интернет') : r.exitId ? 'Каскад' : 'Прямой выход'}</span>
            </span>
          </button>
          <div className="text-[13px] @max-[760px]:row-start-2">
            {r.excluded?.length ? 'Исключений — ' + r.excluded.length : 'Для всех'}
            <div className="text-xs text-sub mt-1">{r.autoName ? 'Автоназвание' : 'Своё название'}</div>
          </div>
          <button aria-label={'Диагностика ' + r.name} onClick={() => open('/cascade?route=' + r.id)}
            className="rounded-lg text-left px-2 py-1 hover:bg-hover @max-[760px]:row-start-3 @max-[760px]:col-span-2 @max-[760px]:flex @max-[760px]:flex-wrap items-center gap-2 @max-[760px]:px-0">
            <Badge dot variant={routeTone(state)}>{routeLabels[state]}</Badge>
            <span className="flex gap-1 items-center text-xs text-sub @min-[760px]:mt-1">
              {checks?.region && checks.region.country + ' · '}{checks ? <ServiceSummary checks={checks} route/> : 'Диагностика'} <ChevronDown size={14} className="-rotate-90"/>
            </span>
          </button>
          <Button className="@max-[760px]:row-start-1 @max-[760px]:col-start-2" variant="outline" size="sm" disabled={!ready} aria-label={'Изменить ' + r.name} onClick={() => setEdit(r)}>
            <Pencil size={14}/><span className="hidden @min-[860px]:inline">Изменить</span>
          </Button>
        </article>)}
      </section>}
      {!!routes.length && <div className="flex flex-wrap gap-3 justify-between text-[13px] text-sub mt-4">
        <p>После синхронизации серверов обновите подписку в VPN-клиенте.</p>
        <button className="text-link" disabled={!ready} onClick={() => { reset.reset(); setConfirmReset(true) }}>Автоназвания для всех</button>
      </div>}
    </>}
    {confirmReset && <Dialog open title="Включить автоназвания для всех маршрутов?" onClose={() => !reset.isPending && setConfirmReset(false)}>
      <p className="text-sm text-sub">Всего маршрутов — {routes.length}. Ручных названий — {customCount}. Панель заменит их именами серверов, включая маршруты вне фильтра.</p>
      {reset.error && <p role="alert" className="mt-3 text-sm text-danger">{reset.error.message}</p>}
      <div className="flex flex-wrap justify-end gap-2 mt-6">
        <Button variant="outline" disabled={reset.isPending} onClick={() => setConfirmReset(false)}>Отмена</Button>
        <Button loading={reset.isPending} onClick={() => reset.mutate()}>Применить ко всем</Button>
      </div>
    </Dialog>}
    {edit && !single && ready && <RouteEditor initial={edit} servers={servers} entries={entries} exits={exits}
      routes={routes} users={users.data ?? []} close={() => setEdit(undefined)}/>}
  </div>
}

function useRouteData(includeUsers = true) {
  const query = useQuery({ queryKey: ['servers'], queryFn: getServers, refetchInterval: 10000 })
  const list = useQuery({ queryKey: ['vpn-routes'], queryFn: getVPNRoutes, refetchInterval: 30000 })
  const users = useQuery({ queryKey: ['users'], queryFn: getUsers, enabled: includeUsers })
  const servers = query.data ?? []
  const entries = servers.filter(isEntry)
  const exits = servers.filter(s => s.role === 'node2')
  const routes = list.data ?? []
  const ready = users.isSuccess && query.isSuccess && list.isSuccess
  const current = query.isSuccess && query.fetchStatus !== 'paused'
  const fresh = current && list.isSuccess && list.fetchStatus !== 'paused'
  return { query, list, users, servers, entries, exits, routes, current, fresh, ready }
}

export function CascadeDialog({ params, close }: PanelDialogProps) {
  const creating = params.get('new') === '1'
  const { query, list, users, servers, entries, exits, routes, current, fresh, ready } = useRouteData(creating)
  const route = routes.find(r => r.id === Number(params.get('route')))
  if (!creating && route) return <RouteDetails path={routeStatus(route, servers, fresh)} current={current} onClose={close}/>
  if (creating ? !ready : !list.isSuccess) {
    const failed = [query, list, ...(creating ? [users] : [])].some(q => q.isError || q.fetchStatus === 'paused')
    return <Dialog open title={creating ? 'Добавить маршрут' : 'Маршрут'} onClose={close}>
      {failed ? 'Не удалось обновить данные. Проверьте связь с Main.' : 'Загружаем маршруты…'}
    </Dialog>
  }
  if (!creating) return <Dialog open title="Маршрут не найден" onClose={close}>Выберите другой путь.</Dialog>
  const available = entries.flatMap(e => [0, ...exits.filter(s => s.exitReady).map(s => s.id)].map(exitId => ({ entryId: e.id, exitId })))
  const free = available.find(p => entries.some(s => s.id === p.entryId && s.supportsRoutes) &&
    !routes.some(r => r.entryId === p.entryId && r.exitId === p.exitId))
  if (!free) return <Dialog open title="Добавить маршрут" onClose={close}>
    <p className="text-sm text-sub">{!entries.length ? 'Для маршрута нужен входной узел.' : entries.some(e => e.supportsRoutes)
      ? 'Для всех доступных сочетаний входа и выхода уже есть маршруты. Измените существующий путь или подключите ещё один сервер.'
      : 'Обновите агенты входных серверов и установите Hysteria 2.14 или новее.'}</p>
    <div className="flex flex-wrap gap-3 mt-5 items-center justify-between">
      <Link className="text-link" to="/servers">Открыть серверы</Link>
      <Button onClick={close}>Закрыть</Button>
    </div>
  </Dialog>
  return <RouteEditor initial={{ id: 0, name: '', autoName: true, ...free, excluded: [] }}
    servers={servers} entries={entries} exits={exits} routes={routes} users={users.data ?? []} close={close}/>
}
