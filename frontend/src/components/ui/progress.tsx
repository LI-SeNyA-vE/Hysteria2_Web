import { cn } from '@/lib/utils'

export function Progress({ value, className }: { value: number; className?: string }) {
  const pct = Math.min(100, Math.max(0, value))
  return <div className={cn('h-1.5 w-full rounded-full overflow-hidden bg-line', className)}>
    <div style={{ width: pct + '%' }} className={cn('h-full rounded-full', pct >= 100 ? 'bg-danger' : pct >= 85 ? 'bg-warning' : 'bg-accent')} />
  </div>
}
