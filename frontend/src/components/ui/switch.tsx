import { cn } from '@/lib/utils'

interface SwitchProps {
  label?: string
  checked: boolean
  onCheckedChange: (v: boolean) => void
  disabled?: boolean
  className?: string
}

export function Switch({ label, checked, onCheckedChange, disabled, className }: SwitchProps) {
  return (
    <button
      type="button"
      aria-label={label}
      role="switch"
      aria-checked={checked}
      disabled={disabled}
      onClick={() => onCheckedChange(!checked)}
      className={cn('relative w-10 h-[22px] rounded-full cursor-pointer transition-all duration-200',
        'disabled:opacity-40 disabled:cursor-not-allowed', className)}
      style={{ background: checked ? 'var(--primary)' : 'var(--color-dim)' }}
    >
      <span
        className={cn(
          'absolute top-[2px] left-[2px] w-[18px] h-[18px] rounded-full bg-white',
          'transition-transform duration-200',
          checked && 'translate-x-[18px]',
        )}
        style={{ boxShadow: '0 1px 3px rgba(0,0,0,0.4)' }}
      />
    </button>
  )
}
