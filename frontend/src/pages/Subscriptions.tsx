import { useEffect, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useSearchParams } from 'react-router-dom'
import { Check, Copy, ExternalLink, Link2, Pencil, Plus, QrCode, Trash2 } from 'lucide-react'
import { getSubscriptions, createSubscription, deleteSubscription } from '@/api/subscriptions'
import { getUsers } from '@/api/users'
import { AccessBadge, AccessEmpty, AccessQR, AccessToolbar, ConfirmRemoval, EditUserDialog } from '@/components/AccessControls'
import { PageHeader } from '@/components/shared/PageHeader'
import { RefreshStatus } from '@/components/RefreshStatus'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Select } from '@/components/ui/select'
import { Dialog } from '@/components/ui/dialog'
import { accessState } from '@/lib/access'
import { copyToClipboard } from '@/lib/utils'
import type { Subscription, User } from '@/types'

const columns = '@min-[590px]:grid-cols-4 @min-[810px]:grid-cols-[1.25fr_1fr_1.2fr_1fr_180px] items-center gap-x-4 px-4 sm:px-5'
const caption = 'block mb-1 text-xs text-sub @min-[810px]:sr-only'
const filters = {
  '': 'Все подписки', active: 'С доступом к VPN', blocked: 'Без доступа к VPN', unused: 'Без обращений', missing: 'Без ссылки',
}

export function Subscriptions() {
  const qc = useQueryClient()
  const [params, setParams] = useSearchParams()
  const scope = Number(params.get('user'))
  const creating = params.get('new') === '1'
  const query = params.get('q') ?? ''
  const [search, setSearch] = useState(query)
  useEffect(() => { setSearch(query) }, [query, scope])
  const [filter, setFilter] = useState('')
  const [copied, setCopied] = useState<number>()
  const [qr, setQR] = useState<Subscription>()
  const [editing, setEditing] = useState<User>()
  const [removing, setRemoving] = useState<Subscription>()

  const list = useQuery({ queryKey: ['subscriptions'], queryFn: getSubscriptions, refetchInterval: 30000 })
  const accounts = useQuery({ queryKey: ['users'], queryFn: getUsers, refetchInterval: 30000 })
  const subs = list.data ?? []
  const users = accounts.data ?? []
  const byId = new Map(users.map(user => [user.id, user]))
  const refresh = () => qc.invalidateQueries({ queryKey: ['subscriptions'] })
  const remove = useMutation({
    mutationFn: deleteSubscription,
    onSuccess: () => { void refresh(); setRemoving(undefined) },
  })
  const copy = useMutation({
    mutationFn: (sub: Subscription) => copyToClipboard(sub.url), gcTime: 0,
    onSuccess: (_, sub) => {
      setCopied(sub.id)
      setTimeout(() => setCopied(current => current === sub.id ? undefined : current), 2000)
    },
  })
  function openForm(open: boolean) {
    const next = new URLSearchParams(params)
    if (open) next.set('new', '1')
    else next.delete('new')
    setParams(next, { replace: true })
  }
  function reset(userId?: number) {
    setSearch('')
    setFilter('')
    setParams(userId ? { user: String(userId) } : {}, { replace: true })
  }
  const term = search.trim().toLowerCase()
  const now = Date.now()
  const visible = subs.filter(sub => {
    if (scope && sub.userId !== scope) return false
    if (filter === 'unused' && sub.lastAccessedAt) return false
    if (filter === 'missing' && sub.url) return false
    const user = byId.get(sub.userId)
    if (filter === 'active' || filter === 'blocked') {
      if (!accounts.isSuccess || (filter === 'active') !== (!!user && accessState(user, now) === 'active')) return false
    }
    return [sub.name, sub.userName, user?.name, sub.token].some(value => value?.toLowerCase().includes(term))
  }).reverse()
  const userScope = scope ? byId.get(scope)?.name || 'Пользователь №' + scope : undefined
  const needsAccess = filter === 'active' || filter === 'blocked'

  return <div className="page">
    <PageHeader title="Подписки" description={list.data ? 'Всего ' + subs.length + ' · Без обращений ' + subs.filter(s => !s.lastAccessedAt).length : undefined}
      action={<>
        <RefreshStatus sources={['subscriptions', 'users']} />
        <Button onClick={() => openForm(true)}><Plus size={16}/>Создать подписку</Button>
      </>} />

    {list.fetchStatus === 'paused' && <p role="alert" className="mb-4 text-sm text-warning">Нет связи с панелью. Статусы могут устареть.</p>}
    {list.isError && <p role="alert" className="mb-4 text-sm text-danger">Не удалось обновить подписки. {list.error.message}</p>}
    {accounts.isError && <p role="alert" className="mb-4 text-sm text-warning">Не удалось проверить доступ пользователей. {accounts.error.message}</p>}
    <section className="surface @container" aria-label="Подписки VPN">
      <AccessToolbar search={search} setSearch={setSearch} placeholder="Название, имя или токен"
        filter={filter} setFilter={setFilter} options={filters} userScope={userScope} reset={() => reset()} shown={visible.length} total={subs.length} />
      {list.isPending || (accounts.isPending && needsAccess) ? <AccessEmpty message="Загружаем подписки…" />
        : needsAccess && accounts.isError ? <AccessEmpty message="Фильтр по доступу недоступен. Обновите статусы." />
        : !visible.length ? list.data && (search || filter
          ? <AccessEmpty message="Совпадений нет." />
          : <AccessEmpty message={scope ? 'У этого пользователя пока нет подписок.' : 'Создайте подписку, чтобы выдать несколько профилей по одной ссылке.'}>
            {accounts.isSuccess && !users.length && <Link className="text-accent hover:underline" to="/users?new=1">Добавить пользователя</Link>}
          </AccessEmpty>)
          : <div className="divide-y divide-line text-sm">
            <div className={'hidden @min-[810px]:grid bg-elevated text-xs font-medium text-sub py-3 ' + columns}>
              <span>Подписка</span><span>Пользователь</span><span>Доступ к VPN</span><span>Последний запрос</span>
              <span className="text-right">Действия</span>
            </div>
            {visible.map(sub => {
              const user = byId.get(sub.userId)
              const last = sub.lastAccessedAt && new Date(sub.lastAccessedAt)
              const ready = accounts.isSuccess && !!user
              return <article key={sub.id} aria-label={sub.name} className={'grid grid-cols-2 gap-y-4 py-4 [overflow-wrap:anywhere] hover:bg-hover/50 ' + columns}>
                <div className="flex items-center min-w-0 gap-2.5">
                  <span aria-hidden className="hidden @min-[590px]:grid place-items-center size-9 shrink-0 rounded-xl bg-accent/10 text-accent">
                    <Link2 size={17} />
                  </span>
                  <div className="min-w-0">
                    <h2 className="font-semibold">{sub.name}</h2>
                    {sub.url ? <code className="mt-1 block text-xs text-sub">/sub/{sub.token.slice(0, 10)}…</code>
                      : <Link to="/settings#main-domain" className="mt-1 block text-xs text-warning hover:underline">Настроить адрес</Link>}
                  </div>
                </div>
                <div>
                  <span className={caption}>Пользователь</span>
                  {ready ? <>
                    <Link to={'/users?user=' + user.id} className="hover:text-accent hover:underline">{user.name}</Link>
                    <Link to={'/cascade?user=' + user.id} className="mt-1 block text-xs text-accent hover:underline">Маршруты</Link>
                  </> : sub.userName || (accounts.isSuccess ? 'Пользователь удалён' : 'Нет данных')}
                </div>
                <div>
                  <span className={caption}>Доступ к VPN</span>
                  {ready ? <>
                    <AccessBadge user={user} />
                    <p className="mt-1 text-xs text-sub">{user.expireAt ? 'До ' + new Date(user.expireAt).toLocaleDateString('ru') : 'Бессрочно'}</p>
                  </> : <span className="text-sub">{accounts.isSuccess ? 'Нет пользователя' : accounts.isPending ? 'Загрузка…' : 'Нет данных'}</span>}
                </div>
                <div className="text-[13px]">
                  <span className={caption}>Последний запрос</span>
                  {last && sub.lastAccessedAt ? <time dateTime={sub.lastAccessedAt}>
                    {last.toLocaleDateString('ru')}<span className="mt-1 block text-xs text-sub">{last.toLocaleTimeString('ru', { timeStyle: 'short' })}</span>
                  </time> : 'Не было'}
                </div>
                <div className="col-span-full flex items-center justify-between @min-[590px]:justify-end @min-[810px]:col-span-1">
                  <Button variant="ghost" size="icon" title="Изменить срок и лимит пользователя" aria-label={'Изменить доступ для ' + sub.name}
                    disabled={!ready} onClick={() => setEditing(user)}><Pencil size={16} /></Button>
                  <Button variant="ghost" size="icon" title="Скопировать ссылку" aria-label={'Скопировать ссылку ' + sub.name}
                    disabled={!sub.url || copy.isPending} onClick={() => copy.mutate(sub)}>
                    {copied === sub.id ? <Check size={16} className="text-success"/> : <Copy size={16} />}
                  </Button>
                  <Button variant="ghost" size="icon" title="QR-код подписки" aria-label={'Показать QR-код подписки ' + sub.name}
                    disabled={!sub.url} onClick={() => setQR(sub)}><QrCode size={16} /></Button>
                  <Button variant="ghost" size="icon" title="Открыть ссылку" aria-label={'Открыть ссылку ' + sub.name} disabled={!sub.url}
                    onClick={() => window.open(sub.url, '_blank', 'noopener,noreferrer')}><ExternalLink size={16} /></Button>
                  <Button variant="ghost" size="icon" title="Удалить" aria-label={'Удалить подписку ' + sub.name}
                    className="hover:text-danger" onClick={() => { remove.reset(); setRemoving(sub) }}><Trash2 size={16} /></Button>
                </div>
                {copy.isError && copy.variables?.id === sub.id && <p role="alert" className="col-span-full text-danger">Не удалось скопировать ссылку. Откройте QR-код и выделите текст под ним.</p>}
              </article>
            })}
          </div>}
    </section>
    <p className="mt-4 text-[13px] text-sub">Срок действия и лимит общие для всех подписок <Link to="/users" className="text-accent hover:underline">пользователя</Link>. Последний запрос показывает, когда клиент загрузил список профилей.</p>
    {creating && <CreateDialog users={users} initialUserId={scope} loading={accounts.isPending} error={accounts.error?.message}
      close={() => openForm(false)} created={sub => {
        void refresh()
        reset(scope ? sub.userId : undefined)
        setQR(sub)
      }} />}
    {editing && <EditUserDialog user={editing} close={() => setEditing(undefined)} />}
    {qr && <AccessQR title="QR-код подписки" name={qr.name} url={qr.url} close={() => setQR(undefined)} />}
    {removing && <ConfirmRemoval title={'Удалить подписку «' + removing.name + '»?'} close={() => setRemoving(undefined)}
      confirm={() => remove.mutate(removing.id)} pending={remove.isPending} error={remove.error?.message}>
      По этой ссылке больше нельзя будет загрузить профили. Чтобы закрыть доступ к уже загруженным профилям, отключите пользователя.
    </ConfirmRemoval>}
  </div>
}

function CreateDialog({ users, initialUserId, loading, error, close, created }: {
  users: User[], initialUserId: number, loading: boolean, error?: string, close: () => void, created: (sub: Subscription) => void
}) {
  const [name, setName] = useState('')
  const [userId, setUserId] = useState(initialUserId)
  const user = users.find(u => u.id === userId)
  const create = useMutation({ mutationFn: createSubscription, onSuccess: created })
  return <Dialog open title="Новая подписка" description="По одной ссылке VPN-клиент получит все доступные пользователю маршруты."
    onClose={() => !create.isPending && close()}>
    {loading ? <p role="status" className="text-sub">Загружаем пользователей…</p>
      : error ? <p role="alert" className="text-danger">{error}</p>
        : !users.length ? <Link className="text-accent hover:underline" to="/users?new=1">Добавить первого пользователя</Link>
          : <form className="grid gap-4 text-sm" onSubmit={e => {
            e.preventDefault()
            if (user && name.trim() && !create.isPending) create.mutate({ name: name.trim(), userId })
          }}>
            <Input required label="Название" placeholder="Например, Мой телефон" value={name} onChange={e => setName(e.target.value)} />
            <Select required label="Пользователь" value={user?.id ?? ''} onChange={e => setUserId(Number(e.target.value))}>
              <option value="">Выберите пользователя</option>
              {users.map(u => <option key={u.id} value={u.id}>{u.name}</option>)}
            </Select>
            {user && accessState(user) !== 'active' && <p className="text-warning">Доступ пользователя к VPN сейчас закрыт. Создание подписки его не восстановит.</p>}
            {create.error && <p role="alert" className="text-danger">{create.error.message}</p>}
            <div className="flex justify-end gap-3 pt-1">
              <Button type="button" variant="outline" disabled={create.isPending} onClick={close}>Отмена</Button>
              <Button type="submit" loading={create.isPending} disabled={!name.trim() || !user || create.isPending}>Создать</Button>
            </div>
          </form>}
  </Dialog>
}
