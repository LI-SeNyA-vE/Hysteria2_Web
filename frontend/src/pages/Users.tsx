import { RefreshStatus } from '@/components/RefreshStatus'
import { useState } from 'react'
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { Plus, Pencil, Trash2, QrCode, Copy, Check, Users as UsersIcon, Search } from 'lucide-react'
import { QRCodeSVG } from 'qrcode.react'
import { getUsers, updateUser, createUser, deleteUser, toggleUser, getUserConnection } from '@/api/users'
import { getServers } from '@/api/servers'
import { Button } from '@/components/ui/button'
import { Badge } from '@/components/ui/badge'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { Progress } from '@/components/ui/progress'
import { Dialog } from '@/components/ui/dialog'
import { formatBytes, copyToClipboard } from '@/lib/utils'
import type { CreateUserRequest, Server, User } from '@/types'

const TABLE_BOX = {
  borderRadius: 16,
  boxShadow: '0 0 0 1px rgba(255,255,255,0.07), 0 1px 2px rgba(0,0,0,0.4), 0 4px 16px rgba(0,0,0,0.25)',
  background: 'linear-gradient(180deg, #18181e 0%, #141418 100%)',
}

export function Users() {
  const qc = useQueryClient()
  const [search, setSearch]         = useState('')
  const [createOpen, setCreateOpen] = useState(false)
  const [editing, setEditing] = useState<User | null>(null)
  const [qrUser, setQrUser]         = useState<User | null>(null)
  const [copiedId, setCopiedId]     = useState<number | null>(null)
  const [uriCopied, setUriCopied]   = useState(false)

  const { data: users = [] }  = useQuery({ queryKey: ['users'],           queryFn: getUsers,           placeholderData: [] })
  const { data: servers = [], isPending: loadingServers, isError: serverError } = useQuery({ queryKey: ['servers'], queryFn: getServers })
  const vpnServers = servers.filter(server => server.role === 'main_node1' || server.role === 'node1')
  const assignedServer = (user: User) => user.serverId
    ? servers.find(s => s.id === user.serverId)
    : vpnServers.find(s => s.role === 'main_node1' && s.name === 'main')
  function serverLabel(user: User) {
    const server = assignedServer(user)
    if (server) return server.displayName || (server.name === 'main' ? 'Main' : server.name)
    if (loadingServers) return 'Загрузка…'
    if (serverError) return 'Ошибка загрузки'
    return user.serverId ? 'Сервер недоступен' : 'Не назначен'
  }
  const connection = useQuery({
    queryKey: ['user-connection', qrUser?.id],
    queryFn: () => getUserConnection(qrUser!.id),
    enabled: !!qrUser,
    staleTime: 0,
    gcTime: 0,
  })
  const copyMut = useMutation({
    mutationFn: async (id: number) => {
      const { uri } = await getUserConnection(id)
      await copyToClipboard(uri)
      return id
    },
    onSuccess: id => {
      setCopiedId(id)
      setTimeout(() => setCopiedId(null), 2000)
    },
  })

  const createMut = useMutation({
    mutationFn: createUser,
    onSuccess: () => { qc.invalidateQueries({ queryKey: ['users'] }); setCreateOpen(false) },
  })
  const deleteMut = useMutation({
    mutationFn: deleteUser,
    onSuccess: () => qc.invalidateQueries({ queryKey: ['users'] }),
  })
  const toggleMut = useMutation({
    mutationFn: ({ id, active }: { id: number; active: boolean }) => toggleUser(id, active),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['users'] }),
  })

  const term = search.trim().toLowerCase()
  const filtered = users.filter(u => {
    const server = assignedServer(u)
    return [u.name, server?.name, server?.displayName, server?.publicIp].some(value => value?.toLowerCase().includes(term))
  })

  const handleUriCopy = async (uri: string) => {
    await copyToClipboard(uri)
    setUriCopied(true)
    setTimeout(() => setUriCopied(false), 2000)
  }

  return (
    <div className="min-h-screen" style={{ padding: '40px 48px' }}>

      {/* Шапка */}
      <div className="flex items-center justify-between" style={{ marginBottom: 28 }}>
        <div>
          <h1 className="text-[22px] font-semibold text-text" style={{ letterSpacing: '-0.02em' }}>
            Пользователи
          </h1>
          <p className="text-[13px] text-dim" style={{ marginTop: 6 }}>{users.length} записей</p>
        </div>
        <div className="flex items-center flex-wrap gap-2">
          <RefreshStatus sources={['users', 'servers']} />
          <Button size="md" onClick={() => setCreateOpen(true)}>
          <Plus className="w-4 h-4" />
          Создать
        </Button>
        </div>
      </div>

      {/* Поиск */}
      <div className="relative" style={{ marginBottom: 20, maxWidth: 300 }}>
        <Search className="absolute left-3 top-1/2 -translate-y-1/2 w-4 h-4 text-dim pointer-events-none" />
        <Input placeholder="Имя, сервер или IP" value={search} onChange={e => setSearch(e.target.value)} className="pl-9" />
      </div>

      <div style={TABLE_BOX} className="overflow-x-auto">
        <table className="w-full border-collapse" style={{ borderRadius: 16 }}>
          <thead>
            <tr style={{ borderBottom: '1px solid rgba(255,255,255,0.07)' }}>
              <Th first>Пользователь</Th>
              <Th>Сервер ссылки</Th>
              <Th>Трафик</Th>
              <Th>Срок</Th>
              <Th>Статус</Th>
              <Th last><span /></Th>
            </tr>
          </thead>
          <tbody>
            {filtered.length === 0 ? (
              <tr>
                <td colSpan={6} style={{ borderRadius: '0 0 16px 16px' }}>
                  <div className="flex flex-col items-center py-20 gap-4">
                    <div
                      className="w-12 h-12 rounded-2xl flex items-center justify-center"
                      style={{ background: 'rgba(255,255,255,0.04)', boxShadow: '0 0 0 1px rgba(255,255,255,0.07)' }}
                    >
                      <UsersIcon className="w-6 h-6 text-dim" strokeWidth={1.5} />
                    </div>
                    <div className="text-center">
                      <p className="text-[15px] font-medium text-sub">
                        {search ? 'Ничего не найдено' : 'Пользователей нет'}
                      </p>
                      <p className="text-[13px] text-dim" style={{ marginTop: 6 }}>
                        {search ? 'Попробуйте другой запрос' : 'Нажмите «Создать» чтобы добавить'}
                      </p>
                    </div>
                  </div>
                </td>
              </tr>
            ) : (
              filtered.map((user, idx) => {
                const server = assignedServer(user)
                const pct = user.trafficLimitGb > 0
                  ? (user.trafficUsedGb / user.trafficLimitGb) * 100 : 0
                const expiry = user.expireAt ? new Date(user.expireAt) : null
                const isLast = idx === filtered.length - 1

                return (
                  <tr
                    key={user.id}
                    className="transition-colors duration-75"
                    style={{ borderBottom: isLast ? 'none' : '1px solid rgba(255,255,255,0.05)' }}
                    onMouseEnter={e => (e.currentTarget.style.background = 'rgba(255,255,255,0.025)')}
                    onMouseLeave={e => (e.currentTarget.style.background = '')}
                  >
                    <td
                      className="py-5 text-[14px] font-medium text-text"
                      style={{ paddingLeft: 28, paddingRight: 20, borderRadius: isLast ? '0 0 0 16px' : undefined }}
                    >
                      {user.name}
                    </td>
                    <td className="px-5 py-5 min-w-40 max-w-60 [overflow-wrap:anywhere]">
                      <div className="text-sm">{serverLabel(user)}</div>
                      {server && <div className="text-xs text-sub mt-1">
                        {server.role === 'main_node1' || server.role === 'node1' ? server.publicIp : 'Вход VPN недоступен'}
                      </div>}
                    </td>
                    <td className="px-5 py-5" style={{ minWidth: 190 }}>
                      <div className="text-[13px] text-dim" style={{ marginBottom: 8 }}>
                        {formatBytes(user.trafficUsedGb)}
                        <span style={{ margin: '0 6px', opacity: 0.4 }}>/</span>
                        {user.trafficLimitGb === 0 ? '∞' : formatBytes(user.trafficLimitGb)}
                      </div>
                      <Progress value={pct} />
                      {pct >= 100 && <Badge variant="danger">Лимит исчерпан</Badge>}
                    </td>
                    <td className="px-5 py-5">
                      {expiry && expiry.getTime() <= Date.now() && <Badge variant="danger">Истёк</Badge>}
                      <div className="text-[13px] text-sub">
                        {expiry ? expiry.toLocaleString('ru', { dateStyle: 'short', timeStyle: 'short' }) : 'Бессрочно'}
                      </div>
                    </td>
                    <td className="px-5 py-5">
                      <Switch
                        label={'Включить доступ для ' + user.name}
                        checked={user.isActive}
                        onCheckedChange={active => toggleMut.mutate({ id: user.id, active })}
                      />
                    </td>
                    <td
                      className="py-5"
                      style={{ paddingLeft: 8, paddingRight: 24, borderRadius: isLast ? '0 0 16px 0' : undefined }}
                    >
                      <div className="flex items-center gap-0.5 justify-end">
                        <Button variant="ghost" size="icon" title="Изменить лимит и срок" aria-label={'Изменить доступ для ' + user.name} onClick={() => setEditing(user)}>
                          <Pencil size={16} />
                        </Button>
                        <Button variant="ghost" size="icon" disabled={copyMut.isPending} onClick={() => copyMut.mutate(user.id)}>
                          {copiedId === user.id
                            ? <Check className="w-4 h-4 text-success" />
                            : <Copy className="w-4 h-4" />}
                        </Button>
                        <Button variant="ghost" size="icon" onClick={() => { setQrUser(user); setUriCopied(false) }}>
                          <QrCode className="w-4 h-4" />
                        </Button>
                        <Button
                          variant="ghost" size="icon"
                          onClick={() => deleteMut.mutate(user.id)}
                          loading={deleteMut.isPending}
                          className="hover:!text-danger"
                        >
                          <Trash2 className="w-4 h-4" />
                        </Button>
                      </div>
                    </td>
                  </tr>
                )
              })
            )}
          </tbody>
        </table>
      </div>

      {copyMut.isError && <p role="alert" className="mt-4 text-[13px] text-danger">{copyMut.error.message}</p>}
      {editing && <EditUserDialog user={editing} close={() => setEditing(null)} />}
      <CreateUserDialog
        servers={vpnServers}
        open={createOpen} onClose={() => setCreateOpen(false)}
        onSubmit={d => createMut.mutate(d)}
        loading={createMut.isPending} error={createMut.error?.message}
      />

      {/* QR-диалог */}
      <Dialog open={!!qrUser} onClose={() => setQrUser(null)} title="Подключение" description={qrUser ? qrUser.name + ' · ' + serverLabel(qrUser) : ''}>
        {qrUser && connection.isFetching && <p className="text-[13px] text-dim">Загружаем профиль…</p>}
        {qrUser && connection.isError && <p role="alert" className="text-[13px] text-danger">{connection.error.message}</p>}
        {qrUser && connection.data && !connection.isFetching && !connection.isError && (() => {
          const { uri } = connection.data
          return (
            <div className="space-y-4">
              {/* QR */}
              <div className="flex justify-center">
                <div className="p-4 rounded-2xl" style={{ background: '#fff' }}>
                  <QRCodeSVG value={uri} size={220} />
                </div>
              </div>

              {/* URI текст */}
              <div
                className="rounded-xl p-3 font-mono text-[11px] text-dim break-all leading-relaxed select-all"
                style={{ background: 'rgba(255,255,255,0.03)', boxShadow: '0 0 0 1px rgba(255,255,255,0.07)' }}
              >
                {uri}
              </div>

              {/* Кнопка копирования */}
              <Button className="w-full" onClick={() => handleUriCopy(uri)}>
                {uriCopied
                  ? <><Check className="w-4 h-4" /> Скопировано</>
                  : <><Copy className="w-4 h-4" /> Скопировать URI</>}
              </Button>
            </div>
          )
        })()}
      </Dialog>
    </div>
  )
}

function Th({ children, first, last }: { children: React.ReactNode; first?: boolean; last?: boolean }) {
  return (
    <th
      className="text-left text-[12px] font-semibold text-dim uppercase tracking-[0.07em]"
      style={{
        paddingTop: 16, paddingBottom: 16,
        paddingLeft: first ? 28 : 20,
        paddingRight: last ? 24 : 20,
        borderRadius: first ? '16px 0 0 0' : last ? '0 16px 0 0' : undefined,
      }}
    >
      {children}
    </th>
  )
}

function CreateUserDialog({ open, onClose, onSubmit, loading, error, servers }: {
  open: boolean; onClose: () => void
  onSubmit: (d: CreateUserRequest) => void
  loading: boolean; error?: string; servers: Server[]
}) {
  const [name, setName]     = useState('')
  const [traffic, setTraff] = useState('0')
  const [days, setDays]     = useState('')
  const [selectedServer, setSelectedServer] = useState(0)
  const serverId = servers.find(server => server.id === selectedServer)?.id ?? servers[0]?.id

  return (
    <Dialog open={open} onClose={onClose} title="Новый пользователь" description="Пароль генерируется автоматически">
      <div className="space-y-4">
        <Input label="Имя" placeholder="alice" value={name} onChange={e => setName(e.target.value)} />
        <Input
          label="Лимит трафика (ГБ, 0 = безлимит)"
          type="number" min="0" placeholder="0"
          value={traffic} onChange={e => setTraff(e.target.value)}
        />
        <Input
          label="Срок действия (дней, пусто = бессрочно)"
          type="number" min="1" placeholder="30"
          value={days} onChange={e => setDays(e.target.value)}
        />
        <label className="block text-[13px] text-sub">
          VPN-сервер
          <select className="mt-2 w-full rounded-xl bg-[#25252d] p-3" value={serverId ?? ''} onChange={event => setSelectedServer(Number(event.target.value))}>
            {!serverId && <option value="">Нет доступных серверов</option>}
            {servers.map(server => <option key={server.id} value={server.id}>{server.displayName || server.name} · {server.publicIp}</option>)}
          </select>
        </label>
        {error && <p className="text-[12px] text-danger">{error}</p>}
        <div className="flex gap-2 pt-1">
          <Button variant="outline" className="flex-1" onClick={onClose}>Отмена</Button>
          <Button className="flex-1" loading={loading} disabled={!name.trim() || !serverId}
            onClick={() => serverId && onSubmit({
              name: name.trim(),
              trafficLimitGb: parseFloat(traffic) || 0,
              expireDays: days ? parseInt(days) : null,
              serverId,
            })}>
            Создать
          </Button>
        </div>
      </div>
    </Dialog>
  )
}

function EditUserDialog({ user, close }: { user: User, close: () => void }) {
  const qc = useQueryClient()
  const date = user.expireAt ? new Date(user.expireAt) : null
  const initial = date ? new Date(date.getTime() - date.getTimezoneOffset() * 60000).toISOString().slice(0, 16) : ''
  const [until, setUntil] = useState(initial)
  const [limit, setLimit] = useState(String(user.trafficLimitGb))
  const changed = Number(limit) !== user.trafficLimitGb
  const save = useMutation({
    mutationFn: () => updateUser(user.id, {
      ...(changed && { trafficLimitGb: Number(limit) }),
      ...(until !== initial && { expireAt: until ? new Date(until).toISOString() : null }),
    }),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['users'] })
      qc.invalidateQueries({ queryKey: ['stats'] })
      close()
    },
  })
  const exhausted = Number(limit) > 0 && Number(limit) <= user.trafficUsedGb
  return <Dialog open title="Доступ к VPN" description={user.name} onClose={close} className="max-h-[90dvh] overflow-y-auto">
    <form className="grid gap-5 text-sm text-sub" onSubmit={e => { e.preventDefault(); save.mutate() }}>
      <Input id="quota" label="Лимит трафика, ГиБ" type="number" min="0" step="any" required
        value={limit} onChange={e => setLimit(e.target.value)}
        hint={'Использовано ' + formatBytes(user.trafficUsedGb) + '. Укажите 0 для безлимита.'} />
      <div>
        <Input id="expiry" label="Доступ до · местное время" type="datetime-local" className="[color-scheme:dark]"
          max="9999-12-31T23:59" value={until} onChange={e => setUntil(e.target.value)} />
        <button type="button" className="mt-2 text-[#a69efa] disabled:text-sub" disabled={!until} onClick={() => setUntil('')}>
          {until ? 'Снять ограничение по времени' : 'Бессрочно'}
        </button>
      </div>
      {(exhausted || Date.parse(until) <= Date.now()) && <p className="text-warning" role="alert">
        {exhausted ? 'Лимит уже исчерпан.' : 'Срок уже истёк.'} Доступ к VPN будет закрыт.
      </p>}
      <p>Ссылка подписки и расход трафика сохранятся.</p>
      {save.error && <p role="alert" className="text-danger">{save.error.message}</p>}
      <div className="flex justify-end gap-3">
        <Button type="button" variant="outline" onClick={close}>Отмена</Button>
        <Button type="submit" loading={save.isPending} disabled={save.isPending || (!changed && until === initial)}>Сохранить</Button>
      </div>
    </form>
  </Dialog>
}
