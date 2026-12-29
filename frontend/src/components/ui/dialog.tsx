import { useId, useLayoutEffect, useRef, type ReactNode } from 'react'
import { X } from 'lucide-react'
import { cn } from '@/lib/utils'
import { Button } from './button'

interface DialogProps {
  open: boolean
  onClose: () => void
  title: string
  description?: string
  children: ReactNode
  className?: string
}

export function Dialog({ open, onClose, title, description, children, className }: DialogProps) {
  const panel = useRef<HTMLDialogElement>(null)
  const titleId = useId()
  useLayoutEffect(() => {
    const el = panel.current
    if (!open || !el) return
    el.showModal()
    el.querySelector<HTMLElement>('input:not(:disabled,[type=hidden]),select:not(:disabled)')?.focus({ preventScroll: true })
    return () => el.close()
  }, [open])

  if (!open) return null
  return <dialog ref={panel} aria-labelledby={titleId}
    onCancel={e => { e.preventDefault(); onClose() }}
    onClick={e => { if (e.target === e.currentTarget) onClose() }}
    className={cn('m-auto w-[calc(100%-24px)] max-w-md max-h-[92dvh] rounded-2xl bg-layer text-text overflow-y-auto shadow-2xl backdrop:bg-[#0b173c]/45 backdrop:backdrop-blur-[3px]', className)}>
    <div className="min-h-full [overflow-wrap:anywhere]">
      <div className="flex items-start gap-3 justify-between px-4 sm:px-6 pt-5 pb-4 border-b border-line">
        <div className="min-w-0">
          <h2 id={titleId} className="text-xl font-semibold tracking-tight">{title}</h2>
          {description && <p className="text-[13px] mt-1 text-sub">{description}</p>}
        </div>
        <Button type="button" className="-mr-1 -mt-1" variant="ghost" size="icon" onClick={onClose} aria-label="Закрыть"><X size={18}/></Button>
      </div>
      <div className="p-4 sm:p-6">{children}</div>
    </div>
  </dialog>
}
