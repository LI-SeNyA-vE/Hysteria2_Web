import { useState } from 'react'
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { apiFetch } from '@/api/client'
import { serverTitle } from '@/lib/network'
import type { Server, User } from '@/types'
import { Button } from './ui/button'
import { Dialog } from './ui/dialog'
import { Input } from './ui/input'
import { Select } from './ui/select'

interface Pair {
  id: number
  userId: number
  entryId: number
  exitId: number
  directName: string
  cascadeName: string
}

type Options = { users: User[], entries: Server[], exits: Server[] }

// The server uses per-user profile pairs only when there are no shared routes.
export function ProfilePairs({ users, entries, exits }: Options) {
  const list = useQuery({ queryKey: ['profile-pairs'], queryFn: () => apiFetch<Pair[]>('/profile-pairs') })
  const [editing, setEditing] = useState<Pair>()
  const available = entries.filter(s => s.supportsProfiles)
  const ready = exits.filter(s => s.exitReady)
  const canAdd = users.length && available.length && ready.length
  return <section className="surface mt-4">
    <div className="section-heading flex-wrap">
      <h2>Индивидуальные профили</h2>
      <Button size="sm" variant="outline" disabled={!canAdd || !list.isSuccess} onClick={() => setEditing({
        id: 0, userId: users[0].id, entryId: available[0].id, exitId: ready[0].id, directName: '', cascadeName: '',
      })}>Добавить пару</Button>
    </div>
    <p className="text-sm text-sub px-5 pb-4">Два профиля в подписке одного пользователя — прямой и через выходной узел. Без пары используется назначенный сервер пользователя.</p>
    {!canAdd && <p className="text-sm text-sub px-5 pb-4">Для пары нужны пользователь, вход с поддержкой профилей и готовый выходной сервер.</p>}
    {list.isPending && <p className="px-5 pb-4 text-sub">Загружаем профили…</p>}
    {list.isError && <p className="px-5 pb-4 text-danger" role="alert">{list.error.message}</p>}
    {list.data?.map(pair => <div key={pair.id} className="flex items-center flex-wrap gap-3 justify-between px-5 py-4 border-t border-line text-sm">
      <div className="min-w-0">
        <h3 className="font-semibold">{users.find(u => u.id === pair.userId)?.name ?? 'Пользователь №' + pair.userId}</h3>
        <p className="text-sub">{pair.directName} · {pair.cascadeName}</p>
      </div>
      <Button variant="outline" size="sm" onClick={() => setEditing(pair)}>Изменить</Button>
    </div>)}
    {editing && <PairEditor pair={editing} pairs={list.data ?? []} entries={available} exits={ready} users={users} close={() => setEditing(undefined)}/>}
  </section>
}

function PairEditor({ pair, pairs, entries, exits, users, close }: Options & { pair: Pair, pairs: Pair[], close: () => void }) {
  const qc = useQueryClient()
  const [draft, setDraft] = useState(pair)
  const [deleting, setDeleting] = useState(false)
  const duplicate = !pair.id && pairs.some(p => p.entryId === draft.entryId && p.userId === draft.userId)
  const save = useMutation({
    mutationFn: () => deleting ? apiFetch<void>('/profile-pairs/' + pair.id, { method: 'DELETE' })
      : apiFetch<void>('/profile-pairs', { method: 'PUT', body: JSON.stringify(draft) }),
    onSuccess: async () => { await qc.invalidateQueries({ queryKey: ['profile-pairs'] }); close() },
  })
  const options = [
    { field: 'userId', label: 'Пользователь', items: users.map(u => ({ id: u.id, label: u.name })) },
    { field: 'entryId', label: 'Вход', items: entries.map(s => ({ id: s.id, label: serverTitle(s) })) },
    { field: 'exitId', label: 'Выход', items: exits.map(s => ({ id: s.id, label: serverTitle(s) })) },
  ] as const
  const valid = !duplicate && options.every(o => o.items.some(s => s.id === draft[o.field]))
  return <Dialog open title={deleting ? 'Удалить пару профилей?' : 'Индивидуальные профили'} onClose={() => !save.isPending && close()}>
    <form className="grid gap-4 text-sm" onSubmit={e => { e.preventDefault(); if (!save.isPending && (deleting || valid)) save.mutate() }}>
      {deleting ? <p>Оба профиля исчезнут из подписки после обновления.</p> : <>
        {options.map(o => <Select key={o.field} label={o.label} disabled={!!pair.id && o.field !== 'exitId'} value={draft[o.field]}
          onChange={e => setDraft({ ...draft, [o.field]: Number(e.target.value) })}>
          {!o.items.some(s => s.id === draft[o.field]) && <option disabled value={draft[o.field]}>Недоступно</option>}
          {o.items.map(s => <option key={s.id} value={s.id}>{s.label}</option>)}
        </Select>)}
        <Input required label="Название прямого профиля" value={draft.directName} onChange={e => setDraft({ ...draft, directName: e.target.value })}/>
        <Input required label="Название каскада" value={draft.cascadeName} onChange={e => setDraft({ ...draft, cascadeName: e.target.value })}/>
        {duplicate && <p className="text-warning">Пара для этого входа уже есть. Выберите другой вход или измените существующую пару.</p>}
      </>}
      {save.error && <p role="alert" className="text-danger">{save.error.message}</p>}
      <div className="flex gap-2 flex-wrap justify-end">
        {!!pair.id && !deleting && <Button type="button" className="mr-auto text-danger" variant="ghost" onClick={() => setDeleting(true)}>Удалить</Button>}
        <Button type="button" variant="outline" disabled={save.isPending} onClick={close}>Отмена</Button>
        <Button type="submit" variant={deleting ? 'danger' : 'default'} disabled={!deleting && !valid} loading={save.isPending}>{deleting ? 'Удалить пару' : 'Сохранить'}</Button>
      </div>
    </form>
  </Dialog>
}
