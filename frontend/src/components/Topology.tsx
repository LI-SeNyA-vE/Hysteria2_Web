import { useState, type CSSProperties } from 'react'
import { ArrowRight, CircleHelp, Clock3, Globe2, Radio, Server, Waypoints } from 'lucide-react'
import { PanelLink as Link } from '@/components/layout/PanelLink'
import { exitTraffic, isMain, routeLabels, routeTone, serverLink, serverTitle, type RouteStatus } from '@/lib/network'
import type { Server as Node } from '@/types'
import { formatRate, mainRTT, nodeStatus, sampleVolume, subscriptionTotal, type TrafficReading } from '@/lib/topology'
import { formatBytes } from '@/lib/utils'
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
      <span className="flex items-center gap-1"><Icon size={14} className="text-accent @min-[490px]:@max-[550px]:hidden"/>{exit ? 'Выход' : 'Вход'}</span>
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

function trafficLabel(sample?: TrafficReading) {
  if (!sample) return 'Нет замера трафика'
  const last = sample.lastActiveAt ? ' · Последний замер с трафиком ' + new Date(sample.lastActiveAt).toLocaleString('ru') : ''
  return 'Средняя скорость ' + formatRate(sample) + ' · ' + sampleVolume(sample) + ' · Замер в ' + new Date(sample.checkedAt).toLocaleTimeString('ru') + last
}

function RateBadge({ sample }: { sample?: TrafficReading }) {
  return <span className="bg-layer rounded-full flex items-center gap-1 px-1 @min-[550px]:px-1.5 py-1 border border-current text-[11px] leading-4 @min-[550px]:text-xs font-medium whitespace-nowrap group-hover:ring-2 group-hover:ring-current/20">
    {sample?.lastActiveAt ? <Clock3 size={12} aria-hidden/> : <ArrowRight className="hidden @min-[650px]:block" size={12} strokeWidth={3} aria-hidden/>}
    {formatRate(sample)}
  </span>
}

function ExitLink({ node, current, onOpen, inline }: {
  node: Node, current: boolean, onOpen: () => void, inline?: boolean
}) {
  const sample = exitTraffic(node, current)
  const name = serverTitle(node) + ' → Интернет'
  const label = name + ' · Весь трафик VPN на выходе · ' + trafficLabel(sample)
  return <button type="button" aria-haspopup="dialog" aria-label={label} title={label} onClick={onOpen}
    className={'group text-accent ' + (inline ? 'absolute top-1/2 left-[75%] -translate-1/2 grid place-items-center min-h-9 min-w-9 rounded-full'
      : 'flex items-center gap-3 justify-between w-full text-left px-4 py-3 hover:bg-elevated')}>
    {!inline && <span className="min-w-0">
      <span className="block truncate text-[13px] font-medium text-text">{name}</span>
      <span className="block text-xs text-sub">Весь трафик VPN на выходе</span>
    </span>}
    <RateBadge sample={sample}/>
  </button>
}

function ExitDetails({ node, current, paths, onClose }: {
  node: Node, current: boolean, paths: RouteStatus[], onClose: () => void
}) {
  const sample = exitTraffic(node, current)
  const incoming = paths.filter(p => p.route.exitId === node.id)
  const total = subscriptionTotal(incoming)
  return <Dialog open title={serverTitle(node) + ' → Интернет'} onClose={onClose}>
    <div className="space-y-4 text-sm">
      <div className="rounded-xl bg-elevated p-4">
        <div className="flex items-center gap-2 text-sub"><Globe2 size={16}/>Средняя скорость VPN на выходе</div>
        <strong className="block text-2xl font-semibold mt-1">{sample ? formatRate(sample) : 'Нет замера'}</strong>
        {sample && <div className="flex flex-wrap justify-between gap-x-3 gap-y-1 mt-1 text-[13px] text-sub">
          <span>{sampleVolume(sample)}</span>
          <time dateTime={sample.checkedAt}>Замер в {new Date(sample.checkedAt).toLocaleTimeString('ru')}</time>
        </div>}
      </div>
      <div>
        <div className="flex gap-2 justify-between font-medium pb-2">
          <span>Объём по подпискам на входах</span><span className="shrink-0">{total === undefined ? '—' : formatBytes(total / 2 ** 30)}</span>
        </div>
        <div className="divide-y divide-line border-y border-line">
          {incoming.map(p => <Link key={p.route.id} to={destination(p)} onClick={onClose}
            className="flex gap-3 items-center justify-between py-2.5 hover:text-accent">
            <span className="min-w-0">
              <span className="block text-accent">{p.route.name}</span>
              <span className="block text-xs text-sub">{p.traffic ? 'Замер в ' + new Date(p.traffic.checkedAt).toLocaleTimeString('ru') : 'Нет замера'}</span>
            </span>
            <span className="max-w-[48%] text-right">
              <span className="whitespace-nowrap font-medium">{formatRate(p.traffic)}</span>
              {p.traffic && <span className="block text-xs text-sub">{sampleVolume(p.traffic)}</span>}
            </span>
          </Link>)}
        </div>
        {total === undefined && <p className="text-xs mt-2 text-sub">Для суммы нужны свежие замеры всех маршрутов через этот выход.</p>}
      </div>
      <p className="text-[13px] text-sub">Hysteria на выходе считает переданные и полученные данные, включая одиночные подключения, прокси и проверки через этот узел. На входах учитываются только подписки. Время замеров может различаться.</p>
    </div>
  </Dialog>
}

// Show the two alternative paths per entry. Use rows for larger networks so links never cover labels.
export function Topology({ paths, current }: { paths: RouteStatus[], current: boolean }) {
  const [dialog, setDialog] = useState<'help' | number>()
  const [hover, setHover] = useState<number>()
  const entries = Array.from(new Map(paths.map(p => [p.route.entryId, p.entry])).values())
  const exits = Array.from(new Map(paths.map(p => [p.route.exitId, p.exit])).values()).filter((s): s is Node => !!s)
  const selectedExit = exits.find(s => s.id === dialog)
  const nodes = [...entries, ...exits].filter((s): s is Node => !!s)
  const diagram = entries.length <= 2 && exits.length <= 1 && paths.every(p => p.entry && (!p.route.exitId || p.exit))
  const y = (index: number) => entries.length === 2 ? (index ? 194 : 66) : 130
  const exit = exits[0]
  const cascadeWorking = paths.some(p => p.exit && p.state === 'working')
  const count = paths.filter(p => p.state === 'working').length
  return <div className="@container">
    {diagram && <div className="route-grid route-diagram relative h-[256px] hidden @min-[490px]:block overflow-hidden border-y border-line">
      <svg viewBox="0 0 1000 260" preserveAspectRatio="none" className="absolute inset-0 w-full h-full" aria-hidden>
        {exit && <path d="M630 130H900" className={cascadeWorking ? 'stroke-accent' : 'stroke-dim'} opacity=".55"
          strokeDasharray={cascadeWorking ? undefined : '5 5'} vectorEffect="non-scaling-stroke" strokeWidth="2"/>}
        {paths.map(p => {
          const i = entries.indexOf(p.entry)
          const via = !!p.route.exitId
          const sy = y(i)
          const edge = i ? 224 : 36
          const d = via ? 'M240 ' + (sy + (i ? -8 : 8)) + ' C355 ' + (sy + (i ? -8 : 8)) + ' 322 130 450 130'
            : 'M240 ' + (sy + (i ? 7 : -7)) + ' C390 ' + (sy + (i ? 7 : -7)) + ' 340 ' + edge + ' 555 ' + edge + ' S900 ' + edge + ' 900 130'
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
        style={{ top: y(i) / 2.6 + '%', left: '2%', width: '23.5%' }}/>)}
      {exit && <MapNode node={exit} paths={paths} current={current} style={{ top: '50%', left: '42.5%', width: '23%' }}/>}
      {exit && <ExitLink node={exit} current={current} inline onOpen={() => setDialog(exit.id)}/>}
      <div className="absolute top-1/2 left-[90%] -translate-1/2 flex flex-col items-center text-[13px] font-medium">
        <div className="grid place-items-center rounded-full size-14 bg-(--primary) text-white shadow-[0_0_0_7px_#5487ff22,0_0_0_14px_#5487ff12]">
          <Globe2 size={32} strokeWidth={1.5} />
        </div>
        <span className="absolute top-full mt-2 right-full px-1 rounded">Интернет</span>
      </div>
      {paths.map(p => {
        const second = entries.indexOf(p.entry) === 1
        const via = !!p.route.exitId
        const label = p.route.name + ' · ' + routeLabels[p.state] + ' · ' + trafficLabel(p.traffic)
        return <Link key={p.route.id} to={destination(p)} title={label} aria-label={label}
          onMouseEnter={() => setHover(p.route.id)} onMouseLeave={() => setHover(undefined)}
          onFocus={() => setHover(p.route.id)} onBlur={() => setHover(undefined)}
          style={{ left: via ? '34%' : '55%', top: (via ? entries.length === 1 ? 51 : second ? 61 : 39 : second ? 86 : 14) + '%', color: colors[routeTone(p.state)] || (via ? 'var(--color-accent)' : 'var(--color-success)') }}
          className="absolute -translate-1/2 grid place-items-center min-h-9 min-w-9 rounded-full group">
          <RateBadge sample={p.traffic}/>
        </Link>
      })}
    </div>}
    <div className={diagram ? '@min-[490px]:hidden' : ''}>
      {!!nodes.length && <div className="map-nodes route-grid grid gap-2 p-2 max-h-52 overflow-auto border-t border-line">
        {nodes.map(node => <MapNode key={node.id} node={node} paths={paths} current={current}/>)}
      </div>}
      <div className="max-h-96 overflow-auto divide-y divide-line border-y border-line">
        {exits.map(node => <ExitLink key={node.id} node={node} current={current} onOpen={() => setDialog(node.id)}/>)}
        {paths.map(p => <Link className="px-4 py-3 flex items-center gap-3 text-[13px] hover:bg-elevated" to={destination(p)} key={p.route.id}>
          <div className="min-w-0 grow">
            <div className="truncate font-medium">{p.route.name}</div>
            <div className="text-xs text-sub truncate">{p.route.autoName ? (p.route.exitId ? 'Каскад' : 'Прямой выход') : (p.entry ? serverTitle(p.entry) : 'Нет входа') + ' → ' + (p.exit ? serverTitle(p.exit) : p.route.exitId ? 'Нет выхода' : 'Интернет')}{p.checks?.region && ' · ' + p.checks.region.country}</div>
          </div>
          <div className="text-right max-w-[48%] shrink-0">
            <Badge dot variant={routeTone(p.state)}>{routeLabels[p.state]}</Badge>
            <div className="flex items-center justify-end gap-1 text-xs text-sub mt-1" title={trafficLabel(p.traffic)}>
              {p.traffic?.lastActiveAt && <Clock3 size={12} aria-label="Ранее был трафик"/>}
              {p.traffic ? formatRate(p.traffic) : 'Нет замера'}
            </div>
          </div>
        </Link>)}
      </div>
    </div>
    <div className="flex flex-wrap px-4 py-2.5 gap-x-4 gap-y-2 text-xs text-sub items-center justify-between">
      <span>Средняя скорость за ~10 с</span>
      <button className="flex items-center gap-1.5 hover:text-accent" type="button" onClick={() => setDialog('help')}>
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
    {selectedExit && <ExitDetails node={selectedExit} current={current} paths={paths} onClose={() => setDialog(undefined)}/>}
    {dialog === 'help' && <Dialog open title="Показатели схемы" onClose={() => setDialog(undefined)}>
      <div className="space-y-3 text-sm text-sub">
        <p><strong className="text-text">Средняя скорость</strong> показывает, сколько бит в секунду передано и получено суммарно. Объём в байтах умножаем на 8 и делим на время между замерами. Нажмите на скорость, чтобы увидеть объём и длительность интервала.</p>
        <p><strong className="text-text">На входах</strong> учитываем только подписки. <strong className="text-text">На выходе в интернет</strong> учитываем весь трафик Hysteria, включая одиночные подключения, прокси и проверки через этот узел.</p>
        <p>0 бит/с означает простой за один интервал. Значок часов у нуля показывает, что раньше был трафик. Прочерк означает, что нет свежего замера или неизвестна его длительность.</p>
        <p><strong className="text-text">Задержка до Main.</strong> Время пути туда и обратно по существующему TCP-соединению агента с панелью. Для самого Main, старых агентов и соединений без доступного замера задержка не показывается.</p>
        <p>Пунктир означает, что работа маршрута не подтверждена. Откройте маршрут, чтобы посмотреть диагностику.</p>
      </div>
    </Dialog>}
  </div>
}
