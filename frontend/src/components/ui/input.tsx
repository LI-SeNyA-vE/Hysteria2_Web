import { forwardRef, useId, type InputHTMLAttributes } from 'react'
import { cn } from '@/lib/utils'
import { FieldHelp } from './field-help'

interface InputProps extends InputHTMLAttributes<HTMLInputElement> {
  label?: string
  hint?: string
  tooltip?: string
  error?: string
}

export const Input = forwardRef<HTMLInputElement, InputProps>(
  ({ className, label, hint, tooltip, error, id, ...props }, ref) => {
    const fallback = useId()
    const field = id ?? fallback
    return <div className="w-full min-w-0">
      {label && <div className="mb-1.5 flex items-center gap-2">
        <label htmlFor={field} className="text-[13px] font-medium text-text">{label}</label>
        {tooltip && <FieldHelp label={label} text={tooltip} />}
      </div>}
      <input ref={ref} id={field} aria-invalid={!!error}
        aria-describedby={error || hint ? field + '-help' : undefined}
        className={cn('control w-full aria-invalid:border-danger', className)} {...props} />
      {(error || hint) && <p id={field + '-help'} role={error ? 'alert' : undefined}
        className={cn('mt-1.5 text-xs leading-relaxed', error ? 'text-danger' : 'text-sub')}>{error || hint}</p>}
    </div>
  }
)
Input.displayName = 'Input'
