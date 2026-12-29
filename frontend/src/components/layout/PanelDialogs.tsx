import { lazy, Suspense, useLayoutEffect, useRef } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import { dialogForLink, dialogTarget, withoutDialog } from '@/lib/dialogNavigation'
import { NewUserDialog } from '@/pages/Users'
import { NewSubscriptionDialog } from '@/pages/Subscriptions'
import { CascadeDialog } from '@/pages/Cascade'
import { Dialog } from '@/components/ui/dialog'

const dialogs = {
  '/servers': lazy(async () => ({ default: (await import('@/pages/Servers')).ServerDialog })),
  '/proxies': lazy(async () => ({ default: (await import('@/pages/Proxies')).ProxyDialog })),
  '/users': NewUserDialog,
  '/subscriptions': NewSubscriptionDialog,
  '/cascade': CascadeDialog,
}

export function PanelDialogs() {
  const location = useLocation()
  const navigate = useNavigate()
  const active = useRef<string | null>(null)
  useLayoutEffect(() => {
    active.current = location.key
    return () => { active.current = null }
  }, [location.key])
  const direct = dialogTarget(location)
  const link = location.state?.panelDialog
  const target = typeof link === 'string' ? dialogForLink(link) : direct
  if (!target) return null
  const Content = dialogs[target.path]
  const close = () => {
    // A save can finish after the user has already gone Back.
    if (active.current !== location.key) return
    active.current = null
    if (direct) void navigate(withoutDialog(location), { replace: true, preventScrollReset: true })
    else void navigate(-1)
  }
  return <Suspense fallback={<Dialog open title="Загружаем…" onClose={close}><p role="status">Открываем окно…</p></Dialog>}>
    <Content params={target.params} close={close}/>
  </Suspense>
}
