import { useEffect, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { usePanelNavigate, type PanelDialogProps } from '@/lib/dialogNavigation'
import { PanelLink as Link } from '@/components/layout/PanelLink'
import { useSearchParams } from 'react-router-dom'
import { Check, Copy, Pencil, Plus, QrCode, Trash2 } from 'lucide-react'
import { getUsers, createUser, deleteUser, toggleUser, getUserConnection } from '@/api/users'
import { getSubscriptions } from '@/api/subscriptions'
import { getServers } from '@/api/servers'
import { AccessBadge, AccessEmpty, AccessQR, AccessToolbar, ConfirmRemoval, EditUserDialog } from '@/components/AccessControls'
import { PageHeader } from '@/components/shared/PageHeader'
import { RefreshStatus } from '@/components/RefreshStatus'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { Progress } from '@/components/ui/progress'
import { Dialog } from '@/components/ui/dialog'
import { Select } from '@/components/ui/select'
import { isEntry, serverTitle as nameOf } from '@/lib/network'
import { accessState, expiresSoon } from '@/lib/access'
import { formatBytes, copyToClipboard } from '@/lib/utils'
import type { User } from '@/types'

const columns = '@min-[590px]:grid-cols-4 @min-[900px]:grid-cols-[1.2fr_1fr_1.2fr_1fr_1fr_192px] items-center gap-x-4 px-4 sm:px-5'
const caption = 'block mb-1 text-xs text-sub @min-[900px]:sr-only'
const filters = {
  '': 'Все статусы', active: 'С доступом', blocked: 'Без доступа', soon: 'Истекает в течение 7 дней',
  expired: 'Срок истёк', exhausted: 'Лимит исчерпан', disabled: 'Отключены',
}

export function Users() {
  const qc = useQueryClient()
  const [params, setParams] = useSearchParams()
  const open = usePanelNavigate()
  const scope = Number(params.get('user'))
  const requested = params.get('status') ?? ''
  const status = Object.hasOwn(filters, requested) ? requested : ''
  const query = params.get('q') ?? ''
  const [search, setSearch] = useState(query)
  useEffect(() => { setSearch(query) }, [query, scope])
  const [editing, setEditing] = useState<User>()
  const [removing, setRemoving] = useState<User>()
  const [qrUser, setQrUser] = useState<User>()
  const [copied, setCopied] = useState<number>()

  function setParam(key: string, value: string) {
    const next = new URLSearchParams(params)
    if (value) next.set(key, value)
    else next.delete(key)
    setParams(next, { replace: true })
  }
  function reset() {
    setSearch('')
    setParams({}, { replace: true })
  }

  const accounts = useQuery({ queryKey: ['users'], queryFn: getUsers, refetchInterval: 30000 })
  const nodes = useQuery({ queryKey: ['servers'], queryFn: getServers })
  const subscriptions = useQuery({ queryKey: ['subscriptions'], queryFn: getSubscriptions })
  const users = accounts.data ?? []
  const servers = nodes.data ?? []
  const vpnServers = servers.filter(isEntry)
  const byId = new Map(servers.map(server => [server.id, server]))
  const fallback = vpnServers.find(server => server.role === 'main_node1' && server.name === 'main')
  const assignedServer = (user: User) => user.serverId ? byId.get(user.serverId) : fallback
  const counts = new Map<number, number>()
  for (const sub of subscriptions.data ?? []) counts.set(sub.userId, (counts.get(sub.userId) ?? 0) + 1)

  const connection = useQuery({
    queryKey: ['user-connection', qrUser?.id], queryFn: () => getUserConnection(qrUser!.id),
    enabled: !!qrUser, staleTime: 0, gcTime: 0, retry: false,
  })
  const copy = useMutation({
    gcTime: 0,
    mutationFn: async (id: number) => {
      const { uri } = await getUserConnection(id)
      await copyToClipboard(uri)
      return id
    },
    onSuccess: id => {
      setCopied(id)
      setTimeout(() => setCopied(current => current === id ? undefined : current), 2000)
    },
  })
  const refresh = () => {
    void qc.invalidateQueries({ queryKey: ['users'] })
    void qc.invalidateQueries({ queryKey: ['stats'] })
  }
  const remove = useMutation({
    mutationFn: deleteUser,
    onSuccess: () => {
      refresh()
      void qc.invalidateQueries({ queryKey: ['subscriptions'] })
      void qc.invalidateQueries({ queryKey: ['vpn-routes'] })
      void qc.invalidateQueries({ queryKey: ['profile-pairs'] })
      if (scope) reset()
      setRemoving(undefined)
    },
  })
  const toggle = useMutation({
    mutationFn: ({ id, active }: { id: number, active: boolean }) => toggleUser(id, active),
    onSuccess: refresh,
  })
  const now = Date.now()
  const term = search.trim().toLowerCase()
  const visible = users.filter(u => {
    if (scope && u.id !== scope) return false
    const state = accessState(u, now)
    if (status === 'blocked') {
      if (state === 'active') return false
    } else if (status === 'soon') {
      if (!expiresSoon(u, now)) return false
    } else if (status && status !== state) return false
    const server = assignedServer(u)
    return [u.name, server?.name, server?.displayName, server?.publicIp].some(value => value?.toLowerCase().includes(term))
  }).reverse()
  const totalActive = users.filter(u => accessState(u, now) === 'active').length
  const userScope = scope ? users.find(u => u.id === scope)?.name || 'Пользователь №' + scope : undefined
  const qrServer = qrUser && assignedServer(qrUser)

  return <div className="page">
    <PageHeader title="Пользователи"
      description={accounts.data ? 'Всего ' + users.length + ' · С доступом к VPN ' + totalActive + ' · Без доступа ' + (users.length - totalActive) : undefined}
      action={<>
        <RefreshStatus sources={['users', 'servers', 'subscriptions']} />
        <Button onClick={() => open('/users?new=1')}><Plus size={16}/>Добавить пользователя</Button>
      </>} />

    {accounts.fetchStatus === 'paused' && <p role="alert" className="mb-4 text-sm text-warning">Нет связи с панелью. Статусы могут устареть.</p>}
    {accounts.isError && <p role="alert" className="mb-4 text-sm text-danger">Не удалось обновить список пользователей. {accounts.error.message}</p>}
    {nodes.isError && <p role="alert" className="mb-4 text-sm text-warning">Не удалось обновить серверы одиночных ссылок.</p>}
    {subscriptions.isError && <p role="alert" className="mb-4 text-sm text-warning">Не удалось обновить число подписок.</p>}
    <section className="surface @container" aria-label="Пользователи VPN">
      <AccessToolbar search={search} setSearch={setSearch} placeholder="Имя, сервер или IP" filter={status}
        setFilter={value => setParam('status', value)} options={filters} userScope={userScope} reset={reset} shown={visible.length} total={users.length} />
      {accounts.isPending ? <AccessEmpty message="Загружаем пользователей…" />
        : !visible.length ? accounts.data && (users.length
          ? <AccessEmpty message="По заданным условиям пользователей нет." />
          : <AccessEmpty message="Добавьте первого пользователя, чтобы выдать ссылку на VPN." />)
          : <div className="divide-y divide-line text-sm">
            <div className={'hidden @min-[900px]:grid bg-elevated text-xs font-medium text-sub py-3 ' + columns}>
              <span>Пользователь</span><span>Сервер ссылки</span><span>Трафик</span><span>Доступ до</span><span>Доступ к VPN</span>
              <span className="text-right">Действия</span>
            </div>
            {visible.map(user => {
              const server = assignedServer(user)
              const count = counts.get(user.id) ?? 0
              const limit = user.trafficLimitGb
              const expiry = user.expireAt && new Date(user.expireAt)
              const limited = expiry && expiry.getTime() <= now
              const copyBusy = copy.isPending && copy.variables === user.id
              return <article key={user.id} aria-label={user.name} className={'grid grid-cols-2 gap-y-4 py-4 [overflow-wrap:anywhere] hover:bg-hover/50 ' + columns}>
                <div className="flex items-center gap-2.5 min-w-0">
                  <span aria-hidden className="hidden @min-[590px]:grid place-items-center size-9 shrink-0 rounded-full bg-accent/10 text-accent font-semibold">
                    {Array.from(user.name.trim())[0]?.toUpperCase()}
                  </span>
                  <div className="min-w-0">
                    <h2 className="font-semibold">{user.name}</h2>
                    <Link className="mt-1 inline-block text-xs text-accent hover:underline"
                      to={'/subscriptions?user=' + user.id + (subscriptions.isSuccess && !count ? '&new=1' : '')}>
                      {subscriptions.isSuccess ? count ? 'Подписки · ' + count : 'Создать подписку' : 'Подписки'}
                    </Link>
                  </div>
                </div>
                <div>
                  <span className={caption}>Сервер ссылки</span>
                  {server ? <>
                    <Link to={'/servers?server=' + server.id} className="hover:text-accent hover:underline">{nameOf(server)}</Link>
                    <p className="mt-1 text-xs text-sub">{isEntry(server) ? server.publicIp : 'Вход VPN недоступен'}</p>
                  </> : <span className="text-sub">{nodes.isPending ? 'Загрузка…' : nodes.isError ? 'Нет данных' : user.serverId ? 'Недоступен' : 'Не назначен'}</span>}
                </div>
                <div className="text-[13px] tabular-nums">
                  <span className={caption}>Трафик</span>
                  <span>{formatBytes(user.trafficUsedGb)}</span>
                  <span className="text-sub"> / {limit ? formatBytes(limit) : <span title="Без лимита">∞</span>}</span>
                  {limit > 0 && <Progress className="mt-2 max-w-36" value={100 * user.trafficUsedGb / limit} />}
                </div>
                <div className="text-[13px]">
                  <span className={caption}>Доступ до</span>
                  {expiry && user.expireAt ? <time className={limited ? 'text-danger' : expiresSoon(user, now) ? 'text-warning' : undefined} dateTime={user.expireAt}>
                    {expiry.toLocaleDateString('ru')}
                    <span className="mt-1 block text-xs">{expiry.toLocaleTimeString('ru', { timeStyle: 'short' })}</span>
                  </time> : 'Бессрочно'}
                </div>
                <div className="col-span-2 @min-[440px]:col-span-1 @min-[590px]:col-span-2 @min-[900px]:col-span-1">
                  <span className={caption}>Доступ к VPN</span>
                  <AccessBadge user={user} />
                </div>
                <div className="col-span-2 @min-[440px]:col-span-1 @min-[590px]:col-span-2 @min-[900px]:col-span-1 flex items-center justify-end gap-2">
                  <Switch className="mr-auto @min-[440px]:mr-0 shrink-0" label={'Включить доступ для ' + user.name} checked={user.isActive} disabled={toggle.isPending || accounts.fetchStatus === 'paused'}
                    onCheckedChange={active => toggle.mutate({ id: user.id, active })} />
                  <div className="flex items-center">
                    <Button variant="ghost" size="icon" title="Изменить лимит и срок" aria-label={'Изменить доступ для ' + user.name} onClick={() => setEditing(user)}>
                      <Pencil size={16} />
                    </Button>
                    <Button variant="ghost" size="icon" title="Скопировать одиночную ссылку" aria-label={'Скопировать ссылку для ' + user.name}
                      disabled={copy.isPending} loading={copyBusy} onClick={() => copy.mutate(user.id)}>
                      {copied === user.id ? <Check size={16} className="text-success"/> : <Copy size={16}/>}
                    </Button>
                    <Button variant="ghost" size="icon" title="QR-код одиночной ссылки" aria-label={'QR-код для ' + user.name} onClick={() => setQrUser(user)}>
                      <QrCode size={16} />
                    </Button>
                    <Button variant="ghost" size="icon" title="Удалить" aria-label={'Удалить пользователя ' + user.name} className="hover:text-danger"
                      onClick={() => { remove.reset(); setRemoving(user) }}><Trash2 size={16} /></Button>
                  </div>
                </div>
                {copy.isError && copy.variables === user.id && <p role="alert" className="col-span-full text-danger">Не удалось скопировать ссылку. {copy.error.message}</p>}
                {toggle.isError && toggle.variables?.id === user.id && <p role="alert" className="col-span-full text-danger">{toggle.error.message}</p>}
              </article>
            })}
          </div>}
    </section>
    <p className="mt-4 text-[13px] text-sub">Одиночная ссылка использует <Link className="text-accent hover:underline" to="/cascade?tab=links">маршрут входного сервера</Link>. Для нескольких маршрутов выдайте <Link className="text-accent hover:underline" to="/subscriptions">подписку</Link>.</p>

    {editing && <EditUserDialog user={editing} close={() => setEditing(undefined)} />}
    {removing && <ConfirmRemoval title={'Удалить пользователя «' + removing.name + '»?'} close={() => setRemoving(undefined)}
      confirm={() => remove.mutate(removing.id)} pending={remove.isPending} error={remove.error?.message}>
      Пользователь потеряет доступ к VPN. Одиночная ссылка и все подписки перестанут работать.
    </ConfirmRemoval>}
    {qrUser && <AccessQR title="QR-код одиночной ссылки" name={qrUser.name + (qrServer ? ' · ' + nameOf(qrServer) : '')}
      loading={connection.isFetching} error={connection.error?.message} url={connection.data?.uri} close={() => setQrUser(undefined)} />}
  </div>
}

export function NewUserDialog({ close }: PanelDialogProps) {
  const qc = useQueryClient()
  const nodes = useQuery({ queryKey: ['servers'], queryFn: getServers })
  const servers = (nodes.data ?? []).filter(isEntry)
  const loading = nodes.isPending
  const error = nodes.error?.message
  const [name, setName] = useState('')
  const [serverId, setServerId] = useState<number>()
  const node = serverId === undefined ? servers[0] : servers.find(s => s.id === serverId)
  const create = useMutation({
    mutationFn: createUser,
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['users'] })
      void qc.invalidateQueries({ queryKey: ['stats'] })
      close()
    },
  })
  return <Dialog open onClose={() => !create.isPending && close()} title="Новый пользователь" description="Панель создаст пароль автоматически.">
    <form className="grid gap-4 text-sm" onSubmit={event => {
      event.preventDefault()
      const fields = new FormData(event.currentTarget)
      if (!node || !name.trim() || create.isPending || error) return
      create.mutate({ name: name.trim(), trafficLimitGb: Number(fields.get('traffic')), expireDays: Number(fields.get('days')) || null, serverId: node.id })
    }}>
      <Input label="Имя" placeholder="Например, Анна" value={name} onChange={e => setName(e.target.value)} required />
      <Select label="Сервер одиночной ссылки" required disabled={loading || !!error || !servers.length}
        value={node?.id ?? ''} onChange={e => setServerId(Number(e.target.value))}>
        {!node && <option value="">{loading ? 'Загрузка…' : 'Выберите входной сервер'}</option>}
        {servers.map(s => <option key={s.id} value={s.id}>{nameOf(s)} · {s.publicIp}</option>)}
      </Select>
      {error ? <p role="alert" className="text-danger">{error}</p> : !loading && !servers.length &&
        <Link className="text-accent hover:underline" to="/servers?new=1">Подключить входной сервер</Link>}
      <Input label="Лимит трафика, ГиБ" name="traffic" type="number" step="any" min={0} defaultValue={0} required hint="Ноль снимает лимит." />
      <Input label="Срок действия, дней" name="days" type="number" min={1} max={36500} placeholder="Бессрочно" />
      {create.error && <p role="alert" className="text-danger">{create.error.message}</p>}
      <div className="flex justify-end gap-3 pt-1">
        <Button type="button" variant="outline" disabled={create.isPending} onClick={close}>Отмена</Button>
        <Button type="submit" loading={create.isPending} disabled={!name.trim() || !node || !!error || create.isPending}>Создать</Button>
      </div>
    </form>
  </Dialog>
}
