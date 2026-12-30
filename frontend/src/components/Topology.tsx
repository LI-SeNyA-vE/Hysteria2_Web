import { useState, type CSSProperties } from 'react'
import { ArrowRight, CircleHelp, Globe2, Radio, Server, Waypoints } from 'lucide-react'
import { PanelLink as Link } from '@/components/layout/PanelLink'
import { isMain, routeLabels, routeTone, serverLink, serverTitle, type RouteStatus } from '@/lib/network'
import type { Server as Node } from '@/types'
import { mainRTT, nodeStatus } from '@/lib/topology'
import { Badge } from './ui/badge'
import { Dialog } from './ui/dialog'

const destination = (r: RouteStatus) => '/cascade?route=' + r.route.id
const colors = { muted: 'var(--color-dim)', danger: 'var(--color-danger)', warning: 'var(--color-warning)', success: '' }

function MapNode({ node, paths, current, style }: {
  node: Node, paths: RouteStatus[], current: boolean, style?: CSSProperties
}) {
  const exit = node.role === 'node2'
  const Icon = exit ? Waypoints : Server
  const status = nodeStatus(node, current, paths)
  const ms = mainRTT(node, current)
  const latency = isMain(node) ? 'На Main' : ms ? 'До Main ' + ms + ' мс' : 'Нет замера задержки до Main'
  return <Link to={serverLink(node.id)} className={'map-node ' + (style ? 'absolute -translate-y-1/2' : 'min-w-0')}
    style={style} title={serverTitle(node) + ' · ' + latency + ' · ' + status.text}>
    <span className="flex items-center justify-between flex-wrap gap-1 text-sub text-xs">
      <span className="flex items-center gap-1"><Icon size={14} className="text-accent"/>{exit ? 'Выход' : 'Вход'}</span>
      {!isMain(node) && <span className="inline-flex items-center gap-1 font-medium whitespace-nowrap" aria-label={latency}>
        <Radio size={13} aria-hidden className="hidden @min-[570px]:block"/>{ms ? ms + ' мс' : '—'}
      </span>}
    </span>
    <strong className="block truncate my-1 font-semibold">{serverTitle(node)}</strong>
    <span className={'flex items-center gap-1.5 text-xs leading-4 ' + status.tone}>
      <i className="rounded-full bg-current size-1.5 shrink-0"/>{status.text}
    </span>
  </Link>
}

const units = ['Б', 'КиБ', 'МиБ', 'ГиБ', 'ТиБ', 'ПиБ']
const compact = new Intl.NumberFormat('ru', { maximumFractionDigits: 1, useGrouping: false })

function volume(path: RouteStatus) {
  if (!path.traffic) return '—'
  let amount = path.traffic.bytes
  let unit = 0
  while (amount >= 1024) {
    amount /= 1024
    unit++
  }
  return (amount >= 10 ? Math.round(amount) : compact.format(amount)) + ' ' + units[unit]
}

// Show the two alternative paths per entry. Use rows for larger networks so links never cover labels.
export function Topology({ paths, current }: { paths: RouteStatus[], current: boolean }) {
  const [help, setHelp] = useState(false)
  const [hover, setHover] = useState<number>()
  const entries = Array.from(new Map(paths.map(p => [p.route.entryId, p.entry])).values())
  const exits = Array.from(new Map(paths.filter(p => p.exit).map(p => [p.route.exitId, p.exit])).values())
  const nodes = [...entries, ...exits].filter((s): s is Node => !!s)
  const diagram = entries.length <= 2 && exits.length <= 1 && paths.every(p => p.entry && (!p.route.exitId || p.exit))
  const y = (index: number) => entries.length === 2 ? (index ? 194 : 66) : 130
  const exit = exits[0]
  const cascadeWorking = paths.some(p => p.exit && p.state === 'working')
  const count = paths.filter(p => p.state === 'working').length
  return <div className="@container">
    {diagram && <div className="route-grid route-diagram relative h-[256px] hidden @min-[490px]:block overflow-hidden border-y border-line">
      <svg viewBox="0 0 1000 260" preserveAspectRatio="none" className="absolute inset-0 w-full h-full" aria-hidden>
        {exit && <path d="M630 130H845" className={cascadeWorking ? 'stroke-accent' : 'stroke-dim'} opacity=".55"
          strokeDasharray={cascadeWorking ? undefined : '5 5'} vectorEffect="non-scaling-stroke" strokeWidth="2"/>}
        {paths.map(p => {
          const i = entries.indexOf(p.entry)
          const via = !!p.route.exitId
          const sy = y(i)
          const edge = i ? 224 : 36
          const d = via ? 'M260 ' + (sy + (i ? -8 : 8)) + ' C375 ' + (sy + (i ? -8 : 8)) + ' 342 130 470 130'
            : 'M260 ' + (sy + (i ? 7 : -7)) + ' C410 ' + (sy + (i ? 7 : -7)) + ' 340 ' + edge + ' 555 ' + edge + ' S850 ' + edge + ' 850 130'
          const color = colors[routeTone(p.state)] || (via ? 'var(--color-accent)' : 'var(--color-success)')
          return <g key={p.route.id} opacity={!hover || hover === p.route.id ? 1 : .24}>
            <path d={d} fill="none" stroke={color} vectorEffect="non-scaling-stroke" strokeWidth={hover === p.route.id ? 3 : 2}
              strokeDasharray={p.state === 'working' ? undefined : '5 5'}/>
            <Link to={destination(p)} tabIndex={-1} onMouseEnter={() => setHover(p.route.id)} onMouseLeave={() => setHover(undefined)}>
              <title>{p.route.name} · {routeLabels[p.state]}</title>
              <path d={d} fill="none" stroke="transparent" strokeWidth={22} />
            </Link>
          </g>
        })}
      </svg>
      {entries.map((s, i) => s && <MapNode key={s.id} node={s} paths={paths} current={current}
        style={{ top: y(i) / 2.6 + '%', left: '3%', width: '24%' }}/>)}
      {exit && <MapNode node={exit} paths={paths} current={current} style={{ top: '50%', left: '44%', width: '23%' }}/>}
      <div className="absolute top-1/2 left-[85%] -translate-1/2 flex flex-col items-center text-[13px] font-medium">
        <div className="grid place-items-center rounded-full size-14 bg-(--primary) text-white shadow-[0_0_0_7px_#5487ff22,0_0_0_14px_#5487ff12]">
          <Globe2 size={32} strokeWidth={1.5} />
        </div>
        <span className="absolute top-full mt-2 right-full px-1 rounded">Интернет</span>
      </div>
      {paths.map(p => {
        const second = entries.indexOf(p.entry) === 1
        const via = !!p.route.exitId
        const size = volume(p)
        const label = p.route.name + ' · ' + routeLabels[p.state] + (p.traffic ? ' · ' + size + ' за последний интервал' : ' · Нет замера трафика')
        return <Link key={p.route.id} to={destination(p)} title={label} aria-label={label}
          onMouseEnter={() => setHover(p.route.id)} onMouseLeave={() => setHover(undefined)}
          onFocus={() => setHover(p.route.id)} onBlur={() => setHover(undefined)}
          style={{ left: via ? '35.5%' : '55%', top: (via ? entries.length === 1 ? 51 : second ? 61 : 39 : second ? 86 : 14) + '%', color: colors[routeTone(p.state)] || (via ? 'var(--color-accent)' : 'var(--color-success)') }}
          className="absolute -translate-1/2 grid place-items-center min-h-9 min-w-9 rounded-full group">
          <span className="bg-layer rounded-full flex items-center gap-1 px-1.5 py-1 border border-current text-xs font-medium group-hover:ring-2 group-hover:ring-current/20">
            <ArrowRight className={size.length > 6 ? 'hidden @min-[570px]:block' : ''} size={12} strokeWidth={3}/>{size}
          </span>
        </Link>
      })}
    </div>}
    <div className={diagram ? '@min-[490px]:hidden' : ''}>
      {!!nodes.length && <div className="map-nodes route-grid grid gap-2 p-2 max-h-52 overflow-auto border-t border-line">
        {nodes.map(node => <MapNode key={node.id} node={node} paths={paths} current={current}/>)}
      </div>}
      <div className="max-h-72 overflow-auto divide-y divide-line border-y border-line">
        {paths.map(p => <Link className="px-4 py-3 flex items-center gap-3 text-[13px] hover:bg-elevated" to={destination(p)} key={p.route.id}>
          <div className="min-w-0 grow">
            <div className="truncate font-medium">{p.route.name}</div>
            <div className="text-xs text-sub truncate">{p.route.autoName ? (p.route.exitId ? 'Каскад' : 'Прямой выход') : (p.entry ? serverTitle(p.entry) : 'Нет входа') + ' → ' + (p.exit ? serverTitle(p.exit) : p.route.exitId ? 'Нет выхода' : 'Интернет')}{p.checks?.region && ' · ' + p.checks.region.country}</div>
          </div>
          <div className="text-right max-w-[48%] shrink-0">
            <Badge dot variant={routeTone(p.state)}>{routeLabels[p.state]}</Badge>
            <div className="text-xs text-sub mt-1">{p.traffic ? volume(p) : 'Нет замера'}</div>
          </div>
        </Link>)}
      </div>
    </div>
    <div className="flex flex-wrap px-4 py-2.5 gap-x-4 gap-y-2 text-xs text-sub items-center justify-between">
      <span>Трафик подписок · ~10 с</span>
      <button className="flex items-center gap-1.5 hover:text-accent" type="button" onClick={() => setHelp(true)}>
        Задержка до Main <CircleHelp size={15}/>
      </button>
    </div>
    <div className="flex items-center flex-wrap px-4 py-2.5 gap-x-5 gap-y-2 text-xs text-sub border-t border-line">
      {diagram && <div className="hidden @min-[490px]:flex items-center gap-4">
        {paths.some(p => !p.route.exitId) && <span className="flex items-center gap-2"><i className="bg-success w-5 h-0.5"/>Напрямую</span>}
        {exit && <span className="flex items-center gap-2"><i className="bg-accent w-5 h-0.5"/>Каскад</span>}
        {count < paths.length && <span className="flex items-center gap-2"><i className="border-t-2 border-dashed w-5"/>Нужна проверка</span>}
      </div>}
      <Link to="/cascade" className="ml-auto hover:underline">Подтверждено {count} из {paths.length}</Link>
    </div>
    {help && <Dialog open title="Показатели схемы" onClose={() => setHelp(false)}>
      <div className="space-y-3 text-sm text-sub">
        <p><strong className="text-text">Трафик.</strong> На линиях показано, сколько данных передали и получили пользователи подписок за последний интервал, обычно 10 секунд. Одиночные ссылки, прокси и служебные проверки сюда не входят.</p>
        <p>Активность узла определяется по маршрутам на схеме. Ноль означает, что трафика не было. Прочерк означает, что свежего замера нет.</p>
        <p><strong className="text-text">Задержка до Main.</strong> Время пути туда и обратно по существующему TCP-соединению агента с панелью. Для самого Main, старых агентов и соединений без доступного замера задержка не показывается.</p>
        <p>Пунктир означает, что работа маршрута не подтверждена. Откройте маршрут, чтобы посмотреть диагностику.</p>
      </div>
    </Dialog>}
  </div>
}
