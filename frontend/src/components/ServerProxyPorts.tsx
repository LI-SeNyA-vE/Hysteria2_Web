import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowUpRight, ChevronDown } from 'lucide-react'
import { Link } from 'react-router-dom'
import { ApiError } from '@/api/client'
import { getProxies, getProxyPorts, protocols, saveProxyPort, type Protocol, type ProxyInfo, type ProxyPort } from '@/api/proxies'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { cn } from '@/lib/utils'
import type { Server } from '@/types'

type PortRow = ProxyPort & { group: ProxyInfo[] }

function portRows(server: Server, proxies: ProxyInfo[], defaults: ProxyPort[]): PortRow[] {
  // Older servers can have several ports for one protocol. Keep each group separate.
  const groups = new Map<number, PortRow>()
  for (const p of proxies) {
    if (p.serverId !== server.id) continue
    const row = groups.get(p.port)
    if (row) row.group.push(p)
    else groups.set(p.port, { serverId: server.id, kind: p.kind, port: p.port, autoFirewall: p.autoFirewall, group: [p] })
  }
  const rows: PortRow[] = []
  for (const kind of Object.keys(protocols) as Protocol[]) {
    if (kind === 'https' && server.name !== 'main') continue
    const existing = [...groups.values()].filter(row => row.kind === kind)
    if (existing.length) {
      rows.push(...existing.sort((a, b) => a.port - b.port))
    } else {
      const preset = defaults.find(p => p.serverId === server.id && p.kind === kind)
      rows.push({ serverId: server.id, kind, port: preset?.port ?? 0, autoFirewall: preset?.autoFirewall ?? true, group: [] })
    }
  }
  return rows
}

const plural = new Intl.PluralRules('ru')
function accessCount(count: number) {
  switch (plural.select(count)) {
    case 'one': return count + ' доступ'
    case 'few': return count + ' доступа'
    default: return count + ' доступов'
  }
}

export function ServerProxyPorts({ server, initialPort }: { server: Server, initialPort?: number }) {
  const proxies = useQuery({ queryKey: ['proxies'], queryFn: getProxies, refetchInterval: 5000 })
  const defaults = useQuery({ queryKey: ['proxy-ports'], queryFn: getProxyPorts })
  const [opened, setOpened] = useState<number | Protocol | undefined>(initialPort)
  const [saved, setSaved] = useState<Protocol>()
  const error = proxies.error ?? defaults.error
  if (error) return <p role="alert" className="text-sm text-danger">{error.message}</p>
  if (!proxies.data || !defaults.data) return <p className="text-sm text-sub">Загружаем порты…</p>

  const rows = portRows(server, proxies.data, defaults.data)
  return (
    <div className="@container">
      <header className="mb-5">
        <h3 className="text-[20px] font-semibold tracking-tight text-text">Порты прокси</h3>
        <p className="mt-1.5 max-w-prose text-[13px] leading-relaxed text-sub">
          Выберите порт для каждого протокола. Панель откроет его только при запуске прокси.
        </p>
      </header>
      <div className="divide-y divide-line rounded-xl border border-line">
        {rows.map(row => {
          const id = row.port || row.kind
          const open = opened === id
          const busy = row.group.some(p => p.state === 'busy')
          return (
            <div key={id} className="first:rounded-t-xl last:rounded-b-xl">
              <button type="button" aria-expanded={open} onClick={() => {
                setSaved(undefined)
                setOpened(open ? undefined : id)
              }} className={cn(
                'grid w-full grid-cols-[minmax(0,1fr)_auto_auto] items-center gap-x-3 gap-y-1 px-3 py-3.5 text-left text-[13px] [border-radius:inherit] @min-[460px]:grid-cols-[minmax(0,1fr)_6rem_6.5rem_auto] @min-[460px]:px-4',
                open ? 'bg-accent/10 text-accent' : 'text-text hover:bg-hover',
              )}>
                <span className="font-semibold">{protocols[row.kind]}</span>
                <span className={cn('tabular-nums', busy && 'text-warning')}>
                  {row.port ? 'TCP ' + row.port : 'Авто'}
                  {busy && <span className="block text-xs">Порт занят</span>}
                </span>
                <span className="col-span-2 row-start-2 text-sub @min-[460px]:col-span-1 @min-[460px]:row-auto">
                  {row.group.length ? accessCount(row.group.length) : 'Без доступов'}
                </span>
                <ChevronDown aria-hidden="true" size={16} className={cn('col-start-3 row-span-2 row-start-1 @min-[460px]:col-start-4 @min-[460px]:row-span-1', open && 'rotate-180')} />
              </button>
              {open && (!row.group.length && server.name !== 'main' && !server.sharedProxies
                ? <p className="px-4 py-3 text-[13px] text-warning">Чтобы заранее выбрать порт, обновите агент сервера.</p>
                : <PortSettings row={row} close={() => setOpened(undefined)} saved={() => {
                    setSaved(row.kind)
                    setOpened(current => current === id ? undefined : current)
                  }} />)}
            </div>
          )
        })}
      </div>
      {saved && <p role="status" className="mt-3 text-[13px] text-success">Настройки {protocols[saved]} сохранены</p>}
    </div>
  )
}

function PortSettings({ row, close, saved }: { row: PortRow, close: () => void, saved: () => void }) {
  const qc = useQueryClient()
  const [port, setPort] = useState(row.port ? String(row.port) : '')
  const [auto, setAuto] = useState(row.autoFirewall)
  const [members] = useState(() => new Set(row.group.map(p => p.id)))
  const groupSize = members.size
  const changedGroup = groupSize !== row.group.length || row.group.some(p => !members.has(p.id))
  const locked = row.group.some(p => p.enabled && !['busy', 'expired', 'limit', 'disabled'].includes(p.state))
  const nextPort = locked ? row.port : Number(port)
  const dirty = nextPort !== row.port || auto !== row.autoFirewall
  const save = useMutation({
    mutationFn: saveProxyPort,
    onSuccess: saved,
    onSettled: () => Promise.all([
      qc.invalidateQueries({ queryKey: ['proxies'] }),
      qc.invalidateQueries({ queryKey: ['proxy-ports'] }),
    ]),
  })
  const alternative = (save.error instanceof ApiError && save.error.suggestedPort)
    || row.group.find(p => p.state === 'busy' && p.alternative)?.alternative

  function changePort(value: string) {
    setPort(value)
    save.reset()
  }

  return (
    <form className="grid grid-cols-1 gap-4 px-3 py-4 text-[13px] text-sub sm:px-4" onSubmit={e => {
      e.preventDefault()
      if (!dirty || changedGroup || save.isPending) return
      save.mutate({
        serverId: row.serverId, kind: row.kind, port: nextPort, autoFirewall: auto,
        previousPort: groupSize ? row.port : 0, groupSize,
      })
    }}>
      {!!row.group.length && <div className="rounded-lg bg-elevated p-3">
        <Link className="text-link" to={'/proxies?server=' + row.serverId + '&port=' + row.port}>
          Доступы на TCP {row.port}<ArrowUpRight size={15}/>
        </Link>
        <p className="mt-1 [overflow-wrap:anywhere]">
          {row.group.slice(0, 3).map(p => p.name).join(', ')}
          {row.group.length > 3 && ' и ещё ' + (row.group.length - 3)}
        </p>
        {row.group.length > 1 && <p className="mt-1.5 text-warning">Изменения затронут все доступы на порту ({row.group.length}). Ключи и лимиты останутся прежними.</p>}
      </div>}
      <div>
        <Input id="proxy-port" type="number" label="Порт TCP" min={1024} max={65535}
          required={groupSize > 0} placeholder="Авто" value={locked ? row.port : port}
          disabled={locked || save.isPending} onChange={e => changePort(e.target.value)} />
        <p className="mt-2">{locked
          ? 'Чтобы сменить порт, отключите активные доступы по ссылке выше.'
          : groupSize ? 'После смены порта обновите настройки в приложениях.' : 'Оставьте поле пустым для автоматического выбора порта.'}</p>
        {!locked && !!alternative && nextPort !== alternative && (
          <Button className="mt-2" size="sm" type="button" variant="outline" disabled={save.isPending}
            onClick={() => changePort(String(alternative))}>Выбрать TCP {alternative}</Button>
        )}
      </div>
      <div className="border-t border-line pt-4">
        <div className="flex items-center justify-between gap-3 text-text">
          Настраивать фаервол автоматически
          <Switch className="shrink-0" label="Настраивать фаервол автоматически" checked={auto}
            disabled={save.isPending} onCheckedChange={setAuto} />
        </div>
        <p className="mt-2">{auto
          ? 'Панель разрешит подключения со всех IP в активном UFW или firewalld и уберёт своё правило после остановки последнего доступа. Ограничения хостинга сохраняются.'
          : 'Панель уберёт своё правило. Для подключения откройте порт вручную.'}</p>
      </div>
      {changedGroup && <p role="alert" className="text-warning">Состав группы изменился. Откройте настройки заново.</p>}
      {save.error && <p role="alert" className="text-danger">{save.error.message}</p>}
      <div className="flex flex-wrap justify-end gap-3">
        <Button type="button" size="sm" variant="outline" disabled={save.isPending} onClick={close}>Отмена</Button>
        <Button type="submit" size="sm" loading={save.isPending} disabled={!dirty || changedGroup || save.isPending}>Сохранить</Button>
      </div>
    </form>
  )
}
