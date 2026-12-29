import { useState, type FormEvent } from 'react'
import { useLocation, useNavigate, Navigate } from 'react-router-dom'
import { ArrowRight, Eye, EyeOff } from 'lucide-react'
import { login } from '@/api/auth'
import { Brand } from '@/components/layout/Sidebar'
import { Input } from '@/components/ui/input'
import { Button } from '@/components/ui/button'

export function Login() {
  const navigate = useNavigate()
  const { state, search } = useLocation()
  const [password, setPassword] = useState('')
  const [error, setError] = useState('')
  const [visible, setVisible] = useState(false)
  const [loading, setLoading] = useState(false)
  if (localStorage.getItem('auth_token')) return <Navigate to="/" replace />

  async function submit(e: FormEvent) {
    e.preventDefault()
    if (loading) return
    setLoading(true)
    try {
      const { token } = import.meta.env.DEV ? { token: 'dev-token' } : await login(password)
      localStorage.setItem('auth_token', token)
      const from = state?.from
      navigate(typeof from === 'string' && /^\/(?![\\/])/.test(from) ? from : '/', { replace: true })
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Не удалось войти')
      setLoading(false)
    }
  }

  return <main className="min-h-dvh grid place-items-center p-4 route-grid">
    <div className="surface w-full max-w-[410px] p-6 sm:p-9">
      <Brand/>
      <h1 className="text-2xl tracking-tight font-semibold mt-9 mb-1">Вход в панель</h1>
      <p className="text-sm text-sub mb-6">Управление сетью Hysteria2</p>
      <form className="space-y-5" onSubmit={submit}>
        {new URLSearchParams(search).get('changed') === '1' && <p role="status" className="text-sm text-success">Пароль изменён. Введите новый пароль.</p>}
        <div className="relative">
          <Input autoComplete="current-password" id="password" type={visible ? 'text' : 'password'} required={!import.meta.env.DEV}
            label="Пароль администратора" value={password} className="pr-11" autoFocus
            onChange={e => { setPassword(e.target.value); setError('') }} />
          <Button type="button" className="absolute right-1 bottom-0.5" variant="ghost" size="icon" aria-label={visible ? 'Скрыть пароль' : 'Показать пароль'}
            onClick={() => setVisible(!visible)}>{visible ? <EyeOff size={17}/> : <Eye size={17}/>}</Button>
        </div>
        {error && <p role="alert" className="text-danger text-sm">{error}</p>}
        <Button type="submit" className="w-full" size="lg" loading={loading}>Войти<ArrowRight size={17}/></Button>
      </form>
    </div>
  </main>
}
