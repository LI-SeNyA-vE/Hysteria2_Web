import { forwardRef, useId, type SelectHTMLAttributes } from 'react'
import { ChevronDown } from 'lucide-react'
import { cn } from '@/lib/utils'

interface SelectProps extends SelectHTMLAttributes<HTMLSelectElement> { label?: string }

export const Select = forwardRef<HTMLSelectElement, SelectProps>(
  ({ className, label, id, children, ...props }, ref) => {
    const fallback = useId()
    const field = id ?? fallback
    return <div className="w-full min-w-0">
      {label && <label htmlFor={field} className="block text-[13px] font-medium text-text mb-1.5">{label}</label>}
      <div className="relative">
        <select ref={ref} id={field} className={cn('control w-full appearance-none pr-9 truncate', className)} {...props}>
          {children}
        </select>
        <ChevronDown size={16} className="absolute right-3 top-1/2 -translate-y-1/2 pointer-events-none text-dim" />
      </div>
    </div>
  }
)
Select.displayName = 'Select'
