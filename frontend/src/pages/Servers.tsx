import { RefreshStatus } from '@/components/RefreshStatus'
import { useState, useEffect, useRef } from 'react'
import { useQuery, useQueryClient, useMutation } from '@tanstack/react-query'
import { useSearchParams } from 'react-router-dom'
import { Server, ChevronDown, ChevronUp, Copy, Check, ScrollText, RefreshCw, Upload, Pencil, Terminal, LayoutList, Cable } from 'lucide-react'
import { getServers, getServerLogs, pushNodeUpdate, updateServerName } from '@/api/servers'
import { getPanelLogs } from '@/api/logs'
import { issueNodeInvite } from '@/api/settings'
import { Input } from '@/components/ui/input'
import { HYSTERIA_SECTIONS, ServerHysteriaSettings, type HysteriaSection } from '@/components/ServerHysteriaSettings'
import { ServerProxyPorts } from '@/components/ServerProxyPorts'
import { LogLine } from '@/components/LogLine'
import { Card, CardContent } from '@/components/ui/card'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Dialog } from '@/components/ui/dialog'
import { cn, copyToClipboard } from '@/lib/utils'
import type { Server as ServerType, ServerRole } from '@/types'

const ROLE_RU: Record<ServerRole, string> = {
  main:       'Главный',
  node1:      'Узел 1',
  node2:      'Узел 2',
  main_node1: 'Главный + Узел 1',
}
const ROLE_COLOR: Record<ServerRole, 'default' | 'success' | 'warning' | 'muted'> = {
  main:       'default',
  node1:      'success',
  node2:      'warning',
  main_node1: 'default',
}

const ICON_BOX = {
  background: 'rgba(255,255,255,0.05)',
  boxShadow: '0 0 0 1px rgba(255,255,255,0.08)',
}

const CARD_BOX = {
  background: 'linear-gradient(180deg, #18181e 0%, #141418 100%)',
  boxShadow: '0 0 0 1px rgba(255,255,255,0.07), 0 1px 2px rgba(0,0,0,0.4), 0 4px 16px rgba(0,0,0,0.25)',
}

function ConnectionBadge({ server }: { server: ServerType }) {
  switch (server.connectionStatus) {
    case 'online': return <Badge dot variant="success">В сети</Badge>
    case 'delayed': return <Badge dot variant="warning">Задержка связи</Badge>
    case 'offline': return <Badge dot variant="danger">Офлайн</Badge>
    default: return <Badge dot variant="muted">Нет данных</Badge>
  }
}

export function Servers() {
  const qc = useQueryClient()
  const { data: servers = [], isFetching, isError } = useQuery({
    queryKey: ['servers'],
    queryFn: getServers,
    placeholderData: [],
    refetchInterval: 10_000,
  })

  const isEmpty = servers.length === 0
  const [connectOpen, setConnectOpen] = useState(isEmpty)
  const [params, setParams] = useSearchParams()
  const selected = servers.find(s => s.id === Number(params.get('server'))) ?? null
  const showLogs = params.get('tab') === 'logs'
  const detailServer = showLogs ? null : selected
  const proxyPort = params.get('tab') === 'proxies' ? Number(params.get('port')) || 0 : undefined
  const [updateMsg, setUpdateMsg] = useState('')

  function selectServer(id?: number, tab?: 'logs') {
    const next = new URLSearchParams(params)
    if (id) next.set('server', String(id))
    else next.delete('server')
    if (tab) next.set('tab', tab)
    else next.delete('tab')
    next.delete('port')
    setParams(next, { replace: true })
  }

  const pushMut = useMutation({
    mutationFn: pushNodeUpdate,
    onSuccess: (res) => {
      setUpdateMsg(`Агенты получат ${res.version} при следующей синхронизации`)
      setTimeout(() => setUpdateMsg(''), 6000)
      setTimeout(() => qc.invalidateQueries({ queryKey: ['servers'] }), 15_000)
    },
  })

  const mainVersion = servers.find(s => s.role === 'main' || s.role === 'main_node1')?.panelVersion
  const nodes = servers.filter(s => s.role !== 'main' && s.role !== 'main_node1')

  const differing = nodes.filter(s => s.panelVersion && mainVersion && s.panelVersion !== mainVersion).length
  const unknown = nodes.filter(s => !s.panelVersion).length

  return (
    <div className="min-h-screen" style={{ padding: '40px 48px' }}>
      {pushMut.error && <p role="alert" className="mb-4 text-sm text-warning">{pushMut.error.message}</p>}
      {isError && <p role="alert" className="mb-4 text-sm text-warning">Не удалось обновить статусы серверов.</p>}
      <div className="flex flex-wrap gap-3 items-center justify-between" style={{ marginBottom: 28 }}>
        <div>
          <h1 className="text-[22px] font-semibold text-text" style={{ letterSpacing: '-0.02em' }}>Серверы</h1>
          {mainVersion && <div className="mt-1.5 flex flex-wrap gap-x-3 text-[13px] text-sub">
            <span>Main · {mainVersion}</span>
            {differing > 0 && <span>Другая версия агента · {differing}</span>}
            {unknown > 0 && <span>Версия неизвестна · {unknown}</span>}
            {nodes.length > 0 && !differing && !unknown && <span>Все ноды на той же версии</span>}
          </div>}
          {nodes.length > 0 && <p className="mt-2 text-[13px] text-sub">Интерфейс работает на Main. Для изменений только в интерфейсе обновлять агенты не нужно.</p>}
        </div>
        <div className="flex items-center gap-2">
          {nodes.length > 0 && (
            <div className="flex items-center gap-2">
              {updateMsg && <span className="text-[12px] text-success">{updateMsg}</span>}
              <Button
                variant="outline" size="sm"
                loading={pushMut.isPending}
                onClick={() => pushMut.mutate()}
              >
                <Upload className="w-3.5 h-3.5" /> Обновить агенты
              </Button>
            </div>
          )}
          <Button
            variant="outline" size="sm"
            loading={isFetching}
            onClick={() => qc.invalidateQueries({ queryKey: ['servers'] })}
          >
            <RefreshCw className="w-3.5 h-3.5" /> Обновить
          </Button>
        </div>
      </div>

      <ConnectNodeBlock
        open={connectOpen}
        onToggle={() => setConnectOpen(o => !o)}
        servers={servers}
      />

      <div style={{ marginTop: 24 }}>
        {servers.length === 0 ? (
          <div className="rounded-2xl py-16 text-center" style={CARD_BOX}>
            <div className="w-12 h-12 rounded-2xl flex items-center justify-center mx-auto mb-4" style={ICON_BOX}>
              <Server className="w-6 h-6 text-dim" strokeWidth={1.5} />
            </div>
            <p className="text-[15px] font-medium text-sub">Серверы не настроены</p>
            <p className="text-[13px] text-dim" style={{ marginTop: 6 }}>Используйте блок выше чтобы добавить первый узел</p>
          </div>
        ) : (
          <div className="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-3 gap-5">
            {servers.map(server => {
              const label = server.displayName || server.name
              return (
                <Card key={server.id}
                  className="cursor-pointer hover:ring-1 hover:ring-white/10 transition-all"
                  onClick={() => selectServer(server.id)}
                >
                  <CardContent className="pt-6">
                    <div className="flex items-start justify-between mb-5">
                      <div className="flex items-center gap-3">
                        <div className="w-9 h-9 rounded-xl flex items-center justify-center" style={ICON_BOX}>
                          <Server className="w-4 h-4 text-sub" strokeWidth={1.5} />
                        </div>
                        <div>
                          <span className="text-[15px] font-medium text-text">{label}</span>
                          {server.displayName && (
                            <p className="text-[11px] text-dim">{server.name}</p>
                          )}
                        </div>
                      </div>
                      <Badge variant={ROLE_COLOR[server.role]}>{ROLE_RU[server.role]}</Badge>
                    </div>

                    <div className="space-y-3">
                      <InfoRow label="IP адрес"  value={server.publicIp}      />
                      <InfoRow label="Порт"       value={`:${server.hy2Port}`} />
                      <InfoRow label={server.name === 'main' ? 'Версия панели' : 'Версия агента'} value={
                        <span className="text-text"
                          title={server.connectionStatus === 'offline' ? 'Последняя известная версия' : undefined}>
                          {server.panelVersion || 'Нет данных'}
                        </span>
                      } />
                      <InfoRow label="Hysteria2"  value={
                        <span className="flex items-center gap-1.5">
                          <span className={`w-1.5 h-1.5 rounded-full ${server.hy2Running ? 'bg-green-400' : 'bg-slate-500'}`} />
                          {server.hy2Version || '—'}
                        </span>
                      } />
                      <InfoRow label="Статус"     value={<ConnectionBadge server={server} />} />
                    </div>
                  </CardContent>
                </Card>
              )
            })}
          </div>
        )}
      </div>

      <ServerDetailDialog
        key={`${detailServer?.id}-${proxyPort}`}
        server={detailServer}
        initialProxyPort={proxyPort}
        onClose={() => selectServer()}
        onOpenLogs={s => selectServer(s.id, 'logs')}
        onRenamed={() => {
          qc.invalidateQueries({ queryKey: ['servers'] })
          qc.invalidateQueries({ queryKey: ['vpn-routes'] })
        }}
      />
      <ServerLogsDialog server={showLogs ? selected : null} onClose={() => selectServer()} />
    </div>
  )
}

// ── ServerDetailDialog ────────────────────────────────────────────────────────

function ServerDetailDialog({
  server, initialProxyPort, onClose, onOpenLogs, onRenamed,
}: {
  server: ServerType | null
  initialProxyPort?: number
  onClose: () => void
  onOpenLogs: (s: ServerType) => void
  onRenamed: () => void
}) {
  const [section, setSection] = useState<'overview' | 'proxies' | HysteriaSection>(initialProxyPort === undefined ? 'overview' : 'proxies')
  const [editName, setEditName] = useState(server?.displayName ?? '')
  const [nameSaved, setNameSaved] = useState(false)

  const renameMut = useMutation({
    mutationFn: () => updateServerName(server!.id, editName),
    onSuccess: () => {
      onRenamed()
      setNameSaved(true)
      setTimeout(() => setNameSaved(false), 2000)
    },
  })

  if (!server) return null

  const sections = [
    { id: 'overview', label: 'Обзор', icon: LayoutList },
    { id: 'proxies', label: 'Порты прокси', icon: Cable },
    ...(server.role === 'main' ? [] : HYSTERIA_SECTIONS),
  ] as const

  return (
    <Dialog
      open={!!server}
      onClose={onClose}
      title={server.displayName || server.name}
      description={`${ROLE_RU[server.role]} · ${server.publicIp}`}
      className="max-w-[920px] max-h-[90dvh] overflow-y-auto md:h-[min(760px,90dvh)]"
    >
      <div className="mb-3 flex justify-end">
        {section === 'proxies'
          ? <RefreshStatus sources={['servers', 'proxies', 'proxy-ports']} probe />
          : <RefreshStatus sources={['servers', 'hysteria-status', 'server-acme', 'certificate-dns']} />}
      </div>
      <div className="grid gap-5 md:grid-cols-[174px_minmax(0,1fr)] md:gap-7">
        <nav aria-label="Разделы сервера" className="flex min-w-0 gap-1 overflow-x-auto border-b border-white/10 pb-2 md:sticky md:top-2 md:flex-col md:self-start md:overflow-visible md:border-b-0 md:border-r md:pb-0 md:pr-3">
          {sections.map(item => (
            <button
              key={item.id}
              type="button"
              aria-current={section === item.id ? 'true' : undefined}
              onClick={() => setSection(item.id)}
              className={cn('flex shrink-0 items-center gap-2.5 whitespace-nowrap rounded-lg px-3 py-2.5 text-left text-[13px] font-medium transition-colors focus-visible:outline-2 focus-visible:outline-accent',
                section === item.id ? 'bg-accent/15 text-[#c5bcff]' : 'text-sub hover:bg-white/[0.05] hover:text-text')}
            >
              <item.icon aria-hidden="true" className="h-4 w-4 shrink-0" />
              {item.label}
            </button>
          ))}
        </nav>
        <div className="min-w-0">
          {server.role !== 'main' && <ServerHysteriaSettings server={server} section={section === 'proxies' ? 'overview' : section} />}
          {section === 'proxies' && <ServerProxyPorts server={server} initialPort={initialProxyPort} />}
          {section === 'overview' && (
            <div className="space-y-5">
              {/* Переименование */}
              <div>
                <p className="text-[12px] text-dim mb-2">Пользовательское имя</p>
                <div className="flex gap-2">
                  <Input
                    placeholder={server.name}
                    value={editName}
                    onChange={e => setEditName(e.target.value)}
                    onKeyDown={e => e.key === 'Enter' && renameMut.mutate()}
                  />
                  <Button size="sm" loading={renameMut.isPending} onClick={() => renameMut.mutate()}>
                    {nameSaved ? <><Check className="w-3.5 h-3.5" /> Сохранено</> : <><Pencil className="w-3.5 h-3.5" /> Сохранить</>}
                  </Button>
                </div>
              </div>

              {renameMut.error && <p role="alert" className="text-sm text-danger">{renameMut.error.message}</p>}
              {/* Статус панели */}
              <div className="rounded-xl p-4 space-y-3" style={{ background: 'rgba(255,255,255,0.03)', boxShadow: '0 0 0 1px rgba(255,255,255,0.07)' }}>
                <p className="text-[12px] font-medium text-sub mb-3">Состояние</p>
                <InfoRow label="Панель" value={<ConnectionBadge server={server} />} />
                <InfoRow label="Hysteria2" value={
                  <span className="flex items-center gap-1.5">
                    <span className={`w-1.5 h-1.5 rounded-full ${server.hy2Running ? 'bg-green-400' : 'bg-slate-500'}`} />
                    <span className="text-[13px]">{server.hy2Running ? 'Работает' : 'Остановлен'}</span>
                  </span>
                } />
                {server.hy2Version && <InfoRow label="Версия Hysteria2" value={server.hy2Version} />}
                <InfoRow label={server.name === 'main' ? 'Версия панели' : 'Версия агента'} value={server.panelVersion || 'Нет данных'} />
              </div>

              {/* Сетевые параметры */}
              <div className="rounded-xl p-4 space-y-3" style={{ background: 'rgba(255,255,255,0.03)', boxShadow: '0 0 0 1px rgba(255,255,255,0.07)' }}>
                <p className="text-[12px] font-medium text-sub mb-3">Сеть</p>
                <InfoRow label="IP адрес" value={server.publicIp} />
                <InfoRow label="UDP порт" value={`:${server.hy2Port}`} />
                {server.lastSeenAt && (
                  <InfoRow label="Последний heartbeat" value={
                    <span className="text-[12px]">
                      {new Date(server.lastSeenAt).toLocaleTimeString('ru')}
                    </span>
                  } />
                )}
              </div>

              {/* Действия */}
              <Button variant="outline" size="sm" onClick={() => onOpenLogs(server)}>
                <ScrollText className="w-3.5 h-3.5" /> Логи
              </Button>
            </div>
          )}
        </div>
      </div>
    </Dialog>
  )
}

// ── ConnectNodeBlock ───────────────────────────────────────────────────────────

function ConnectNodeBlock({
  open, onToggle, servers,
}: {
  open: boolean
  onToggle: () => void
  servers: ServerType[]
}) {
  const invite = useMutation({ mutationFn: issueNodeInvite, gcTime: 0 })
  const [installed, setInstalled] = useState(false)
  const [selectedRole, setSelectedRole] = useState<'node2' | 'node1'>('node2')
  const [cascadeTarget, setCascadeTarget] = useState('@direct')
  const [panelUrl, setPanelUrl] = useState(() =>
    isRemotePanelUrl(window.location.origin) ? window.location.origin : '',
  )
  const nodeToken = open && invite.variables?.role === selectedRole && invite.variables.installed === installed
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
    <div className="rounded-2xl overflow-hidden" style={{
      background: 'linear-gradient(180deg, #18181e 0%, #141418 100%)',
      boxShadow: '0 0 0 1px rgba(255,255,255,0.07), 0 1px 2px rgba(0,0,0,0.4), 0 4px 16px rgba(0,0,0,0.25)',
    }}>
      {/* Заголовок */}
      <button
        onClick={() => { invite.reset(); onToggle() }}
        className="w-full flex items-center justify-between px-6 py-4 text-left hover:bg-white/[0.02] transition-colors"
      >
        <span className="text-[14px] font-medium text-sub">+ Подключить новый сервер</span>
        {open
          ? <ChevronUp className="w-4 h-4 text-dim" />
          : <ChevronDown className="w-4 h-4 text-dim" />
        }
      </button>

      {open && (
        <div className="px-6 pb-6" style={{ borderTop: '1px solid rgba(255,255,255,0.06)' }}>
          <div className="space-y-5 pt-5">

            {/* Выбор роли */}
            <div>
              <p className="text-[12px] text-dim mb-2">Роль нового сервера</p>
              <div className="flex gap-2">
                {(['node2', 'node1'] as const).map(role => (
                  <button
                    key={role}
                    onClick={() => { invite.reset(); setSelectedRole(role); setCascadeTarget('@direct') }}
                    className="px-4 py-1.5 rounded-lg text-[13px] font-medium transition-colors"
                    style={selectedRole === role ? {
                      background: 'rgba(255,255,255,0.12)',
                      color: 'var(--color-text, #f1f5f9)',
                      boxShadow: '0 0 0 1px rgba(255,255,255,0.15)',
                    } : {
                      background: 'rgba(255,255,255,0.04)',
                      color: 'var(--color-dim, #64748b)',
                      boxShadow: '0 0 0 1px rgba(255,255,255,0.06)',
                    }}
                  >
                    {role}
                  </button>
                ))}
              </div>
            </div>

            <label className="flex items-center gap-2 text-sm text-sub">
              <input type="checkbox" checked={installed} onChange={e => { invite.reset(); setInstalled(e.target.checked) }} />
              Нода уже установлена
            </label>
            {!installed && selectedRole === 'node1' && (
              <div>
                <label className="text-[12px] text-dim mb-2 block" htmlFor="new-node-cascade">Маршрут Node 1</label>
                <select
                  id="new-node-cascade"
                  value={cascadeTarget}
                  onChange={e => setCascadeTarget(e.target.value)}
                  className="w-full rounded-xl px-4 py-2.5 text-[13px] text-sub outline-none bg-white/[0.04]"
                >
                  <option value="@direct">Прямой выход (без Node 2)</option>
                  {node2Servers.length > 0 && <option value="">Через первую Node 2</option>}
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
                className="w-full rounded-xl px-4 py-2.5 text-[13px] text-sub outline-none bg-white/[0.04]"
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
        </div>
      )}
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
  const [copied, setCopied] = useState(false)

  const copy = () => {
    copyToClipboard(value).then(() => {
      setCopied(true)
      setTimeout(() => setCopied(false), 1800)
    })
  }

  return (
    <div
      className="flex items-start gap-3 rounded-xl px-4 py-3 cursor-pointer"
      style={{ background: 'rgba(255,255,255,0.04)', boxShadow: '0 0 0 1px rgba(255,255,255,0.08)' }}
      onClick={copy}
    >
      <span
        className="flex-1 text-[12px] text-sub break-all select-none"
        style={{ fontFamily: 'monospace', lineHeight: '1.7' }}
      >
        {value}
      </span>
      <button
        onClick={e => { e.stopPropagation(); copy() }}
        className="flex-shrink-0 mt-0.5 text-dim hover:text-sub transition-colors"
        title="Копировать"
      >
        {copied
          ? <Check className="w-4 h-4 text-green-400" />
          : <Copy className="w-4 h-4" />
        }
      </button>
    </div>
  )
}

// ── ServerLogsDialog ──────────────────────────────────────────────────────────

type LogSource = 'panel' | 'hysteria'

function ServerLogsDialog({ server, onClose }: { server: ServerType | null; onClose: () => void }) {
  const bottomRef = useRef<HTMLDivElement>(null)
  const isMain = server?.role === 'main' || server?.role === 'main_node1'
  const [source, setSource] = useState<LogSource>('hysteria')

  useEffect(() => {
    setSource('hysteria')
    // Скролл вниз только при открытии диалога или смене вкладки
    setTimeout(() => bottomRef.current?.scrollIntoView(), 50)
  }, [server?.id])

  useEffect(() => {
    bottomRef.current?.scrollIntoView()
  }, [source])

  const { data: hy2Data } = useQuery({
    queryKey: ['server-logs', server?.id],
    queryFn: () => getServerLogs(server!.id),
    enabled: !!server && source === 'hysteria',
    refetchInterval: 5_000,
  })

  const { data: panelData } = useQuery({
    queryKey: ['panel-logs-main'],
    queryFn: getPanelLogs,
    enabled: !!server && isMain && source === 'panel',
    refetchInterval: 5_000,
  })

  const lines = source === 'hysteria' ? (hy2Data?.lines ?? []) : (panelData?.lines ?? [])

  const tabs: { id: LogSource; label: string }[] = [
    { id: 'hysteria', label: 'Hysteria2' },
    ...(isMain ? [{ id: 'panel' as LogSource, label: 'Панель' }] : []),
  ]

  return (
    <Dialog
      open={!!server}
      onClose={onClose}
      title={`Логи — ${server?.displayName || server?.name || ''}`}
      description="обновляется каждые 5 сек"
      className="max-w-4xl"
    >
      <div className="mb-3 flex justify-end"><RefreshStatus sources={['server-logs', 'panel-logs-main']} /></div>
      {/* Табы */}
      {isMain && (
        <div className="flex gap-2" style={{ marginBottom: 12 }}>
          {tabs.map(tab => (
            <button
              key={tab.id}
              onClick={() => setSource(tab.id)}
              className="px-4 py-1.5 rounded-lg text-[13px] font-medium transition-colors"
              style={source === tab.id ? {
                background: 'rgba(124,111,247,0.15)',
                color: '#a5b4fc',
                boxShadow: '0 0 0 1px rgba(124,111,247,0.3)',
              } : {
                background: 'rgba(255,255,255,0.04)',
                color: 'var(--color-dim, #64748b)',
                boxShadow: '0 0 0 1px rgba(255,255,255,0.07)',
              }}
            >
              {tab.label}
            </button>
          ))}
          <span className="text-[12px] text-dim self-center ml-auto">{lines.length} строк</span>
        </div>
      )}

      {/* Терминал */}
      <div
        className="rounded-2xl overflow-hidden flex flex-col"
        style={{
          background: '#0d0d10',
          boxShadow: '0 0 0 1px rgba(255,255,255,0.07)',
          minHeight: 420,
        }}
      >
        {/* Шапка */}
        <div className="flex items-center gap-2 px-4 py-3" style={{ borderBottom: '1px solid rgba(255,255,255,0.06)' }}>
          <div className="w-3 h-3 rounded-full" style={{ background: '#ff5f57' }} />
          <div className="w-3 h-3 rounded-full" style={{ background: '#febc2e' }} />
          <div className="w-3 h-3 rounded-full" style={{ background: '#28c840' }} />
          <span className="text-[12px] text-dim ml-2 font-mono">
            {source === 'panel' ? 'hysteria2-panel' : 'hysteria2 server'}
          </span>
          <Terminal className="w-3.5 h-3.5 text-dim ml-auto" />
        </div>

        {/* Строки */}
        <div className="overflow-y-auto px-4 py-3" style={{ maxHeight: 480 }}>
          {lines.length === 0 ? (
            <p className="text-[13px] font-mono" style={{ color: '#4b5563' }}>
              {source === 'hysteria' && !isMain
                ? '— Логи появятся при следующем heartbeat (≤10 сек) —'
                : '— Нет данных —'}
            </p>
          ) : (
            lines.map((line, i) => <LogLine key={i} raw={line} />)
          )}
          <div ref={bottomRef} />
        </div>
      </div>
    </Dialog>
  )
}


// ── InfoRow ────────────────────────────────────────────────────────────────────

function InfoRow({ label, value }: { label: string; value: React.ReactNode }) {
  return (
    <div className="flex items-center justify-between">
      <span className="text-[13px] text-dim">{label}</span>
      <span className="text-[14px] text-sub font-medium ml-2 min-w-0 text-right [overflow-wrap:anywhere]">{value}</span>
    </div>
  )
}
