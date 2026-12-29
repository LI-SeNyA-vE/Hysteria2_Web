import { useState } from 'react'
import { ArrowRight, Globe2, Server, Waypoints } from 'lucide-react'
import { PanelLink as Link } from '@/components/layout/PanelLink'
import { routeLabels, routeTone, serverLink, serverTitle, type RouteStatus } from '@/lib/network'
import { Badge } from './ui/badge'

const destination = (r: RouteStatus) => '/cascade?route=' + r.route.id
const colors = { muted: 'var(--color-dim)', danger: 'var(--color-danger)', warning: 'var(--color-warning)', success: '' }

// Show the two alternative paths per entry. Use rows for larger networks so links never cover labels.
export function Topology({ paths }: { paths: RouteStatus[] }) {
  const [hover, setHover] = useState<number>()
  const entries = Array.from(new Map(paths.map(p => [p.route.entryId, p.entry])).values())
  const exits = Array.from(new Map(paths.filter(p => p.exit).map(p => [p.route.exitId, p.exit])).values())
  const diagram = entries.length <= 2 && exits.length <= 1 && paths.every(p => p.entry && (!p.route.exitId || p.exit))
  const y = (index: number) => entries.length === 2 ? (index ? 194 : 66) : 130
  const exit = exits[0]
  const count = paths.filter(p => p.state === 'working').length
  return <div className="@container">
    {diagram && <div className="route-grid relative h-[256px] hidden @min-[510px]:block overflow-hidden border-y border-line">
      <svg viewBox="0 0 1000 260" preserveAspectRatio="none" className="absolute inset-0 w-full h-full" aria-hidden>
        {exit && <path d="M630 130H845" className="stroke-accent" opacity=".55" vectorEffect="non-scaling-stroke" strokeWidth="2"/>}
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
      {entries.map((s, i) => s && <Link key={s.id} to={serverLink(s.id)} style={{ top: y(i) / 2.6 + '%' }} className="map-node left-[4%] w-[23%]">
        <Server size={20} className="text-accent shrink-0" />
        <span className="min-w-0"><strong className="block truncate">{serverTitle(s)}</strong><span className="text-xs text-sub">Вход</span></span>
      </Link>)}
      {exit && <Link className="map-node left-[45%] top-1/2 w-[20%]" to={serverLink(exit.id)}>
        <Waypoints size={20} className="text-accent shrink-0" />
        <span className="min-w-0"><strong className="block truncate">{serverTitle(exit)}</strong><span className="text-xs text-sub">Выход</span></span>
      </Link>}
      <div className="absolute top-1/2 left-[85%] -translate-1/2 flex flex-col items-center text-[13px] font-medium">
        <div className="grid place-items-center rounded-full size-14 bg-(--primary) text-white shadow-[0_0_0_7px_#5487ff22,0_0_0_14px_#5487ff12]">
          <Globe2 size={32} strokeWidth={1.5} />
        </div>
        <span className="absolute top-full mt-2 right-full px-1 rounded">Интернет</span>
      </div>
      {paths.map(p => {
        const second = entries.indexOf(p.entry) === 1
        const via = !!p.route.exitId
        const label = p.route.name + ' · ' + routeLabels[p.state]
        return <Link key={p.route.id} to={destination(p)} title={label} aria-label={label}
          onMouseEnter={() => setHover(p.route.id)} onMouseLeave={() => setHover(undefined)}
          onFocus={() => setHover(p.route.id)} onBlur={() => setHover(undefined)}
          style={{ left: via ? '35.5%' : '55%', top: (via ? entries.length === 1 ? 51 : second ? 61 : 39 : second ? 86 : 14) + '%', color: colors[routeTone(p.state)] || (via ? 'var(--color-accent)' : 'var(--color-success)') }}
          className="absolute -translate-1/2 grid place-items-center rounded-full size-8 group">
          <span className="bg-layer rounded-full p-0.5 border-2 border-current group-hover:scale-125"><ArrowRight size={11} strokeWidth={3}/></span>
        </Link>
      })}
    </div>}
    <div className={'max-h-64 overflow-auto divide-y divide-line border-y border-line ' + (diagram ? '@min-[510px]:hidden' : '')}>
      {paths.map(p => <Link className="px-4 py-3 flex items-center gap-3 text-[13px] hover:bg-elevated" to={destination(p)} key={p.route.id}>
        <div className="min-w-0 grow">
          <div className="truncate font-medium">{p.route.name}</div>
          <div className="text-xs text-sub truncate">{p.route.autoName ? (p.route.exitId ? 'Каскад' : 'Прямой выход') : (p.entry ? serverTitle(p.entry) : 'Нет входа') + ' → ' + (p.exit ? serverTitle(p.exit) : p.route.exitId ? 'Нет выхода' : 'Интернет')}{p.checks?.region && ' · ' + p.checks.region.country}</div>
        </div>
        <Badge dot variant={routeTone(p.state)}>{routeLabels[p.state]}</Badge>
      </Link>)}
    </div>
    <div className="flex items-center flex-wrap px-5 py-3.5 gap-x-5 gap-y-2 text-xs text-sub">
      {diagram && <div className="hidden @min-[510px]:flex items-center gap-4">
        {paths.some(p => !p.route.exitId) && <span className="flex items-center gap-2"><i className="bg-success w-5 h-0.5"/>Напрямую</span>}
        {exit && <span className="flex items-center gap-2"><i className="bg-accent w-5 h-0.5"/>Каскад</span>}
        {count < paths.length && <span className="flex items-center gap-2"><i className="border-t-2 border-dashed w-5"/>Нужна проверка</span>}
      </div>}
      <Link to="/cascade" className="ml-auto hover:underline">Подтверждено {count} из {paths.length}</Link>
    </div>
  </div>
}
