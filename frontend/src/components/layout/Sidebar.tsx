import { useEffect, useRef, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { usePanelNavigate } from '@/lib/dialogNavigation'
import { PanelLink as Link } from '@/components/layout/PanelLink'
import { NavLink, useLocation, useNavigate } from 'react-router-dom'
import {
  Cable, CircleUserRound, ChevronRight, GitBranch, KeyRound, LayoutGrid, Link2, LogOut,
  Menu, Moon, ScrollText, Search, Server, Settings2, Sun, Users, X,
} from 'lucide-react'
import { getPanelVersion } from '@/api/update'
import { getServers } from '@/api/servers'
import { getUsers } from '@/api/users'
import { ChangePasswordDialog } from '@/components/ChangePasswordDialog'
import { Button } from '@/components/ui/button'
import { Dialog } from '@/components/ui/dialog'

const groups = [
  { title: '', links: [{ to: '/', icon: LayoutGrid, label: 'Обзор' }] },
  { title: 'Сеть', links: [
    { to: '/servers', icon: Server, label: 'Серверы' },
    { to: '/cascade', icon: GitBranch, label: 'Маршруты' },
    { to: '/proxies', icon: Cable, label: 'Прокси' },
  ] },
  { title: 'Доступ', links: [
    { to: '/users', icon: Users, label: 'Пользователи' },
    { to: '/subscriptions', icon: Link2, label: 'Подписки' },
  ] },
  { title: 'Система', links: [
    { to: '/logs', icon: ScrollText, label: 'Логи' },
    { to: '/settings', icon: Settings2, label: 'Настройки панели' },
  ] },
]

const shortcuts = [
  ...groups.flatMap(g => g.links),
  { label: 'Домен Main, DNS и сертификат TLS', to: '/settings#main-domain', icon: Settings2 },
  { label: 'Домены и сертификаты входных узлов', to: '/settings#node-domains', icon: Settings2 },
  { label: 'Обновление панели и агентов', to: '/settings#updates', icon: Settings2 },
  { label: 'Одиночные ссылки', to: '/cascade?tab=links', icon: Link2 },
  { label: 'Подключить сервер', to: '/servers?new=1', icon: Server },
  { label: 'Создать пользователя', to: '/users?new=1', icon: Users },
  { label: 'Создать подписку', to: '/subscriptions?new=1', icon: Link2 },
  { label: 'Создать прокси', to: '/proxies?new=1', icon: Cable },
]

function Finder({ close }: { close: () => void }) {
  const [query, setQuery] = useState('')
  const servers = useQuery({ queryKey: ['servers'], queryFn: getServers })
  const users = useQuery({ queryKey: ['users'], queryFn: getUsers })
  const results = [
    ...shortcuts,
    ...(servers.data ?? []).map(s => ({ label: (s.displayName || s.name) + ' · ' + s.publicIp, to: '/servers?server=' + s.id, icon: Server })),
    ...(users.data ?? []).map(u => ({ label: u.name, to: '/users?user=' + u.id, icon: CircleUserRound })),
  ].filter(x => x.label.toLowerCase().includes(query.trim().toLowerCase())).slice(0, 20)
  const navigate = usePanelNavigate()
  return <Dialog open onClose={close} title="Поиск по панели">
    <input type="search" aria-label="Раздел, сервер или пользователь" className="control w-full"
      placeholder="Раздел, сервер или пользователь" value={query} onChange={e => setQuery(e.target.value)}
      onKeyDown={e => { if (e.key === 'Enter' && results.length) { close(); navigate(results[0].to) } }} />
    <nav className="mt-3 max-h-[50dvh] overflow-auto">
      {results.map(({ icon: Icon, label, to }) => <Link key={to} to={to} className="nav-item" onClick={close}>
        <Icon size={16} className="shrink-0" /><span className="truncate">{label}</span>
      </Link>)}
      {!results.length && <p className="text-sm text-sub py-3">{users.isPending || servers.isPending ? 'Идёт поиск…' : 'Совпадений нет'}</p>}
      {(users.isError || servers.isError) && <p className="text-warning text-sm">Часть данных недоступна.</p>}
    </nav>
  </Dialog>
}

export function Brand() {
  return <Link to="/" className="flex items-center gap-2.5 w-fit font-bold text-[21px] tracking-[-.045em]">
    <img width="34" height="34" src="/favicon.svg" alt="" />H2 Panel
  </Link>
}

export function Sidebar() {
  const qc = useQueryClient()
  const navigate = useNavigate()
  const location = useLocation()
  const drawer = useRef<HTMLDialogElement>(null)
  const version = useQuery({ queryKey: ['panel-version'], queryFn: getPanelVersion, refetchInterval: 60_000 })
  const [modal, setModal] = useState<'password' | 'search' | 'account'>()
  const [dark, setDark] = useState(document.documentElement.dataset.theme === 'dark')
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k' && !document.querySelector('dialog[open]')) {
        e.preventDefault()
        setModal('search')
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])
  useEffect(() => { drawer.current?.close() }, [location])
  const close = () => setModal(undefined)
  function show(next: typeof modal) {
    drawer.current?.close()
    setModal(next)
  }
  const content = <>
    <div className="flex items-center justify-between px-2 mb-7">
      <Brand />
      <Button className="lg:hidden" size="icon" variant="ghost" aria-label="Закрыть меню" onClick={() => drawer.current?.close()}><X size={20}/></Button>
    </div>
    <button className="flex items-center gap-2 rounded-[9px] bg-elevated hover:bg-hover text-dim text-sm px-3 h-10 shrink-0 border border-line mb-5"
      onClick={() => show('search')}><Search size={16} />Поиск<kbd className="ml-auto text-[11px] px-1.5 py-0.5 border border-line rounded bg-layer font-sans">⌘ K</kbd></button>
    <nav aria-label="Основное меню" className="space-y-5 flex-1">
      {groups.map(g => <div key={g.title} className="space-y-1">
        {g.title && <p className="px-3 pb-1 text-[12px] font-medium text-dim">{g.title}</p>}
        {g.links.map(({ to, icon: Icon, label }) => <NavLink key={to} to={to} end className="nav-item">
          <Icon size={18} strokeWidth={1.85} />{label}
        </NavLink>)}
      </div>)}
    </nav>
    <div className="mt-8">
      <Link to="/settings#updates" className="nav-item justify-between text-[13px]">
        Версия панели<span className="text-dim truncate">{version.data?.currentVersion || '—'}</span>
      </Link>
      <button className="nav-item w-full" onClick={() => {
        document.documentElement.dataset.theme = dark ? 'light' : 'dark'
        localStorage.setItem('theme', document.documentElement.dataset.theme)
        setDark(!dark)
      }}>{dark ? <Sun size={18}/> : <Moon size={18}/>}{dark ? 'Светлая тема' : 'Тёмная тема'}</button>
      <div className="mt-3 pt-3 border-t border-line">
        <button className="nav-item w-full px-2 font-semibold text-text" onClick={() => show('account')}>
          <span className="grid place-items-center size-8 rounded-full bg-active text-accent">А</span>Администратор<ChevronRight className="ml-auto" size={16}/>
        </button>
      </div>
    </div>
  </>
  return <>
    <aside className="sidebar hidden sticky top-0 h-dvh lg:flex flex-col bg-layer border-r border-line px-4 py-6 overflow-auto">{content}</aside>
    <div className="sticky top-0 z-30 bg-layer flex lg:hidden items-center gap-2 py-2.5 px-3 border-b border-line">
      <Button aria-label="Открыть меню" size="icon" variant="ghost" onClick={() => drawer.current?.showModal()}><Menu size={21}/></Button>
      <Brand />
      <Button className="ml-auto" size="icon" variant="ghost" aria-label="Поиск" onClick={() => show('search')}><Search size={19}/></Button>
    </div>
    <dialog ref={drawer} aria-label="Меню панели" className="m-0 max-h-dvh h-dvh w-[280px] bg-layer text-text backdrop:bg-[#0b173c]/45"
      onClick={e => { if (e.target === e.currentTarget) drawer.current?.close() }}>
      <div className="min-h-full flex flex-col p-5">{content}</div>
    </dialog>
    {modal === 'search' && <Finder close={close} />}
    {modal === 'account' && <Dialog open title="Администратор" onClose={close}>
      <button className="nav-item w-full" onClick={() => show('password')}><KeyRound size={17}/>Сменить пароль</button>
      <button className="nav-item w-full text-danger" onClick={() => {
        localStorage.removeItem('auth_token')
        qc.clear()
        navigate('/login', { replace: true })
      }}><LogOut size={17}/>Выйти</button>
    </Dialog>}
    {modal === 'password' && <ChangePasswordDialog onClose={close} />}
  </>
}
