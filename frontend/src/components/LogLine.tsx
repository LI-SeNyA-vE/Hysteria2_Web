import { parseLog, type Entry, type Level } from '@/lib/logs'

const colors: Record<Level, string> = {
  TRACE: '#a1a1aa', DEBUG: '#c4b5fd', INFO: '#82b8fa', WARN: '#fbbf24',
  ERROR: '#fb7886', FATAL: '#ff626e', PANIC: '#ff626e',
}

export function LogLine(props: { raw: string } | { entry: Entry }) {
  const row = 'entry' in props ? props.entry : parseLog(props.raw)
  const separator = row.message.lastIndexOf('\t{')
  return (
    <div className="flex flex-wrap gap-x-3 py-1 px-4 font-mono text-[12px] leading-relaxed hover:bg-white/[0.035] select-text">
      <span className="text-sub tabular-nums" title={row.stamp}>
        {row.time ? row.time.replace('T', ' ') : 'Без времени'}
        {row.stamp?.endsWith('Z') ? 'Z' : row.stamp?.match(/[+-]\d\d:\d\d$/)?.[0]}
      </span>
      <span className="w-[6ch] font-semibold" style={{ color: colors[row.level] }}
        title={row.inferred ? 'Уровень определён по тексту' : 'Уровень из журнала'}>{row.level}</span>
      <span className="basis-full sm:basis-48 grow min-w-0 whitespace-pre-wrap [overflow-wrap:anywhere] text-slate-300">
        {separator < 0 ? row.message : <>{row.message.slice(0, separator)}<span className="text-sub">  {row.message.slice(separator + 1)}</span></>}
      </span>
    </div>
  )
}
