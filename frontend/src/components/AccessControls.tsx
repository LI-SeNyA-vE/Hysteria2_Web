import { useState, type ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Check, Copy, Search, X } from 'lucide-react'
import { QRCodeSVG } from 'qrcode.react'
import { updateUser } from '@/api/users'
import { accessChanges, accessState, localMinute } from '@/lib/access'
import { copyToClipboard, formatBytes } from '@/lib/utils'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Dialog } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Select } from '@/components/ui/select'
import type { User } from '@/types'

export function AccessBadge({ user }: { user: User }) {
  switch (accessState(user)) {
    case 'active': return <Badge variant="success" dot>Разрешён</Badge>
    case 'disabled': return <Badge variant="muted" dot>Отключён</Badge>
    case 'expired': return <Badge variant="danger" dot>Срок истёк</Badge>
    case 'exhausted': return <Badge variant="warning" dot>Лимит исчерпан</Badge>
  }
}

export function AccessToolbar({ search, setSearch, placeholder, filter, setFilter, options, userScope, reset, shown, total }: {
  search: string
  setSearch: (value: string) => void
  placeholder: string
  filter: string
  setFilter: (value: string) => void
  options: Record<string, string>
  userScope?: string
  reset: () => void
  shown: number
  total: number
}) {
  return <>
    <div className="flex flex-wrap items-center gap-3 p-4 border-b border-line">
      <div className="relative min-w-0 grow basis-60 sm:max-w-sm sm:mr-auto">
        <Search size={16} aria-hidden className="absolute left-3 top-1/2 -translate-y-1/2 text-dim pointer-events-none" />
        <Input type="search" aria-label={placeholder} placeholder={placeholder} className="pl-9"
          value={search} onChange={event => setSearch(event.target.value)} />
      </div>
      <div className="max-w-full w-full sm:w-52">
        <Select aria-label="Фильтр по статусу" value={filter} onChange={e => setFilter(e.target.value)}>
          {Object.entries(options).map(([id, name]) => <option key={id} value={id}>{name}</option>)}
        </Select>
      </div>
    </div>
    {(!!userScope || !!filter || !!search) && <div className="flex flex-wrap items-center gap-3 border-b border-line px-5 py-2 text-[13px] text-sub">
      {userScope && <span className="break-all">{userScope}</span>}
      <span aria-live="polite">{shown} из {total}</span>
      <button className="ml-auto inline-flex items-center gap-1 text-accent hover:underline" onClick={reset}><X size={14}/>Сбросить</button>
    </div>}
  </>
}

export function AccessEmpty({ message, children }: { message: string, children?: ReactNode }) {
  return <div className="py-12 px-4 text-center text-sm text-sub space-y-3">
    <p role="status">{message}</p>
    {children}
  </div>
}

export function AccessQR({ title, name, url, loading, error, close }: {
  title: string
  name: string
  url?: string
  loading?: boolean
  error?: string
  close: () => void
}) {
  const [copied, setCopied] = useState('')
  return <Dialog open title={title} description={name} onClose={close}>
    {error ? <p role="alert" className="text-sm text-danger">{error}</p>
      : loading ? <p role="status" className="text-sm text-sub">Загружаем ссылку…</p>
        : url ? <div className="grid min-w-0 gap-4 text-center text-sm">
          <QRCodeSVG className="mx-auto max-w-full h-auto rounded-xl bg-white" size={244} value={url} marginSize={4} title={title} />
          <p className="text-sub">Откройте сканер QR-кодов в VPN-клиенте.</p>
          <code className="text-left select-all p-3 break-all rounded-lg bg-elevated text-xs">{url}</code>
          <Button onClick={() => copyToClipboard(url).then(() => setCopied(url), () => setCopied('error'))}>
            {copied === url ? <><Check size={16} />Скопировано</> : <><Copy size={16} />Скопировать ссылку</>}
          </Button>
          {copied === 'error' && <p role="alert" className="text-danger">Выделите ссылку и скопируйте вручную.</p>}
        </div> : <p className="text-sm text-sub">Проверьте <Link to="/settings#main-domain" className="text-accent">публичный адрес панели</Link>. Ссылка пока недоступна.</p>}
  </Dialog>
}

export function ConfirmRemoval({ title, children, pending, error, confirm, close }: {
  title: string, children: ReactNode, pending: boolean, error?: string, confirm: () => void, close: () => void
}) {
  return <Dialog open title={title} onClose={() => !pending && close()}>
    <p className="text-sm text-sub">{children}</p>
    {error && <p role="alert" className="mt-3 text-sm text-danger">{error}</p>}
    <div className="mt-6 flex justify-end gap-2">
      <Button variant="outline" disabled={pending} onClick={close}>Отмена</Button>
      <Button variant="danger" loading={pending} onClick={confirm}>Удалить</Button>
    </div>
  </Dialog>
}

export function EditUserDialog({ user, close }: { user: User, close: () => void }) {
  const qc = useQueryClient()
  const initial = localMinute(user.expireAt)
  const [until, setUntil] = useState(initial)
  const [limit, setLimit] = useState(String(user.trafficLimitGb))
  const changed = Number(limit) !== user.trafficLimitGb || until !== initial
  const save = useMutation({
    mutationFn: () => updateUser(user.id, accessChanges(user, Number(limit), until)),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['users'] })
      void qc.invalidateQueries({ queryKey: ['stats'] })
      close()
    },
  })
  const exhausted = Number(limit) > 0 && Number(limit) <= user.trafficUsedGb
  const expired = Date.parse(until === initial ? user.expireAt ?? '' : until) <= Date.now()
  return <Dialog open title="Доступ к VPN" description={user.name} onClose={() => !save.isPending && close()}>
    <form className="grid gap-5 text-sm text-sub" onSubmit={e => {
      e.preventDefault()
      if (changed && !save.isPending) save.mutate()
    }}>
      <Input id="quota" label="Лимит трафика, ГиБ" type="number" min="0" step="any" required
        value={limit} onChange={e => setLimit(e.target.value)}
        hint={'Использовано ' + formatBytes(user.trafficUsedGb) + '. Ноль снимает лимит.'} />
      <div>
        <Input id="expiry" label="Доступ до (местное время)" type="datetime-local"
          max="9999-12-31T23:59" value={until} onChange={e => setUntil(e.target.value)} />
        <button type="button" className="mt-2 text-accent disabled:text-sub" disabled={!until} onClick={() => setUntil('')}>
          {until ? 'Снять ограничение по времени' : 'Бессрочно'}
        </button>
      </div>
      {(exhausted || expired || !user.isActive) && <p className="text-warning" role="alert">
        {exhausted ? 'Лимит уже исчерпан.' : expired ? 'Срок уже истёк.' : 'Пользователь отключён.'} Доступ к VPN будет закрыт.
      </p>}
      <p>Изменения затронут все подписки пользователя. Ссылки и расход трафика сохранятся.</p>
      {save.error && <p role="alert" className="text-danger">{save.error.message}</p>}
      <div className="flex justify-end gap-3">
        <Button type="button" variant="outline" onClick={close} disabled={save.isPending}>Отмена</Button>
        <Button type="submit" loading={save.isPending} disabled={save.isPending || !changed}>Сохранить</Button>
      </div>
    </form>
  </Dialog>
}
