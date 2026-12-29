import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { getPanelVersion } from '@/api/update'
import { ChangePasswordDialog } from '@/components/ChangePasswordDialog'
import { NavLink, useNavigate } from 'react-router-dom'
import {
  LayoutDashboard, Server, Users, Link2, Cable,
  GitBranch, KeyRound, LogOut, Zap, ScrollText,
} from 'lucide-react'
import { cn } from '@/lib/utils'

const NAV = [
  { to: '/',              icon: LayoutDashboard, label: 'Главная'       },
  { to: '/servers',       icon: Server,          label: 'Серверы'       },
  { to: '/users',         icon: Users,           label: 'Пользователи'  },
  { to: '/subscriptions', icon: Link2,           label: 'Подписки'      },
  { to: '/proxies',       icon: Cable,           label: 'Прокси'        },
  { to: '/cascade',       icon: GitBranch,       label: 'Маршруты трафика' },
  { to: '/logs',          icon: ScrollText,      label: 'Логи'          },
]

export function Sidebar() {
  const navigate = useNavigate()
  const version = useQuery({ queryKey: ['panel-version'], queryFn: getPanelVersion, refetchInterval: 60_000 })
  const [showPasswordDialog, setShowPasswordDialog] = useState(false)

  return (
    <aside
      className="w-[250px] h-screen flex flex-col shrink-0"
      style={{ background: '#111115', borderRight: '1px solid rgba(255,255,255,0.06)' }}
    >
      {/* Логотип */}
      <div
        className="h-[68px] flex items-center gap-3 px-6"
        style={{ borderBottom: '1px solid rgba(255,255,255,0.06)' }}
      >
        <div
          className="w-7 h-7 rounded-lg flex items-center justify-center shrink-0"
          style={{
            background: 'linear-gradient(135deg, #8a7ef8, #5b52d6)',
            boxShadow: '0 0 14px rgba(124,111,247,0.4)',
          }}
        >
          <Zap className="w-4 h-4 text-white" strokeWidth={2.5} />
        </div>
        <span className="text-[16px] font-semibold text-text" style={{ letterSpacing: '-0.01em' }}>
          H2 Panel
        </span>
      </div>

      {/* Навигация */}
      <nav className="flex-1 px-4 py-4 space-y-1 overflow-y-auto">
        {NAV.map(({ to, icon: Icon, label }) => (
          <NavLink
            key={to}
            to={to}
            end={to === '/'}
            className={({ isActive }) =>
              cn(
                'flex items-center gap-3 px-4 py-3 rounded-xl text-[15px] transition-all duration-100 group',
                isActive ? 'text-text font-medium' : 'text-sub hover:text-text',
              )
            }
            style={({ isActive }) =>
              isActive ? { background: 'rgba(124,111,247,0.13)' } : undefined
            }
          >
            {({ isActive }) => (
              <>
                <Icon
                  className={cn(
                    'w-[17px] h-[17px] shrink-0 transition-colors duration-100',
                    isActive ? 'text-accent' : 'text-dim group-hover:text-sub',
                  )}
                  strokeWidth={isActive ? 2 : 1.75}
                />
                {label}
              </>
            )}
          </NavLink>
        ))}
      </nav>

      {/* Выход */}
      <div className="px-4 py-4" style={{ borderTop: '1px solid rgba(255,255,255,0.06)' }}>
        <div className="flex items-center justify-between gap-2 px-4 pb-2 text-[12px] text-sub">
          <span>H2 Panel</span>
          <span className="font-mono text-right break-all text-indigo-300">
            {version.data?.currentVersion ?? (version.isPending ? '…' : 'Нет данных')}
          </span>
        </div>
        <button
          onClick={() => setShowPasswordDialog(true)}
          className="w-full flex items-center gap-3 px-4 py-3 rounded-xl text-[15px] text-sub hover:text-text"
        >
          <KeyRound className="w-[17px] h-[17px] shrink-0" strokeWidth={1.75} />
          Сменить пароль
        </button>
        {showPasswordDialog && <ChangePasswordDialog onClose={() => setShowPasswordDialog(false)} />}
        <button
          onClick={() => { localStorage.removeItem('auth_token'); navigate('/login') }}
          className="w-full flex items-center gap-3 px-4 py-3 rounded-xl text-[15px] text-dim hover:text-sub transition-all duration-100 group"
        >
          <LogOut className="w-[17px] h-[17px] shrink-0" strokeWidth={1.75} />
          Выйти
        </button>
      </div>
    </aside>
  )
}
