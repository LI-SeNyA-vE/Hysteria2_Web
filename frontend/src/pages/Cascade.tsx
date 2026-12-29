import { RefreshStatus } from '@/components/RefreshStatus'
import { ServiceChecks } from '@/components/ServiceChecks'
import { routeReadings, serviceAvailability } from '@/lib/proxyServices'
import { RouteEditor, type VPNRoute } from '@/components/RouteEditor'
import { apiFetch } from '@/api/client'
import { getUsers } from '@/api/users'
import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowRight, ChevronDown, Globe2, Pencil, Plus, Server as ServerIcon, Waypoints } from 'lucide-react'
import { Link, useSearchParams } from 'react-router-dom'
import { getServers, saveRoute } from '@/api/servers'
import { Dialog } from '@/components/ui/dialog'
import { Button } from '@/components/ui/button'
import { Badge } from '@/components/ui/badge'
import type { Server } from '@/types'

const title = (s: Server) => s.displayName || s.name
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
        {serviceAvailability(checks) === 'partial' ? <span className="text-warning">Частичный доступ</span> : checks ? 'Сервисы' : 'Подробнее'}
        <ChevronDown size={14} className="group-open:rotate-180" aria-hidden="true"/>
      </span>
    </summary>
    <div className="mt-1 pt-3 border-t border-white/[.08] space-y-3">
      <p className="text-xs text-sub [overflow-wrap:anywhere]">{hint}</p>
      {exit && report?.state === 'failed' && <p className="text-xs text-sub [overflow-wrap:anywhere]">
        Проверь, разрешён ли входящий трафик от {title(entry)} на порт UDP {exit.hy2Port} сервера {title(exit)}.{' '}
        <Link className="text-[#ab9bff] hover:underline" to={`/servers?server=${entry.id}&tab=logs`}>Логи входного сервера</Link>
      </p>}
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
  const tone = blocked ? 'text-warning' : direct ? 'text-[#52caba]' : 'text-[#ab9bff]'
  return (
    <section aria-label={`Маршрут ${title(entry)}`} className="p-5 sm:p-6">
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
      {blocked && <p className="mt-4 text-sm text-warning">Узел 2 недоступен. Выбери другой выход.</p>}
      {current && !direct && exit?.exitReady && (exit.connectionStatus === 'offline' || !exit.hy2Running) &&
        <p className="mt-4 text-sm text-warning">Проверь Узел 2. При обрыве связи прямого выхода не будет.</p>}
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

export function Cascade() {
  const [params, setParams] = useSearchParams()
  const single = params.get('tab') === 'links'
  const query = useQuery({ queryKey: ['servers'], queryFn: getServers, refetchInterval: 10000 })
  const list = useQuery({ queryKey: ['vpn-routes'], queryFn: () => apiFetch<VPNRoute[]>('/vpn-routes') })
  const users = useQuery({ queryKey: ['users'], queryFn: getUsers })
  const [edit, setEdit] = useState<VPNRoute>()
  const [filter, setFilter] = useState(0)
  const servers = query.data ?? []
  const entries = servers.filter(s => s.role === 'node1' || s.role === 'main_node1')
  const exits = servers.filter(s => s.role === 'node2')
  const routes = list.data ?? []
  const qc = useQueryClient()
  const [confirmReset, setConfirmReset] = useState(false)
  const customCount = routes.filter(route => !route.autoName).length
  const reset = useMutation({
    mutationFn: () => apiFetch<void>('/vpn-routes/auto-names', { method: 'POST' }),
    onSuccess: async () => {
      await qc.invalidateQueries({ queryKey: ['vpn-routes'] })
      setConfirmReset(false)
    },
  })
  const visible = routes.filter(r => !filter || !r.excluded?.includes(filter))
  const ready = users.isSuccess && query.isSuccess && list.isSuccess
  const current = query.isSuccess && query.fetchStatus !== 'paused'
  const add = () => {
    const paths = entries.flatMap(e => [0, ...exits.filter(s => s.exitReady).map(s => s.id)].map(exitId => ({ entryId: e.id, exitId })))
    const free = paths.find(p => entries.some(s => s.id === p.entryId && s.supportsRoutes) &&
      !routes.some(r => r.entryId === p.entryId && r.exitId === p.exitId))
    setEdit({ id: 0, name: '', autoName: true, entryId: free?.entryId ?? entries[0].id, exitId: free?.exitId ?? 0, excluded: [] })
  }
  return <div className="@container max-w-[1160px] px-4 py-7 md:px-10 md:py-10">
    <div className="flex items-center justify-between flex-wrap gap-2">
      <h1 className="text-[22px] font-semibold tracking-tight">Маршруты трафика</h1>
      <RefreshStatus sources={['servers', 'vpn-routes', 'users']} probe="routes" />
    </div>
    <nav aria-label="Тип подключения" className="mt-5 flex gap-6 border-b border-white/10">
      {['Подписки', 'Одиночные ссылки'].map((name, i) => (
        <button key={name} aria-pressed={single === (i === 1)}
          onClick={() => setParams(i ? { tab: 'links' } : {})}
          className="border-b-2 border-transparent py-3 text-sm font-medium text-sub hover:text-text aria-pressed:text-indigo-300 aria-pressed:border-accent">
          {name}
        </button>
      ))}
    </nav>
    {query.isError && <p role="alert" className="mt-5 text-danger">Не удалось загрузить серверы. Проверь связь с Main.</p>}
    {query.isPending && <p className="mt-5 text-sub">Загружаем серверы…</p>}
    <div hidden={!single}>
      <p className="text-sm text-sub my-5">Выбери выход для каждого входного сервера. Все одиночные ссылки на этот сервер используют один маршрут.</p>
      {query.isSuccess && !entries.length && <p className="py-6 text-sub">Добавь входной сервер, чтобы настроить выход в интернет.</p>}
      {!!entries.length && <div className="rounded-2xl bg-elevated border border-white/10 divide-y divide-white/10">
        {entries.map(e => <RouteRow key={e.id} entry={e} exits={exits} current={current}
          assigned={users.data?.filter(u => u.serverId === e.id || (!u.serverId && e.role === 'main_node1')).length} />)}
      </div>}
      <p className="mt-4 text-xs text-sub">Назначить входной сервер и скопировать ссылку можно в разделе <Link className="text-indigo-300" to="/users">«Пользователи»</Link>.</p>
    </div>
    {!single && <>
      <header className="flex flex-wrap gap-4 justify-between items-center my-5">
        <p className="text-sm text-sub max-w-xl">Каждый маршрут появится в VPN-клиенте отдельным профилем. Для одного входа можно задать несколько выходов.</p>
        {!!entries.length && <Button onClick={add} disabled={!ready}><Plus className="size-4" />Добавить маршрут</Button>}
      </header>
      {!!routes.length && <div className="flex items-center flex-wrap justify-between gap-3 mt-8 mb-4">
        <h2 className="font-medium">{filter ? 'В подписке' : 'Все маршруты'} · {visible.length}</h2>
        <button className="text-sm text-indigo-300 hover:text-text disabled:text-dim" disabled={!ready}
          onClick={() => { reset.reset(); setConfirmReset(true) }}>Автоназвания для всех</button>
        <label className="text-sm text-sub">Показать
          <select className="ml-3 h-9 max-w-48 rounded-lg bg-elevated text-text px-3 border border-white/10"
            value={filter} onChange={e => setFilter(Number(e.target.value))}>
            <option value={0}>Все маршруты</option>
            {users.data?.map(u => <option value={u.id} key={u.id}>{u.name}</option>)}
          </select>
        </label>
      </div>}
      {(list.isError || users.isError) && <p role="alert" className="text-danger">Не удалось загрузить данные. Проверь связь с Main.</p>}
      {query.isSuccess && (list.isPending || users.isPending) && <p>Загружаем маршруты…</p>}
      {ready && !visible.length && <section className="rounded-2xl border border-white/10 bg-elevated px-6 py-8">
        <h2 className="font-medium">{!entries.length ? 'Нужен входной сервер' : routes.length ? 'Нет доступных маршрутов' : 'Маршруты по умолчанию'}</h2>
        <p className="mt-2 text-sm text-sub max-w-xl">{!entries.length ? 'Добавь сервер с ролью «Узел 1» или «Главный + Узел 1».' :
          routes.length ? 'Чтобы открыть доступ, выбери «Все маршруты» и отметь пользователя в настройках маршрута.' :
          'Панель формирует подписку по настройкам пользователя. Если отдельные профили не заданы, трафик идёт через назначенный сервер.'}</p>
      </section>}
      {!!visible.length && <div className="rounded-2xl bg-elevated border border-white/10 divide-y divide-white/10">
        {visible.map(r => {
          const entry = entries.find(s => s.id === r.entryId)
          const exit = exits.find(s => s.id === r.exitId)
          const direct = !r.exitId
          const unavailable = !entry?.supportsRoutes || (!direct && !exit?.exitReady)
          const tone = unavailable ? 'text-warning' : direct ? 'text-[#52caba]' : 'text-[#ab9bff]'
          return <section key={r.id} className="p-5 sm:px-6">
            <div className="flex items-center gap-3 mb-4">
              <h3 className="font-semibold break-all mr-auto">{r.name}</h3>
              <span className="text-xs text-sub">{r.excluded?.length ? 'Исключений · ' + r.excluded.length : 'Для всех'}</span>
              <Button size="sm" variant="outline" onClick={() => setEdit(r)} disabled={!ready} aria-label={'Изменить ' + r.name}>
                <Pencil className="size-3.5" /><span className="hidden sm:inline">Изменить</span>
              </Button>
            </div>
            <div className={'grid items-center @min-[590px]:grid-cols-[minmax(0,1.3fr)_9%_minmax(0,1.2fr)_9%_minmax(0,1fr)] gap-x-2 ' + tone}>
              <div className="flex items-center gap-3">
                <ServerIcon className="size-5 shrink-0" />
                <div className="min-w-0">
                  <div className="text-text text-sm break-all">{entry ? title(entry) : (servers.find(s => s.id === r.entryId)?.name ?? 'Сервер №' + r.entryId) + ' · недоступен'}</div>
                  <div className="text-xs text-sub break-all">{entry?.publicIp}</div>
                  {entry && <Health server={entry} current={current} />}
                </div>
              </div>
              <Line />
              <div className="flex items-center gap-3">
                {direct ? <ArrowRight className="size-5 shrink-0" /> : <Waypoints className="size-5 shrink-0" />}
                <div className="min-w-0">
                  <div className="text-sm font-medium break-all">{direct ? 'Напрямую' : exit ? title(exit) : 'Выход недоступен'}</div>
                  {exit && <><div className="text-xs text-sub break-all">{exit.publicIp}</div><Health server={exit} current={current} /></>}
                </div>
              </div>
              <Line />
              <div className="flex items-center gap-2"><Globe2 className="size-5" /><span className="text-text text-sm">Интернет</span></div>
            </div>
            {unavailable && <p className="mt-3 text-warning text-sm">Профиль недоступен. Проверь агент входа и сертификат выхода.</p>}
            {!unavailable && r.id > 0 && edit?.id !== r.id && <RouteChecks name={r.name}
              entry={entry} exit={exit} routeId={r.id} current={current && list.isSuccess && list.fetchStatus !== 'paused'}/>}
          </section>
        })}
      </div>}
      {!!visible.length && <p className="mt-4 text-xs text-sub">После синхронизации серверов обнови подписку в VPN-клиенте.</p>}
    </>}
    <Link className="inline-block mt-5 text-sm text-[#ab9bff]" to="/servers">К серверам</Link>
    {confirmReset && <Dialog open title="Включить автоназвания для всех маршрутов?" onClose={() => !reset.isPending && setConfirmReset(false)}>
      <p className="text-sm text-sub">Всего маршрутов — {routes.length}. Ручных названий — {customCount}. Панель заменит их именами серверов, включая маршруты вне фильтра. Пользователи увидят изменения после обновления подписки.</p>
      {reset.error && <p role="alert" className="mt-3 text-sm text-danger">{reset.error.message}</p>}
      <div className="flex flex-wrap justify-end gap-2 mt-6">
        <Button variant="outline" disabled={reset.isPending} onClick={() => setConfirmReset(false)}>Отмена</Button>
        <Button loading={reset.isPending} disabled={reset.isPending} onClick={() => reset.mutate()}>Применить ко всем</Button>
      </div>
    </Dialog>}
    {edit && <RouteEditor initial={edit} servers={servers} entries={entries} exits={exits} routes={routes} users={users.data ?? []} close={() => { setEdit(undefined); setFilter(0) }} />}
  </div>
}
