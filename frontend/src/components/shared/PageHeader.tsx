import type { ReactNode } from 'react'

interface PageHeaderProps {
  title: string
  description?: ReactNode
  action?: ReactNode
}

export function PageHeader({ title, description, action }: PageHeaderProps) {
  return <header className="flex flex-wrap items-center justify-between gap-4 mb-6">
    <div className="min-w-0">
      <h1 className="text-[26px] sm:text-[30px] font-semibold leading-tight tracking-[-0.035em]">{title}</h1>
      {description && <div className="mt-1.5 text-[13px] sm:text-sm text-sub">{description}</div>}
    </div>
    {action && <div className="flex flex-wrap items-center gap-2">{action}</div>}
  </header>
}
