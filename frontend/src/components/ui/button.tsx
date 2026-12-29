import { forwardRef, type ButtonHTMLAttributes } from 'react'
import { LoaderCircle } from 'lucide-react'
import { cn } from '@/lib/utils'

interface ButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: 'default' | 'outline' | 'ghost' | 'danger'
  size?: 'sm' | 'md' | 'lg' | 'icon'
  loading?: boolean
}

const styles = {
  default: 'bg-(--primary) text-white shadow-xs hover:brightness-110',
  outline: 'bg-layer border-field text-sub hover:text-text hover:bg-elevated shadow-xs',
  ghost: 'text-sub hover:text-accent hover:bg-hover',
  danger: 'bg-[#c43145] hover:brightness-110 text-white',
}

export const Button = forwardRef<HTMLButtonElement, ButtonProps>(
  ({ className, variant = 'default', size = 'md', loading, children, disabled, ...props }, ref) => (
    <button ref={ref} disabled={disabled || loading} aria-busy={loading}
      className={cn(
        'inline-flex items-center justify-center gap-2 font-medium rounded-[9px] border border-transparent',
        'select-none disabled:opacity-50 disabled:cursor-not-allowed [&_svg]:shrink-0',
        styles[variant],
        size === 'sm' && 'min-h-9 px-3 py-1.5 text-[13px]',
        size === 'md' && 'min-h-10 px-4 py-2 text-sm',
        size === 'lg' && 'min-h-11 px-5 py-2 text-[15px]',
        size === 'icon' && 'size-9 shrink-0 rounded-lg',
        className,
      )} {...props}>
      {loading ? <LoaderCircle aria-label="Загрузка" className="animate-spin size-4" /> : children}
    </button>
  )
)
Button.displayName = 'Button'
