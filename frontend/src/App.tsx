import { createBrowserRouter, Navigate, RouterProvider } from 'react-router-dom'
import { AppLayout } from '@/components/layout/AppLayout'
import { Login } from '@/pages/Login'
import { Dashboard } from '@/pages/Dashboard'
import { Users } from '@/pages/Users'
import { Subscriptions } from '@/pages/Subscriptions'
import { Cascade } from '@/pages/Cascade'

const router = createBrowserRouter([
  { path: '/login', element: <Login /> },
  {
    path: '/',
    element: <AppLayout />,
    children: [
      { index: true,                  element: <Dashboard />    },
      { path: 'servers',              lazy: async () => ({ Component: (await import('@/pages/Servers')).Servers })      },
      { path: 'proxies',              lazy: async () => ({ Component: (await import('@/pages/Proxies')).Proxies })      },
      { path: 'users',                element: <Users />        },
      { path: 'subscriptions',        element: <Subscriptions /> },
      { path: 'cascade',              element: <Cascade />      },
      { path: 'logs',                 lazy: async () => ({ Component: (await import('@/pages/Logs')).Logs })         },
      { path: 'settings',             element: <Navigate to="/servers" replace />     },
    ],
  },
])

export default function App() {
  return <RouterProvider router={router} />
}
