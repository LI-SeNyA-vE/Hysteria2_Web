import { useEffect } from 'react'
import { Outlet, Navigate, useLocation } from 'react-router-dom'
import { PanelDialogs } from './PanelDialogs'
import { Sidebar } from './Sidebar'

export function AppLayout() {
  const { pathname, search, hash } = useLocation()
  useEffect(() => {
    if (!hash) window.scrollTo(0, 0)
    document.title = (document.querySelector('main h1')?.textContent || 'Управление VPN') + ' · H2 Panel'
  }, [pathname, hash])
  if (!localStorage.getItem('auth_token')) return <Navigate to="/login" state={{ from: pathname + search + hash }} replace />

  return <div className="min-h-dvh lg:grid lg:grid-cols-[224px_minmax(0,1fr)] xl:grid-cols-[238px_minmax(0,1fr)]">
    <a className="sr-only focus:not-sr-only focus:fixed focus:top-2 focus:left-2 focus:z-50 focus:bg-layer focus:p-3" href="#content">К содержимому</a>
    <Sidebar />
    <main id="content" className="min-w-0"><Outlet /></main>
    <PanelDialogs />
  </div>
}
