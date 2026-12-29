import { ChevronRight, Server as ServerIcon, ScrollText } from 'lucide-react'
import { PanelLink as Link } from '@/components/layout/PanelLink'
import { isMain, roles, serverLink, serverTitle } from '@/lib/network'
import type { Server } from '@/types'
import { Badge } from './ui/badge'

export function ConnectionBadge({ server, current = true }: { server: Server, current?: boolean }) {
  switch (current && server.connectionStatus) {
    case 'online': return <Badge dot variant="success">В сети</Badge>
    case 'delayed': return <Badge dot variant="warning">Задержка</Badge>
    case 'offline': return <Badge dot variant="danger">Нет связи</Badge>
    default: return <Badge dot variant="muted">Нет данных</Badge>
  }
}

export function ServerList({ servers, current, full = false }: { servers: Server[], current: boolean, full?: boolean }) {
  return <div className="@container divide-y divide-line">
    {servers.map(s => {
      const active = current && s.connectionStatus === 'online'
      const name = serverTitle(s)
      return <div key={s.id} className="server-row relative flex items-center gap-1 px-4 sm:px-5 py-3.5 last:rounded-b-2xl hover:bg-elevated">
        <Link to={serverLink(s.id)} className="grid grow min-w-0 items-center gap-x-3 gap-y-2 grid-cols-[minmax(0,1fr)_auto] @min-[580px]:grid-cols-[minmax(0,1.35fr)_1fr_1fr_auto]">
          <div className="flex items-center gap-3 min-w-0">
            <span className="hidden @min-[430px]:grid size-9 place-items-center shrink-0 rounded-[10px] bg-hover text-sub"><ServerIcon size={17}/></span>
            <div className="min-w-0">
              <h3 className="font-semibold text-sm truncate" title={name}>{name}</h3>
              <p className="text-xs text-sub truncate mt-1" title={s.publicIp}>{s.publicIp || 'Нет адреса'}</p>
              {full && s.displayName && s.displayName.toLowerCase() !== s.name.toLowerCase() && <p className="text-xs text-sub truncate">{s.name}</p>}
            </div>
          </div>
          <div className="text-[13px] min-w-0 @max-[580px]:row-start-2">
            {roles[s.role]}
            <p className="text-xs text-sub mt-1 break-all">{isMain(s) ? 'Панель' : 'Агент'} {s.panelVersion || '—'}</p>
          </div>
          <div className="text-[13px] @max-[580px]:row-start-2">
            {s.role === 'main' ? <span className="text-sub">Без VPN</span> : <>
              <span className={!active ? 'text-dim' : s.hy2Running ? 'text-success' : 'text-danger'}>
                {!active ? 'VPN · нет данных' : s.hy2Running ? 'VPN работает' : 'VPN остановлен'}
              </span>
              <p className="text-xs text-sub mt-1 break-all">Hysteria {s.hy2Version || '—'}{full && !!s.hy2Port && ' · UDP ' + s.hy2Port}</p>
            </>}
          </div>
          <div title={isMain(s) ? 'Связь с панелью' : 'Связь с агентом'} className="justify-self-start">
            <ConnectionBadge server={s} current={current} />
            {full && !isMain(s) && <p className="text-xs text-sub mt-1">{s.lastSeenAt ? new Date(s.lastSeenAt).toLocaleString('ru', { dateStyle: 'short', timeStyle: 'short' }) : 'Нет отчётов'}</p>}
          </div>
        </Link>
        {full && <Link to={serverLink(s.id, 'logs')} aria-label={'Логи ' + name} title="Логи" className="p-2 text-sub rounded-lg hover:text-accent hover:bg-hover"><ScrollText size={17}/></Link>}
        <Link to={serverLink(s.id)} tabIndex={-1} aria-hidden="true" className="p-1 text-dim"><ChevronRight size={16}/></Link>
      </div>
    })}
  </div>
}
