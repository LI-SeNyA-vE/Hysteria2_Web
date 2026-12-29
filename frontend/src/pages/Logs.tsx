import { RefreshStatus } from '@/components/RefreshStatus'
import { useMemo, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { CalendarRange, Pause, Play, RotateCcw, Search } from 'lucide-react'
import { getPanelLogs, getHysteriaLogs } from '@/api/logs'
import { LogLine } from '@/components/LogLine'
import { defaults, levels, parseLog, selectLogs, type Filters, type Order } from '@/lib/logs'

const sources = { panel: 'Панель', hysteria: 'Hysteria2' }
type Source = keyof typeof sources
const control = 'h-9 px-3 rounded-lg bg-elevated text-[13px] text-text border border-white/10 hover:border-white/25 [color-scheme:dark]'
const empty: string[] = []

export function Logs() {
  const [source, setSource] = useState<Source>('panel')
  const [filters, setFilters] = useState(defaults)
  const [periodOpen, setPeriodOpen] = useState(false)
  const [snapshot, setSnapshot] = useState<string[] | null>(null)
  const list = useRef<HTMLDivElement>(null)
  const { data, isPending, isError } = useQuery({
    queryKey: ['logs', source],
    queryFn: source === 'panel' ? getPanelLogs : getHysteriaLogs,
    refetchInterval: snapshot ? false : 3000,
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

  return (
    <div className="flex flex-col min-h-dvh px-4 py-6 md:px-8 lg:px-12 md:py-10">
      <header className="flex items-center justify-between gap-3 mb-6">
        <div>
          <h1 className="text-[22px] font-semibold tracking-tight">Логи</h1>
          <p className="text-[13px] text-sub mt-1">Последние 1 000 строк каждого источника с момента запуска панели</p>
        </div>
        <div className="flex items-center flex-wrap gap-2">
          {!snapshot && <RefreshStatus sources={['logs']} />}
          <button className={control + ' flex items-center gap-2 shrink-0'} disabled={!data && !snapshot}
          onClick={() => setSnapshot(snapshot ? null : lines)}>
          {snapshot ? <Play size={14} /> : <Pause size={14} />}
          {snapshot ? 'Продолжить' : 'Пауза'}
        </button>
        </div>
      </header>
      <div className="flex gap-2 items-center mb-4">
        {(Object.keys(sources) as Source[]).map(id => (
          <button key={id} aria-pressed={id === source}
            className={control + ' aria-pressed:bg-accent/15 aria-pressed:border-accent/40 aria-pressed:text-indigo-300'}
            onClick={() => {
              if (id === source) return
              setSource(id)
              setSnapshot(null)
              update({})
            }}>{sources[id]}</button>
        ))}
        <span className="text-[12px] text-sub ml-auto tabular-nums">{rows.length} из {lines.length}</span>
      </div>
      <section className="bg-[#0d0d10] border border-white/10 rounded-2xl flex flex-col flex-1 overflow-hidden">
        <div className="p-3 border-b border-white/10 space-y-3">
          <div className="flex flex-wrap gap-2 items-center">
            <label className="relative grow basis-52">
              <Search size={15} className="absolute left-3 top-2.5 text-sub" />
              <input aria-label="Поиск по журналу" type="search" className={control + ' w-full pl-9'}
                placeholder="Поиск по тексту или IP" value={query} onChange={e => update({ query: e.target.value })} />
            </label>
            <button aria-expanded={periodOpen} className={control + ' flex gap-2 items-center aria-expanded:border-accent/60 max-w-full'}
              onClick={() => setPeriodOpen(!periodOpen)}>
              <CalendarRange size={15} />
              {from || to ? 'Задан период' : 'Период'}
            </button>
            <select className={control} aria-label="Уровень" value={level} onChange={e => update({ level: e.target.value })}>
              <option value="">Все уровни</option>
              {levels.map(value => <option key={value}>{value}</option>)}
            </select>
            <select className={control} aria-label="Сортировка" value={order} onChange={e => update({ order: e.target.value as Order })}>
              <option value="new">Сначала новые</option>
              <option value="old">Сначала старые</option>
              <option value="severity">По важности</option>
            </select>
            {active && <button className="p-2 text-sub hover:text-text" title="Сбросить фильтры и сортировку"
              aria-label="Сбросить фильтры и сортировку" onClick={() => update(defaults)}><RotateCcw size={16} /></button>}
          </div>
          {periodOpen && <div className="flex flex-wrap items-center gap-3 text-[13px] text-sub">
            {(['from', 'to'] as const).map(key => (
              <label key={key} className="flex flex-wrap items-center gap-2">
                {key === 'from' ? 'С' : 'По'}
                <input type="datetime-local" className={control} value={filters[key]}
                  onChange={e => update({ [key]: e.target.value })} />
              </label>
            ))}
            <span>Время из лога, включая последнюю минуту</span>
            {(from || to) && <button className="text-indigo-300" onClick={() => update({ from: '', to: '' })}>Очистить период</button>}
          </div>}
        </div>
        <div className="flex flex-wrap gap-x-4 gap-y-1 px-4 py-2 text-[12px] text-sub border-b border-white/5">
          <span className="flex gap-2 items-center">
            <span className={'size-1.5 rounded-full ' + (snapshot || isError ? 'bg-warning' : 'bg-success')} />
            {snapshot ? 'На паузе' : isError ? 'Ошибка обновления' : isPending ? 'Загрузка…' : 'Обновление каждые 3 с'}
          </span>
          {entries.some(row => row.inferred) && <span>Для строк без метки уровень определён по тексту</span>}
        </div>
        <div ref={list} className="flex-1 overflow-y-auto py-2 min-h-64 max-h-[calc(100dvh-310px)]">
          {invalid ? <p role="alert" className="p-4 text-danger">Начало периода позже окончания. Измени даты или время.</p>
            : rows.length ? rows.map(row => <LogLine key={row.index} entry={row} />)
            : <p className="p-4 text-sm text-sub">{isPending ? 'Загрузка журнала…' : isError ? 'Не удалось получить журнал.'
              : lines.length ? 'Совпадений нет. Измени фильтры или период.' : 'В этом журнале пока нет записей.'}</p>}
        </div>
      </section>
    </div>
  )
}
