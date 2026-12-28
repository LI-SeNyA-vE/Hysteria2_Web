import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowRight, ChevronDown, Globe2, Network, RefreshCw, Server as ServerIcon, Waypoints } from 'lucide-react'
import { Link } from 'react-router-dom'
import { getServers, saveRoute } from '@/api/servers'
import { Button } from '@/components/ui/button'
import type { Server } from '@/types'

const title = (s: Server) => s.displayName || s.name
const online = (s: Server) => s.role === 'main_node1' ||
  (s.lastSeenAt && Date.now() - Date.parse(s.lastSeenAt) < 30_000)

function Health({ server }: { server: Server }) {
  const state = !online(server) ? 'Нет связи' : server.hy2Running ? 'VPN запущен' : 'VPN остановлен'
  return <span className="inline-flex items-center gap-1.5 text-xs text-sub">
    <span className={`size-1.5 rounded-full ${!online(server) ? 'bg-danger' : server.hy2Running ? 'bg-success' : 'bg-warning'}`} />
    {state}
  </span>
}

function Line() {
  return <div aria-hidden className="flex items-center justify-center @max-[590px]:h-8 @max-[590px]:rotate-90 @max-[590px]:w-8">
    <div className="grow border-t border-dashed border-current opacity-60" />
    <ArrowRight className="size-4 -ml-1" />
  </div>
}

function RouteRow({ entry, exits }: { entry: Server, exits: Server[] }) {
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
        <span className="text-sub">{entry.role === 'main_node1' ? 'Main + Узел 1' : 'Узел 1'}</span>
        <span className={tone}>{dirty ? 'Предпросмотр' : automatic ? 'Автовыбор' : direct ? 'Прямой выход' : 'Каскад'}</span>
      </div>
      <div className={`grid items-center @min-[590px]:grid-cols-[minmax(0,1.1fr)_8%_minmax(0,1.35fr)_8%_minmax(0,1fr)] ${tone}`}>
        <div className="min-w-0 flex items-center gap-3">
          <ServerIcon className="size-5 shrink-0 text-sub" />
          <div className="min-w-0">
            <h2 className="text-text font-semibold break-all">{title(entry)}</h2>
            <p className="text-sub text-xs break-all my-1">{entry.publicIp || 'Нет адреса'}</p>
            <Health server={entry} />
          </div>
        </div>
        <Line />
        <div className="relative flex items-center gap-3 rounded-xl border border-current/30 bg-current/5 p-3 focus-within:ring-2 focus-within:ring-accent hover:border-current">
          {direct ? <ArrowRight className="size-5 shrink-0" /> : <Waypoints className="size-5 shrink-0" />}
          <div className="min-w-0 grow">
            <div className="text-xs">{automatic ? 'Автовыбор' : direct ? 'Без Узла 2' : 'Узел 2'}</div>
            <div className="font-semibold text-text break-all my-0.5">{label}</div>
            {!direct && exit && <Health server={exit} />}
          </div>
          <ChevronDown className="size-4 shrink-0" />
          <select aria-label={`Выход для ${title(entry)}`} value={target} disabled={save.isPending}
            className="absolute inset-0 w-full h-full opacity-0 cursor-pointer"
            onChange={e => { setDraft(e.target.value); save.reset() }}>
            <option value="@direct">Напрямую в интернет</option>
            <option value="">Авто · первый Узел 2</option>
            {blocked && !exit && <option disabled value={target}>{target} · отсутствует</option>}
            {exits.map(s => <option key={s.id} value={s.name} disabled={!s.exitReady}>
              {title(s)} · {s.publicIp} {!s.exitReady ? '· не готов' : !online(s) ? '· нет связи' : ''}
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
      {blocked && <p className="mt-4 text-sm text-warning">Узел 2 отсутствует или ещё не готов. Вход приостановлен. Выбери другой выход.</p>}
      {!direct && exit?.exitReady && (!online(exit) || !exit.hy2Running) &&
        <p className="mt-4 text-sm text-warning">Проверь Узел 2. При обрыве связи прямого выхода не будет.</p>}
      {dirty && <div className="mt-5 flex flex-wrap items-center gap-2">
        <p className="mr-auto text-xs text-sub">Смена маршрута может прервать подключения к {title(entry)}.</p>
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
  const query = useQuery({ queryKey: ['servers'], queryFn: getServers, refetchInterval: 10000 })
  const servers = query.data ?? []
  const entries = servers.filter(s => s.role === 'node1' || s.role === 'main_node1')
  const exits = servers.filter(s => s.role === 'node2')
  return (
    <div className="@container max-w-[1160px] px-4 py-7 md:px-10 md:py-10">
      <header className="flex items-center justify-between gap-3 mb-2">
        <h1 className="text-[22px] font-semibold tracking-tight">Маршруты VPN</h1>
        <Button variant="outline" size="sm" disabled={query.isFetching} onClick={() => query.refetch()}>
          <RefreshCw className="size-3.5" /> Обновить
        </Button>
      </header>
      <p className="text-sm text-sub mb-7">Каждая строка — отдельный вход. Выбери в центре, через какой сервер выпускать трафик.</p>
      {query.isError && <p role="alert" className="text-danger mb-4">Не удалось обновить маршруты. Проверь связь с Main.</p>}
      {query.isPending && <p>Загружаем маршруты…</p>}
      {query.isSuccess && !entries.length && <p>Для первого маршрута добавь Узел 1 в разделе «Серверы».</p>}
      {!!entries.length && <div className="rounded-2xl bg-elevated border border-white/10 divide-y divide-white/10">
        {entries.map(entry => <RouteRow key={entry.id} entry={entry} exits={exits} />)}
      </div>}
      <div className="flex items-center justify-between gap-3 mt-7 mb-3">
        <h2 className="font-medium flex items-center gap-2"><Network className="size-4 text-sub" /> Выходные узлы</h2>
        <Link className="text-sm text-[#ab9bff] hover:underline" to="/servers">К серверам</Link>
      </div>
      {query.isSuccess && !exits.length && <p className="text-sm text-sub">Для каскада подключи сервер с ролью «Узел 2».</p>}
      {exits.map(s => <div key={s.id} className="flex flex-wrap gap-x-4 gap-y-1 py-3 items-center border-t border-white/10 text-sm">
        <span className="font-medium break-all">{title(s)}</span>
        <span className="text-sub break-all mr-auto">{s.publicIp}</span>
        {!s.exitReady && <span className="text-warning">Нет адреса или сертификата</span>}
        <Health server={s} />
      </div>)}
      <p className="text-xs text-sub mt-5">Схема показывает настройки Main и состояние служб. Фактический IP выхода не проверяется.</p>
    </div>
  )
}
