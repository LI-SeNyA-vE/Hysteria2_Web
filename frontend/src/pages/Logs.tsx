import { useMemo, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { CalendarRange, Pause, Play, RotateCcw, Search } from 'lucide-react'
import { useSearchParams } from 'react-router-dom'
import { getPanelLogs, getHysteriaLogs } from '@/api/logs'
import { getServers, getServerLogs } from '@/api/servers'
import { PageHeader } from '@/components/shared/PageHeader'
import { LogLine } from '@/components/LogLine'
import { RefreshStatus } from '@/components/RefreshStatus'
import { Button } from '@/components/ui/button'
import { isMain, serverTitle } from '@/lib/network'
import type { Server } from '@/types'
import { defaults, levels, parseLog, selectLogs, type Filters, type Order } from '@/lib/logs'

const control = 'control h-9 text-[13px]'
const empty: string[] = []

export function Logs() {
  const [params, setParams] = useSearchParams()
  const source = params.get('source') === 'hysteria' ? 'hysteria' : 'panel'
  const serverId = Number(params.get('server'))
  const nodes = useQuery({ queryKey: ['servers'], queryFn: getServers })
  const selected = nodes.data?.find(s => s.id === serverId)
  return <div className="page">
    <PageHeader title="Логи" description="Журналы панели и VPN на каждом сервере" />
    {nodes.isError && <p className="notice text-warning">Не удалось обновить список серверов.</p>}
    <select aria-label="Источник журнала" className="control mb-4 w-full sm:max-w-sm" value={serverId || source}
      onChange={e => setParams(Number(e.target.value) ? {server: e.target.value} : {source: e.target.value})}>
      <option value="panel">Панель · Main</option>
      <option value="hysteria">Hysteria2 · Main</option>
      {nodes.data?.filter(s => !isMain(s)).map(s => <option key={s.id} value={s.id}>Hysteria2 · {serverTitle(s)}</option>)}
    </select>
    {serverId && !selected ? <p className="text-sm text-sub">{nodes.isPending ? 'Загрузка…' : 'Сервер не найден. Выберите другой источник.'}</p>
      : <LogViewer key={serverId || source} server={selected} initial={serverId ? 'hysteria' : source} />}
  </div>
}

export function LogViewer({ server, initial, embedded = false }: { server?: Server, initial: 'panel' | 'hysteria', embedded?: boolean }) {
  const [source, setSource] = useState(initial)
  const [filters, setFilters] = useState(defaults)
  const [periodOpen, setPeriodOpen] = useState(false)
  const [snapshot, setSnapshot] = useState<string[] | null>(null)
  const list = useRef<HTMLDivElement>(null)
  const { data, isPending, isError } = useQuery({
    queryKey: ['logs', source, server?.id],
    queryFn: source === 'panel' ? getPanelLogs : server ? () => getServerLogs(server.id) : getHysteriaLogs,
    refetchInterval: snapshot ? false : embedded ? 5000 : 3000,
    enabled: !snapshot,
  })
  const lines = snapshot ?? data?.lines ?? empty
  const entries = useMemo(() => lines.map(parseLog), [lines])
  const rows = useMemo(() => selectLogs(entries, filters), [entries, filters])
  const { query, from, to, level, order } = filters
  const invalid = from && to && from > to
  const active = query || from || to || level || order !== defaults.order
  function update(patch: Partial<Filters>) {
    setFilters(prev => ({ ...prev, ...patch }))
    if (list.current) list.current.scrollTop = 0
  }
  return <section className="surface overflow-hidden">
    <div className="px-4 py-3 border-b border-line flex flex-wrap gap-3 items-center justify-between">
      {embedded && server && isMain(server) ?
        <select className={control} aria-label="Источник журнала" value={source} onChange={e => {
          setSource(e.target.value === 'panel' ? 'panel' : 'hysteria')
          setSnapshot(null)
          update({})
        }}><option value="panel">Панель</option><option value="hysteria">Hysteria2</option></select>
        : <span className="text-sm font-semibold">{source === 'panel' ? 'Панель' : 'Hysteria2'}</span>}
      <div className="flex items-center flex-wrap gap-2">
        {!snapshot && <RefreshStatus sources={['logs']} />}
        <Button size="sm" variant="outline" disabled={!data && !snapshot}
          onClick={() => setSnapshot(snapshot ? null : lines)}>
          {snapshot ? <Play size={14} /> : <Pause size={14} />}{snapshot ? 'Продолжить' : 'Пауза'}
        </Button>
      </div>
    </div>
    <div className="p-4 border-b border-line space-y-3">
      <div className="flex flex-wrap gap-2 items-center">
        <label className="relative min-w-0 grow basis-52">
          <Search size={15} className="absolute left-3 top-2.5 text-sub" />
          <input aria-label="Поиск по журналу" type="search" className={control + ' w-full pl-9'}
            placeholder="Поиск по тексту или IP" value={query} onChange={e => update({ query: e.target.value })} />
        </label>
        <button aria-expanded={periodOpen} className={control + ' flex gap-2 items-center aria-expanded:border-accent'}
          onClick={() => setPeriodOpen(!periodOpen)}>
          <CalendarRange size={15} />{from || to ? 'Задан период' : 'Период'}
        </button>
        <select className={control} aria-label="Уровень" value={level} onChange={e => update({ level: e.target.value })}>
          <option value="">Все уровни</option>
          {levels.map(value => <option key={value}>{value}</option>)}
        </select>
        <select className={control} aria-label="Сортировка" value={order} onChange={e => update({ order: e.target.value as Order })}>
          <option value="new">Сначала новые</option><option value="old">Сначала старые</option><option value="severity">По важности</option>
        </select>
        {active && <Button variant="ghost" size="icon" title="Сбросить фильтры и сортировку"
          aria-label="Сбросить фильтры и сортировку" onClick={() => update(defaults)}><RotateCcw size={16} /></Button>}
      </div>
      {periodOpen && <div className="flex flex-wrap items-center gap-3 text-[13px] text-sub">
        {(['from', 'to'] as const).map(key => (
          <label key={key} className="flex min-w-0 flex-wrap items-center gap-2">
            {key === 'from' ? 'С' : 'По'}
            <input type="datetime-local" className={control} value={filters[key]}
              onChange={e => update({ [key]: e.target.value })} />
          </label>
        ))}
        <span>Время из лога, включая последнюю минуту</span>
        {(from || to) && <button className="text-accent" onClick={() => update({ from: '', to: '' })}>Очистить период</button>}
      </div>}
    </div>
    <div className="flex flex-wrap items-center gap-x-4 gap-y-1 px-4 py-3 text-xs text-sub border-b border-line bg-elevated">
      <span className="flex gap-2 items-center">
        <span className={'size-1.5 rounded-full ' + (snapshot || isError || isPending ? 'bg-warning' : 'bg-success')} />
        {snapshot ? 'На паузе' : isError ? 'Ошибка обновления' : isPending ? 'Загрузка…' : 'Обновление каждые ' + (embedded ? 5 : 3) + ' с'}
      </span>
      {entries.some(row => row.inferred) && <span>Для строк без метки уровень определён по тексту</span>}
      <span className="ml-auto">Показано {rows.length} из {lines.length}</span>
    </div>
    <div ref={list} className={'overflow-auto divide-y divide-line min-h-56 ' + (embedded ? 'max-h-[45dvh]' : 'max-h-[calc(100dvh-370px)]')}>
      {invalid ? <p role="alert" className="p-4 text-danger">Начало периода позже окончания. Измените даты или время.</p>
        : rows.length ? rows.map(row => <LogLine key={row.index} entry={row} />)
        : <p className="p-4 text-sm text-sub">{isPending ? 'Загрузка журнала…' : isError ? 'Не удалось получить журнал.'
          : lines.length ? 'Совпадений нет. Измените фильтры или период.' : 'В этом журнале пока нет записей.'}</p>}
    </div>
  </section>
}
