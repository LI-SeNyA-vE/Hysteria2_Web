import { useState, type FormEvent } from 'react'
import { changePassword } from '@/api/auth'
import { Dialog } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Button } from '@/components/ui/button'

export function ChangePasswordDialog({ onClose }: { onClose: () => void }) {
  const [pending, setPending] = useState(false)
  const [error, setError] = useState('')

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (pending) return
    const data = new FormData(event.currentTarget)
    const current = String(data.get('current'))
    const next = String(data.get('next'))
    if (Array.from(next).length < 15 || new TextEncoder().encode(next).length > 72) {
      setError('Используйте минимум 15 символов и максимум 72 байта UTF-8.')
      return
    }
    if (next !== data.get('confirm')) {
      setError('Новые пароли не совпадают.')
      return
    }
    setPending(true)
    try {
      await changePassword(current, next)
      localStorage.removeItem('auth_token')
      window.location.replace('/login?changed=1')
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Не удалось сменить пароль.')
      setPending(false)
    }
  }

  return (
    <Dialog open title="Сменить пароль панели" onClose={() => { if (!pending) onClose() }}
      className="max-h-[90dvh] overflow-y-auto"
      description="После смены пароля войдите заново на всех устройствах. VPN продолжит работать.">
      <form className="space-y-5" onSubmit={submit} onInput={() => setError('')}>
        <Input type="password" id="admin-current" name="current" required autoFocus
          label="Текущий пароль" autoComplete="current-password" disabled={pending} />
        <Input type="password" id="admin-new" name="next" required
          label="Новый пароль" autoComplete="new-password" disabled={pending}
          hint="От 15 символов. Максимум 72 байта, например 72 латинские буквы или 36 русских." />
        <Input type="password" id="admin-repeat" name="confirm" required
          label="Повторите новый пароль" autoComplete="new-password" disabled={pending} />
        {error && <p role="alert" className="text-sm text-danger">{error}</p>}
        <div className="flex justify-end gap-3">
          <Button type="button" variant="ghost" disabled={pending} onClick={onClose}>Отмена</Button>
          <Button type="submit" loading={pending}>Сменить пароль</Button>
        </div>
      </form>
    </Dialog>
  )
}
