import { cn } from '@/lib/utils'
import type { ReactNode } from 'react'

const tones = {
  default: 'bg-accent/10 text-accent',
  success: 'bg-success/10 text-success',
  danger: 'bg-danger/10 text-danger',
  warning: 'bg-warning/10 text-warning',
  muted: 'bg-hover text-sub',
}

interface BadgeProps {
  children: ReactNode
  variant?: keyof typeof tones
  dot?: boolean
  className?: string
}

export function Badge({ children, variant = 'default', dot, className }: BadgeProps) {
  return <span className={cn('inline-flex items-center gap-1.5 px-2.5 py-1 rounded-full text-xs font-medium leading-4', tones[variant], className)}>
    {dot && <span className="size-1.5 rounded-full shrink-0 bg-current" />}
    {children}
  </span>
}
