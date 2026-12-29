import type { ComponentProps } from 'react'
import { useHref, useLinkClickHandler, useLocation } from 'react-router-dom'
import { panelDestination } from '@/lib/dialogNavigation'

type Props = Omit<ComponentProps<'a'>, 'href'> & { to: string }

// Copying a link or opening a new tab still uses its standalone URL.
export function PanelLink({ to, onClick, ...props }: Props) {
  const href = useHref(to)
  const destination = panelDestination(useLocation(), to)
  const follow = useLinkClickHandler(destination.to, { ...destination.options, target: props.target })
  return <a {...props} href={href} onClick={event => {
    onClick?.(event)
    if (!event.defaultPrevented) follow(event)
  }}/>
}
