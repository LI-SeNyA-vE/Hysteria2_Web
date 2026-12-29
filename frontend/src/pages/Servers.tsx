import { useState } from 'react'
import { useQuery, useQueryClient, useMutation } from '@tanstack/react-query'
import { usePanelNavigate, type PanelDialogProps } from '@/lib/dialogNavigation'
import { PanelLink as Link } from '@/components/layout/PanelLink'
import { Copy, Check, ScrollText, Pencil, LayoutList, Cable, Plus, Search, ArrowRight } from 'lucide-react'
import { getServers, updateServerName } from '@/api/servers'
import { issueNodeInvite } from '@/api/settings'
import { Input } from '@/components/ui/input'
import { PageHeader } from '@/components/shared/PageHeader'
import { RefreshStatus } from '@/components/RefreshStatus'
import { ServerList, ConnectionBadge } from '@/components/ServerList'
import { ServerHysteriaSettings } from '@/components/ServerHysteriaSettings'
import { ServerProxyPorts } from '@/components/ServerProxyPorts'
import { HYSTERIA_SECTIONS } from '@/lib/serverSections'
import { LogViewer } from './Logs'
import { Button } from '@/components/ui/button'
import { Dialog } from '@/components/ui/dialog'
import { cn, copyToClipboard } from '@/lib/utils'
import { roles, isMain, serverTitle, serverLink } from '@/lib/network'
import type { Server as ServerType } from '@/types'

export function Servers() {
  const open = usePanelNavigate()
  const [search, setSearch] = useState('')
  const [role, setRole] = useState('')
  const query = useQuery({queryKey: ['servers'], queryFn: getServers, refetchInterval: 10000})
  const servers = query.data ?? []
  const current = query.isSuccess && query.fetchStatus !== 'paused'
  const visible = servers.filter(s => (!role || role === s.role || (role === 'node1' && s.role === 'main_node1')) &&
    [s.name, s.displayName, s.publicIp].join(' ').toLowerCase().includes(search.trim().toLowerCase()))

  return <div className="page">
    <PageHeader title="Серверы"
      description={current ? 'В сети ' + servers.filter(s => s.connectionStatus === 'online').length + ' из ' + servers.length + '. Настройки и логи доступны по имени сервера.' : undefined}
      action={<>
        <RefreshStatus sources={['servers']}/>
        <Button onClick={() => open('/servers?new=1')}><Plus size={16}/>Подключить сервер</Button>
      </>} />
    {!current && !query.isPending && <p className="notice text-warning" role="alert">Статусы не обновились. Данные могут быть устаревшими.</p>}
    <div className="surface">
      <div className="p-4 flex flex-wrap gap-3 items-center justify-between border-b border-line">
        <div className="relative grow max-w-sm">
          <Search size={16} className="absolute left-3 top-3 text-dim"/>
          <Input type="search" className="pl-9" placeholder="Название или IP" aria-label="Поиск сервера" value={search} onChange={e => setSearch(e.target.value)}/>
        </div>
        <select aria-label="Роль сервера" className="control" value={role} onChange={e => setRole(e.target.value)}>
          <option value="">Все роли</option><option value="node1">Входы VPN</option><option value="node2">Выходы VPN</option>
        </select>
      </div>
      {!!visible.length && <ServerList servers={visible} current={current} full/>}
      {!visible.length && <div className="p-8 text-center text-sub text-sm">
        {query.isPending ? 'Загружаем серверы…' : !current ? 'Нет данных' : !servers.length ? 'Подключите первый сервер, чтобы настроить VPN.' : 'Подходящих серверов нет'}
      </div>}
    </div>
    <div className="mt-4 flex flex-wrap gap-4">
      <Link to="/settings#updates" className="text-link">Версии и обновление агентов <ArrowRight size={14}/></Link>
      <Link to="/settings#node-domains" className="text-link">Сертификаты входных узлов <ArrowRight size={14}/></Link>
    </div>
  </div>
}

export function ServerDialog({ params, close }: PanelDialogProps) {
  const query = useQuery({ queryKey: ['servers'], queryFn: getServers, refetchInterval: 10000 })
  const servers = query.data ?? []
  if (params.get('new') === '1') return <Dialog open title="Подключить сервер" onClose={close} className="max-w-xl">
    <ConnectNodeBlock servers={servers}/>
  </Dialog>
  const server = servers.find(s => s.id === Number(params.get('server')))
  const current = query.isSuccess && query.fetchStatus !== 'paused'
  if (!server) return <Dialog open title="Сервер" onClose={close}>
    {current ? 'Сервер не найден. Выберите другой сервер.' : query.isPending && query.fetchStatus !== 'paused'
      ? 'Загружаем сервер…' : 'Нет связи с панелью.'}
  </Dialog>
  if (params.get('tab') === 'logs') return <Dialog open title={'Логи · ' + serverTitle(server)} onClose={close} className="max-w-5xl">
    <LogViewer key={server.id} embedded server={server} initial={server.role === 'main' ? 'panel' : 'hysteria'}/>
  </Dialog>
  return <ServerDetailDialog key={server.id} server={server} current={current} params={params} onClose={close}/>
}

function ServerDetailDialog({ server, onClose, current, params }: {
  server: ServerType, onClose: () => void, current: boolean, params: URLSearchParams
}) {
  const open = usePanelNavigate()
  const qc = useQueryClient()
  const [editName, setEditName] = useState(server.displayName ?? '')
  const rename = useMutation({
    mutationFn: () => updateServerName(server.id, editName.trim()),
    onSuccess: () => {
      for (const key of ['servers', 'vpn-routes']) void qc.invalidateQueries({ queryKey: [key] })
    },
  })
  const sections = [
    { id: 'overview', label: 'Обзор', icon: LayoutList },
    ...(server.role === 'main' ? [] : HYSTERIA_SECTIONS),
    { id: 'proxies', label: 'Порты прокси', icon: Cable },
    { id: 'logs', label: 'Логи', icon: ScrollText },
  ] as const
  const section = sections.find(s => s.id === params.get('tab'))?.id ?? 'overview'
  const vpn = current && server.connectionStatus === 'online'
  return <Dialog open title={serverTitle(server)} description={roles[server.role] + ' · ' + server.publicIp}
    className="max-w-[940px] md:h-[min(740px,92dvh)]" onClose={onClose}>
    <div className="grid gap-5 md:grid-cols-[176px_minmax(0,1fr)] md:gap-6">
      <nav aria-label="Разделы сервера" className="grid grid-cols-2 gap-1 min-w-0 md:sticky md:top-4 md:grid-cols-1 md:self-start">
        {sections.map(item => <button key={item.id} type="button" aria-current={section === item.id ? 'true' : undefined}
          onClick={() => open(serverLink(server.id, item.id))}
          className={cn('flex min-w-0 items-center gap-2 rounded-lg px-2.5 py-2.5 text-left text-[13px] font-medium',
            section === item.id ? 'bg-active text-accent' : 'text-sub hover:bg-hover hover:text-text')}>
          <item.icon aria-hidden className="size-4 shrink-0"/>{item.label}
        </button>)}
      </nav>
      <div className="min-w-0">
        <div className="mb-4 flex justify-end">
          {section === 'proxies' ? <RefreshStatus sources={['servers', 'proxies', 'proxy-ports']} probe/>
            : <RefreshStatus sources={['servers', 'hysteria-status', 'server-acme', 'certificate-dns']}/>}
        </div>
        {!current && <p className="notice text-warning">Нет свежих данных сервера.</p>}
        {server.role !== 'main' && <ServerHysteriaSettings server={server} section={section === 'proxies' || section === 'logs' ? 'overview' : section}/>}
        {section === 'proxies' && <ServerProxyPorts server={server} initialPort={Number(params.get('port')) || 0}/>}
        {section === 'overview' && <div className="space-y-5">
          <form onSubmit={e => { e.preventDefault(); if (!rename.isPending) rename.mutate() }} className="flex items-end gap-2">
            <Input label="Отображаемое имя" placeholder={server.name} value={editName}
              onChange={e => { setEditName(e.target.value); rename.reset() }}/>
            <Button className="shrink-0" type="submit" disabled={editName.trim() === server.displayName} loading={rename.isPending}>
              {rename.isSuccess ? <><Check size={15}/>Сохранено</> : <><Pencil size={15}/>Сохранить</>}
            </Button>
          </form>
          {rename.error && <p role="alert" className="text-sm text-danger">{rename.error.message}</p>}
          <div className="rounded-xl p-4 space-y-3 bg-elevated">
            <InfoRow label={isMain(server) ? 'Панель' : 'Агент'} value={<ConnectionBadge server={server} current={current} />} />
            <InfoRow label={isMain(server) ? 'Версия панели' : 'Версия агента'} value={server.panelVersion || 'Нет данных'} />
            {!isMain(server) && <InfoRow label="Последний отчёт" value={server.lastSeenAt ? new Date(server.lastSeenAt).toLocaleString('ru') : 'Отчётов нет'}/>}
            <InfoRow label="IP-адрес" value={server.publicIp || '—'} />
            {server.role !== 'main' && <>
              <InfoRow label="Служба VPN" value={!vpn ? 'Нет данных' : server.hy2Running ? 'Работает' : 'Остановлена'} />
              <InfoRow label="Версия Hysteria2" value={server.hy2Version || '—'} />
              <InfoRow label="Порт UDP" value={server.hy2Port || '—'} />
            </>}
          </div>
          <div className="flex flex-wrap gap-4">
            <Link className="text-link" to={serverLink(server.id, 'logs')}><ScrollText size={15}/>Открыть логи</Link>
            {isMain(server) && <Link className="text-link" to="/settings">Настройки панели <ArrowRight size={14}/></Link>}
          </div>
        </div>}
      </div>
    </div>
  </Dialog>
}

function ConnectNodeBlock({ servers }: { servers: ServerType[] }) {
  const invite = useMutation({ mutationFn: issueNodeInvite, gcTime: 0 })
  const [installed, setInstalled] = useState(false)
  const [selectedRole, setSelectedRole] = useState<'node2' | 'node1'>('node2')
  const [cascadeTarget, setCascadeTarget] = useState('@direct')
  const [panelUrl, setPanelUrl] = useState(() =>
    isRemotePanelUrl(window.location.origin) ? window.location.origin : '',
  )
  const nodeToken = invite.variables?.role === selectedRole && invite.variables.installed === installed
    ? invite.data?.token : undefined
  const origin = isRemotePanelUrl(panelUrl) ? new URL(panelUrl.trim()).origin : ''
  const node2Servers = servers.filter(s => s.role === 'node2')

  const INSTALL_URL = 'https://github.com/LI-SeNyA-vE/Hysteria2_Web/releases/latest/download/install.sh'
  const quote = (value: string) => "'" + value.replace(/'/g, "'\\''") + "'"
  const envParts = [
    `PANEL_ROLE=${selectedRole}`,
    `PANEL_MAIN_URL=${quote(origin)}`,
    'PANEL_NODE_TOKEN="$key"',
    selectedRole === 'node1' && cascadeTarget ? `PANEL_CASCADE_TARGET=${quote(cascadeTarget)}` : null,
  ].filter(Boolean).join(' ')
  const script = [
    'set -eo pipefail',
    'if [[ -e /opt/hysteria2-panel/panel.yaml || -e /opt/hysteria2-panel/panel || -e /etc/systemd/system/hysteria2-panel.service ]]; then echo "Панель уже установлена" >&2; exit 1; fi',
    `key=$(curl -fsS -X POST -H ${quote('X-Node-Invite: ' + nodeToken)} ${quote(origin + '/api/node/exchange')})`,
    '[[ "$key" == node_* ]]',
    `curl -fsSL --proto =https ${INSTALL_URL} | env ${envParts} bash`,
  ].join('; ')
  const installCmd = `sudo bash -c ${quote(script)}`

  return (
    <div className="space-y-5">

      {/* Выбор роли */}
      <div>
        <p className="text-[12px] text-dim mb-2">Роль нового сервера</p>
        <div className="flex gap-2">
          {(['node2', 'node1'] as const).map(role => (
            <button
              key={role}
              onClick={() => { invite.reset(); setSelectedRole(role); setCascadeTarget('@direct') }}
              aria-pressed={selectedRole === role}
              className="rounded-lg px-3 py-2 text-sm text-sub bg-elevated aria-pressed:bg-active aria-pressed:text-accent"
            >
              {role === 'node1' ? 'Вход · Узел 1' : 'Выход · Узел 2'}
            </button>
          ))}
        </div>
      </div>

      <label className="flex items-center gap-2 text-sm text-sub">
        <input type="checkbox" checked={installed} onChange={e => { invite.reset(); setInstalled(e.target.checked) }} />
        Агент уже установлен
      </label>
      {!installed && selectedRole === 'node1' && (
        <div>
          <label className="text-[12px] text-dim mb-2 block" htmlFor="new-node-cascade">Маршрут входного узла</label>
          <select
            id="new-node-cascade"
            value={cascadeTarget}
            onChange={e => setCascadeTarget(e.target.value)}
            className="w-full control"
          >
            <option value="@direct">Прямой выход (без выходного узла)</option>
            {node2Servers.length > 0 && <option value="">Через первый выходной узел</option>}
            {node2Servers.map(s => (
              <option key={s.id} value={s.name}>Через {s.name} ({s.publicIp})</option>
            ))}
          </select>
        </div>
      )}

      <div>
        <label className="text-[12px] text-dim mb-2 block" htmlFor="new-node-panel-url">
          Адрес главной панели, доступный новому серверу
        </label>
        <input
          id="new-node-panel-url"
          type="url"
          value={panelUrl}
          onChange={e => { invite.reset(); setPanelUrl(e.target.value) }}
          placeholder="https://panel.example.com"
          className="w-full control"
        />
        {!isRemotePanelUrl(panelUrl) && (
          <p className="mt-2 text-[12px] text-dim">Укажи HTTPS-адрес Main без пути. Localhost и локальный SSH-туннель здесь не подходят.</p>
        )}
      </div>

      <div className="space-y-3">
        <Button size="sm" disabled={!origin || invite.isPending} loading={invite.isPending}
          onClick={() => invite.mutate({ role: selectedRole, installed })}>
          {installed ? 'Получить ключ' : 'Создать одноразовую команду'}
        </Button>
        {invite.error && <p role="alert" className="text-sm text-danger">{invite.error.message}</p>}
        {nodeToken && origin && <>
          <p className="text-[13px] text-sub">
            {installed
              ? 'В течение 15 минут замени main.token в /opt/hysteria2-panel/panel.yaml на этот ключ. Проверь main.url и перезапусти hysteria2-panel. Ключ закрепится за первой зарегистрированной нодой.'
              : 'Выполни команду в течение 15 минут на новом сервере. После обмена приглашения понадобится новая команда для повторной попытки.'}
          </p>
          <CopyField value={installed ? nodeToken : installCmd} />
        </>}
      </div>
    </div>
  )
}

function isRemotePanelUrl(value: string) {
  try {
    const url = new URL(value.trim())
    const host = url.hostname.replace(/\.$/, '')
    return url.protocol === 'https:' && url.pathname === '/'
      && !url.username && !url.password && !url.search && !url.hash
      && host !== 'localhost' && !host.endsWith('.localhost')
      && !host.startsWith('127.') && host !== '[::1]' && host !== '0.0.0.0' && host !== '[::]'
  } catch {
    return false
  }
}

// ── CopyField ──────────────────────────────────────────────────────────────────

function CopyField({ value }: { value: string }) {
  const [failed, setFailed] = useState(false)
  const [copied, setCopied] = useState(false)

  const copy = () => {
    copyToClipboard(value).then(() => {
      setFailed(false)
      setCopied(true)
      setTimeout(() => setCopied(false), 1800)
    }, () => setFailed(true))
  }

  return (
    <div
      className="flex items-start gap-3 rounded-xl px-4 py-3 cursor-pointer bg-elevated"
      onClick={copy}
    >
      <span
        className="flex-1 text-[12px] text-sub break-all select-all"
        style={{ fontFamily: 'monospace', lineHeight: '1.7' }}
      >
        {value}{failed && <span role="alert"> Не удалось скопировать. Выделите текст вручную.</span>}
      </span>
      <button
        onClick={e => { e.stopPropagation(); copy() }}
        className="flex-shrink-0 mt-0.5 text-dim hover:text-sub transition-colors"
        title="Копировать"
      >
        {copied
          ? <Check className="w-4 h-4 text-success" />
          : <Copy className="w-4 h-4" />
        }
      </button>
    </div>
  )
}

function InfoRow({ label, value }: { label: string; value: React.ReactNode }) {
  return (
    <div className="flex items-center justify-between">
      <span className="text-[13px] text-dim">{label}</span>
      <span className="text-[14px] text-sub font-medium ml-2 min-w-0 text-right [overflow-wrap:anywhere]">{value}</span>
    </div>
  )
}
