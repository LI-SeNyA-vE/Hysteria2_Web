import { useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { deleteVPNRoute, saveVPNRoute, type VPNRoute } from '@/api/routes'
import { serverTitle as title } from '@/lib/network'
import { Dialog } from '@/components/ui/dialog'
import { Button } from '@/components/ui/button'
import type { Server, User } from '@/types'

const field = 'control w-full mt-1.5'
type Props = {
  initial: VPNRoute
  servers: Server[]
  entries: Server[]
  exits: Server[]
  users: User[]
  routes: VPNRoute[]
  close: () => void
}

export function RouteEditor({ initial, servers, entries, exits, users, routes, close }: Props) {
  const qc = useQueryClient()
  const [entryId, setEntry] = useState(initial.entryId)
  const [exitId, setExit] = useState(initial.exitId)
  const [name, setName] = useState(initial.autoName ? '' : initial.name)
  const [excluded, setExcluded] = useState(initial.excluded ?? [])
  const [search, setSearch] = useState('')
  const [deleting, setDeleting] = useState(false)
  const entry = entries.find(s => s.id === entryId)
  const exit = exits.find(s => s.id === exitId)
  const unavailable = (id: number) => {
    const server = servers.find(s => s.id === id)
    return server ? title(server) : 'Сервер №' + id
  }
  const suggested = entry ? title(entry) + (exit ? ' → ' + title(exit) : ' · напрямую') : ''
  const duplicate = routes.some(r => r.id !== initial.id && r.entryId === entryId && r.exitId === exitId)
  const valid = !duplicate && entry?.supportsRoutes && (!exitId || exit?.exitReady)
  const matching = users.filter(u => u.name.toLowerCase().includes(search.trim().toLowerCase()))
  const save = useMutation({
    mutationFn: async () => {
      if (deleting) await deleteVPNRoute(initial.id)
      else await saveVPNRoute({
        id: initial.id, entryId, exitId, name: name.trim(), autoName: !name.trim(),
        excluded: excluded.filter(id => users.some(u => u.id === id)),
      })
    },
    onSuccess: async () => {
      await Promise.all(['vpn-routes', 'servers', 'proxies'].map(key => qc.invalidateQueries({ queryKey: [key] })))
      close()
    },
  })
  return <Dialog open title={deleting ? 'Удалить маршрут?' : initial.id ? 'Изменить маршрут' : 'Добавить маршрут'}
    className="max-w-lg" onClose={() => !save.isPending && close()}>
    <form className="space-y-5 text-sm text-sub" onSubmit={e => { e.preventDefault(); if (!save.isPending && (deleting || valid)) save.mutate() }}>
      {deleting ? <p>«{initial.name}» исчезнет из подписок после обновления. {routes.length === 1 && 'Без общих маршрутов панель формирует подписку по индивидуальным настройкам пользователя и назначенному серверу.'}</p> : <>
        <label className="block">Вход
          <select className={field} value={entryId} onChange={e => setEntry(Number(e.target.value))}>
            {!entry && <option value={entryId} disabled>{unavailable(entryId)} · вход недоступен</option>}
            {entries.map(s => <option key={s.id} value={s.id}>{title(s)} · {s.publicIp}</option>)}
          </select>
        </label>
        {!entry && <p className="text-warning">Выберите входной сервер.</p>}
        {entry && !entry.supportsRoutes && <p className="text-warning">Обновите агент входа и установите Hysteria версии 2.14 или новее.</p>}
        <label className="block">Выход
          <select className={field} value={exitId} onChange={e => setExit(Number(e.target.value))}>
            <option value={0}>Напрямую в интернет</option>
            {!!exitId && !exit && <option value={exitId} disabled>{unavailable(exitId)} · выход недоступен</option>}
            {exits.map(s => <option key={s.id} value={s.id} disabled={!s.exitReady}>{title(s)} · {s.publicIp}{!s.exitReady && ' · не готов'}</option>)}
          </select>
        </label>
        {duplicate && <p className="text-warning">Этот путь уже добавлен. Выберите другой вход или выход.</p>}
        <label className="block">Название в VPN-клиенте
          <input className={field} placeholder={suggested} value={name} onChange={e => setName(e.target.value)} />
        </label>
        <div className="flex items-center justify-between gap-3 text-xs">
          {name.trim() ? <>
            <span>Своё название останется при переименовании серверов.</span>
            <button type="button" className="shrink-0 text-accent hover:text-text" onClick={() => setName('')}>Вернуть автоназвание</button>
          </> : <span>Автоматически по именам серверов. Введите своё название, чтобы закрепить его.</span>}
        </div>
        <fieldset>
          <legend className="text-text mb-1">Доступ к маршруту</legend>
          <p className="text-xs mb-2">По умолчанию доступен всем, включая новых пользователей. Снимите отметку, чтобы исключить пользователя.</p>
          {users.length > 6 && <input type="search" aria-label="Поиск пользователя" placeholder="Поиск пользователя" className="control w-full mb-2" value={search} onChange={e => setSearch(e.target.value)}/>}
          {!matching.length && <p className="text-sm">{users.length ? 'Пользователь не найден' : 'Новые пользователи получат доступ автоматически'}</p>}
          <div className="max-h-36 overflow-auto divide-y divide-line">
            {matching.map(u => <label key={u.id} className="flex items-center gap-2 py-1.5 break-all cursor-pointer">
              <input type="checkbox" className="size-4 accent-accent" checked={!excluded.includes(u.id)}
                onChange={e => setExcluded(e.target.checked ? excluded.filter(id => id !== u.id) : [...excluded, u.id])} />
              {u.name}
            </label>)}
          </div>
        </fieldset>
        {!routes.length && <p className="text-warning">После сохранения во всех подписках будут только маршруты из этого списка с учётом доступа пользователя.</p>}
      </>}
      {save.error && <p role="alert" className="text-danger">{save.error.message}</p>}
      <div className="flex flex-wrap gap-2 justify-end">
        {!!initial.id && !deleting && <Button type="button" className="mr-auto" variant="ghost" onClick={() => setDeleting(true)}>Удалить</Button>}
        <Button type="button" variant="outline" onClick={close} disabled={save.isPending}>Отмена</Button>
        <Button type="submit" variant={deleting ? 'danger' : 'default'} loading={save.isPending}
          disabled={save.isPending || (!deleting && !valid)}>
          {deleting ? 'Удалить маршрут' : 'Сохранить'}
        </Button>
      </div>
    </form>
  </Dialog>
}
