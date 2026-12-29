import { createBrowserRouter, Navigate, RouterProvider, useLocation } from 'react-router-dom'
import { AppLayout } from '@/components/layout/AppLayout'
import { Login } from '@/pages/Login'
import { Dashboard } from '@/pages/Dashboard'
import { Users } from '@/pages/Users'
import { Subscriptions } from '@/pages/Subscriptions'
import { Cascade } from '@/pages/Cascade'

function Home() {
  const { hash } = useLocation()
  if (['#main-domain', '#node-domains', '#domains'].includes(hash)) return <Navigate to={'/settings' + hash} replace />
  return <Dashboard />
}

function PanelError() {
  return <main className="min-h-dvh grid place-items-center p-5">
    <section className="surface p-6 max-w-md space-y-3">
      <h1 className="font-semibold text-xl">Не удалось открыть раздел</h1>
      <p className="text-sm text-sub">Обновите страницу или вернитесь к обзору сети.</p>
      <div className="flex flex-wrap gap-5">
        <button className="text-link" onClick={() => window.location.reload()}>Обновить страницу</button>
        <a className="text-link" href="/">К обзору сети</a>
      </div>
    </section>
  </main>
}

const router = createBrowserRouter([
  { path: '/login', element: <Login /> },
  {
    path: '/',
    element: <AppLayout />,
    errorElement: <PanelError />,
    hydrateFallbackElement: <p role="status" className="p-6 text-sub">Открываем панель…</p>,
    children: [
      { index: true, element: <Home /> },
      { path: 'servers', lazy: async () => ({ Component: (await import('@/pages/Servers')).Servers }) },
      { path: 'proxies', lazy: async () => ({ Component: (await import('@/pages/Proxies')).Proxies }) },
      { path: 'users', element: <Users /> },
      { path: 'subscriptions', element: <Subscriptions /> },
      { path: 'cascade', element: <Cascade /> },
      { path: 'logs', lazy: async () => ({ Component: (await import('@/pages/Logs')).Logs }) },
      { path: 'settings', lazy: async () => ({ Component: (await import('@/pages/Settings')).Settings }) },
    ],
  },
])

export default function App() {
  return <RouterProvider router={router} />
}
