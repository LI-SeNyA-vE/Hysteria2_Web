import { parsePath, useLocation, useNavigate, type Location, type Path } from 'react-router-dom'

const dialogKeys = {
  '/servers': ['new', 'server', 'tab', 'port'],
  '/cascade': ['new', 'route'],
  '/proxies': ['new', 'kind', 'check'],
  '/users': ['new'],
  '/subscriptions': ['new'],
}

export type PanelDialogProps = { params: URLSearchParams, close: () => void }

export function dialogTarget({ pathname, search }: Partial<Path>) {
  if (!pathname || !search || !Object.hasOwn(dialogKeys, pathname)) return
  const path = pathname as keyof typeof dialogKeys
  const params = new URLSearchParams(search)
  if (params.get('new') === '1' ||
    (path === '/servers' && params.has('server')) ||
    (path === '/cascade' && params.has('route')) ||
    (path === '/proxies' && params.has('check'))) return { path, params }
}

export function dialogForLink(to: string) {
  return dialogTarget(parsePath(to))
}

// Keep the outlet and its URL intact. A chain of dialogs takes one history entry.
export function panelDestination(location: Location, to: string) {
  if (!dialogForLink(to)) return { to }
  const { pathname, search, hash, state } = location
  return {
    to: { pathname, search, hash },
    options: {
      state: { ...state, panelDialog: to },
      replace: !!state?.panelDialog || !!dialogTarget(location),
      preventScrollReset: true,
    },
  }
}

export function usePanelNavigate() {
  const navigate = useNavigate()
  const location = useLocation()
  return (to: string) => {
    const destination = panelDestination(location, to)
    return navigate(destination.to, destination.options)
  }
}

// A pasted link has no previous panel entry. Keep the section, filters and anchor.
export function withoutDialog(location: Path) {
  const match = dialogTarget(location)
  if (!match) return location
  for (const key of dialogKeys[match.path]) match.params.delete(key)
  const query = match.params.toString()
  return { pathname: location.pathname, search: query ? '?' + query : '', hash: location.hash }
}
